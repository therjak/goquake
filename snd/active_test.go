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

func TestASoundsAudibilityCullingLoopingAndOneShot(t *testing.T) {
	as := newASounds()
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	// Far ambient looping sound starts out of range: kept in a.ambient, not in mixer.
	amb := &playingSound{
		sound:              constStreamer{},
		entnum:             0,
		entchannel:         0,
		masterVolume:       1,
		origin:             vec.Vec3{2000, 0, 0},
		distanceMultiplier: 1.0 / clipDistance,
		looping:            true,
	}
	amb.spatialize(1, listenerPos, listenerRight)
	as.add(amb)

	if as.mixer.len() != 0 {
		t.Fatalf("expected silent ambient sound not to be in mixer, got %d", as.mixer.len())
	}

	// Move listener into range: ambient sound attaches to mixer.
	as.update(1, vec.Vec3{1500, 0, 0}, listenerRight)
	if as.mixer.len() != 1 || !amb.inMixer {
		t.Fatalf("expected ambient sound to attach when in range, mixer.len=%d inMixer=%v", as.mixer.len(), amb.inMixer)
	}

	// Move listener back out of range: ambient detaches from mixer but stays alive in a.ambient.
	as.update(1, listenerPos, listenerRight)
	if as.mixer.len() != 0 || amb.inMixer {
		t.Fatalf("expected ambient sound to detach when out of range, mixer.len=%d inMixer=%v", as.mixer.len(), amb.inMixer)
	}
	if amb.isDone() || len(as.ambient) != 1 {
		t.Fatalf("expected looping ambient sound to remain tracked, done=%v len=%d", amb.isDone(), len(as.ambient))
	}

	// Non-looping entity sound that moves out of range is detached, stopped, and pruned.
	oneShot := &playingSound{
		sound:              constStreamer{},
		entnum:             5,
		entchannel:         1,
		masterVolume:       1,
		origin:             vec.Vec3{200, 0, 0},
		distanceMultiplier: 1.0 / clipDistance,
		looping:            false,
	}
	oneShot.spatialize(1, listenerPos, listenerRight)
	as.add(oneShot)
	if as.mixer.len() != 1 {
		t.Fatalf("expected audible one-shot in mixer, got %d", as.mixer.len())
	}

	as.update(1, vec.Vec3{5000, 0, 0}, listenerRight)
	if as.mixer.len() != 0 || !oneShot.isDone() || len(as.sounds) != 0 {
		t.Fatalf("expected out-of-range one-shot to be stopped and pruned, mixer=%d done=%v sounds=%d",
			as.mixer.len(), oneShot.isDone(), len(as.sounds))
	}
}

func TestASoundsChannelBudgetAndAutoEviction(t *testing.T) {
	as := newASounds()
	as.maxAuto = 2
	as.maxActive = 2
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	makeSound := func(entnum, ch int, dist float32, looping bool) *playingSound {
		ps := &playingSound{
			sound:              constStreamer{},
			entnum:             entnum,
			entchannel:         ch,
			masterVolume:       1,
			origin:             vec.Vec3{dist, 0, 0},
			distanceMultiplier: 1.0 / clipDistance,
			looping:            looping,
		}
		ps.spatialize(1, listenerPos, listenerRight)
		return ps
	}

	// Auto channel eviction: keep the 2 loudest auto sounds.
	autoFar := makeSound(2, 0, 800, true)
	autoMid := makeSound(3, 0, 400, true)
	autoNear := makeSound(4, 0, 100, true)
	autoQuietest := makeSound(5, 0, 900, true)

	as.add(autoFar)
	as.add(autoMid)
	as.add(autoNear) // should evict autoFar

	if !autoFar.isDone() {
		t.Fatal("expected quietest auto sound (autoFar) to be evicted")
	}
	if autoMid.isDone() || autoNear.isDone() {
		t.Fatal("expected louder auto sounds to remain active")
	}
	if len(as.auto) != 2 {
		t.Fatalf("expected len(as.auto) == 2, got %d", len(as.auto))
	}

	as.add(autoQuietest) // quieter than both remaining auto sounds -> dropped
	if !autoQuietest.isDone() {
		t.Fatal("expected quieter incoming auto sound to be dropped when full")
	}

	// Active budget prioritization: entity channel > auto > ambient.
	entSnd := makeSound(10, 1, 500, true)
	ambClose := makeSound(0, 0, 50, true)
	as.add(entSnd)
	as.add(ambClose)

	as.update(1, listenerPos, listenerRight)
	if as.mixer.len() != 2 {
		t.Fatalf("expected mixer capped at maxActive=2, got %d", as.mixer.len())
	}
	if !entSnd.inMixer {
		t.Fatal("expected entity channel sound to win active slot")
	}
	if !autoNear.inMixer {
		t.Fatal("expected loudest auto sound (autoNear) to win remaining active slot")
	}
	if autoMid.inMixer || ambClose.inMixer {
		t.Fatal("expected lower-priority sounds to be detached when over active budget")
	}

	// Stopping entity and auto sounds lets the ambient sound attach on next update.
	as.stop(10, 1)
	as.stop(4, 0)
	as.stop(3, 0)
	as.update(1, listenerPos, listenerRight)
	if !ambClose.inMixer || as.mixer.len() != 1 {
		t.Fatalf("expected ambient sound to attach once budget frees up, inMixer=%v mixer=%d", ambClose.inMixer, as.mixer.len())
	}
}

func TestASoundsOverBudgetEvictsNonLoopingSounds(t *testing.T) {
	as := newASounds()
	as.maxActive = 1
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	makeSound := func(entnum, ch int, dist float32, looping bool) *playingSound {
		ps := &playingSound{
			sound:              constStreamer{},
			entnum:             entnum,
			entchannel:         ch,
			masterVolume:       1,
			origin:             vec.Vec3{dist, 0, 0},
			distanceMultiplier: 1.0 / clipDistance,
			looping:            looping,
		}
		ps.spatialize(1, listenerPos, listenerRight)
		return ps
	}

	loudEnt := makeSound(10, 1, 100, true)
	quietOneShotEnt := makeSound(11, 1, 500, false)
	oneShotAuto := makeSound(12, 0, 200, false)
	loopingAmb := makeSound(0, 0, 200, true)

	as.add(loudEnt)
	as.add(quietOneShotEnt)
	as.add(oneShotAuto)
	as.add(loopingAmb)

	as.update(1, listenerPos, listenerRight)

	if !loudEnt.inMixer || as.mixer.len() != 1 {
		t.Fatalf("expected loudEnt in mixer, inMixer=%v mixer=%d", loudEnt.inMixer, as.mixer.len())
	}
	if !quietOneShotEnt.isDone() || quietOneShotEnt.inMixer {
		t.Fatalf("expected over-budget non-looping entity sound to be stopped, done=%v inMixer=%v",
			quietOneShotEnt.isDone(), quietOneShotEnt.inMixer)
	}
	if _, ok := as.sounds[11]; ok {
		t.Fatal("expected over-budget non-looping entity sound to be pruned from sounds map")
	}
	if !oneShotAuto.isDone() || oneShotAuto.inMixer || len(as.auto) != 0 {
		t.Fatalf("expected over-budget non-looping auto sound to be stopped and pruned, done=%v inMixer=%v len=%d",
			oneShotAuto.isDone(), oneShotAuto.inMixer, len(as.auto))
	}
	if loopingAmb.isDone() || loopingAmb.inMixer || len(as.ambient) != 1 {
		t.Fatalf("expected over-budget looping ambient sound to remain tracked, done=%v inMixer=%v len=%d",
			loopingAmb.isDone(), loopingAmb.inMixer, len(as.ambient))
	}

	// Freeing the budget attaches loopingAmb, while evicted one-shots stay gone.
	as.stop(10, 1)
	as.update(1, listenerPos, listenerRight)
	if !loopingAmb.inMixer || as.mixer.len() != 1 {
		t.Fatalf("expected loopingAmb to attach once budget frees up, inMixer=%v mixer=%d", loopingAmb.inMixer, as.mixer.len())
	}
}

func TestASoundsUpdateZeroAllocsAfterWarmup(t *testing.T) {
	as := newASounds()
	as.maxActive = 2
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	makeSound := func(entnum, ch int, dist float32) *playingSound {
		ps := &playingSound{
			sound:              constStreamer{},
			entnum:             entnum,
			entchannel:         ch,
			masterVolume:       1,
			origin:             vec.Vec3{dist, 0, 0},
			distanceMultiplier: 1.0 / clipDistance,
			looping:            true,
		}
		ps.spatialize(1, listenerPos, listenerRight)
		return ps
	}

	as.add(makeSound(10, 1, 100))
	as.add(makeSound(11, 0, 200))
	as.add(makeSound(12, 0, 300))
	as.add(makeSound(0, 0, 400))

	as.update(1, listenerPos, listenerRight) // warmup scratch slices

	allocs := testing.AllocsPerRun(100, func() {
		as.update(1, listenerPos, listenerRight)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs in aSounds.update, got %v", allocs)
	}
}

func TestASoundsLocalSoundsDoNotConsumeSpatialBudget(t *testing.T) {
	as := newASounds()
	as.maxActive = 1
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	local1 := &playingSound{sound: &finiteStreamer{remaining: 2}, entnum: 1, entchannel: Local, masterVolume: 1, left: 1, right: 1}
	local2 := &playingSound{sound: &finiteStreamer{remaining: 2}, entnum: 1, entchannel: Local, masterVolume: 1, left: 1, right: 1}
	as.add(local1)
	as.add(local2)

	if as.mixer.len() != 2 || as.attached != 0 {
		t.Fatalf("expected 2 local sounds in mixer and 0 managed attached, got mixer=%d attached=%d", as.mixer.len(), as.attached)
	}

	spatial := &playingSound{
		sound:              constStreamer{},
		entnum:             5,
		entchannel:         1,
		masterVolume:       1,
		origin:             vec.Vec3{100, 0, 0},
		distanceMultiplier: 1.0 / clipDistance,
		looping:            true,
	}
	spatial.spatialize(1, listenerPos, listenerRight)
	as.add(spatial)

	if !spatial.inMixer || as.attached != 1 || as.mixer.len() != 3 {
		t.Fatalf("expected spatial sound to attach despite local sounds, inMixer=%v attached=%d mixer=%d",
			spatial.inMixer, as.attached, as.mixer.len())
	}

	// Update keeps the spatial sound attached alongside local sounds.
	as.update(1, listenerPos, listenerRight)
	if !spatial.inMixer || as.attached != 1 {
		t.Fatalf("expected spatial sound to stay attached after update, inMixer=%v attached=%d", spatial.inMixer, as.attached)
	}

	// Draining the mixer finishes local sounds while keeping the spatial sound.
	buf := make([][2]float64, 4)
	as.mixer.Stream(buf)
	as.mixer.Stream(buf)
	if as.mixer.len() != 1 || as.attached != 1 {
		t.Fatalf("expected local sounds to drain and spatial sound to remain, mixer=%d attached=%d", as.mixer.len(), as.attached)
	}
}

func TestASoundsEqualGainPrefersAlreadyAttached(t *testing.T) {
	as := newASounds()
	as.maxActive = 1
	listenerPos := vec.Vec3{0, 0, 0}
	listenerRight := vec.Vec3{0, 1, 0}

	makeSound := func(entnum int) *playingSound {
		ps := &playingSound{
			sound:              constStreamer{},
			entnum:             entnum,
			entchannel:         1,
			masterVolume:       1,
			origin:             vec.Vec3{200, 0, 0},
			distanceMultiplier: 1.0 / clipDistance,
			looping:            true,
		}
		ps.spatialize(1, listenerPos, listenerRight)
		return ps
	}

	first := makeSound(10)
	as.add(first) // attaches immediately (within maxActive=1)

	// Add several equal-gain entity sounds; none can attach on add since budget is full.
	others := make([]*playingSound, 0, 8)
	for ent := 11; ent < 19; ent++ {
		ps := makeSound(ent)
		as.add(ps)
		others = append(others, ps)
	}

	// Repeated updates must keep the already-attached sound despite randomized map iteration.
	for i := range 50 {
		as.update(1, listenerPos, listenerRight)
		if !first.inMixer {
			t.Fatalf("iteration %d: expected already-attached sound to remain in mixer", i)
		}
		for _, o := range others {
			if o.inMixer {
				t.Fatalf("iteration %d: expected equal-gain contender %d not to displace attached sound", i, o.entnum)
			}
		}
	}
}
