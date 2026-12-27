// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"time"
)

// Start launches the server's background goroutine if it is not already running.
func (s *Server) Start() {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if s.running.Load() {
		return
	}
	stopCh := make(chan struct{})
	doneCh := make(chan struct{})
	ctrlCh := make(chan func())
	s.stopCh = stopCh
	s.doneCh = doneCh
	s.ctrlCh = ctrlCh
	s.running.Store(true)
	go s.run(stopCh, doneCh, ctrlCh)
}

// Stop signals the server goroutine to shut down and waits until it exits.
func (s *Server) Stop() {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	if s.stopCh == nil {
		return
	}
	close(s.stopCh)
	<-s.doneCh
	s.stopCh = nil
	s.doneCh = nil
	s.ctrlCh = nil
}

// Running reports whether the server's background goroutine is currently active.
func (s *Server) Running() bool {
	return s.running.Load()
}

func (s *Server) doSync(fn func() error) error {
	for {
		s.runMu.Lock()
		if !s.running.Load() || s.doneCh == nil || s.ctrlCh == nil {
			defer s.runMu.Unlock()
			return fn()
		}
		doneCh := s.doneCh
		ctrlCh := s.ctrlCh
		s.runMu.Unlock()

		reply := make(chan error, 1)
		req := func() {
			reply <- fn()
		}
		select {
		case ctrlCh <- req:
		case <-doneCh:
			continue
		}
		select {
		case err := <-reply:
			return err
		case <-doneCh:
			select {
			case err := <-reply:
				return err
			default:
				return nil
			}
		}
	}
}

func (s *Server) tickInterval() time.Duration {
	rate := float64(s.cvars.tickRate.Value())
	if rate < float64(minTickRate) {
		rate = float64(minTickRate)
	} else if rate > float64(maxTickRate) {
		rate = float64(maxTickRate)
	}
	return time.Duration(float64(time.Second) / rate)
}

func (s *Server) run(stopCh <-chan struct{}, doneCh chan struct{}, ctrlCh <-chan func()) {
	var ticker *time.Ticker
	var tickCh <-chan time.Time

	syncTicker := func(reset bool) {
		if s.active.Load() {
			d := s.tickInterval()
			if ticker == nil {
				s.gametime.Sync()
				ticker = time.NewTicker(d)
				tickCh = ticker.C
			} else if reset {
				ticker.Reset(d)
			}
		} else if ticker != nil {
			ticker.Stop()
			ticker = nil
			tickCh = nil
		}
	}

	defer func() {
		if ticker != nil {
			ticker.Stop()
		}
		s.running.Store(false)
		close(doneCh)
	}()

	syncTicker(false)

	for {
		select {
		case <-stopCh:
			_ = s.shutdown()
			return
		case req := <-ctrlCh:
			req()
			syncTicker(false)
		case <-s.cmdNotify:
			if err := s.flushCommands(); err != nil {
				s.reportError(err)
			}
			syncTicker(false)
		case <-s.tickRateChanged:
			syncTicker(true)
		case <-tickCh:
			s.gametime.Tick()
			if err := s.serverFrame(); err != nil {
				s.reportError(err)
			}
			syncTicker(false)
		}
	}
}
