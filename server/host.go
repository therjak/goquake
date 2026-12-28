// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"log"
	"runtime/debug"
	"time"

	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvar"
)

func (s *Server) HostInit() {
	// TODO: this is some random stuff and needs cleanup
	svs.maxClients = 1
	if cmdl.Dedicated() {
		svs.maxClients = cmdl.DedicatedNum()
	}
	if cmdl.Listen() {
		if cmdl.Dedicated() {
			debug.PrintStack()
			log.Fatalf("Only one of -dedicated or -listen can be specified")
		}
		svs.maxClients = cmdl.ListenNum()
	}
	if svs.maxClients < 1 {
		svs.maxClients = 8
	} else if svs.maxClients > 16 {
		svs.maxClients = 16
	}

	svs.maxClientsLimit = max(svs.maxClients, 4)
	s.SetMaxClients(svs.maxClients)
	CreateSVClients()
	if svs.maxClients > 1 {
		s.cvars.deathMatch.SetByString("1")
	} else {
		s.cvars.deathMatch.SetByString("0")
	}
}

type frameProfile struct {
	server              *Server
	frameCountStartTime time.Time
	start               func()
	end                 func()
	frameCount          int
}

func newFrameProfile(s *Server) *frameProfile {
	p := &frameProfile{
		server: s,
	}
	f := func(profile bool) {
		if profile {
			p.start = p.startFunc
			p.end = p.endFunc
		} else {
			p.start = func() {}
			p.end = func() {}
		}
	}
	f(s.cvars.profile.Bool())
	s.cvars.profile.SetCallback(func(cv *cvar.Cvar) {
		f(cv.Bool())
	})
	return p
}

func (p *frameProfile) startFunc() {
	if p.frameCount == 0 {
		p.frameCountStartTime = time.Now()
	}
}

func (p *frameProfile) endFunc() {
	p.frameCount++
	if p.frameCount < 1000 {
		return
	}

	end := time.Now()
	div := end.Sub(p.frameCountStartTime)
	p.frameCount = 0

	conlog.Printf("serverprofile: %2d clients %v\n", p.server.ActiveClients(), div.String())
}

// FlushCommands drains and executes any queued server commands and refreshes
// archived cvar snapshots without advancing the simulation frame.
func (s *Server) FlushCommands() error {
	return s.doSync(s.flushCommands)
}

func (s *Server) flushCommands() error {
	s.drainCommands()
	hadCmds := s.cbuf.Buf() != ""
	if err := s.cbuf.Execute(); err != nil {
		return err
	}
	if hadCmds {
		s.updateArchivedCvars()
	}
	return nil
}

func (s *Server) ServerFrame() error {
	return s.serverFrame()
}

func (s *Server) serverFrame() error {
	// keep the random time dependent
	s.rand.NewSeed(uint32(time.Now().UnixNano()))

	if err := s.flushCommands(); err != nil {
		return err
	}
	if !s.active.Load() {
		return nil
	}

	s.profile.start()
	defer s.profile.end()

	// run the world state
	progsdat.Globals.FrameTime = float32(s.gametime.FrameTime())

	// set the time and clear the general datagram
	s.datagram.ClearMessage()

	// check for new clients
	if err := s.checkForNewClients(); err != nil {
		return err
	}

	// read client messages
	if err := s.runClients(); err != nil {
		return err
	}

	// move things around and think
	if !s.paused {
		// TODO(therjak): is this pause stuff really needed?
		// always pause in single player if in console or menus
		//if svs.maxClients > 1 || keyDestination == keys.Game {
		if err := s.runPhysics(); err != nil {
			return err
		}
		//}
	}
	// send all messages to the clients
	if err := s.SendClientMessages(); err != nil {
		return err
	}
	return nil
}
