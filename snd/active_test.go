// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"testing"

	"goquake/math/vec"
)

type finiteStreamer struct {
	remaining int
}

func (f *finiteStreamer) Stream(samples [][2]float64) (int, bool) {
	if f.remaining <= 0 {
		return 0, false
	}
	n := min(len(samples), f.remaining)
	f.remaining -= n
	return n, true
}

func (f *finiteStreamer) Err() error { return nil }

func TestASoundsChannelBounds(t *testing.T) {
	as := newASounds()

	// Channel with CHAN_NO_PHS_ADD (8) | 1 should mask to slot 1 without panicking.
	ps := &playingSound{
		sound:      constStreamer{},
		entnum:     5,
		entchannel: 8 | 1,
	}
	as.add(ps)

	if got := as.sounds[5][1]; got != ps {
		t.Fatalf("expected sound in masked slot 1, got %v", got)
	}

	// Out-of-range and negative channels on stop must not panic.
	as.stop(5, -1)
	as.stop(5, 100)

	// Stopping via masked channel 1 stops the sound and cleans up empty entity entry.
	as.stop(5, 8|1)
	if _, ok := as.sounds[5]; ok {
		t.Fatalf("expected empty entity entry 5 to be deleted after stop")
	}
	buf := make([][2]float64, 4)
	if n, ok := ps.Stream(buf); n != 0 || ok {
		t.Fatalf("expected stopped sound to return (0, false), got (%d, %v)", n, ok)
	}
}

func TestASoundsChannelOverrideStopsPrevious(t *testing.T) {
	as := newASounds()

	first := &playingSound{sound: constStreamer{}, entnum: 3, entchannel: 1}
	second := &playingSound{sound: constStreamer{}, entnum: 3, entchannel: 1}

	as.add(first)
	as.add(second)

	if !first.isDone() {
		t.Fatal("expected previous sound on channel 1 to be stopped when overridden")
	}
	buf := make([][2]float64, 4)
	if n, ok := first.Stream(buf); n != 0 || ok {
		t.Fatalf("expected overridden sound to return (0, false), got (%d, %v)", n, ok)
	}
	if got := as.sounds[3][1]; got != second {
		t.Fatalf("expected second sound in slot 1, got %v", got)
	}
}

func TestASoundsAutoChannelDoesNotOverride(t *testing.T) {
	as := newASounds()

	first := &playingSound{sound: constStreamer{}, entnum: 4, entchannel: 0}
	second := &playingSound{sound: constStreamer{}, entnum: 4, entchannel: 0}

	as.add(first)
	as.add(second)

	if first.isDone() || second.isDone() {
		t.Fatal("expected CHAN_AUTO sounds to play concurrently without overriding each other")
	}
	if len(as.auto) != 2 {
		t.Fatalf("expected 2 auto sounds, got %d", len(as.auto))
	}

	as.stop(4, 0)
	if !first.isDone() || !second.isDone() {
		t.Fatal("expected stop(ent, 0) to stop auto sounds for that entity")
	}
	if len(as.auto) != 0 {
		t.Fatalf("expected auto slice to be empty after stop, got %d", len(as.auto))
	}
}

func TestASoundsUpdatePrunesFinishedSounds(t *testing.T) {
	as := newASounds()

	entSnd := &playingSound{sound: &finiteStreamer{remaining: 2}, entnum: 7, entchannel: 2}
	autoSnd := &playingSound{sound: &finiteStreamer{remaining: 2}, entnum: 7, entchannel: 0}
	ambSnd := &playingSound{sound: &finiteStreamer{remaining: 2}, entnum: 0, entchannel: 0}

	as.add(entSnd)
	as.add(autoSnd)
	as.add(ambSnd)

	// Drain all three sounds until EOF.
	buf := make([][2]float64, 4)
	for _, s := range []*playingSound{entSnd, autoSnd, ambSnd} {
		s.Stream(buf)
		if _, ok := s.Stream(buf); ok {
			t.Fatal("expected finite streamer to finish")
		}
	}

	as.update(1, vec.Vec3{}, vec.Vec3{0, 1, 0})

	if len(as.sounds) != 0 {
		t.Fatalf("expected finished entity sounds to be pruned, got %d entries", len(as.sounds))
	}
	if len(as.auto) != 0 {
		t.Fatalf("expected finished auto sounds to be pruned, got %d entries", len(as.auto))
	}
	if len(as.ambient) != 0 {
		t.Fatalf("expected finished ambient sounds to be pruned, got %d entries", len(as.ambient))
	}
}

func TestASoundsStopAmbientEntityZero(t *testing.T) {
	as := newASounds()

	amb0 := &playingSound{sound: constStreamer{}, entnum: 0, entchannel: 0}
	amb1 := &playingSound{sound: constStreamer{}, entnum: 0, entchannel: 1}
	ambMasked1 := &playingSound{sound: constStreamer{}, entnum: 0, entchannel: 8 | 1}

	as.add(amb0)
	as.add(amb1)
	as.add(ambMasked1)

	// Stopping channel 1 on entity 0 stops both channel 1 and masked (8|1) sounds, leaving channel 0 playing.
	as.stop(0, 1)
	if !amb1.isDone() || !ambMasked1.isDone() {
		t.Fatal("expected entity 0 channel 1 sounds to be stopped")
	}
	if amb0.isDone() {
		t.Fatal("expected entity 0 channel 0 sound to remain active")
	}
	if len(as.ambient) != 1 || as.ambient[0] != amb0 {
		t.Fatalf("expected only amb0 remaining in ambient slice, got %v", as.ambient)
	}

	// Stopping channel 0 on entity 0 stops the remaining ambient sound and empties the slice.
	as.stop(0, 0)
	if !amb0.isDone() {
		t.Fatal("expected entity 0 channel 0 sound to be stopped")
	}
	if len(as.ambient) != 0 {
		t.Fatalf("expected ambient slice to be empty, got %d entries", len(as.ambient))
	}
}
