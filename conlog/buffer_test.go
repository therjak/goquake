// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import (
	"fmt"
	"reflect"
	"sync"
	"testing"
	"time"
)

func TestBufferPrintEmpty(t *testing.T) {
	b := NewBuffer(16)
	b.Print("")
	if b.Len() != 0 {
		t.Fatalf("expected 0 lines, got %d", b.Len())
	}
	if b.Lines() != nil {
		t.Fatalf("expected nil lines, got %v", b.Lines())
	}
}

func TestBufferPrintAppendLines(t *testing.T) {
	b := NewBuffer(16)

	b.Print("hello")
	want := []string{"hello"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	b.Print(" world")
	want = []string{"hello world"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	b.Print("!\n")
	want = []string{"hello world!\n"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	b.Print("new line")
	want = []string{"hello world!\n", "new line"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	b.Print("\nsecond line\nthird line")
	want = []string{"hello world!\n", "new line\n", "second line\n", "third line"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBufferPrintfAndWrite(t *testing.T) {
	b := NewBuffer(16)
	b.Printf("hello %s %d\n", "world", 42)
	n, err := b.Write([]byte("via writer\n"))
	if err != nil || n != len("via writer\n") {
		t.Fatalf("Write returned (%d, %v)", n, err)
	}
	want := []string{"hello world 42\n", "via writer\n"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBufferSpecialChars(t *testing.T) {
	b := NewBuffer(16)

	if b.ConsumeTalkSound() {
		t.Fatalf("expected talkSound to be false initially")
	}

	// \x01 sets talkSound and high-bit masks characters except '\n'
	b.Print("\x01abc\n")
	if !b.ConsumeTalkSound() {
		t.Fatalf("expected talkSound to be true after \\x01")
	}
	if b.ConsumeTalkSound() {
		t.Fatalf("expected talkSound to reset after ConsumeTalkSound")
	}
	want1 := string([]byte{'a' | 128, 'b' | 128, 'c' | 128, '\n'})
	if got := b.Lines(); len(got) != 1 || got[0] != want1 {
		t.Fatalf("got %q, want [%q]", got, want1)
	}

	b.Clear()

	// \x02 masks characters without setting talkSound
	b.Print("\x02def\n")
	if b.ConsumeTalkSound() {
		t.Fatalf("expected talkSound to remain false after \\x02")
	}
	want2 := string([]byte{'d' | 128, 'e' | 128, 'f' | 128, '\n'})
	if got := b.Lines(); len(got) != 1 || got[0] != want2 {
		t.Fatalf("got %q, want [%q]", got, want2)
	}

	// Bare control byte with no payload
	b.Clear()
	b.Print("\x01")
	if !b.ConsumeTalkSound() {
		t.Fatalf("expected talkSound for bare \\x01")
	}
	if b.Len() != 0 {
		t.Fatalf("expected 0 lines for bare \\x01, got %d", b.Len())
	}
}

func TestBufferRingWrapAround(t *testing.T) {
	b := NewBuffer(3)
	for i := range 5 {
		b.Printf("line %d\n", i)
	}
	if b.Len() != 3 {
		t.Fatalf("expected Len=3, got %d", b.Len())
	}
	want := []string{"line 2\n", "line 3\n", "line 4\n"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Continuation onto wrapped last line without trailing newline
	b.Print("partial")
	b.Print(" end\n")
	want = []string{"line 3\n", "line 4\n", "partial end\n"}
	if got := b.Lines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestBufferTail(t *testing.T) {
	b := NewBuffer(5)
	for i := range 7 {
		b.Printf("l%d\n", i)
	}
	// Buffer now contains: l2, l3, l4, l5, l6

	tests := []struct {
		name   string
		offset int
		count  int
		want   []string
	}{
		{"last 3", 0, 3, []string{"l4\n", "l5\n", "l6\n"}},
		{"more than available", 0, 10, []string{"l2\n", "l3\n", "l4\n", "l5\n", "l6\n"}},
		{"scrolled back", 2, 2, []string{"l3\n", "l4\n"}},
		{"scrolled near start", 3, 5, []string{"l2\n", "l3\n"}},
		{"scrolled past start", 5, 3, nil},
		{"zero count", 0, 0, nil},
		{"negative offset clamped", -2, 2, []string{"l5\n", "l6\n"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := b.Tail(tc.offset, tc.count)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Tail(%d, %d) = %q, want %q", tc.offset, tc.count, got, tc.want)
			}
		})
	}
}

func TestBufferNotifyLinesAndClear(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	b := NewBuffer(16)
	b.now = func() time.Time { return now }

	b.Print("one\n")
	now = now.Add(2 * time.Second)
	b.Print("two\n")
	now = now.Add(2 * time.Second)
	b.Print("three\n")

	// At t=4s, with maxAge=3s: "two" (age 2s) and "three" (age 0s) match; "one" (age 4s) expired.
	want := []string{"two\n", "three\n"}
	if got := b.NotifyLines(4, 3*time.Second); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Respect maxLines limit
	want = []string{"three\n"}
	if got := b.NotifyLines(1, 3*time.Second); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	// ClearNotify hides previous lines even at the exact same timestamp
	b.ClearNotify()
	if got := b.NotifyLines(4, 3*time.Second); got != nil {
		t.Fatalf("expected nil after ClearNotify, got %q", got)
	}

	// New line at same timestamp is shown
	b.Print("four\n")
	want = []string{"four\n"}
	if got := b.NotifyLines(4, 3*time.Second); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q, want %q", got, want)
	}

	// Clear removes lines and notifications cleanly (no out-of-bounds)
	b.Clear()
	if b.Len() != 0 {
		t.Fatalf("expected Len=0 after Clear, got %d", b.Len())
	}
	if got := b.NotifyLines(4, 3*time.Second); got != nil {
		t.Fatalf("expected nil after Clear, got %q", got)
	}
}

func TestBufferDump(t *testing.T) {
	b := NewBuffer(16)
	b.Print("normal\n")
	b.Print("\x02copper\n")

	got := string(b.Dump())
	want := "normal\ncopper\n"
	if got != want {
		t.Fatalf("Dump() = %q, want %q", got, want)
	}
}

func TestBufferVersion(t *testing.T) {
	b := NewBuffer(16)
	v0 := b.Version()

	b.Print("")
	if b.Version() != v0 {
		t.Fatalf("empty Print should not change version")
	}

	b.Print("hello")
	v1 := b.Version()
	if v1 <= v0 {
		t.Fatalf("expected version to increase after Print: v0=%d v1=%d", v0, v1)
	}

	lines, vSnap := b.LinesWithVersion()
	if vSnap != v1 || !reflect.DeepEqual(lines, []string{"hello"}) {
		t.Fatalf("LinesWithVersion() = (%q, %d), want ([hello], %d)", lines, vSnap, v1)
	}

	b.Clear()
	v2 := b.Version()
	if v2 <= v1 {
		t.Fatalf("expected version to increase after Clear: v1=%d v2=%d", v1, v2)
	}
}

func TestBufferConcurrentAccess(t *testing.T) {
	b := NewBuffer(64)

	var wg sync.WaitGroup
	// Concurrent writers
	for w := range 4 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := range 200 {
				if i%10 == 0 {
					b.Printf("\x01worker %d msg %d\n", id, i)
				} else {
					b.Printf("worker %d msg %d\n", id, i)
				}
			}
		}(w)
	}

	// Concurrent readers and control ops
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 200 {
				_ = b.Len()
				_ = b.Tail(0, 20)
				_ = b.NotifyLines(4, 3*time.Second)
				_ = b.ConsumeTalkSound()
				if i%50 == 0 {
					_ = b.Dump()
					b.ClearNotify()
				}
				if i%100 == 0 {
					b.Clear()
				}
			}
		}()
	}

	wg.Wait()

	// Buffer must remain in a valid state after concurrent stress
	b.Print("final\n")
	tail := b.Tail(0, 1)
	if len(tail) != 1 || tail[0] != "final\n" {
		t.Fatalf("expected final line, got %q (len=%d)", tail, b.Len())
	}
	_ = fmt.Sprint(b.Lines())
}
