// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"errors"
	"strings"
	"testing"
	"time"

	"goquake/cbuf"
)

func TestServerRunStartStop(t *testing.T) {
	s := NewServer()
	if s.Running() {
		t.Fatal("Running() = true before Start()")
	}

	s.Start()
	if !s.Running() {
		t.Fatal("Running() = false after Start()")
	}
	// Second Start() is a no-op.
	s.Start()

	s.Stop()
	if s.Running() {
		t.Fatal("Running() = true after Stop()")
	}
	// Second Stop() is a no-op.
	s.Stop()
}

func TestServerRunIdleCommandWakeupAndFlush(t *testing.T) {
	s := NewServer()
	s.Start()
	t.Cleanup(s.Stop)

	s.EnqueueCommand("sv_gravity 321")
	s.EnqueueCommand("sv_tickrate 100")

	// FlushCommands synchronizes with the server goroutine so queued commands
	// are guaranteed to have executed when it returns.
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}

	if got := s.GameConfig().Gravity; got != 321 {
		t.Errorf("GameConfig().Gravity = %v, want 321", got)
	}
	var b strings.Builder
	if err := s.WriteArchivedCvars(&b); err != nil {
		t.Fatalf("WriteArchivedCvars() err = %v", err)
	}
	if !strings.Contains(b.String(), "sv_tickrate \"100\"\n") {
		t.Errorf("WriteArchivedCvars() missing sv_tickrate \"100\", got:\n%s", b.String())
	}
}

func TestServerRunPropagatesCommandError(t *testing.T) {
	s := NewServer()
	wantErr := errors.New("async server error")
	if err := s.commands.Add("failasync", func(_ cbuf.Arguments) error {
		return wantErr
	}); err != nil {
		t.Fatalf("commands.Add() err = %v", err)
	}

	s.Start()
	t.Cleanup(s.Stop)

	s.EnqueueCommand("failasync")

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if err, ok := s.PollError(); ok {
			if !errors.Is(err, wantErr) {
				t.Fatalf("PollError() = %v, want %v", err, wantErr)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("timed out waiting for PollError()")
}

func TestServerRunShutdownSync(t *testing.T) {
	s := NewServer()
	s.Start()
	t.Cleanup(s.Stop)

	s.EnqueueCommand("sv_gravity 250")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}
	if s.Active() {
		t.Error("Active() = true after Shutdown()")
	}
	if _, ok := s.PollError(); ok {
		t.Error("PollError() returned error after Shutdown()")
	}
}

func TestServerRunRestartSync(t *testing.T) {
	s := NewServer()

	s.Start()
	s.EnqueueCommand("sv_gravity 300")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("first FlushCommands() err = %v", err)
	}
	s.Stop()

	s.Start()
	t.Cleanup(s.Stop)
	s.EnqueueCommand("sv_gravity 450")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("second FlushCommands() err = %v", err)
	}
	if got := s.GameConfig().Gravity; got != 450 {
		t.Fatalf("GameConfig().Gravity after restart = %v, want 450", got)
	}
}

func TestServerRunStartDuringStop(t *testing.T) {
	s := NewServer()
	started := make(chan struct{})
	release := make(chan struct{})
	if err := s.commands.Add("blockonce", func(_ cbuf.Arguments) error {
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatalf("commands.Add() err = %v", err)
	}

	s.Start()
	t.Cleanup(s.Stop)

	s.EnqueueCommand("blockonce")
	<-started

	stopDone := make(chan struct{})
	go func() {
		s.Stop()
		close(stopDone)
	}()

	// Give Stop() time to enter and block waiting for the loop to exit.
	time.Sleep(10 * time.Millisecond)

	startDone := make(chan struct{})
	go func() {
		s.Start()
		close(startDone)
	}()

	time.Sleep(10 * time.Millisecond)
	close(release)

	<-stopDone
	<-startDone

	if !s.Running() {
		t.Fatal("Running() = false after Start() racing with Stop()")
	}
	s.EnqueueCommand("sv_gravity 333")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}
	if got := s.GameConfig().Gravity; got != 333 {
		t.Fatalf("GameConfig().Gravity = %v, want 333", got)
	}
}

func TestServerRunConcurrentStartStopFlush(t *testing.T) {
	s := NewServer()
	t.Cleanup(s.Stop)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 50 {
			s.Start()
			s.Stop()
		}
	}()

	for {
		select {
		case <-done:
			return
		default:
			s.EnqueueCommand("sv_gravity 400")
			if err := s.FlushCommands(); err != nil {
				t.Fatalf("FlushCommands() err = %v", err)
			}
		}
	}
}
