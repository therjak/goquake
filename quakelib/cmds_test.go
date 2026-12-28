// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"goquake/conlog"
	"goquake/cvars"
	"goquake/server"
)

func TestForwardServerCvarCommands(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	for _, name := range []string{"sv_gravity", "pausable"} {
		if cv, ok := (*commandVars)[name]; ok {
			orig := cv.String()
			t.Cleanup(func() { cv.SetByString(orig) })
		}
	}

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	// Direct assignment and helper commands (including mixed/upper case) should be forwarded to svTODO.
	cmdBuf.AddText("SV_GRAVITY 250\n")
	cmdBuf.AddText("INC Sv_Gravity 50\n")
	cmdBuf.AddText("Toggle PAUSABLE\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("svTODO.ServerFrame() err = %v", err)
	}

	// Query server cvars directly through svTODO to verify values changed on the server.
	svTODO.EnqueueCommand("sv_gravity")
	svTODO.EnqueueCommand("pausable")
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("svTODO.ServerFrame() err = %v", err)
	}

	logged := string(buf.Dump())
	if !strings.Contains(logged, `"sv_gravity" is "300"`) {
		t.Errorf("expected server sv_gravity to be 300, log:\n%s", logged)
	}
	if !strings.Contains(logged, `"pausable" is "0"`) {
		t.Errorf("expected server pausable to be 0, log:\n%s", logged)
	}
}

func TestWriteCvarVariablesIncludesServerArchivedCvars(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	cmdBuf.AddText("sv_altnoclip 0\n")
	cmdBuf.AddText("saved2 99\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("svTODO.ServerFrame() err = %v", err)
	}

	var buf bytes.Buffer
	if err := writeCvarVariables(&buf); err != nil {
		t.Fatalf("writeCvarVariables() err = %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"sv_altnoclip \"0\"\n",
		"saved2 \"99\"\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("writeCvarVariables() missing %q", want)
		}
	}
}

func TestClientServerCvarsConcurrent(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	origFov := cvars.Fov.String()
	t.Cleanup(func() { cvars.Fov.SetByString(origFov) })

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				if err := svTODO.ServerFrame(); err != nil {
					t.Errorf("ServerFrame() err = %v", err)
					return
				}
			}
		}
	})

	var buf bytes.Buffer
	for i := range 100 {
		// Client hot-path reads & writes
		_ = cvars.Fov.Value()
		_ = cvars.RDrawEntities.Bool()
		cvars.Fov.SetValue(float32(90 + i%20))

		// Forward server cvar updates via client command buffer
		cmdBuf.AddText(fmt.Sprintf("sv_gravity %d\n", 400+i))
		cmdBuf.AddText(fmt.Sprintf("teamplay %d\n", i%3))
		cmdBuf.AddText(fmt.Sprintf("saved1 %d\n", i))
		if err := cmdBuf.Execute(); err != nil {
			t.Fatalf("cmdBuf.Execute() err = %v", err)
		}

		// Concurrent client reads of server snapshots
		cfg := svTODO.GameConfig()
		_ = cfg.Gravity
		_ = cfg.TeamPlay

		buf.Reset()
		if err := writeCvarVariables(&buf); err != nil {
			t.Fatalf("writeCvarVariables() err = %v", err)
		}
	}

	close(stop)
	wg.Wait()

	// Drain any remaining enqueued commands on the server.
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("final ServerFrame() err = %v", err)
	}
	if got := svTODO.GameConfig().Gravity; got != 499 {
		t.Errorf("final Gravity = %v, want 499", got)
	}
}

func TestRestartAndChangelevelForwardedAfterCvars(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	// skill 2 followed by restart in the same command buffer should apply
	// skill 2 and execute restart on the server without error.
	cmdBuf.AddText("skill 2\nrestart\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("svTODO.ServerFrame() err = %v", err)
	}
	if got := svTODO.GameConfig().Skill; got != 2 {
		t.Errorf("GameConfig().Skill = %d, want 2", got)
	}

	// changelevel while server is inactive should report an error to conlog.
	cmdBuf.AddText("changelevel e1m2\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if !strings.Contains(string(buf.Dump()), "Only the server may changelevel") {
		t.Errorf("expected inactive changelevel warning, got:\n%s", string(buf.Dump()))
	}
}

func TestSingleAndMultiplayerStartSequencesPreserveCvars(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() {
		svTODO.StopListen()
		svTODO = origServer
	})
	t.Cleanup(func() { pendingLocalConnect = false })

	// Initialize server maxClientsLimit via HostInit so maxplayers 4 works.
	svTODO.HostInit()

	// Start in deathmatch mode, then run the Single Player -> New Game sequence
	// (up to map, using "map" with no args to avoid loading progs.dat in tests).
	cmdBuf.AddText("deathmatch 1\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if !svTODO.GameConfig().DeathMatch {
		t.Fatal("expected DeathMatch=true before single-player reset")
	}

	cmdBuf.AddText("disconnect\nmaxplayers 1\ndeathmatch 0\ncoop 0\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	cfg := svTODO.GameConfig()
	if cfg.DeathMatch || cfg.Coop {
		t.Errorf("after single-player sequence: GameConfig() = %+v, want DeathMatch=false Coop=false", cfg)
	}

	// Multiplayer -> Game Options -> Begin Game sequence.
	cmdBuf.AddText("disconnect\nlisten 0\nmaxplayers 4\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if !svTODO.GameConfig().DeathMatch {
		t.Errorf("after multiplayer sequence: DeathMatch = false, want true")
	}
	if got := svTODO.MaxClients(); got != 4 {
		t.Errorf("after multiplayer sequence: MaxClients() = %d, want 4", got)
	}
}

func TestFlushCommandsPersistsArchivedCvarsBeforeConfigWrite(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	cmdBuf.AddText("sv_altnoclip 0\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}

	var buf bytes.Buffer
	if err := writeCvarVariables(&buf); err != nil {
		t.Fatalf("writeCvarVariables() err = %v", err)
	}
	if !strings.Contains(buf.String(), "sv_altnoclip \"0\"\n") {
		t.Errorf("writeCvarVariables() missing sv_altnoclip \"0\", got:\n%s", buf.String())
	}
}

func TestSvProtocolForwardedToServer(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	cmdBuf.AddText("sv_protocol 15\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("ServerFrame() err = %v", err)
	}
	if got := svTODO.Protocol(); got != 15 {
		t.Errorf("svTODO.Protocol() = %d, want 15", got)
	}
}

func TestHandleFrameErrorDrainsSpawnEvents(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() {
		pendingLocalConnect = false
		svTODO = origServer
	})

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	// Trigger a failed load so a SpawnEvent{OK: false} is queued on svTODO.
	pendingLocalConnect = true
	svTODO.EnqueueCommand("load nonexistent_savegame_xyz")
	if err := svTODO.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}

	// Simulate a frame error before completePendingLocalConnect runs.
	handleFrameError(errors.New("simulated spawn error"))

	if pendingLocalConnect {
		t.Errorf("pendingLocalConnect = true after handleFrameError, want false")
	}
	if ev, ok := svTODO.PollSpawnEvent(); ok {
		t.Errorf("PollSpawnEvent() = (%+v, true) after handleFrameError, want empty", ev)
	}
}

func TestLoadMissingFileDoesNotDisconnect(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	origState := cls.state
	t.Cleanup(func() {
		pendingLocalConnect = false
		cls.state = origState
		svTODO = origServer
	})

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	cls.state = ca_connected
	cmdBuf.AddText("load nonexistent_savegame_xyz\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if cls.state != ca_connected {
		t.Errorf("cls.state = %v after missing load, want ca_connected", cls.state)
	}
	if pendingLocalConnect {
		t.Errorf("pendingLocalConnect = true after missing load, want false")
	}
	if err := svTODO.FlushCommands(); err != nil {
		t.Fatalf("FlushCommands() err = %v", err)
	}
	if ev, ok := svTODO.PollSpawnEvent(); ok {
		t.Errorf("PollSpawnEvent() = (%+v, true), want no spawn event enqueued", ev)
	}
	if !strings.Contains(string(buf.Dump()), "ERROR: couldn't read file.") {
		t.Errorf("expected read error in conlog, got:\n%s", string(buf.Dump()))
	}
}

func TestHandleFrameErrorResetsStateAndLogs(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	origState := cls.state
	origConn := cls.connection
	origDemoNum := cls.demoNum
	origSignon := cls.signon
	origIntermission := cl.intermission
	origDisabled := screen.disabled
	t.Cleanup(func() {
		pendingLocalConnect = false
		svTODO = origServer
		cls.state = origState
		cls.connection = origConn
		cls.demoNum = origDemoNum
		cls.signon = origSignon
		cl.intermission = origIntermission
		screen.disabled = origDisabled
	})

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	cls.state = ca_connected
	cls.connection = nil
	cls.demoNum = 2
	cls.signon = 4
	cl.intermission = 1
	pendingLocalConnect = true
	screen.disabled = true

	handleFrameError(errors.New("simulated failure"))

	if cls.state != ca_disconnected {
		t.Errorf("cls.state = %v, want ca_disconnected", cls.state)
	}
	if cls.demoNum != -1 {
		t.Errorf("cls.demoNum = %d, want -1", cls.demoNum)
	}
	if cls.signon != 0 {
		t.Errorf("cls.signon = %d, want 0", cls.signon)
	}
	if cl.intermission != 0 {
		t.Errorf("cl.intermission = %d, want 0", cl.intermission)
	}
	if pendingLocalConnect {
		t.Errorf("pendingLocalConnect = true, want false")
	}
	if screen.disabled {
		t.Errorf("screen.disabled = true, want false")
	}
	if !strings.Contains(string(buf.Dump()), "Host_Error: simulated failure") {
		t.Errorf("expected frame error in conlog, got:\n%s", string(buf.Dump()))
	}
}

func TestNextDemoEmptyDemosResetsDemoNum(t *testing.T) {
	origDemoNum := cls.demoNum
	origDemos := cls.demos
	origState := cls.state
	t.Cleanup(func() {
		cls.demoNum = origDemoNum
		cls.demos = origDemos
		cls.state = origState
	})

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	cls.state = ca_disconnected
	cls.demoNum = 0
	cls.demos = nil

	nextDemo()

	if cls.demoNum != -1 {
		t.Errorf("cls.demoNum = %d, want -1", cls.demoNum)
	}
	if !strings.Contains(string(buf.Dump()), "No demos listed with startdemos") {
		t.Errorf("expected empty demo message in conlog, got:\n%s", string(buf.Dump()))
	}
}

func TestCvarListForwardsToServer(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	buf := conlog.NewBuffer(32)
	origLog := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(origLog) })

	cmdBuf.AddText("cvarlist sv_\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if err := svTODO.ServerFrame(); err != nil {
		t.Fatalf("svTODO.ServerFrame() err = %v", err)
	}

	logged := string(buf.Dump())
	if !strings.Contains(logged, ` s sv_gravity "800"`) {
		t.Errorf("expected server cvar sv_gravity in cvarlist output, got:\n%s", logged)
	}
	if !strings.Contains(logged, `*  sv_tickrate "72"`) {
		t.Errorf("expected server cvar sv_tickrate in cvarlist output, got:\n%s", logged)
	}
}

func TestResetGlTextureModeRestoresDefault(t *testing.T) {
	orig := cvars.GlTextureMode.String()
	t.Cleanup(func() { cvars.GlTextureMode.SetByString(orig) })

	cvars.GlTextureMode.SetByString("GL_NEAREST")
	if got := cvars.GlTextureMode.String(); got != "GL_NEAREST" {
		t.Fatalf("GlTextureMode = %q, want %q", got, "GL_NEAREST")
	}

	cmdBuf.AddText("reset gl_texturemode\n")
	if err := cmdBuf.Execute(); err != nil {
		t.Fatalf("cmdBuf.Execute() err = %v", err)
	}
	if got := cvars.GlTextureMode.String(); got != "GL_LINEAR_MIPMAP_LINEAR" {
		t.Errorf("after reset: GlTextureMode = %q, want %q", got, "GL_LINEAR_MIPMAP_LINEAR")
	}
}
