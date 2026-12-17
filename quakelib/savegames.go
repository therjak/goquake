// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"os"
	"path/filepath"
	"strings"

	"goquake/cbuf"
	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/filesystem"
	"goquake/protos"

	"google.golang.org/protobuf/proto"
)

func init() {
	addCommand("save", saveGame)
	addCommand("load", loadGame)
}

func saveGame(a cbuf.Arguments) error {
	args := a.Args()
	if len(args) != 2 {
		conlog.Printf("save <savename> : save a game\n")
		return nil
	}
	if cl.intermission != 0 {
		conlog.Printf("Can't save in intermission.\n")
		return nil
	}
	forwardToServer(a)
	return nil
}

func loadGame(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) != 1 {
		conlog.Printf("load <savename> : load a game\n")
		return nil
	}

	filename := filepath.Clean(args[0].String())
	if strings.Contains(filename, "..") {
		// We will add filename to the gamedir so we with this we are always inside the gamedir
		conlog.Printf("Relative pathnames are not allowed.\n")
		return nil
	}

	// stop demo loop in case this fails
	cls.demoNum = -1

	fullname := filepath.Join(filesystem.GameDir(), filename)
	if filepath.Ext(fullname) != ".sav" {
		fullname += ".sav"
	}

	in, err := os.ReadFile(fullname)
	if err != nil {
		conlog.Printf("ERROR: couldn't read file.\n")
		screen.EndLoadingPlaque()
		return nil
	}
	if err := proto.Unmarshal(in, &protos.SaveGame{}); err != nil {
		conlog.Printf("failed to decode savegame.\n")
		screen.EndLoadingPlaque()
		return nil
	}

	if err := cls.disconnectClient(); err != nil {
		return err
	}

	pendingLocalConnect = !cmdl.Dedicated()
	svTODO.EnqueueCommand(a.Full())
	return nil
}
