// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"math"
	"runtime"
	"sync"
	"testing"
	"uuid"

	"goquake/math/vec"

	"github.com/gopxl/beep/v2"
)

func TestSndSysShutdownNoDeadlock(t *testing.T) {
	stop := make(chan struct{})
	sys := newSndSys(stop)

	pc := sys.NewPrecache()
	if pc == nil {
		t.Fatal("expected non-nil precache before shutdown")
	}

	// Shut down via Shutdown() and verify idempotency.
	sys.Shutdown()
	sys.Shutdown()

	// Closing external stop channel after Shutdown() must also be safe.
	close(stop)

	// Subsequent calls must not deadlock.
	sys.Stop(1, 0)
	sys.StopAll()
	sys.Update(1, vec.Vec3{}, vec.Vec3{0, 1, 0})
	sys.Block()
	sys.Unblock()
	sys.SetVolume(0.5)
	if got := sys.NewPrecache(); got != nil {
		t.Fatalf("expected nil precache after shutdown, got %v", got)
	}
	pc.Start(1, 0, 0, vec.Vec3{}, 1, 1)
	pc.StartAmbient(0, vec.Vec3{}, 1, 1)

	// Trigger GC so the precache cleanup runs after shutdown without blocking.
	pc = nil
	runtime.GC()
	runtime.GC()
}

func TestSndSysStopChannelShutdownNoDeadlock(t *testing.T) {
	stop := make(chan struct{})
	sys := newSndSys(stop)

	close(stop)
	<-sys.done

	// Shutdown and all API calls after stop channel close must not deadlock.
	sys.Shutdown()
	sys.Stop(1, 0)
	sys.StopAll()
	sys.Update(1, vec.Vec3{}, vec.Vec3{0, 1, 0})
	sys.Block()
	sys.Unblock()
	sys.SetVolume(0.5)
	if got := sys.NewPrecache(); got != nil {
		t.Fatalf("expected nil precache after stop, got %v", got)
	}
}

func TestSndSysConcurrentShutdown(t *testing.T) {
	stop := make(chan struct{})
	sys := newSndSys(stop)
	pc := sys.NewPrecache()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range 200 {
			sys.Update(1, vec.Vec3{1, 2, 3}, vec.Vec3{0, 1, 0})
			sys.SetVolume(0.5)
			sys.Block()
			sys.Unblock()
			sys.Stop(1, 0)
			pc.Start(1, 0, 0, vec.Vec3{}, 1, 1)
		}
	}()
	go func() {
		defer wg.Done()
		sys.Shutdown()
	}()
	wg.Wait()
}

func TestSndSysConcurrentInstancesIsolated(t *testing.T) {
	stop1 := make(chan struct{})
	stop2 := make(chan struct{})
	sys1 := newSndSys(stop1)
	sys2 := newSndSys(stop2)
	defer sys1.Shutdown()
	defer sys2.Shutdown()

	var wg sync.WaitGroup
	wg.Add(2)
	runOps := func(sys *SndSys) {
		defer wg.Done()
		for i := range 100 {
			sys.Update(1, vec.Vec3{float32(i), 0, 0}, vec.Vec3{0, 1, 0})
			sys.Stop(1, 1)
			sys.StopAll()
		}
	}
	go runOps(sys1)
	go runOps(sys2)
	wg.Wait()
}

func makeTestPCM(numSamples int, loopStart, loopSamples uint32) *pcmSound {
	data := make([]byte, numSamples)
	for i := range data {
		data[i] = byte(128 + i)
	}
	return &pcmSound{
		name:          "test.wav",
		numChans:      1,
		loopStart:     loopStart,
		loopSamples:   loopSamples,
		sampleRate:    desiredSampleRate,
		byteRate:      desiredSampleRate,
		bytesPerFrame: 1,
		bitsPerSample: 8,
		data:          data,
		dataSize:      uint32(len(data)),
	}
}

func TestNewSoundStreamerLooping(t *testing.T) {
	t.Run("non-looping wav without forceLoop plays once", func(t *testing.T) {
		p := makeTestPCM(4, math.MaxUint32, 0)
		s, looping, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if looping {
			t.Fatal("expected looping == false")
		}
		buf := make([][2]float64, 10)
		n, ok := s.Stream(buf)
		if n != 4 || !ok {
			t.Fatalf("expected (4, true), got (%d, %v)", n, ok)
		}
		n, ok = s.Stream(buf)
		if n != 0 || ok {
			t.Fatalf("expected (0, false) at EOF, got (%d, %v)", n, ok)
		}
	})

	t.Run("ambient wav without cue chunk loops whole sample", func(t *testing.T) {
		p := makeTestPCM(4, math.MaxUint32, 0)
		s, looping, err := newSoundStreamer(p, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !looping {
			t.Fatal("expected looping == true")
		}
		buf := make([][2]float64, 10)
		n, ok := s.Stream(buf)
		if n != 10 || !ok {
			t.Fatalf("expected (10, true), got (%d, %v)", n, ok)
		}
		// Sample 0 and sample 4 should match because the 4-sample clip loops.
		if buf[0][0] != buf[4][0] || buf[1][0] != buf[5][0] {
			t.Fatalf("expected full-clip loop, got samples %v", buf)
		}
	})

	t.Run("wav with cue chunk and no ltxt loops from loopStart to end even without forceLoop", func(t *testing.T) {
		p := makeTestPCM(6, 2, 0)
		s, looping, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !looping {
			t.Fatal("expected looping == true")
		}
		buf := make([][2]float64, 10)
		n, ok := s.Stream(buf)
		if n != 10 || !ok {
			t.Fatalf("expected (10, true), got (%d, %v)", n, ok)
		}
		// Sequence should be: 0, 1, 2, 3, 4, 5, 2, 3, 4, 5
		if buf[6][0] != buf[2][0] || buf[7][0] != buf[3][0] {
			t.Fatalf("expected loop starting at sample 2, got buf[2]=%v buf[6]=%v", buf[2][0], buf[6][0])
		}
	})

	t.Run("wav with cue chunk and ltxt loops between loopStart and loopStart+loopSamples", func(t *testing.T) {
		p := makeTestPCM(6, 1, 2)
		s, looping, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !looping {
			t.Fatal("expected looping == true")
		}
		buf := make([][2]float64, 8)
		n, ok := s.Stream(buf)
		if n != 8 || !ok {
			t.Fatalf("expected (8, true), got (%d, %v)", n, ok)
		}
		// Sequence should be: 0, 1, 2, 1, 2, 1, 2, 1
		if buf[3][0] != buf[1][0] || buf[4][0] != buf[2][0] {
			t.Fatalf("expected loop [1,3), got buf[1]=%v buf[2]=%v buf[3]=%v buf[4]=%v", buf[1][0], buf[2][0], buf[3][0], buf[4][0])
		}
	})

	t.Run("wav with overflowing loopSamples clamps to end without error", func(t *testing.T) {
		p := makeTestPCM(4, 1, math.MaxUint32)
		s, looping, err := newSoundStreamer(p, true)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !looping {
			t.Fatal("expected looping == true")
		}
		buf := make([][2]float64, 8)
		n, ok := s.Stream(buf)
		if n != 8 || !ok {
			t.Fatalf("expected (8, true), got (%d, %v)", n, ok)
		}
	})
}

func TestNewSoundStreamerResampling(t *testing.T) {
	t.Run("matching sample rate does not wrap in resampler", func(t *testing.T) {
		p := makeTestPCM(16, math.MaxUint32, 0)
		s, _, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if _, isResampler := s.(*beep.Resampler); isResampler {
			t.Fatal("expected native sample rate sound not to be wrapped in Resampler")
		}
	})

	t.Run("2x sample rate downsamples to half the frames", func(t *testing.T) {
		p := makeTestPCM(100, math.MaxUint32, 0)
		p.sampleRate = desiredSampleRate * 2
		s, _, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		buf := make([][2]float64, 32)
		total := 0
		for {
			n, ok := s.Stream(buf)
			total += n
			if !ok {
				break
			}
		}
		if total != 50 {
			t.Fatalf("expected 50 resampled frames for 100 frames at 2x rate, got %d", total)
		}
	})

	t.Run("looping sound at higher sample rate loops cleanly after resampling", func(t *testing.T) {
		p := makeTestPCM(16, 4, 8)
		p.sampleRate = desiredSampleRate * 4
		s, looping, err := newSoundStreamer(p, false)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !looping {
			t.Fatal("expected looping == true")
		}
		buf := make([][2]float64, 64)
		n, ok := s.Stream(buf)
		if n != 64 || !ok {
			t.Fatalf("expected continuous looping stream (64, true), got (%d, %v)", n, ok)
		}
	})
}

func TestSndSysSetVolumeClamps(t *testing.T) {
	s := &SndSys{
		volume: make(chan float32, 1),
		done:   make(chan struct{}),
	}

	cases := []struct {
		in   float32
		want float32
	}{
		{-1.5, 0},
		{0, 0},
		{0.5, 0.5},
		{1, 1},
		{2.5, 1},
		{float32(math.NaN()), 0},
	}

	for _, tc := range cases {
		s.SetVolume(tc.in)
		got := <-s.volume
		if got != tc.want {
			t.Errorf("SetVolume(%v): got %v, want %v", tc.in, got, tc.want)
		}
	}
}

func TestSndSysStartSoundOutOfRangeOneShot(t *testing.T) {
	mixer := newSoundMixer()
	cacheID := uuid.New()
	s := &SndSys{
		mixer:        mixer,
		activeSounds: newASoundsWithMixer(mixer),
		cache: map[uuid.UUID][]*pcmSound{
			cacheID: {makeTestPCM(16, math.MaxUint32, 0)},
		},
		listener: listener{
			ID:     1,
			Origin: vec.Vec3{0, 0, 0},
			Right:  vec.Vec3{0, 1, 0},
		},
	}

	// Start an audible sound on entity 5, channel 1.
	s.startSound(Start{
		entityNum:   5,
		entityChan:  1,
		cache:       cacheID,
		sfx:         0,
		origin:      vec.Vec3{100, 0, 0},
		volume:      1,
		attenuation: 1,
	})
	prev := s.activeSounds.sounds[5][1]
	if prev == nil || !prev.inMixer || mixer.len() != 1 {
		t.Fatalf("expected audible sound to be active and in mixer, prev=%v mixer=%d", prev, mixer.len())
	}

	// An out-of-range one-shot on the same entity/channel must stop the overridden
	// sound without adding the culled one-shot.
	s.startSound(Start{
		entityNum:   5,
		entityChan:  1,
		cache:       cacheID,
		sfx:         0,
		origin:      vec.Vec3{2000, 0, 0},
		volume:      1,
		attenuation: 1,
	})
	if !prev.isDone() || prev.inMixer {
		t.Fatalf("expected overridden sound to be stopped and detached, done=%v inMixer=%v", prev.isDone(), prev.inMixer)
	}
	if mixer.len() != 0 || len(s.activeSounds.sounds) != 0 {
		t.Fatalf("expected culled one-shot not to be tracked or mixed, mixer=%d sounds=%d", mixer.len(), len(s.activeSounds.sounds))
	}

	// An out-of-range one-shot on CHAN_AUTO (channel 0) must be culled without
	// stopping existing auto sounds on the same entity.
	s.startSound(Start{
		entityNum:   5,
		entityChan:  0,
		cache:       cacheID,
		sfx:         0,
		origin:      vec.Vec3{100, 0, 0},
		volume:      1,
		attenuation: 1,
	})
	if len(s.activeSounds.auto) != 1 || mixer.len() != 1 {
		t.Fatalf("expected audible auto sound to be active, auto=%d mixer=%d", len(s.activeSounds.auto), mixer.len())
	}
	autoPrev := s.activeSounds.auto[0]

	s.startSound(Start{
		entityNum:   5,
		entityChan:  0,
		cache:       cacheID,
		sfx:         0,
		origin:      vec.Vec3{2000, 0, 0},
		volume:      1,
		attenuation: 1,
	})
	if autoPrev.isDone() || !autoPrev.inMixer || len(s.activeSounds.auto) != 1 || mixer.len() != 1 {
		t.Fatalf("expected out-of-range auto one-shot to be culled without stopping existing auto sound, done=%v inMixer=%v auto=%d mixer=%d",
			autoPrev.isDone(), autoPrev.inMixer, len(s.activeSounds.auto), mixer.len())
	}
}

func TestSndSysStartSoundClampsMasterVolume(t *testing.T) {
	cases := []struct {
		name string
		in   float32
		want float64
	}{
		{"negative", -0.5, 0},
		{"NaN", float32(math.NaN()), 0},
		{"normal", 0.5, 0.5},
		{"above one", 2.5, 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			mixer := newSoundMixer()
			cacheID := uuid.New()
			s := &SndSys{
				mixer:        mixer,
				activeSounds: newASoundsWithMixer(mixer),
				cache: map[uuid.UUID][]*pcmSound{
					cacheID: {makeTestPCM(16, math.MaxUint32, 0)},
				},
			}
			// Use local channel (< 0) so even 0-volume sounds are added to the mixer.
			s.startSound(Start{
				entityNum:  Local,
				entityChan: -1,
				cache:      cacheID,
				sfx:        0,
				volume:     tc.in,
			})
			if mixer.len() != 1 {
				t.Fatalf("expected 1 sound in mixer, got %d", mixer.len())
			}
			got := mixer.streams[0].masterVolume
			if got != tc.want {
				t.Fatalf("masterVolume for input %v: got %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestSoundPrecacheClose(t *testing.T) {
	// Nil receiver must not panic.
	var nilPC *SoundPrecache
	nilPC.Close()

	stop := make(chan struct{})
	sys := newSndSys(stop)
	defer sys.Shutdown()

	pc := sys.NewPrecache()
	if pc == nil {
		t.Fatal("expected non-nil precache")
	}

	// Close must deterministically remove the cache entry and be idempotent.
	pc.Close()
	pc.Close()

	// Synchronize with SndSys.run by sending a no-op StopAll before inspecting cache on shutdown.
	sys.StopAll()
	sys.Shutdown()

	if _, ok := sys.cache[pc.id]; ok {
		t.Fatalf("expected precache %v to be removed from cache after Close", pc.id)
	}

	// Calling Close after Shutdown must not deadlock.
	pc2 := &SoundPrecache{sys: sys, id: uuid.NewV7()}
	pc2.Close()
}
