// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import "testing"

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

	// Stopping via unmasked or masked channel 1 stops the sound.
	as.stop(5, 8|1)
	if got := as.sounds[5][1]; got != nil {
		t.Fatalf("expected slot 1 to be cleared after stop, got %v", got)
	}
	buf := make([][2]float64, 4)
	if n, ok := ps.Stream(buf); n != 0 || ok {
		t.Fatalf("expected stopped sound to return (0, false), got (%d, %v)", n, ok)
	}
}
