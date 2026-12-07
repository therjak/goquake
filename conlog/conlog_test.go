// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func TestDefaultPrintAndPrintf(t *testing.T) {
	orig := Default()
	t.Cleanup(func() {
		SetDefault(orig)
		SetMirror(nil)
		SetPrintf(nil)
	})

	buf := NewBuffer(16)
	SetDefault(buf)
	SetPrintf(nil)

	Print("hello ")
	Printf("%s %d\n", "world", 1)

	want := []string{"hello world 1\n"}
	if got := buf.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	// SetDefault(nil) must install a fresh non-nil buffer, never panic.
	SetDefault(nil)
	if Default() == nil {
		t.Fatalf("expected non-nil Default() after SetDefault(nil)")
	}
	Printf("after nil reset\n")
	if got := Default().Lines(); !reflect.DeepEqual(got, []string{"after nil reset\n"}) {
		t.Fatalf("got %q, want [\"after nil reset\\n\"]", got)
	}
}

func TestMirror(t *testing.T) {
	orig := Default()
	t.Cleanup(func() {
		SetDefault(orig)
		SetMirror(nil)
		SetPrintf(nil)
	})

	buf := NewBuffer(16)
	SetDefault(buf)
	SetPrintf(nil)

	var mirrored []string
	SetMirror(func(s string) {
		mirrored = append(mirrored, s)
	})

	Printf("msg %d\n", 1)
	Print("msg 2\n")

	want := []string{"msg 1\n", "msg 2\n"}
	if !reflect.DeepEqual(mirrored, want) {
		t.Fatalf("mirrored = %q, want %q", mirrored, want)
	}
	if got := buf.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("buf.Lines() = %q, want %q", got, want)
	}

	SetMirror(nil)
	Print("msg 3\n")
	if len(mirrored) != 2 {
		t.Fatalf("expected mirror to stop after SetMirror(nil), got %q", mirrored)
	}
}

func TestSetPrintfCompatibilityAndNilSafety(t *testing.T) {
	orig := Default()
	t.Cleanup(func() {
		SetDefault(orig)
		SetMirror(nil)
		SetPrintf(nil)
	})

	buf := NewBuffer(16)
	SetDefault(buf)

	var captured []string
	SetPrintf(func(format string, v ...any) {
		captured = append(captured, fmt.Sprintf(format, v...))
	})

	Printf("via custom %d\n", 1)
	Print("via print\n")

	want := []string{"via custom 1\n", "via print\n"}
	if !reflect.DeepEqual(captured, want) {
		t.Fatalf("captured = %q, want %q", captured, want)
	}
	if buf.Len() != 0 {
		t.Fatalf("expected default buffer untouched while SetPrintf active, got %d", buf.Len())
	}

	// Clearing with nil must restore routing to Default() without panicking.
	SetPrintf(nil)
	Printf("back to default\n")
	if got := buf.Lines(); !reflect.DeepEqual(got, []string{"back to default\n"}) {
		t.Fatalf("got %q, want [\"back to default\\n\"]", got)
	}
}

func TestPackageLevelConcurrentAccess(t *testing.T) {
	orig := Default()
	t.Cleanup(func() {
		SetDefault(orig)
		SetMirror(nil)
		SetPrintf(nil)
	})

	var wg sync.WaitGroup
	for w := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 200 {
				Printf("worker %d iter %d\n", id, i)
				Print("plain\n")
			}
		}(w)
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := range 100 {
			if i%2 == 0 {
				SetDefault(NewBuffer(32))
				SetMirror(func(string) {})
			} else {
				SetDefault(nil)
				SetMirror(nil)
			}
			if i%5 == 0 {
				SetPrintf(func(string, ...any) {})
			} else {
				SetPrintf(nil)
			}
		}
	}()

	wg.Wait()
}
