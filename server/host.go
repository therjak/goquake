// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"log"
	"runtime/debug"
	"time"

	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/gametime"
	"goquake/math"
)

func (s *Server) HostInit() {
	// TODO: this is some random stuff and needs cleanup
	s.svs.maxClients = 1
	if cmdl.Dedicated() {
		s.svs.maxClients = cmdl.DedicatedNum()
	}
	if cmdl.Listen() {
		if cmdl.Dedicated() {
			debug.PrintStack()
			log.Fatalf("Only one of -dedicated or -listen can be specified")
		}
		s.svs.maxClients = cmdl.ListenNum()
	}
	if s.svs.maxClients < 1 {
		s.svs.maxClients = 8
	} else if s.svs.maxClients > 16 {
		s.svs.maxClients = 16
	}

	s.svs.maxClientsLimit = max(s.svs.maxClients, 4)
	s.maxClients.Store(int32(s.svs.maxClients))
	s.maxClientsLimit.Store(int32(s.svs.maxClientsLimit))
	s.createSVClients()
	if s.svs.maxClients > 1 {
		cvars.DeathMatch.SetByString("1")
	} else {
		cvars.DeathMatch.SetByString("0")
	}
}

func init() {
	cvars.Coop.SetCallback(func(cv *cvar.Cvar) {
		conlog.Printf("Changed coop: %v\n", cv.Bool())
		if cv.Bool() {
			cvars.DeathMatch.SetByString("0")
		}
	})
	cvars.DeathMatch.SetCallback(func(cv *cvar.Cvar) {
		conlog.Printf("Changed deathmatch: %v\n", cv.Bool())
		if cv.Bool() {
			cvars.Coop.SetByString("0")
		}
	})

	cvars.MaxEdicts.SetCallback(func(cv *cvar.Cvar) {
		v := int(cv.Value())
		c := math.Clamp(MIN_EDICTS, v, MAX_EDICTS)
		if v != c {
			cv.SetValue(float32(c))
		} else {
			conlog.Printf("Changes to max_edicts will not take effect until the next time a map is loaded.\n")
		}
	})
}

// Start launches the server's dedicated goroutine.
// Closing stop triggers a graceful shutdown; call Wait() to block until exit.
func (s *Server) Start(stop <-chan struct{}) {
	s.done = make(chan struct{})
	s.running.Store(true)
	go s.run(stop)
}

// Wait blocks until the server goroutine has exited.
func (s *Server) Wait() {
	if s.done != nil {
		<-s.done
	}
}

// Errors returns a channel receiving asynchronous errors from ServerFrame.
func (s *Server) Errors() <-chan error {
	return s.errChan
}

func (s *Server) run(stop <-chan struct{}) {
	defer close(s.done)
	defer s.running.Store(false)

	timer := time.NewTimer(time.Millisecond)
	if !timer.Stop() {
		select {
		case <-timer.C:
		default:
		}
	}
	defer timer.Stop()

	for {
		// When inactive, block without consuming CPU until a command or stop arrives.
		if !s.active.Load() {
			select {
			case <-stop:
				return
			case fn := <-s.cmdChan:
				fn()
			}
			continue
		}

		// Drain any pending control commands before ticking.
		for {
			select {
			case <-stop:
				_ = s.shutdown()
				return
			case fn := <-s.cmdChan:
				fn()
			default:
				goto tick
			}
		}

	tick:
		if !s.active.Load() {
			continue
		}

		tickRate := math.Clamp(10.0, float64(cvars.ServerTickRate.Value()), 1000.0)
		timeUp := gametime.Update{
			TimeScale: float64(cvars.HostTimeScale.Value()),
			FrameRate: float64(cvars.HostFrameRate.Value()),
			MaxFPS:    tickRate,
		}

		if s.gametime.UpdateTime(timeUp) {
			s.rand.NewSeed(uint32(time.Now().UnixNano()))
			if err := s.ServerFrame(); err != nil {
				select {
				case s.errChan <- err:
				default:
				}
			}
			s.updateActiveClients()
		}

		// Sleep until the next tick, waking immediately on commands or stop.
		sleep := time.Duration(float64(time.Second) / tickRate)
		if sleep > 10*time.Millisecond {
			sleep = 10 * time.Millisecond
		}
		if sleep < 500*time.Microsecond {
			sleep = 500 * time.Microsecond
		}
		timer.Reset(sleep)
		select {
		case <-stop:
			_ = s.shutdown()
			return
		case fn := <-s.cmdChan:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			fn()
		case <-timer.C:
		}
	}
}

func (s *Server) ServerFrame() error {
	// run the world state
	s.progsdat.Globals.FrameTime = float32(s.gametime.FrameTime())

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
		//if s.svs.maxClients > 1 || keyDestination == keys.Game {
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
