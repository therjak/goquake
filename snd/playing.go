// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"sync"

	"goquake/math"
	"goquake/math/vec"

	"github.com/gopxl/beep/v2"
)

type playingSound struct {
	mu         sync.Mutex
	sound      beep.Streamer
	entchannel int // entchannel
	// TODO:
	// entchannel. 0 willingly overrides, 1-7 always overrides
	// 0 auto
	// 1 weapon
	// 2 voice
	// 3 item
	// 4 body
	// 8 no phys add
	entnum             int // entnum
	masterVolume       float64
	right              float64
	left               float64
	origin             vec.Vec3
	distanceMultiplier float32
	done               bool // if done it must no longer be updated
	paused             bool
}

func (s *playingSound) stop() {
	s.mu.Lock()
	s.done = true
	s.paused = true
	s.sound = nil
	s.mu.Unlock()
}

func (s *playingSound) isDone() bool {
	s.mu.Lock()
	done := s.done
	s.mu.Unlock()
	return done
}

func (s *playingSound) spatialize(listener int, listenerPos, listenerRight vec.Vec3) {
	var left, right float64
	if listener == s.entnum || s.entchannel < 0 {
		right = 1
		left = 1
	} else {
		v := vec.Sub(s.origin, listenerPos)
		dist := v.Length() * s.distanceMultiplier
		v = v.Normalize()
		dot := vec.Dot(listenerRight, v)
		dist = 1.0 - dist
		lscale := (1.0 - dot) * dist
		rscale := (1.0 + dot) * dist
		left = math.Clamp(0, float64(lscale), 1)
		right = math.Clamp(0, float64(rscale), 1)
	}
	s.mu.Lock()
	s.left = left
	s.right = right
	s.mu.Unlock()
}

func (s *playingSound) Stream(samples [][2]float64) (int, bool) {
	s.mu.Lock()
	snd := s.sound
	paused := s.paused
	left := s.left
	right := s.right
	s.mu.Unlock()

	if snd == nil {
		return 0, false
	}
	if paused {
		clear(samples)
		return len(samples), true
	}
	n, ok := snd.Stream(samples)
	if !ok {
		s.mu.Lock()
		s.done = true
		s.mu.Unlock()
	}
	for i := range samples[:n] {
		samples[i][0] *= left * s.masterVolume
		samples[i][1] *= right * s.masterVolume
	}
	return n, ok
}

func (s *playingSound) Err() error {
	s.mu.Lock()
	snd := s.sound
	s.mu.Unlock()

	if snd == nil {
		return nil
	}
	return snd.Err()
}
