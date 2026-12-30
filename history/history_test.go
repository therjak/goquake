// SPDX-License-Identifier: GPL-2.0-or-later

package history

import (
	"fmt"
	"testing"

	"goquake/filesystem"
)

func TestEmpty(t *testing.T) {
	h := History{}
	want := ""
	got := h.Current()
	if got != want {
		t.Errorf("empty Current() = %q, want %q", got, want)
	}
}

func TestEmptyUp(t *testing.T) {
	h := History{}
	h.Up()
	want := ""
	got := h.Current()
	if got != want {
		t.Errorf("empty after Up Current() = %q, want %q", got, want)
	}
}

func TestEmptyDown(t *testing.T) {
	h := History{}
	h.Down()
	want := ""
	got := h.Current()
	if got != want {
		t.Errorf("empty after Down Current() = %q, want %q", got, want)
	}
}

func TestAdd(t *testing.T) {
	h := History{}
	l0 := "line0"
	l1 := "line1"
	h.Add(l0)
	// expect the 'empty' head
	want := ""
	got := h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Up()
	want = l0
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Add(l1)
	h.Up()
	want = l1
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Up()
	want = l0
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Up()
	want = l0
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
}

func testHistory() *History {
	h := &History{}
	for i := range 10 {
		h.Add(fmt.Sprintf("line%d", i))
	}
	return h
}

func TestUpDown(t *testing.T) {
	h := testHistory()
	h.Up()
	want := "line9"
	got := h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Up()
	want = "line8"
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
	h.Down()
	want = "line9"
	got = h.Current()
	if got != want {
		t.Errorf("Current() = %q, want %q", got, want)
	}
}

func TestSaveKeepsNewest(t *testing.T) {
	filesystem.UseBaseDir(t.TempDir())

	h := &History{}
	total := maxHistory + 10
	for i := range total {
		h.Add(fmt.Sprintf("line%d", i))
	}
	if len(h.txt) != maxHistory {
		t.Fatalf("len(h.txt) = %d, want %d", len(h.txt), maxHistory)
	}
	if err := h.Save(); err != nil {
		t.Fatalf("Save() error = %v", err)
	}

	loaded := &History{}
	if err := loaded.Load(); err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if len(loaded.txt) != maxHistory {
		t.Fatalf("len(loaded.txt) = %d, want %d", len(loaded.txt), maxHistory)
	}
	loaded.Up()
	if got, want := loaded.Current(), fmt.Sprintf("line%d", total-1); got != want {
		t.Errorf("newest entry = %q, want %q", got, want)
	}
	for range maxHistory {
		loaded.Up()
	}
	if got, want := loaded.Current(), fmt.Sprintf("line%d", total-maxHistory); got != want {
		t.Errorf("oldest kept entry = %q, want %q", got, want)
	}
}

func TestAddIgnoresEmptyAndConsecutiveDuplicates(t *testing.T) {
	h := &History{}
	h.Add("")
	h.Add("   \t ")
	if len(h.txt) != 0 {
		t.Fatalf("len(h.txt) = %d, want 0", len(h.txt))
	}

	h.Add("map e1m1")
	h.Up()
	h.Add("")
	if got := h.Current(); got != "" {
		t.Errorf("Current() after Add empty = %q, want \"\"", got)
	}

	h.Up()
	h.Add("map e1m1")
	if len(h.txt) != 1 {
		t.Fatalf("len(h.txt) after duplicate = %d, want 1", len(h.txt))
	}
	if got := h.Current(); got != "" {
		t.Errorf("Current() after Add duplicate = %q, want \"\"", got)
	}

	h.Add("noclip")
	h.Add("map e1m1")
	if len(h.txt) != 3 {
		t.Fatalf("len(h.txt) after non-consecutive duplicate = %d, want 3", len(h.txt))
	}
}

func TestBottom(t *testing.T) {
	h := testHistory()
	h.Up()
	h.Up()
	if got := h.Current(); got != "line8" {
		t.Fatalf("Current() = %q, want %q", got, "line8")
	}
	h.Bottom()
	if got := h.Current(); got != "" {
		t.Errorf("Current() after Bottom() = %q, want \"\"", got)
	}
	h.Up()
	if got := h.Current(); got != "line9" {
		t.Errorf("Current() after Bottom() then Up() = %q, want %q", got, "line9")
	}
}
