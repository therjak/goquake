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
	must(s.commands.Add("load", s.loadCmd))
	must(s.commands.Add("listen", s.listenCmd))
	must(s.commands.Add("maxplayers", s.maxPlayersCmd))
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

// EnqueueCommand safely queues a command string from another goroutine
// to be executed on the server's command buffer in ServerFrame.
func (s *Server) EnqueueCommand(command string) {
	if command == "" {
		return
	}
	s.cmdMu.Lock()
	s.cmdQueue = append(s.cmdQueue, command)
	s.cmdMu.Unlock()
	s.signalCmd()
}

func (s *Server) drainCommands() {
	s.cmdMu.Lock()
	queued := s.cmdQueue
	s.cmdQueue = nil
	s.cmdMu.Unlock()

	if len(queued) == 0 {
		return
	}
	var b strings.Builder
	for _, command := range queued {
		b.WriteString(command)
		if !strings.HasSuffix(command, "\n") {
			b.WriteByte('\n')
		}
	}
	s.cbuf.AddText(b.String())
}

func (s *Server) clearCommands() {
	s.cmdMu.Lock()
	s.cmdQueue = nil
	s.cmdMu.Unlock()
}

func (s *Server) changelevelCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) != 1 {
		conlog.Printf("changelevel <levelname> : continue game on a new level\n")
		return nil
	}
	if !s.active.Load() {
		conlog.Printf("Only the server may changelevel\n")
		return nil
	}
	level := args[0].String()
	if _, err := filesystem.Stat(fmt.Sprintf("maps/%s.bsp", level)); err != nil {
		conlog.Printf("cannot find map %s\n", level)
		return nil
	}
	return s.changeLevel(level)
}

func (s *Server) restartCmd(_ cbuf.Arguments) error {
	return s.resetServer()
}

func (s *Server) mapCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	if len(args) == 0 {
		if s.active.Load() {
			conlog.Printf("Current map: %s\n", s.name)
		} else {
			conlog.Printf("Server not active\n")
		}
		return nil
	}
	if err := s.shutdownActive(); err != nil {
		s.notifySpawn(false)
		return err
	}
	s.resetServerFlags()
	mapName := strings.TrimSuffix(args[0].String(), ".bsp")
	err := s.spawnServer(mapName)
	s.notifySpawn(err == nil)
	return err
}

func (s *Server) listenCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	switch len(args) {
	case 1:
		if args[0].Bool() {
			s.Listen()
		} else {
			s.StopListen()
		}
	default:
		conlog.Printf("listen is %t", s.Listening())
	}
	return nil
}

func (s *Server) maxPlayersCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	switch len(args) {
	default:
		conlog.Printf("maxplayers is %d", s.MaxClients())
	case 1:
		if s.Active() {
			conlog.Printf("maxplayers can not be changed while a server is running")
			return nil
		}
		arg := max(args[0].Int(), 1)
		if s.MaxClientsLimit() < arg {
			arg = s.MaxClientsLimit()
			conlog.Printf("maxplayers set to %d", arg)
		}
		s.SetMaxClients(arg)
		if arg == 1 && s.Listening() {
			s.StopListen()
		}
		if arg > 1 && !s.Listening() {
			s.Listen()
		}
		if arg == 1 {
			s.cvars.deathMatch.SetByString("0")
		} else if !s.cvars.coop.Bool() {
			s.cvars.deathMatch.SetByString("1")
		}
	}
	return nil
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
		if s.active.Load() {
			conlog.Printf("changes will not take effect until the next level load.\n")
		}
	}
	return nil
}
