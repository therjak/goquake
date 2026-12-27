// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"sync"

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
	looping            bool
	inMixer            bool // owned by SndSys.run / aSounds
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

func (s *playingSound) audibleGain() float64 {
	s.mu.Lock()
	gain := max(s.left, s.right) * s.masterVolume
	s.mu.Unlock()
	return gain
}

func (s *playingSound) isAudible() bool {
	return s.audibleGain() > 0
}

func (s *playingSound) spatialize(listener int, listenerPos, listenerRight vec.Vec3) {
	var left, right float64
	if (s.entnum > 0 && listener == s.entnum) || s.entchannel < 0 {
		right = 1
		left = 1
	} else {
		v := vec.Sub(s.origin, listenerPos)
		length := v.Length()
		var dot float32
		if length > 0 {
			dot = vec.Dot(listenerRight, vec.Scale(1/length, v))
		}
		dist := 1.0 - length*s.distanceMultiplier
		lscale := (1.0 - dot) * dist
		rscale := (1.0 + dot) * dist
		left = clamp01(float64(lscale))
		right = clamp01(float64(rscale))
	}
	s.mu.Lock()
	s.left = left
	s.right = right
	s.mu.Unlock()
}

func clamp01(v float64) float64 {
	if !(v >= 0) {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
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
