// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"runtime"
	"sync"
	"testing"

	"goquake/math/vec"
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
