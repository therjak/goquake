// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"goquake/math/vec"
)

type channel [8]*playingSound

type aSounds struct {
	sounds map[int]channel
	// auto holds CHAN_AUTO (channel 0) sounds which do not override each other.
	auto []*playingSound
	// ambient holds entity 0 (static/ambient) sounds.
	ambient []*playingSound
}

func newASounds() *aSounds {
	return &aSounds{
		auto:    make([]*playingSound, 0),
		ambient: make([]*playingSound, 0),
		sounds:  make(map[int]channel),
	}
}

func (a *aSounds) add(p *playingSound) {
	if p.entchannel < 0 {
		// Local sounds are not spatialized or overridden and drain from the mixer on completion.
		return
	}
	if p.entnum == 0 {
		a.ambient = append(a.ambient, p)
		return
	}
	ch := p.entchannel & 7
	if ch == 0 {
		a.auto = append(a.auto, p)
		return
	}
	c, ok := a.sounds[p.entnum]
	if !ok {
		c = channel{}
	}
	if c[ch] != nil {
		c[ch].stop()
	}
	c[ch] = p
	a.sounds[p.entnum] = c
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
	for entnum, c := range a.sounds {
		active := false
		changed := false
		for i, s := range c {
			if s == nil {
				continue
			}
			if s.isDone() {
				c[i] = nil
				changed = true
				continue
			}
			s.spatialize(listener, listenerOrigin, listenerRight)
			active = true
		}
		if !active {
			delete(a.sounds, entnum)
		} else if changed {
			a.sounds[entnum] = c
		}
	}
	a.auto = updateSlice(a.auto, listener, listenerOrigin, listenerRight)
	a.ambient = updateSlice(a.ambient, listener, listenerOrigin, listenerRight)
	// TODO(therjak): start sounds which became audible
	//                stop sounds which are unaudible
	// ambientsounds to ambient_levels
}

func updateSlice(list []*playingSound, listener int, listenerOrigin, listenerRight vec.Vec3) []*playingSound {
	n := 0
	for _, s := range list {
		if s == nil || s.isDone() {
			continue
		}
		s.spatialize(listener, listenerOrigin, listenerRight)
		list[n] = s
		n++
	}
	clear(list[n:])
	return list[:n]
}
