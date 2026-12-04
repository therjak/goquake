// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"sync"
	"testing"

	"goquake/conlog"
	"goquake/cvars"
)

func TestServerGoroutineLifecycle(t *testing.T) {
	conlog.SetPrintf(func(string, ...any) {})

	cvs := cvars.New()
	if err := cvars.Register(cvs); err != nil {
		t.Fatal(err)
	}
	s := NewServer(cvs)
	s.HostInit()

	stop := make(chan struct{})
	s.Start(stop)

	var wg sync.WaitGroup
	wg.Add(2)

	// Concurrently mutate server config and cvars (which fire notifyCallback)
	go func() {
		defer wg.Done()
		for i := 1; i <= 20; i++ {
			s.SetMaxClients(i%4 + 1)
			s.ResetServerFlags()
			cvars.ServerGravity.SetValue(float32(700 + i))
		}
	}()

	// Concurrently read atomic snapshots from another goroutine
	go func() {
		defer wg.Done()
		for range 50 {
			_ = s.Active()
			_ = s.Map()
			_ = s.MaxClients()
			_ = s.MaxClientsLimit()
			_ = s.ActiveClients()
			_ = s.Listening()
		}
	}()

	wg.Wait()

	if err := s.Shutdown(); err != nil {
		t.Fatalf("Shutdown returned error: %v", err)
	}
	close(stop)
	s.Wait()

	// Calling Shutdown after Wait must not deadlock
	if err := s.Shutdown(); err != nil {
		t.Fatalf("post-stop Shutdown returned error: %v", err)
	}
}
