// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"log"
	"math"
	"path/filepath"
	"sync"
	"uuid"

	"goquake/math/vec"
	"goquake/snd/speaker"

	"github.com/gopxl/beep/v2"
)

const (
	clipDistance      = 1000.0
	desiredSampleRate = 11025
	desiredBitdepth   = 16
	desiredChannelNum = 2
	resampleQuality   = 3
)

var (
	mustSampleRate = desiredSampleRate
	mustChannelNum = desiredChannelNum
)

const Local = -1

func chunkSize() int {
	if desiredSampleRate <= 11025 {
		return 256
	} else if desiredSampleRate <= 22050 {
		return 512
	} else if desiredSampleRate <= 44100 {
		return 1024
	} else if desiredSampleRate <= 56000 {
		return 2048 /* for 48 kHz */
	}
	return 4096 /* for 96 kHz */
}

func initSound() error {
	sr := beep.SampleRate(desiredSampleRate)
	return speaker.Init(sr, chunkSize())
}

func (s *SndSys) startSound(start Start) {
	list, ok := s.cache[start.cache]
	if !ok {
		log.Printf("snd cache not found: %v", start.cache)
		return
	}
	if start.sfx < 0 || start.sfx >= len(list) {
		log.Printf("snd out of bounds: %v, %v", start.cache, start.sfx)
		return
	}
	pres := list[start.sfx]
	if pres == nil {
		log.Printf("snd is nil: %v", start.sfx)
		return
	}

	ns, looping, err := newSoundStreamer(pres, start.looping)
	if err != nil {
		log.Printf("%d: %v", start.sfx, err)
		return
	}

	ps := &playingSound{
		masterVolume:       clamp01(float64(start.volume)),
		origin:             start.origin,
		entnum:             start.entityNum,
		entchannel:         start.entityChan,
		distanceMultiplier: start.attenuation / clipDistance,
		sound:              ns,
		looping:            looping,
	}

	ps.spatialize(s.listener.ID, s.listener.Origin, s.listener.Right) // update panning
	if !looping && start.entityChan >= 0 && !ps.isAudible() {
		// One-shot sound started out of audible range: still stop any overridden channel.
		if start.entityNum != 0 && start.entityChan&7 != 0 {
			s.activeSounds.stop(start.entityNum, start.entityChan)
		}
		return
	}
	s.activeSounds.add(ps)
}

func newSoundStreamer(pres *pcmSound, forceLoop bool) (beep.Streamer, bool, error) {
	nss := newSound(pres)
	totalLen := nss.Len()
	if totalLen <= 0 {
		return nss, false, nil
	}

	var streamer beep.Streamer = nss
	looping := false
	hasLoop := pres.loopStart != math.MaxUint32
	if hasLoop || forceLoop {
		var begin, end int
		shouldLoop := true
		if hasLoop {
			begin = int(pres.loopStart)
			if pres.loopSamples > 0 {
				end64 := uint64(pres.loopStart) + uint64(pres.loopSamples)
				if end64 > uint64(totalLen) {
					end = totalLen
				} else {
					end = int(end64)
				}
			} else {
				end = totalLen
			}
			if begin < 0 || begin >= end {
				if !forceLoop {
					shouldLoop = false
				} else {
					begin = 0
					end = totalLen
				}
			}
		} else {
			begin = 0
			end = totalLen
		}
		if shouldLoop {
			var err error
			streamer, err = beep.Loop2(nss, beep.LoopBetween(begin, end))
			if err != nil {
				return nil, false, err
			}
			looping = true
		}
	}

	if pres.sampleRate > 0 && pres.sampleRate != desiredSampleRate {
		streamer = beep.Resample(
			resampleQuality,
			beep.SampleRate(pres.sampleRate),
			beep.SampleRate(desiredSampleRate),
			streamer,
		)
	}
	return streamer, looping, nil
}

func (s *SndSys) stopSound(entnum, entchannel int) {
	// why does the server know which channel to stop
	s.activeSounds.stop(entnum, entchannel)
}

func (s *SndSys) stopAllSound() {
	s.mixer.clear()
	s.activeSounds = newASoundsWithMixer(s.mixer)
}

type listener struct {
	Origin vec.Vec3
	Right  vec.Vec3
	ID     int
}

func (s *SndSys) updateListener(l listener) {
	// update the direction and distance to all sound sources
	s.listener = l
	s.activeSounds.update(s.listener.ID, s.listener.Origin, s.listener.Right)
}

func (s *SndSys) createCache(cr cacheRequest) {
	for i, s := range cr.snds {
		if i != s.ID {
			log.Printf("cache request out of order: %d, %d", i, s.ID)
			return
		}
	}

	list := make([]*pcmSound, len(cr.snds))
	for i, s := range cr.snds {
		name := filepath.Join("sound", s.Name)
		s, err := loadSFX(name)
		if err != nil {
			log.Println(err)
			continue
		}
		list[i] = s
	}
	s.cache[cr.id] = list
}

func (s *SndSys) deleteCache(id uuid.UUID) {
	delete(s.cache, id)
}

// The API

func InitSoundSystem(stop chan struct{}) *SndSys {
	if err := initSound(); err != nil {
		log.Println(err)
		return nil
	}
	mixer := newSoundMixer()
	speaker.Play(mixer)
	return newSndSysWithMixer(stop, mixer)
}

func newSndSys(stop chan struct{}) *SndSys {
	return newSndSysWithMixer(stop, newSoundMixer())
}

func newSndSysWithMixer(stop chan struct{}, mixer *soundMixer) *SndSys {
	s := &SndSys{
		mixer:        mixer,
		activeSounds: newASoundsWithMixer(mixer),
		cache:        make(map[uuid.UUID][]*pcmSound),
		shutdown:     stop,
		shutdownReq:  make(chan struct{}),
		done:         make(chan struct{}),
		block:        make(chan bool),
		volume:       make(chan float32),
		stop:         make(chan Stop),
		stopAll:      make(chan bool),
		update:       make(chan listener),
		start:        make(chan Start),
		removeCache:  make(chan uuid.UUID),
		addCache:     make(chan cacheRequest),
	}
	go s.run()
	return s
}

type SndSys struct {
	mixer        *soundMixer
	activeSounds *aSounds
	cache        map[uuid.UUID][]*pcmSound
	shutdown     chan struct{}
	shutdownReq  chan struct{}
	done         chan struct{}
	shutdownOnce sync.Once
	block        chan bool
	volume       chan float32
	stop         chan Stop
	stopAll      chan bool
	update       chan listener
	start        chan Start
	removeCache  chan uuid.UUID
	addCache     chan cacheRequest
	listener     listener
}

type cacheRequest struct {
	snds []Sound
	id   uuid.UUID
}

type Stop struct {
	entityNum  int
	entityChan int
}

type Start struct {
	entityNum   int
	entityChan  int
	cache       uuid.UUID
	sfx         int
	origin      vec.Vec3
	volume      float32
	attenuation float32
	looping     bool
}

type Sound struct {
	Name string
	ID   int
}

func (s *SndSys) run() {
	defer func() {
		speaker.Close()
		close(s.done)
	}()
	for {
		select {
		case <-s.shutdown:
			return
		case <-s.shutdownReq:
			return
		case b := <-s.block:
			if b {
				speaker.Suspend()
			} else {
				speaker.Resume()
			}
		case v := <-s.volume:
			speaker.SetVolume(float64(v))
		case stop := <-s.stop:
			s.stopSound(stop.entityNum, stop.entityChan)
		case <-s.stopAll:
			s.stopAllSound()
		case l := <-s.update:
			s.updateListener(l)
		case dc := <-s.removeCache:
			s.deleteCache(dc)
		case ac := <-s.addCache:
			s.createCache(ac)
		case start := <-s.start:
			s.startSound(start)
		}
	}
}

func (s *SndSys) Stop(entnum, entchannel int) {
	if s == nil {
		return
	}
	select {
	case s.stop <- Stop{
		entityNum:  entnum,
		entityChan: entchannel,
	}:
	case <-s.done:
	}
}
func (s *SndSys) StopAll() {
	if s == nil {
		return
	}
	select {
	case s.stopAll <- true:
	case <-s.done:
	}
}

func (s *SndSys) Update(id int, origin vec.Vec3, right vec.Vec3) {
	if s == nil {
		return
	}
	select {
	case s.update <- listener{
		ID:     id,
		Origin: origin,
		Right:  right,
	}:
	case <-s.done:
	}
}

// Shutdown stops the sound system goroutine and closes the speaker.
func (s *SndSys) Shutdown() {
	if s == nil {
		return
	}
	s.shutdownOnce.Do(func() {
		close(s.shutdownReq)
	})
	<-s.done
}
func (s *SndSys) Unblock() {
	if s == nil {
		return
	}
	select {
	case s.block <- false:
	case <-s.done:
	}
}
func (s *SndSys) Block() {
	if s == nil {
		return
	}
	select {
	case s.block <- true:
	case <-s.done:
	}
}
func (s *SndSys) SetVolume(v float32) {
	if s == nil {
		return
	}
	if !(v >= 0) {
		v = 0
	} else if v > 1 {
		v = 1
	}
	select {
	case s.volume <- v:
	case <-s.done:
	}
}
