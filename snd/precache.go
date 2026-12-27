package snd

import (
	"runtime"
	"slices"
	"uuid"

	"goquake/math/vec"
)

type SoundPrecache struct {
	sys *SndSys
	id  uuid.UUID
}

func (sys *SndSys) NewPrecache(snds ...Sound) *SoundPrecache {
	if sys == nil {
		return nil
	}
	s := &SoundPrecache{
		sys: sys,
		id:  uuid.NewV7(),
	}
	select {
	case sys.addCache <- cacheRequest{
		id:   s.id,
		snds: slices.Clone(snds),
	}:
	case <-sys.done:
		return nil
	}
	runtime.AddCleanup(s, func(id uuid.UUID) {
		select {
		case sys.removeCache <- id:
		case <-sys.done:
		}
	}, s.id)
	return s
}

func (sp *SoundPrecache) Start(entnum int, entchannel int, sfx int, sndOrigin vec.Vec3, fvol float32, attenuation float32) {
	if sp == nil || sp.sys == nil {
		return
	}
	select {
	case sp.sys.start <- Start{
		entityNum:   entnum,
		entityChan:  entchannel,
		cache:       sp.id,
		sfx:         sfx,
		origin:      sndOrigin,
		volume:      fvol,
		attenuation: attenuation,
		looping:     false,
	}:
	case <-sp.sys.done:
	}
	runtime.KeepAlive(sp)
}

func (sp *SoundPrecache) StartAmbient(sfx int, sndOrigin vec.Vec3, fvol float32, attenuation float32) {
	if sp == nil || sp.sys == nil {
		return
	}
	select {
	case sp.sys.start <- Start{
		entityNum:   0,
		entityChan:  0,
		cache:       sp.id,
		sfx:         sfx,
		origin:      sndOrigin,
		volume:      fvol,
		attenuation: attenuation,
		looping:     true,
	}:
	case <-sp.sys.done:
	}
	runtime.KeepAlive(sp)
}
