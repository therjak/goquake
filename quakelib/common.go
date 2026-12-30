// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"log"
	"log/slog"
	"os"
	"path/filepath"

	"goquake/cbuf"
	cmdl "goquake/commandline"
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
	// TODO
	log.Printf("path called")
	return nil
}
func CmdGame(args cbuf.Arguments) error {
	// TODO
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

	// g := cmdl.Game()
	var gameDir string
	if cmdl.Rogue() /*|| game == "rogue"*/ {
		gameDir = "rogue"
	} else if cmdl.Hipnotic() /*|| game == "hipnotic"*/ {
		gameDir = "hipnotic"
	} else if cmdl.Quoth() /*|| game == "quoth"*/ {
		gameDir = "quoth"
	}
	if gameDir != "" {
		if err := filesystem.UseGameDir(gameDir); err != nil {
			log.Fatalf("Could not set game dir %q: %v", gameDir, err)
		}
	}
}
