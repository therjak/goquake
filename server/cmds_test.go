// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"goquake/cbuf"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/protocol"
)

func TestServerCommandBuffer(t *testing.T) {
	cv := cvars.New()
	testVar := cvar.New("test_sv_var", "0", cvar.NONE)
	if err := cv.Add(testVar); err != nil {
		t.Fatalf("cv.Add failed: %v", err)
	}

	s1 := NewServer(cv)
	s2 := NewServer(cv)

	s1.cbuf.AddText("alias bump \"test_sv_var 42\"\n")
	s1.cbuf.AddText("bump\n")

	if s2.cbuf.Buf() != "" {
		t.Fatalf("s2 cbuf = %q, want empty", s2.cbuf.Buf())
	}

	s1.cbuf.Execute()

	if got := testVar.String(); got != "42" {
		t.Errorf("test_sv_var = %q, want %q", got, "42")
	}
}

func TestServerShutdownClearsCommandBuffer(t *testing.T) {
	cv := cvars.New()
	s := NewServer(cv)
	s.cbuf.AddText("wait\necho stale\n")
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if got := s.cbuf.Buf(); got != "" {
		t.Errorf("s.cbuf.Buf() = %q, want empty", got)
	}
}

func TestServerCvarHelperCommands(t *testing.T) {
	cv := cvars.New()
	testVar := cvar.New("test_sv_toggle", "0", cvar.NONE)
	if err := cv.Add(testVar); err != nil {
		t.Fatalf("cv.Add failed: %v", err)
	}

	s := NewServer(cv)
	s.cbuf.AddText("toggle test_sv_toggle\n")
	s.cbuf.AddText("inc test_sv_toggle 2\n")
	s.cbuf.Execute()

	if got := testVar.String(); got != "3" {
		t.Errorf("test_sv_toggle = %q, want %q", got, "3")
	}

	s.cbuf.AddText("reset test_sv_toggle\n")
	s.cbuf.Execute()

	if got := testVar.String(); got != "0" {
		t.Errorf("test_sv_toggle after reset = %q, want %q", got, "0")
	}
}

func TestServerFramePropagatesCommandError(t *testing.T) {
	cv := cvars.New()
	s := NewServer(cv)
	wantErr := errors.New("fatal cmd error")
	if err := s.commands.Add("failcmd", func(_ cbuf.Arguments) error {
		return wantErr
	}); err != nil {
		t.Fatalf("Add failed: %v", err)
	}

	s.cbuf.AddText("failcmd\n")
	if err := s.ServerFrame(); !errors.Is(err, wantErr) {
		t.Errorf("ServerFrame() err = %v, want %v", err, wantErr)
	}
}

func TestServerChangelevelMissingMapNonFatal(t *testing.T) {
	var logged strings.Builder
	conlog.SetPrintf(func(format string, v ...any) {
		fmt.Fprintf(&logged, format, v...)
	})
	defer conlog.SetPrintf(nil)

	cv := cvars.New()
	s := NewServer(cv)
	s.active = true
	s.cbuf.AddText("changelevel nonexistent_map_xyz\n")
	if err := s.cbuf.Execute(); err != nil {
		t.Errorf("Execute() err = %v, want nil for missing map", err)
	}
	if !strings.Contains(logged.String(), "cannot find map nonexistent_map_xyz") {
		t.Errorf("logged = %q, want message about missing map", logged.String())
	}
}

func TestVMChangelevelMissingMapDoesNotSetIssued(t *testing.T) {
	var logged strings.Builder
	conlog.SetPrintf(func(format string, v ...any) {
		fmt.Fprintf(&logged, format, v...)
	})
	defer conlog.SetPrintf(nil)

	cv := cvars.New()
	s := NewServer(cv)
	s.vm.issueChangeLevel(s, "nonexistent_map_xyz")
	if s.vm.changeLevelIssued {
		t.Errorf("s.vm.changeLevelIssued = true, want false for missing map")
	}
	if got := s.cbuf.Buf(); got != "" {
		t.Errorf("s.cbuf.Buf() = %q, want empty", got)
	}
	if !strings.Contains(logged.String(), "cannot find map nonexistent_map_xyz") {
		t.Errorf("logged = %q, want message about missing map", logged.String())
	}
}

func TestServerProtocol(t *testing.T) {
	cv := cvars.New()
	s := NewServer(cv)
	if got := s.Protocol(); got != protocol.FitzQuake {
		t.Fatalf("default Protocol() = %d, want %d", got, protocol.FitzQuake)
	}

	if err := s.SetProtocol(protocol.RMQ); err != nil {
		t.Fatalf("SetProtocol(RMQ) failed: %v", err)
	}
	if got := s.Protocol(); got != protocol.RMQ {
		t.Errorf("Protocol() = %d, want %d", got, protocol.RMQ)
	}

	// reset() must not clear the configured defaultProtocol
	s.reset()
	if got := s.Protocol(); got != protocol.RMQ {
		t.Errorf("Protocol() after reset() = %d, want %d", got, protocol.RMQ)
	}

	if err := s.SetProtocol(12345); err == nil {
		t.Errorf("SetProtocol(12345) = nil, want error")
	}
	if got := s.Protocol(); got != protocol.RMQ {
		t.Errorf("Protocol() changed after invalid SetProtocol: got %d, want %d", got, protocol.RMQ)
	}

	s.cbuf.AddText("sv_protocol 15\n")
	if err := s.cbuf.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if got := s.Protocol(); got != protocol.NetQuake {
		t.Errorf("Protocol() after sv_protocol 15 = %d, want %d", got, protocol.NetQuake)
	}
}
