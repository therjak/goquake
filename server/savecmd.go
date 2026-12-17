// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"goquake/cbuf"
	"goquake/conlog"
	"goquake/filesystem"
	"goquake/progs"
	"goquake/protos"

	"google.golang.org/protobuf/proto"
)

func saveGameComment(p *progs.LoadedProg) string {
	levelName, err := p.String(entvars.Get(0).Message)
	if err != nil {
		levelName = ""
	}
	km := p.Globals.KilledMonsters
	tm := p.Globals.TotalMonsters
	// somehow nobody can count?
	// we should have 39 chars total available, why clip at 22 for the map?
	// log.Printf("%-22s kills:%3d/%3d", levelName, int(km), int(tm))
	return fmt.Sprintf("%-22s kills:%3d/%3d", levelName, int(km), int(tm))
}

func (s *Server) saveCmd(sc *SVClient, a cbuf.Arguments) {
	args := a.Args()
	if len(args) != 2 {
		return
	}

	if svs.maxClients != 1 || !sc.admin {
		sc.Printf("Can't save multiplayer games.\n")
		return
	}

	if entvars.Get(sc.edictId).Health <= 0 {
		sc.Printf("Can't savegame with a dead player\n")
		return
	}

	filename := args[1].String()
	filename = filepath.Clean(filename)
	if strings.Contains(filename, "..") {
		// We will add filename to the gamedir so we with this we are always inside the gamedir
		sc.Printf("Relative pathnames are not allowed.\n")
		return
	}

	fullname := filepath.Join(filesystem.GameDir(), filename)
	if filepath.Ext(fullname) != ".sav" {
		fullname = fullname + ".sav"
	}

	sc.Printf("Saving game to %s...\n", fullname)

	data := protos.SaveGame_builder{
		Comment:      saveGameComment(progsdat),
		SpawnParams:  sc.spawnParams[:], //[]float32
		CurrentSkill: int32(s.cvars.skill.Value()),
		MapName:      s.name,
		MapTime:      s.time,
		LightStyles:  s.lightStyles[:],       //[]string
		Globals:      s.vm.SaveGameGlobals(), // protos.Globals
		Edicts:       s.saveGameEdicts(),     // []protos.Edict
	}.Build()

	out, err := proto.Marshal(data)
	if err != nil {
		sc.Printf("failed to encode savegame.\n")
		return
	}

	if err := os.WriteFile(fullname, out, 0660); err != nil {
		sc.Printf("ERROR: couldn't write file.\n")
		return
	}
	sc.Printf("done.\n")
}

func (s *Server) loadCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) != 1 {
		conlog.Printf("load <savename> : load a game\n")
		return nil
	}

	filename := filepath.Clean(args[0].String())
	if strings.Contains(filename, "..") {
		conlog.Printf("Relative pathnames are not allowed.\n")
		s.notifySpawn(false)
		return nil
	}

	fullname := filepath.Join(filesystem.GameDir(), filename)
	if filepath.Ext(fullname) != ".sav" {
		fullname += ".sav"
	}

	conlog.Printf("Loading game from %s...\n", fullname)

	in, err := os.ReadFile(fullname)
	if err != nil {
		conlog.Printf("ERROR: couldn't read file.\n")
		s.notifySpawn(false)
		return nil
	}

	data := &protos.SaveGame{}
	if err := proto.Unmarshal(in, data); err != nil {
		conlog.Printf("failed to decode savegame.\n")
		s.notifySpawn(false)
		return nil
	}

	if err := s.shutdownActive(); err != nil {
		s.notifySpawn(false)
		return err
	}

	if err := s.spawnSaveGameServer(data); err != nil {
		conlog.Printf("Couldn't load map\n")
		s.notifySpawn(false)
		return err
	}
	s.notifySpawn(true)
	return nil
}
