// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"fmt"
	"strings"

	"goquake/alias"
	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/filesystem"
	"goquake/protocol"
)

func (s *Server) initCommands(cv *cvar.Cvars) {
	s.commands = cmd.New()
	s.aliases = alias.New()

	must := func(err error) {
		if err != nil {
			panic(err.Error())
		}
	}

	must(s.aliases.Commands(s.commands))
	must(s.commands.Add("changelevel", s.changelevelCmd))
	must(s.commands.Add("restart", s.restartCmd))
	must(s.commands.Add("map", s.mapCmd))
	must(s.commands.Add("echo", s.echoCmd))
	must(s.commands.Add("exec", s.execCmd))
	must(s.commands.Add("sv_protocol", s.svProtocolCmd))

	executors := []cbuf.Efunc{
		s.commands.Execute(),
		s.aliases.Execute(),
	}
	if cv != nil {
		must(cv.Commands(s.commands))
		executors = append(executors, cv.Execute())
	}
	s.cbuf.SetCommandExecutors(executors)
}

func (s *Server) changelevelCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) != 1 {
		conlog.Printf("changelevel <levelname> : continue game on a new level\n")
		return nil
	}
	if !s.active {
		conlog.Printf("Only the server may changelevel\n")
		return nil
	}
	level := args[0].String()
	if _, err := filesystem.Stat(fmt.Sprintf("maps/%s.bsp", level)); err != nil {
		conlog.Printf("cannot find map %s\n", level)
		return nil
	}
	return s.ChangeLevel(level)
}

func (s *Server) restartCmd(_ cbuf.Arguments) error {
	return s.ResetServer()
}

func (s *Server) mapCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) == 0 {
		if s.active {
			conlog.Printf("Current map: %s\n", s.name)
		} else {
			conlog.Printf("Server not active\n")
		}
		return nil
	}
	s.ResetServerFlags()
	mapName := strings.TrimSuffix(args[0].String(), ".bsp")
	return s.SpawnServer(mapName)
}

func (s *Server) echoCmd(a cbuf.Arguments) error {
	for _, arg := range a.Args()[1:] {
		conlog.Printf("%s ", arg)
	}
	conlog.Printf("\n")
	return nil
}

func (s *Server) execCmd(a cbuf.Arguments) error {
	args := a.Args()
	if len(args) != 2 {
		conlog.Printf("exec <filename> : execute a script file\n")
		return nil
	}
	b, err := filesystem.ReadFile(args[1].String())
	if err != nil {
		conlog.Printf("couldn't exec %v\n", args[1])
		return nil
	}
	conlog.Printf("execing %v\n", args[1])
	s.cbuf.InsertText(string(b))
	return nil
}

func (s *Server) svProtocolCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	switch len(args) {
	default:
		conlog.Printf("usage: sv_protocol <protocol>\n")
	case 0:
		conlog.Printf(`"sv_protocol" is "%v"`+"\n", s.defaultProtocol)
	case 1:
		i := args[0].Int()
		if err := s.SetProtocol(i); err != nil {
			conlog.Printf("sv_protocol must be %v or %v or %v\n",
				protocol.NetQuake, protocol.FitzQuake, protocol.RMQ)
			return nil
		}
		if s.active {
			conlog.Printf("changes will not take effect until the next level load.\n")
		}
	}
	return nil
}
