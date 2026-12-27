// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import "sync"

// soundMixer mixes active playingSound instances into a single beep.Streamer.
// It always returns (len(samples), true) so it stays permanently attached to speaker.
type soundMixer struct {
	mu      sync.Mutex
	streams []*playingSound
	buf     [][2]float64
}

func newSoundMixer() *soundMixer {
	return &soundMixer{}
}

func (m *soundMixer) add(ps *playingSound) {
	if m == nil || ps == nil {
		return
	}
	m.mu.Lock()
	m.streams = append(m.streams, ps)
	m.mu.Unlock()
}

func (m *soundMixer) remove(ps *playingSound) {
	if m == nil || ps == nil {
		return
	}
	m.mu.Lock()
	for i, s := range m.streams {
		if s == ps {
			last := len(m.streams) - 1
			m.streams[i] = m.streams[last]
			m.streams[last] = nil
			m.streams = m.streams[:last]
			break
		}
	}
	m.mu.Unlock()
}

func (m *soundMixer) clear() {
	if m == nil {
		return
	}
	m.mu.Lock()
	clear(m.streams)
	m.streams = m.streams[:0]
	m.mu.Unlock()
}

func (m *soundMixer) len() int {
	if m == nil {
		return 0
	}
	m.mu.Lock()
	n := len(m.streams)
	m.mu.Unlock()
	return n
}

func (m *soundMixer) Stream(samples [][2]float64) (int, bool) {
	clear(samples)

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.streams) == 0 {
		return len(samples), true
	}

	if len(m.buf) < len(samples) {
		m.buf = make([][2]float64, len(samples))
	}
	buf := m.buf[:len(samples)]

	n := 0
	for _, ps := range m.streams {
		sn, ok := ps.Stream(buf)
		for i := range sn {
			samples[i][0] += buf[i][0]
			samples[i][1] += buf[i][1]
		}
		if ok {
			m.streams[n] = ps
			n++
		}
	}
	clear(m.streams[n:])
	m.streams = m.streams[:n]
	return len(samples), true
}

func (m *soundMixer) Err() error {
	return nil
}
