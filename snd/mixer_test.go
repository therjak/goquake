// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"sync"
	"testing"
)

type constFiniteStreamer struct {
	remaining int
	val       float64
}

func (f *constFiniteStreamer) Stream(samples [][2]float64) (int, bool) {
	if f.remaining <= 0 {
		return 0, false
	}
	n := min(len(samples), f.remaining)
	for i := range n {
		samples[i] = [2]float64{f.val, f.val}
	}
	f.remaining -= n
	return n, true
}

func (f *constFiniteStreamer) Err() error { return nil }

func TestSoundMixerMixAndDrain(t *testing.T) {
	m := newSoundMixer()
	buf := make([][2]float64, 4)

	// Empty mixer streams silence and stays open.
	n, ok := m.Stream(buf)
	if n != 4 || !ok {
		t.Fatalf("expected (4, true) from empty mixer, got (%d, %v)", n, ok)
	}
	for i, s := range buf {
		if s[0] != 0 || s[1] != 0 {
			t.Fatalf("expected silence at %d, got %v", i, s)
		}
	}

	ps1 := &playingSound{sound: constStreamer{}, masterVolume: 1, left: 0.5, right: 0.5}
	ps2 := &playingSound{sound: &constFiniteStreamer{remaining: 2, val: 0.1}, masterVolume: 1, left: 1, right: 1}
	m.add(ps1)
	m.add(ps2)

	n, ok = m.Stream(buf)
	if n != 4 || !ok {
		t.Fatalf("expected (4, true), got (%d, %v)", n, ok)
	}
	// Frames 0..1 mix ps1 (0.25) + ps2 (0.1) = 0.35; frames 2..3 have only ps1 (0.25).
	want := []float64{0.35, 0.35, 0.25, 0.25}
	for i, w := range want {
		if buf[i][0] != w || buf[i][1] != w {
			t.Fatalf("sample %d: expected (%v, %v), got %v", i, w, w, buf[i])
		}
	}

	// Next Stream hits EOF on ps2 and drops it from the mixer.
	m.Stream(buf)
	if got := m.len(); got != 1 {
		t.Fatalf("expected 1 active stream after ps2 finishes, got %d", got)
	}

	// Removing ps1 leaves mixer empty.
	m.remove(ps1)
	if got := m.len(); got != 0 {
		t.Fatalf("expected 0 active streams after remove, got %d", got)
	}
}

func TestSoundMixerZeroAllocsAfterWarmup(t *testing.T) {
	m := newSoundMixer()
	ps := &playingSound{sound: constStreamer{}, masterVolume: 1, left: 1, right: 1}
	m.add(ps)

	buf := make([][2]float64, 64)
	m.Stream(buf) // warmup internal scratch buffer

	allocs := testing.AllocsPerRun(100, func() {
		m.Stream(buf)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs in soundMixer.Stream, got %v", allocs)
	}
}

func TestSoundMixerConcurrentAccess(t *testing.T) {
	m := newSoundMixer()
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		buf := make([][2]float64, 32)
		for range 500 {
			m.Stream(buf)
		}
	}()

	go func() {
		defer wg.Done()
		for range 500 {
			ps := &playingSound{sound: constStreamer{}, masterVolume: 1, left: 1, right: 1}
			m.add(ps)
			m.remove(ps)
		}
		m.clear()
	}()

	wg.Wait()
}
