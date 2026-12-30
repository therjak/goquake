// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"goquake/cbuf"
	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/filesystem"
)

var programLevel = new(slog.LevelVar)

func init() {
	addCommand("path", CmdPath)
	addCommand("game", CmdGame)

	cvars.Developer.SetCallback(func(cv *cvar.Cvar) {
		programLevel.Set(slog.Level(cv.Value()))
	})
}

func CmdPath(a cbuf.Arguments) error {
	conlog.Printf("Current search path:\n")
	for _, p := range filesystem.SearchPaths() {
		conlog.Printf("%s\n", p)
	}
	return nil
}

func CmdGame(args cbuf.Arguments) error {
	a := args.Args()
	if len(a) < 2 {
		conlog.Printf("\"game\" is %q\n", filepath.Base(filesystem.GameDir()))
		return nil
	}
	conlog.Printf("changing game directory at runtime is not supported; use -game %s\n", a[1].String())
	return nil
}

func filesystemInit() {
	bd := cmdl.BaseDirectory()
	var baseDirectory string
	if bd != "" {
		baseDirectory = filepath.Clean(bd)
	} else {
		var err error
		baseDirectory, err = os.Getwd()
		if err != nil {
			log.Fatalf("Could not get current working dir: %v", err)
		}
	}

	filesystem.UseBaseDir(baseDirectory)

	var gameDir string
	if cmdl.Rogue() {
		gameDir = "rogue"
	} else if cmdl.Hipnotic() {
		gameDir = "hipnotic"
	} else if cmdl.Quoth() {
		gameDir = "quoth"
	}
	if g := cmdl.Game(); g != "" {
		gameDir = g
	}
	if gameDir != "" {
		if err := filesystem.UseGameDir(gameDir); err != nil {
			log.Fatalf("Could not set game dir %q: %v", gameDir, err)
		}
	}
}
