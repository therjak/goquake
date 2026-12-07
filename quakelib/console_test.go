// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"reflect"
	"testing"
	"time"

	"goquake/conlog"
)

func TestConsolePrintNotInitialized(t *testing.T) {
	c := &qconsole{
		buf:         conlog.NewBuffer(16),
		initialized: false,
	}
	c.Print("hello")
	if c.buf.Len() != 0 {
		t.Errorf("Print on uninitialized console should not print anything, got: %v", c.buf.Lines())
	}
}

func TestConsolePrintf(t *testing.T) {
	c := &qconsole{
		buf:         conlog.NewBuffer(16),
		initialized: true,
	}
	c.Printf("hello %s %d", "world", 42)
	expected := []string{"hello world 42"}
	if got := c.buf.Lines(); !reflect.DeepEqual(got, expected) {
		t.Errorf("expected %v, got %v", expected, got)
	}
}

func TestConsoleClear(t *testing.T) {
	buf := conlog.NewBuffer(16)
	buf.Print("a\nb\n")
	c := &qconsole{
		buf:         buf,
		initialized: true,
		backScroll:  5,
	}
	c.Clear()
	if c.buf.Len() != 0 || c.backScroll != 0 {
		t.Errorf("Clear failed, got lines=%v, backScroll=%v", c.buf.Lines(), c.backScroll)
	}
	if notify := c.buf.NotifyLines(4, 3*time.Second); notify != nil {
		t.Errorf("Clear should also clear notify lines, got %v", notify)
	}
}

func TestConsoleCenterPrintHelper(t *testing.T) {
	c := &qconsole{
		buf:         conlog.NewBuffer(16),
		initialized: true,
		lineWidth:   40,
	}

	// 1. Text length less than width (40)
	// "hello" length is 5 -> wl = (40 - 5) / 2 = 17 spaces.
	c.centerPrint("hello")
	expected := []string{"                 hello\n"}
	if got := c.buf.Lines(); !reflect.DeepEqual(got, expected) {
		t.Errorf("expected %q, got %q", expected, got)
	}

	c.Clear()

	// 2. Multi-line text separated by '\n'
	c.centerPrint("abc\ndef")
	expected2 := []string{"                  abc\n", "                  def\n"}
	if got := c.buf.Lines(); !reflect.DeepEqual(got, expected2) {
		t.Errorf("expected %q, got %q", expected2, got)
	}

	c.Clear()

	// 3. Mix of line >= width and short line: long line must print only that line, not whole txt
	longLine := "0123456789012345678901234567890123456789" // len 40 == w
	c.centerPrint(longLine + "\nhi")
	expected3 := []string{longLine + "\n", "                   hi\n"}
	if got := c.buf.Lines(); !reflect.DeepEqual(got, expected3) {
		t.Errorf("expected %q, got %q", expected3, got)
	}
}

func TestConsolePrintBarNarrow(t *testing.T) {
	c := &qconsole{
		buf:         conlog.NewBuffer(16),
		initialized: true,
		lineWidth:   6,
	}
	c.printBar()
	expected := []string{"\x1d\x1e\x1e\x1e\x1e\x1f\n"}
	if got := c.buf.Lines(); !reflect.DeepEqual(got, expected) {
		t.Errorf("expected %q, got %q", expected, got)
	}
}

func TestConsoleCenterPrint(t *testing.T) {
	c := &qconsole{
		buf:         conlog.NewBuffer(16),
		initialized: true,
		lineWidth:   40, // match quakeBar length
	}

	c.CenterPrint("hello")

	lines := c.buf.Lines()
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d: %q", len(lines), lines)
	}
	if lines[0] != quakeBar {
		t.Errorf("expected first line to be quakeBar, got %q", lines[0])
	}
	expectedCenter := "                 hello\n"
	if lines[1] != expectedCenter {
		t.Errorf("expected second line to be %q, got %q", expectedCenter, lines[1])
	}
	if lines[2] != quakeBar {
		t.Errorf("expected third line to be quakeBar, got %q", lines[2])
	}
	// CenterPrint clears notify lines so the text is not shown twice.
	if notify := c.buf.NotifyLines(4, 3*time.Second); notify != nil {
		t.Errorf("expected no notify lines after CenterPrint, got %q", notify)
	}

	// Duplicate CenterPrint with identical text should be ignored.
	c.CenterPrint("hello")
	if c.buf.Len() != 3 {
		t.Errorf("expected duplicate CenterPrint to be ignored, got %d lines", c.buf.Len())
	}
}

func TestWrapLines(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		width int
		want  []string
	}{
		{
			name:  "empty input",
			lines: nil,
			width: 10,
			want:  []string{},
		},
		{
			name:  "short lines and blank line",
			lines: []string{"abc\n", "\n", "def"},
			width: 10,
			want:  []string{"abc", "", "def"},
		},
		{
			name:  "exact width no extra empty line",
			lines: []string{"12345\n", "1234567890\n"},
			width: 5,
			want:  []string{"12345", "12345", "67890"},
		},
		{
			name:  "long line wraps into chunks",
			lines: []string{"abcdefghijkl\n"},
			width: 5,
			want:  []string{"abcde", "fghij", "kl"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := wrapLines(tc.lines, tc.width)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("wrapLines(%q, %d) = %q, want %q", tc.lines, tc.width, got, tc.want)
			}
		})
	}
}

func TestConsoleReflowOnResize(t *testing.T) {
	c := &qconsole{
		buf:          conlog.NewBuffer(16),
		initialized:  true,
		width:        80, // (80/8)-2 = 8 chars
		lineWidth:    8,
		visibleLines: 32, // 4 rows
	}

	c.Print("1234567890ab\n") // 12 chars -> 2 lines at width 8
	got := c.ensureWrapped()
	want := []string{"12345678", "90ab"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("at width 8: got %q, want %q", got, want)
	}

	// Narrow to 4 chars: (48/8)-2 = 4 -> 3 wrapped lines
	c.width = 48
	c.backScroll = 1
	c.CheckResize()
	if c.lineWidth != 4 {
		t.Fatalf("expected lineWidth=4, got %d", c.lineWidth)
	}
	if c.backScroll != 0 {
		t.Fatalf("expected backScroll reset to 0 on resize, got %d", c.backScroll)
	}
	got = c.ensureWrapped()
	want = []string{"1234", "5678", "90ab"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("at width 4: got %q, want %q", got, want)
	}
	if maxScroll := c.maxBackScroll(); maxScroll != 1 {
		// 3 wrapped lines - (32/8) + 2 = 3 - 4 + 2 = 1
		t.Fatalf("maxBackScroll() = %d, want 1", maxScroll)
	}

	// Widen to 16 chars: (144/8)-2 = 16 -> reflows back to 1 line
	c.width = 144
	c.CheckResize()
	got = c.ensureWrapped()
	want = []string{"1234567890ab"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("at width 16: got %q, want %q", got, want)
	}

	// Appending more text invalidates the cache automatically
	c.Print("next\n")
	got = c.ensureWrapped()
	want = []string{"1234567890ab", "next"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("after append: got %q, want %q", got, want)
	}

	// Clearing invalidates the cache automatically
	c.Clear()
	if got := c.ensureWrapped(); len(got) != 0 {
		t.Fatalf("after Clear: expected empty wrapped lines, got %q", got)
	}
}
