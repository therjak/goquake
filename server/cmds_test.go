// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"errors"
	"strings"
	"sync"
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
	testVar := cvar.New("test_sv_shutdown", "0", cvar.NONE)
	if err := cv.Add(testVar); err != nil {
		t.Fatalf("cv.Add failed: %v", err)
	}
	s := NewServer(cv)
	s.cbuf.AddText("wait\necho stale\n")
	s.EnqueueCommand("test_sv_shutdown 42")
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown failed: %v", err)
	}
	if got := s.cbuf.Buf(); got != "" {
		t.Errorf("s.cbuf.Buf() = %q, want empty", got)
	}
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if got := testVar.String(); got != "0" {
		t.Errorf("test_sv_shutdown = %q, want %q", got, "0")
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
	buf := conlog.NewBuffer(16)
	orig := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(orig) })

	cv := cvars.New()
	s := NewServer(cv)
	s.active = true
	s.cbuf.AddText("changelevel nonexistent_map_xyz\n")
	if err := s.cbuf.Execute(); err != nil {
		t.Errorf("Execute() err = %v, want nil for missing map", err)
	}
	if logged := string(buf.Dump()); !strings.Contains(logged, "cannot find map nonexistent_map_xyz") {
		t.Errorf("logged = %q, want message about missing map", logged)
	}
}

func TestVMChangelevelMissingMapDoesNotSetIssued(t *testing.T) {
	buf := conlog.NewBuffer(16)
	orig := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(orig) })

	cv := cvars.New()
	s := NewServer(cv)
	s.vm.issueChangeLevel(s, "nonexistent_map_xyz")
	if s.vm.changeLevelIssued {
		t.Errorf("s.vm.changeLevelIssued = true, want false for missing map")
	}
	if got := s.cbuf.Buf(); got != "" {
		t.Errorf("s.cbuf.Buf() = %q, want empty", got)
	}
	if logged := string(buf.Dump()); !strings.Contains(logged, "cannot find map nonexistent_map_xyz") {
		t.Errorf("logged = %q, want message about missing map", logged)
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

func TestServerEnqueueCommand(t *testing.T) {
	cv := cvars.New()
	testVar := cvar.New("test_sv_enqueued", "0", cvar.NONE)
	if err := cv.Add(testVar); err != nil {
		t.Fatalf("cv.Add failed: %v", err)
	}

	s := NewServer(cv)
	s.EnqueueCommand("test_sv_enqueued 10")
	s.EnqueueCommand("inc test_sv_enqueued 5\n")
	s.EnqueueCommand("")

	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if got := testVar.String(); got != "15" {
		t.Errorf("test_sv_enqueued = %q, want %q", got, "15")
	}
}

func TestServerEnqueueCommandConcurrent(t *testing.T) {
	cv := cvars.New()
	counter := cvar.New("test_sv_concurrent", "0", cvar.NONE)
	if err := cv.Add(counter); err != nil {
		t.Fatalf("cv.Add failed: %v", err)
	}

	s := NewServer(cv)
	const workers = 4
	const perWorker = 25

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				s.EnqueueCommand("inc test_sv_concurrent 1")
			}
		}()
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	for {
		select {
		case <-done:
			if err := s.ServerFrame(); err != nil {
				t.Fatalf("final ServerFrame() err = %v", err)
			}
			if got := counter.Value(); got != workers*perWorker {
				t.Errorf("test_sv_concurrent = %v, want %v", got, workers*perWorker)
			}
			return
		default:
			if err := s.ServerFrame(); err != nil {
				t.Fatalf("ServerFrame() err = %v", err)
			}
		}
	}
}

func TestServerCvarsIsolated(t *testing.T) {
	s1 := NewServer(cvars.New())
	s2 := NewServer(cvars.New())

	if s1.cvars == nil || s1.cvars.registry == nil {
		t.Fatal("s1.cvars not initialized")
	}
	if _, ok := (*s1.cvars.registry)["sv_gravity"]; !ok {
		t.Fatal("sv_gravity missing from server cvar registry")
	}
	if _, ok := (*s1.cvars.registry)["registered"]; !ok {
		t.Fatal("registered missing from server cvar registry")
	}

	s1.cvars.serverGravity.SetByString("200")
	if got := s2.cvars.serverGravity.String(); got != "800" {
		t.Errorf("s2 sv_gravity = %q, want %q", got, "800")
	}
}
