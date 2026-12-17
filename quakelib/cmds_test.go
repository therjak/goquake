// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"bytes"
	"strings"
	"testing"

	"goquake/conlog"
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
	cmdBuf.AddText("sv_gravity 250\n")
	cmdBuf.AddText("INC sv_gravity 50\n")
	cmdBuf.AddText("Toggle pausable\n")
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
