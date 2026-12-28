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
	"goquake/net"
	"goquake/progs"
	"goquake/protocol"
)

func TestServerCommandBuffer(t *testing.T) {
	s1 := NewServer()
	s2 := NewServer()

	testVar := cvar.New("test_sv_var", "0", cvar.NONE)
	if err := s1.cvars.registry.Add(testVar); err != nil {
		t.Fatalf("registry.Add failed: %v", err)
	}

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
	s := NewServer()
	testVar := cvar.New("test_sv_shutdown", "0", cvar.NONE)
	if err := s.cvars.registry.Add(testVar); err != nil {
		t.Fatalf("registry.Add failed: %v", err)
	}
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
	s := NewServer()
	testVar := cvar.New("test_sv_toggle", "0", cvar.NONE)
	if err := s.cvars.registry.Add(testVar); err != nil {
		t.Fatalf("registry.Add failed: %v", err)
	}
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
	s := NewServer()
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

	s := NewServer()
	s.active.Store(true)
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

	s := NewServer()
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
	s := NewServer()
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
	s := NewServer()
	testVar := cvar.New("test_sv_enqueued", "0", cvar.NONE)
	if err := s.cvars.registry.Add(testVar); err != nil {
		t.Fatalf("registry.Add failed: %v", err)
	}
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
	s := NewServer()
	counter := cvar.New("test_sv_concurrent", "0", cvar.NONE)
	if err := s.cvars.registry.Add(counter); err != nil {
		t.Fatalf("registry.Add failed: %v", err)
	}
	const workers = 4
	const perWorker = 25

	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for range perWorker {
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
	s1 := NewServer()
	s2 := NewServer()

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

func TestServerGameConfigSnapshot(t *testing.T) {
	s := NewServer()
	s.EnqueueCommand(`hostname "My Quake Server"`)
	s.EnqueueCommand("coop 1")
	s.EnqueueCommand("teamplay 2")
	s.EnqueueCommand("skill 3")
	s.EnqueueCommand("fraglimit 20")
	s.EnqueueCommand("timelimit 15")
	s.EnqueueCommand("sv_gravity 400")

	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}

	got := s.GameConfig()
	want := GameConfig{
		HostName:   "My Quake Server",
		Coop:       true,
		DeathMatch: false,
		TeamPlay:   2,
		Skill:      3,
		FragLimit:  20,
		TimeLimit:  15,
		Gravity:    400,
	}
	if got != want {
		t.Errorf("GameConfig() = %+v, want %+v", got, want)
	}
}

func TestServerWriteArchivedCvars(t *testing.T) {
	s := NewServer()
	s.EnqueueCommand("sv_altnoclip 0")
	s.EnqueueCommand("saved1 42")
	s.EnqueueCommand("seta custom_sv_var 7")
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}

	var b strings.Builder
	if err := s.WriteArchivedCvars(&b); err != nil {
		t.Fatalf("WriteArchivedCvars() err = %v", err)
	}
	out := b.String()
	for _, want := range []string{
		"sv_altnoclip \"0\"\n",
		"saved1 \"42\"\n",
		"seta custom_sv_var \"7\"\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("WriteArchivedCvars() missing %q, got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "sv_gravity") {
		t.Errorf("WriteArchivedCvars() should not include non-archived sv_gravity, got:\n%s", out)
	}
}

func TestServerShutdownActivePreservesQueuedCommands(t *testing.T) {
	s := NewServer()
	s.active.Store(true)
	s.cvars.deathMatch.SetByString("1")

	// Enqueue cvar updates and a trailing command, then tear down active state
	// as mapCmd does before SpawnServer.
	s.EnqueueCommand("deathmatch 0")
	s.EnqueueCommand("coop 1")
	s.cbuf.AddText("skill 2\n")

	if err := s.shutdownActive(); err != nil {
		t.Fatalf("shutdownActive() err = %v", err)
	}
	if s.Active() {
		t.Fatalf("s.Active() = true after shutdownActive(), want false")
	}

	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}

	cfg := s.GameConfig()
	if cfg.DeathMatch {
		t.Errorf("GameConfig().DeathMatch = true, want false")
	}
	if !cfg.Coop {
		t.Errorf("GameConfig().Coop = false, want true")
	}
	if cfg.Skill != 2 {
		t.Errorf("GameConfig().Skill = %d, want 2", cfg.Skill)
	}
}

func TestServerMaxPlayersFIFO(t *testing.T) {
	origMaxClients := svs.maxClients
	origMaxClientsLimit := svs.maxClientsLimit
	origNetMaxClients := net.MaxClients()
	origPort := net.Port()
	net.SetPort(0)
	t.Cleanup(func() {
		svs.maxClients = origMaxClients
		svs.maxClientsLimit = origMaxClientsLimit
		net.SetMaxClients(origNetMaxClients)
		net.SetPort(origPort)
	})

	svs.maxClients = 1
	svs.maxClientsLimit = 4

	s := NewServer()
	t.Cleanup(s.StopListen)

	// coop 1 followed by maxplayers 4 in the same frame must see coop=true
	// and keep deathmatch=false.
	s.EnqueueCommand("coop 1")
	s.EnqueueCommand("maxplayers 4")
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if got := s.MaxClients(); got != 4 {
		t.Errorf("MaxClients() = %d, want 4", got)
	}
	if got := net.MaxClients(); got != 4 {
		t.Errorf("net.MaxClients() = %d, want 4", got)
	}
	if !s.Listening() {
		t.Fatal("Listening() = false after maxplayers 4, want true")
	}
	if cfg := s.GameConfig(); !cfg.Coop || cfg.DeathMatch {
		t.Errorf("after coop 1 + maxplayers 4: GameConfig() = %+v, want Coop=true DeathMatch=false", cfg)
	}

	// Lowering maxplayers while already listening must still sync net.MaxClients().
	s.EnqueueCommand("maxplayers 2")
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if !s.Listening() {
		t.Errorf("Listening() = false after maxplayers 2, want true")
	}
	if got := s.MaxClients(); got != 2 {
		t.Errorf("MaxClients() = %d, want 2", got)
	}
	if got := net.MaxClients(); got != 2 {
		t.Errorf("net.MaxClients() = %d, want 2", got)
	}

	// coop 0 followed by maxplayers 4 enables deathmatch.
	s.EnqueueCommand("coop 0")
	s.EnqueueCommand("maxplayers 4")
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if cfg := s.GameConfig(); cfg.Coop || !cfg.DeathMatch {
		t.Errorf("after coop 0 + maxplayers 4: GameConfig() = %+v, want Coop=false DeathMatch=true", cfg)
	}

	// maxplayers 1 disables deathmatch.
	s.EnqueueCommand("maxplayers 1")
	if err := s.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if got := s.MaxClients(); got != 1 {
		t.Errorf("MaxClients() = %d, want 1", got)
	}
	if got := net.MaxClients(); got != 1 {
		t.Errorf("net.MaxClients() = %d, want 1", got)
	}
	if cfg := s.GameConfig(); cfg.DeathMatch {
		t.Errorf("after maxplayers 1: GameConfig().DeathMatch = true, want false")
	}
}

func TestServerSpawnEvents(t *testing.T) {
	s := NewServer()

	if _, ok := s.PollSpawnEvent(); ok {
		t.Fatal("PollSpawnEvent() returned event before any spawn")
	}

	s.notifySpawn(true)
	s.notifySpawn(false)

	ev, ok := s.PollSpawnEvent()
	if !ok || !ev.OK {
		t.Fatalf("first PollSpawnEvent() = (%+v, %v), want ({OK:true}, true)", ev, ok)
	}
	ev, ok = s.PollSpawnEvent()
	if !ok || ev.OK {
		t.Fatalf("second PollSpawnEvent() = (%+v, %v), want ({OK:false}, true)", ev, ok)
	}
	if _, ok := s.PollSpawnEvent(); ok {
		t.Fatal("PollSpawnEvent() returned unexpected third event")
	}

	// Overflowing the buffer must never block and should keep the latest events.
	for i := range 10 {
		s.notifySpawn(i%2 == 0)
	}
	var last SpawnEvent
	count := 0
	for {
		ev, ok := s.PollSpawnEvent()
		if !ok {
			break
		}
		last = ev
		count++
	}
	if count != cap(s.spawnEvents) {
		t.Errorf("drained %d events, want %d", count, cap(s.spawnEvents))
	}
	if last.OK {
		t.Errorf("last event OK = true, want false (i=9)")
	}

	s.notifySpawn(true)
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}
	if _, ok := s.PollSpawnEvent(); ok {
		t.Errorf("PollSpawnEvent() returned event after Shutdown")
	}
}

func TestServerLoadMissingFileNotifiesFailure(t *testing.T) {
	buf := conlog.NewBuffer(32)
	orig := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(orig) })

	s := NewServer()
	s.EnqueueCommand("load nonexistent_savegame_xyz")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}

	ev, ok := s.PollSpawnEvent()
	if !ok {
		t.Fatal("expected a SpawnEvent after failed load")
	}
	if ev.OK {
		t.Errorf("SpawnEvent.OK = true, want false for missing savegame")
	}
	if !strings.Contains(string(buf.Dump()), "ERROR: couldn't read file.") {
		t.Errorf("expected read error in conlog, got:\n%s", string(buf.Dump()))
	}
}

func TestServerTickRateCvar(t *testing.T) {
	if !IsServerCvar("sv_tickrate") {
		t.Fatal("IsServerCvar(\"sv_tickrate\") = false, want true")
	}

	s := NewServer()
	if got := s.cvars.tickRate.Value(); got != 72 {
		t.Fatalf("default sv_tickrate = %v, want 72", got)
	}

	cases := []struct {
		cmd  string
		want float32
	}{
		{"sv_tickrate 20", 20},
		{"sv_tickrate 120", 120},
		{"sv_tickrate 0", 10},
		{"sv_tickrate -5", 10},
		{"sv_tickrate 5", 10},
		{"sv_tickrate 5000", 1000},
		{"sv_tickrate nan", 10},
		{"sv_tickrate inf", 10},
		{"sv_tickrate -inf", 10},
	}
	for _, tc := range cases {
		s.EnqueueCommand(tc.cmd)
		if err := s.FlushCommands(); err != nil {
			t.Fatalf("FlushCommands(%q) err = %v", tc.cmd, err)
		}
		if got := s.cvars.tickRate.Value(); got != tc.want {
			t.Errorf("after %q: sv_tickrate = %v, want %v", tc.cmd, got, tc.want)
		}
	}

	s.EnqueueCommand("sv_tickrate 60")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}
	var b strings.Builder
	if err := s.WriteArchivedCvars(&b); err != nil {
		t.Fatalf("WriteArchivedCvars() err = %v", err)
	}
	if !strings.Contains(b.String(), "sv_tickrate \"60\"\n") {
		t.Errorf("WriteArchivedCvars() missing sv_tickrate \"60\", got:\n%s", b.String())
	}
}

func TestServerStatusAccessorsConcurrent(t *testing.T) {
	origMaxClients := svs.maxClients
	origMaxClientsLimit := svs.maxClientsLimit
	origNetMaxClients := net.MaxClients()
	t.Cleanup(func() {
		svs.maxClients = origMaxClients
		svs.maxClientsLimit = origMaxClientsLimit
		net.SetMaxClients(origNetMaxClients)
	})
	svs.maxClients = 1
	svs.maxClientsLimit = 8

	s := NewServer()
	t.Cleanup(s.StopListen)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				_ = s.Active()
				_ = s.Map()
				_ = s.Protocol()
				_ = s.MaxClients()
				_ = s.MaxClientsLimit()
			}
		}
	})

	for i := range 50 {
		s.active.Store(i%2 == 0)
		if i%2 == 0 {
			s.SetProtocol(protocol.FitzQuake)
		} else {
			s.SetProtocol(protocol.RMQ)
		}
		s.SetMaxClients(1 + i%4)
		s.name = "start"
		s.updateStatusSnapshot()
		s.reset()
	}
	close(stop)
	wg.Wait()
}

func TestServerSignalChannels(t *testing.T) {
	s := NewServer()

	// EnqueueCommand signals cmdNotify and coalesces without blocking.
	s.EnqueueCommand("echo a")
	s.EnqueueCommand("echo b")
	select {
	case <-s.cmdNotify:
	default:
		t.Fatal("expected cmdNotify signal after EnqueueCommand")
	}
	select {
	case <-s.cmdNotify:
		t.Fatal("unexpected second cmdNotify signal")
	default:
	}

	// Changing sv_tickrate signals tickRateChanged.
	s.EnqueueCommand("sv_tickrate 60")
	if err := s.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}
	select {
	case <-s.tickRateChanged:
	default:
		t.Fatal("expected tickRateChanged signal after sv_tickrate change")
	}
}

func TestServerErrorPolling(t *testing.T) {
	s := NewServer()

	if _, ok := s.PollError(); ok {
		t.Fatal("PollError() returned error before any report")
	}

	err1 := errors.New("err1")
	err2 := errors.New("err2")
	s.reportError(nil)
	s.reportError(err1)
	s.reportError(err2)

	got, ok := s.PollError()
	if !ok || !errors.Is(got, err1) {
		t.Fatalf("first PollError() = (%v, %v), want (%v, true)", got, ok, err1)
	}
	got, ok = s.PollError()
	if !ok || !errors.Is(got, err2) {
		t.Fatalf("second PollError() = (%v, %v), want (%v, true)", got, ok, err2)
	}
	if _, ok := s.PollError(); ok {
		t.Fatal("PollError() returned unexpected third error")
	}

	// Overflowing errCh must not block and should retain the latest error.
	var lastErr error
	for i := range 10 {
		lastErr = errors.New(strings.Repeat("e", i+1))
		s.reportError(lastErr)
	}
	var polled error
	count := 0
	for {
		e, ok := s.PollError()
		if !ok {
			break
		}
		polled = e
		count++
	}
	if count != cap(s.errCh) {
		t.Errorf("drained %d errors, want %d", count, cap(s.errCh))
	}
	if !errors.Is(polled, lastErr) {
		t.Errorf("last polled error = %v, want %v", polled, lastErr)
	}

	s.reportError(err1)
	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown() err = %v", err)
	}
	if _, ok := s.PollError(); ok {
		t.Error("PollError() returned error after Shutdown")
	}
}

func TestServerSetaArchivedSnapshotUpdates(t *testing.T) {
	t.Run("direct mutation after seta", func(t *testing.T) {
		s := NewServer()
		s.EnqueueCommand("seta sv_gravity 400")
		if err := s.FlushCommands(); err != nil {
			t.Fatalf("FlushCommands() err = %v", err)
		}

		// Subsequent direct mutation (e.g., from Go code or QuakeC) must refresh archivedCfg.
		s.cvars.serverGravity.SetByString("600")

		var b strings.Builder
		if err := s.WriteArchivedCvars(&b); err != nil {
			t.Fatalf("WriteArchivedCvars() err = %v", err)
		}
		if !strings.Contains(b.String(), "seta sv_gravity \"600\"\n") {
			t.Errorf("WriteArchivedCvars() missing updated sv_gravity, got:\n%s", b.String())
		}
	})

	t.Run("seta with unchanged value", func(t *testing.T) {
		s := NewServer()
		s.EnqueueCommand("seta sv_gravity 800")
		if err := s.FlushCommands(); err != nil {
			t.Fatalf("FlushCommands() err = %v", err)
		}

		var b strings.Builder
		if err := s.WriteArchivedCvars(&b); err != nil {
			t.Fatalf("WriteArchivedCvars() err = %v", err)
		}
		if !strings.Contains(b.String(), "seta sv_gravity \"800\"\n") {
			t.Errorf("WriteArchivedCvars() missing sv_gravity \"800\", got:\n%s", b.String())
		}
	})

	t.Run("seta before failing command", func(t *testing.T) {
		s := NewServer()
		wantErr := errors.New("boom")
		if err := s.commands.Add("failcmd", func(_ cbuf.Arguments) error {
			return wantErr
		}); err != nil {
			t.Fatalf("commands.Add() err = %v", err)
		}

		// Neither unchanged seta nor creating a new user cvar triggers a cvar callback,
		// so both rely on flushCommands refreshing archivedCfg even when a later command fails.
		s.EnqueueCommand("seta sv_accelerate 10\nseta custom_fail_var 15\nfailcmd")
		if err := s.FlushCommands(); !errors.Is(err, wantErr) {
			t.Fatalf("FlushCommands() err = %v, want %v", err, wantErr)
		}

		var b strings.Builder
		if err := s.WriteArchivedCvars(&b); err != nil {
			t.Fatalf("WriteArchivedCvars() err = %v", err)
		}
		got := b.String()
		for _, want := range []string{
			"seta sv_accelerate \"10\"\n",
			"seta custom_fail_var \"15\"\n",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("WriteArchivedCvars() missing %q, got:\n%s", want, got)
			}
		}
	})

	t.Run("vm cvar_set on user-defined seta cvar", func(t *testing.T) {
		s := NewServer()
		s.EnqueueCommand("seta custom_vm_var 1")
		if err := s.FlushCommands(); err != nil {
			t.Fatalf("FlushCommands() err = %v", err)
		}

		prog := progs.NewEmptyProg()
		prog.Globals.Parm0[0] = prog.AddString("custom_vm_var")
		prog.Globals.Parm1[0] = prog.AddString("2")
		s.vm.prog = prog

		if err := s.vm.cvarSet(s); err != nil {
			t.Fatalf("cvarSet() err = %v", err)
		}

		var b strings.Builder
		if err := s.WriteArchivedCvars(&b); err != nil {
			t.Fatalf("WriteArchivedCvars() err = %v", err)
		}
		if !strings.Contains(b.String(), "seta custom_vm_var \"2\"\n") {
			t.Errorf("WriteArchivedCvars() missing updated custom_vm_var, got:\n%s", b.String())
		}
	})
}
