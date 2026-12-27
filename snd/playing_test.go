// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"sync"
	"testing"

	"goquake/math/vec"
)

type constStreamer struct{}

func (constStreamer) Stream(samples [][2]float64) (int, bool) {
	for i := range samples {
		samples[i] = [2]float64{0.5, 0.5}
	}
	return len(samples), true
}

func (constStreamer) Err() error { return nil }

func TestPlayingSoundConcurrentSpatializeStopStream(t *testing.T) {
	as := newASounds()
	ps := &playingSound{
		sound:              constStreamer{},
		entnum:             2,
		entchannel:         1,
		masterVolume:       1.0,
		origin:             vec.Vec3{100, 0, 0},
		distanceMultiplier: 1.0 / clipDistance,
	}
	as.add(ps)

	var wg sync.WaitGroup
	wg.Add(2)

	// Simulate audio callback goroutine streaming samples.
	go func() {
		defer wg.Done()
		buf := make([][2]float64, 64)
		for range 1000 {
			_, ok := ps.Stream(buf)
			_ = ps.Err()
			if !ok {
				return
			}
		}
	}()

	// Simulate SndSys.run updating spatialization and stopping the sound.
	go func() {
		defer wg.Done()
		for i := range 500 {
			as.update(1, vec.Vec3{float32(i), 10, 0}, vec.Vec3{0, 1, 0})
		}
		as.stop(2, 1)
	}()

	wg.Wait()

	buf := make([][2]float64, 16)
	if n, ok := ps.Stream(buf); n != 0 || ok {
		t.Fatalf("expected stopped sound to return (0, false), got (%d, %v)", n, ok)
	}
}

func TestPlayingSoundSpatializeLocalAndClient(t *testing.T) {
	listenerID := 1
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	t.Run("local sound (entchannel < 0) is not spatialized", func(t *testing.T) {
		ps := &playingSound{
			entnum:             Local,
			entchannel:         -1,
			origin:             vec.Vec3{0, 5000, 0},
			distanceMultiplier: 1.0 / clipDistance,
		}
		ps.spatialize(listenerID, listenerPos, listenerRight)
		if ps.left != 1 || ps.right != 1 {
			t.Fatalf("expected local sound (1, 1), got (%v, %v)", ps.left, ps.right)
		}
	})

	t.Run("client sound (entnum == Local, entchannel == 0) is spatialized by origin", func(t *testing.T) {
		ps := &playingSound{
			entnum:             Local,
			entchannel:         0,
			origin:             vec.Vec3{0, 500, 0}, // directly to the right, half clipDistance
			distanceMultiplier: 1.0 / clipDistance,
		}
		ps.spatialize(listenerID, listenerPos, listenerRight)
		if ps.left >= 0.01 || ps.right <= 0.99 {
			t.Fatalf("expected right-panned client sound (~0, ~1), got (%v, %v)", ps.left, ps.right)
		}

		// Beyond clipDistance should attenuate to silence.
		ps.origin = vec.Vec3{0, 2000, 0}
		ps.spatialize(listenerID, listenerPos, listenerRight)
		if ps.left != 0 || ps.right != 0 {
			t.Fatalf("expected distant client sound (0, 0), got (%v, %v)", ps.left, ps.right)
		}
	})

	t.Run("listener entity sound is full volume", func(t *testing.T) {
		ps := &playingSound{
			entnum:             listenerID,
			entchannel:         1,
			origin:             vec.Vec3{0, 5000, 0},
			distanceMultiplier: 1.0 / clipDistance,
		}
		ps.spatialize(listenerID, listenerPos, listenerRight)
		if ps.left != 1 || ps.right != 1 {
			t.Fatalf("expected listener entity sound (1, 1), got (%v, %v)", ps.left, ps.right)
		}
	})

	t.Run("ambient entity 0 sound is spatialized even when listener ID is 0", func(t *testing.T) {
		ps := &playingSound{
			entnum:             0,
			entchannel:         0,
			origin:             vec.Vec3{0, 2000, 0},
			distanceMultiplier: 1.0 / clipDistance,
		}
		ps.spatialize(0, listenerPos, listenerRight)
		if ps.left != 0 || ps.right != 0 {
			t.Fatalf("expected distant ambient sound (0, 0) when listener ID is 0, got (%v, %v)", ps.left, ps.right)
		}
	})

	t.Run("sound at exact listener origin does not produce NaN", func(t *testing.T) {
		ps := &playingSound{
			sound:              constStreamer{},
			entnum:             2,
			entchannel:         1,
			masterVolume:       1.0,
			origin:             listenerPos,
			distanceMultiplier: 1.0 / clipDistance,
		}
		ps.spatialize(listenerID, listenerPos, listenerRight)
		if ps.left != 1 || ps.right != 1 {
			t.Fatalf("expected (1, 1) at listener origin, got (%v, %v)", ps.left, ps.right)
		}
		buf := make([][2]float64, 4)
		n, ok := ps.Stream(buf)
		if n != 4 || !ok {
			t.Fatalf("expected (4, true), got (%d, %v)", n, ok)
		}
		for i, sample := range buf {
			if sample[0] != 0.5 || sample[1] != 0.5 {
				t.Fatalf("sample %d: expected (0.5, 0.5), got %v", i, sample)
			}
		}
	})
}
