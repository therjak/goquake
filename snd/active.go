// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"slices"

	"goquake/math/vec"
)

const (
	defaultMaxActiveChannels = 128
	defaultMaxAutoChannels   = 64
)

type channel [8]*playingSound

type aSounds struct {
	mixer     *soundMixer
	maxActive int
	maxAuto   int
	attached  int

	sounds map[int]channel
	// auto holds CHAN_AUTO (channel 0) sounds which do not override each other.
	auto []*playingSound
	// ambient holds entity 0 (static/ambient) sounds.
	ambient []*playingSound

	// Reusable per-update scratch slices to avoid per-frame allocations.
	audibleEntity  []*playingSound
	audibleAuto    []*playingSound
	audibleAmbient []*playingSound
}

func newASounds() *aSounds {
	return newASoundsWithMixer(newSoundMixer())
}

func newASoundsWithMixer(mixer *soundMixer) *aSounds {
	return &aSounds{
		mixer:     mixer,
		maxActive: defaultMaxActiveChannels,
		maxAuto:   defaultMaxAutoChannels,
		auto:      make([]*playingSound, 0),
		ambient:   make([]*playingSound, 0),
		sounds:    make(map[int]channel),
	}
}

func (a *aSounds) attach(p *playingSound) {
	if p == nil || p.inMixer {
		return
	}
	a.mixer.add(p)
	p.inMixer = true
	a.attached++
}

func (a *aSounds) detach(p *playingSound) {
	if p == nil || !p.inMixer {
		return
	}
	a.mixer.remove(p)
	p.inMixer = false
	a.attached--
}

func (a *aSounds) markDetached(p *playingSound) {
	if p == nil || !p.inMixer {
		return
	}
	p.inMixer = false
	a.attached--
}

func (a *aSounds) add(p *playingSound) {
	if p.entchannel < 0 {
		// Local sounds are not spatialized or overridden and drain from the mixer on completion.
		a.mixer.add(p)
		return
	}
	if p.entnum == 0 {
		a.ambient = append(a.ambient, p)
		if p.isAudible() && a.attached < a.maxActive {
			a.attach(p)
		}
		return
	}
	ch := p.entchannel & 7
	if ch == 0 {
		if !a.addAuto(p) {
			return
		}
		if p.isAudible() && a.attached < a.maxActive {
			a.attach(p)
		}
		return
	}
	c, ok := a.sounds[p.entnum]
	if !ok {
		c = channel{}
	}
	if c[ch] != nil {
		a.detach(c[ch])
		c[ch].stop()
	}
	c[ch] = p
	a.sounds[p.entnum] = c
	if p.isAudible() && a.attached < a.maxActive {
		a.attach(p)
	}
}

func (a *aSounds) addAuto(p *playingSound) bool {
	if len(a.auto) < a.maxAuto {
		a.auto = append(a.auto, p)
		return true
	}

	// First prune finished auto sounds to free slots without evicting active ones.
	n := 0
	for _, s := range a.auto {
		if s == nil || s.isDone() {
			a.markDetached(s)
			continue
		}
		a.auto[n] = s
		n++
	}
	clear(a.auto[n:])
	a.auto = a.auto[:n]

	if len(a.auto) < a.maxAuto {
		a.auto = append(a.auto, p)
		return true
	}
	if a.maxAuto <= 0 {
		p.stop()
		return false
	}

	// Evict the quietest auto sound if the new sound is at least as loud.
	quietIdx := 0
	quietGain := a.auto[0].audibleGain()
	for i := 1; i < len(a.auto); i++ {
		if g := a.auto[i].audibleGain(); g < quietGain {
			quietGain = g
			quietIdx = i
		}
	}
	if p.audibleGain() < quietGain {
		p.stop()
		return false
	}
	a.detach(a.auto[quietIdx])
	a.auto[quietIdx].stop()
	a.auto[quietIdx] = p
	return true
}

func (a *aSounds) stop(entnum, entchannel int) {
	if entchannel < 0 {
		return
	}
	ch := entchannel & 7
	if entnum == 0 {
		n := 0
		for _, s := range a.ambient {
			if s == nil {
				continue
			}
			if s.entchannel&7 == ch {
				a.detach(s)
				s.stop()
				continue
			}
			a.ambient[n] = s
			n++
		}
		clear(a.ambient[n:])
		a.ambient = a.ambient[:n]
		return
	}
	if ch == 0 {
		n := 0
		for _, s := range a.auto {
			if s.entnum == entnum {
				a.detach(s)
				s.stop()
				continue
			}
			a.auto[n] = s
			n++
		}
		clear(a.auto[n:])
		a.auto = a.auto[:n]
		return
	}
	c, ok := a.sounds[entnum]
	if !ok {
		return
	}
	ps := c[ch]
	if ps != nil {
		a.detach(ps)
		ps.stop()
	}
	c[ch] = nil
	if channelEmpty(c) {
		delete(a.sounds, entnum)
		return
	}
	a.sounds[entnum] = c
}

func channelEmpty(c channel) bool {
	for _, s := range c {
		if s != nil {
			return false
		}
	}
	return true
}

func (a *aSounds) update(listener int, listenerOrigin, listenerRight vec.Vec3) {
	a.audibleEntity = a.audibleEntity[:0]
	for entnum, c := range a.sounds {
		active := false
		changed := false
		for i, s := range c {
			if s == nil {
				continue
			}
			if s.isDone() {
				a.markDetached(s)
				c[i] = nil
				changed = true
				continue
			}
			s.spatialize(listener, listenerOrigin, listenerRight)
			if !s.isAudible() {
				a.detach(s)
				if !s.looping {
					s.stop()
					c[i] = nil
					changed = true
					continue
				}
			} else {
				a.audibleEntity = append(a.audibleEntity, s)
			}
			active = true
		}
		if !active {
			delete(a.sounds, entnum)
		} else if changed {
			a.sounds[entnum] = c
		}
	}

	a.auto, a.audibleAuto = a.updateSlice(a.auto, a.audibleAuto[:0], listener, listenerOrigin, listenerRight)
	a.ambient, a.audibleAmbient = a.updateSlice(a.ambient, a.audibleAmbient[:0], listener, listenerOrigin, listenerRight)

	budget := a.maxActive
	var evicted bool
	budget, evicted = a.reconcileTier(a.audibleEntity, budget)
	if evicted {
		a.pruneDoneEntity()
	}
	budget, evicted = a.reconcileTier(a.audibleAuto, budget)
	if evicted {
		a.auto = a.pruneDone(a.auto)
	}
	_, evicted = a.reconcileTier(a.audibleAmbient, budget)
	if evicted {
		a.ambient = a.pruneDone(a.ambient)
	}

	clear(a.audibleEntity)
	a.audibleEntity = a.audibleEntity[:0]
	clear(a.audibleAuto)
	a.audibleAuto = a.audibleAuto[:0]
	clear(a.audibleAmbient)
	a.audibleAmbient = a.audibleAmbient[:0]
	// TODO(therjak): ambientsounds to ambient_levels
}

func (a *aSounds) pruneDoneEntity() {
	for entnum, c := range a.sounds {
		active := false
		changed := false
		for i, s := range c {
			if s == nil {
				continue
			}
			if s.isDone() {
				a.markDetached(s)
				c[i] = nil
				changed = true
				continue
			}
			active = true
		}
		if !active {
			delete(a.sounds, entnum)
		} else if changed {
			a.sounds[entnum] = c
		}
	}
}

func (a *aSounds) pruneDone(list []*playingSound) []*playingSound {
	n := 0
	for _, s := range list {
		if s == nil || s.isDone() {
			a.markDetached(s)
			continue
		}
		list[n] = s
		n++
	}
	clear(list[n:])
	return list[:n]
}

func (a *aSounds) updateSlice(list, audible []*playingSound, listener int, listenerOrigin, listenerRight vec.Vec3) ([]*playingSound, []*playingSound) {
	n := 0
	for _, s := range list {
		if s == nil || s.isDone() {
			a.markDetached(s)
			continue
		}
		s.spatialize(listener, listenerOrigin, listenerRight)
		if !s.isAudible() {
			a.detach(s)
			if !s.looping {
				s.stop()
				continue
			}
		} else {
			audible = append(audible, s)
		}
		list[n] = s
		n++
	}
	clear(list[n:])
	return list[:n], audible
}

func (a *aSounds) reconcileTier(audible []*playingSound, budget int) (int, bool) {
	if len(audible) == 0 {
		return budget, false
	}
	evictedOneShot := false
	if budget <= 0 {
		for _, s := range audible {
			a.detach(s)
			if !s.looping {
				s.stop()
				evictedOneShot = true
			}
		}
		return 0, evictedOneShot
	}
	if len(audible) > budget {
		slices.SortFunc(audible, func(x, y *playingSound) int {
			gx, gy := x.audibleGain(), y.audibleGain()
			if gx > gy {
				return -1
			}
			if gx < gy {
				return 1
			}
			if x.inMixer != y.inMixer {
				if x.inMixer {
					return -1
				}
				return 1
			}
			return 0
		})
		for _, s := range audible[budget:] {
			a.detach(s)
			if !s.looping {
				s.stop()
				evictedOneShot = true
			}
		}
		audible = audible[:budget]
	}
	for _, s := range audible {
		a.attach(s)
	}
	return budget - len(audible), evictedOneShot
}
