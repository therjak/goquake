// SPDX-License-Identifier: GPL-2.0-or-later

package cvar

import (
	"strconv"
	"sync"
	"testing"
)

func TestCvarConcurrentAndReentrantCallback(t *testing.T) {
	cvs := NewCvars()
	a := New("a", "0", NONE)
	b := New("b", "0", NONE)
	if err := cvs.Add(a); err != nil {
		t.Fatal(err)
	}
	if err := cvs.Add(b); err != nil {
		t.Fatal(err)
	}

	// Re-entrant callback: setting a triggers setting b
	a.SetCallback(func(cv *Cvar) {
		if cv.Bool() {
			b.SetByString("0")
		}
	})
	b.SetCallback(func(cv *Cvar) {
		if cv.Bool() {
			a.SetByString("0")
		}
	})

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := range 200 {
			a.SetByString(strconv.Itoa(i % 2))
		}
	}()
	go func() {
		defer wg.Done()
		for i := range 200 {
			b.SetByString(strconv.Itoa(i % 2))
		}
	}()
	go func() {
		defer wg.Done()
		for range 200 {
			if cv, ok := cvs.Get("a"); ok {
				_ = cv.Value()
				_ = cv.String()
				_ = cv.Bool()
			}
			_ = cvs.All()
		}
	}()
	wg.Wait()
}
