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
