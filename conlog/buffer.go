// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultMaxLines is the default maximum number of logical lines kept in a Buffer.
	DefaultMaxLines = 4096
)

type line struct {
	text string
	time time.Time
}

// Buffer is a thread-safe, bounded ring buffer of console log lines.
type Buffer struct {
	mu        sync.RWMutex
	lines     []line
	head      int
	maxLines  int
	version   atomic.Uint64
	talkSound atomic.Bool
	now       func() time.Time
}

// NewBuffer creates a new Buffer retaining at most maxLines logical lines.
// If maxLines <= 0, DefaultMaxLines is used.
func NewBuffer(maxLines int) *Buffer {
	if maxLines <= 0 {
		maxLines = DefaultMaxLines
	}
	return &Buffer{
		maxLines: maxLines,
		now:      time.Now,
	}
}

func (b *Buffer) currentTime() time.Time {
	if b.now != nil {
		return b.now()
	}
	return time.Now()
}

func (b *Buffer) limit() int {
	if b.maxLines <= 0 {
		return DefaultMaxLines
	}
	return b.maxLines
}

// at returns a pointer to the i-th logical line (0 is oldest).
// Caller must hold b.mu (read or write).
func (b *Buffer) at(i int) *line {
	return &b.lines[(b.head+i)%len(b.lines)]
}

// appendLine adds a single line to the ring buffer.
// Caller must hold b.mu (write).
func (b *Buffer) appendLine(l line) {
	max := b.limit()
	if len(b.lines) < max {
		b.lines = append(b.lines, l)
		return
	}
	b.lines[b.head] = l
	b.head = (b.head + 1) % max
}

// Printf formats according to a format specifier and appends to the buffer.
func (b *Buffer) Printf(format string, v ...any) {
	b.Print(fmt.Sprintf(format, v...))
}

// Write implements io.Writer by appending string(p) to the buffer.
func (b *Buffer) Write(p []byte) (int, error) {
	b.Print(string(p))
	return len(p), nil
}

// Print appends txt to the buffer, handling Quake's \x01 (talk sound + copper)
// and \x02 (copper) control prefixes and preserving newline-delimited logical lines.
func (b *Buffer) Print(txt string) {
	if len(txt) == 0 {
		return
	}

	switch txt[0] {
	case 1:
		b.talkSound.Store(true)
		fallthrough
	case 2:
		raw := []byte(txt[1:])
		for i := range raw {
			if raw[i] != '\n' {
				raw[i] |= 128
			}
		}
		txt = string(raw)
	}

	if len(txt) == 0 {
		return
	}

	parts := splitLinesKeepNewline(txt)

	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.currentTime()

	if len(b.lines) == 0 || strings.HasSuffix(b.at(len(b.lines)-1).text, "\n") {
		for _, p := range parts {
			b.appendLine(line{text: p, time: now})
		}
		b.version.Add(1)
		return
	}

	last := b.at(len(b.lines) - 1)
	last.text += parts[0]
	for _, p := range parts[1:] {
		b.appendLine(line{text: p, time: now})
	}
	b.version.Add(1)
}

func splitLinesKeepNewline(txt string) []string {
	var parts []string
	for {
		idx := strings.IndexByte(txt, '\n')
		if idx < 0 {
			break
		}
		parts = append(parts, txt[:idx+1])
		txt = txt[idx+1:]
	}
	if len(txt) > 0 {
		parts = append(parts, txt)
	}
	return parts
}

// ConsumeTalkSound reports whether a \x01 talk-sound message was received
// since the last call and resets the flag.
func (b *Buffer) ConsumeTalkSound() bool {
	return b.talkSound.Swap(false)
}

// Len returns the number of logical lines currently stored in the buffer.
func (b *Buffer) Len() int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.lines)
}

// Clear removes all stored lines and clears pending notifications.
func (b *Buffer) Clear() {
	b.mu.Lock()
	defer b.mu.Unlock()
	clear(b.lines)
	b.lines = b.lines[:0]
	b.head = 0
	b.version.Add(1)
}

// Version returns a monotonically increasing counter that changes whenever
// the buffer's lines are modified (by Print/Printf/Write or Clear).
func (b *Buffer) Version() uint64 {
	return b.version.Load()
}

// ClearNotify marks all currently stored lines as already notified so they
// will not be returned by NotifyLines.
func (b *Buffer) ClearNotify() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := range slices.Backward(b.lines) {
		l := b.at(i)
		if l.time.IsZero() {
			break
		}
		l.time = time.Time{}
	}
}

// Lines returns a copy of all stored lines in chronological order (oldest first).
func (b *Buffer) Lines() []string {
	lines, _ := b.LinesWithVersion()
	return lines
}

// LinesWithVersion atomically returns a copy of all stored lines (oldest first)
// along with the buffer's current modification version.
func (b *Buffer) LinesWithVersion() ([]string, uint64) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	ver := b.version.Load()
	n := len(b.lines)
	if n == 0 {
		return nil, ver
	}
	out := make([]string, n)
	for i := range n {
		out[i] = b.at(i).text
	}
	return out, ver
}

// Tail returns up to count lines ending at (Len() - offsetFromEnd), in
// chronological order (oldest first).
// If offsetFromEnd < 0, it is treated as 0.
// If offsetFromEnd >= Len() or count <= 0, it returns nil.
func (b *Buffer) Tail(offsetFromEnd, count int) []string {
	if count <= 0 {
		return nil
	}
	if offsetFromEnd < 0 {
		offsetFromEnd = 0
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	n := len(b.lines)
	end := n - offsetFromEnd
	if end <= 0 {
		return nil
	}
	start := max(0, end-count)
	out := make([]string, end-start)
	for i := start; i < end; i++ {
		out[i-start] = b.at(i).text
	}
	return out
}

// NotifyLines returns up to maxLines of the most recent lines that are newer
// than maxAge, in chronological order (oldest first).
func (b *Buffer) NotifyLines(maxLines int, maxAge time.Duration) []string {
	if maxLines <= 0 || maxAge <= 0 {
		return nil
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	now := b.currentTime()

	n := len(b.lines)
	limit := min(n, maxLines)
	matched := 0
	for i := range limit {
		t := b.at(n - 1 - i).time
		if t.IsZero() || now.Sub(t) >= maxAge {
			break
		}
		matched++
	}
	if matched == 0 {
		return nil
	}

	out := make([]string, matched)
	start := n - matched
	for i := range matched {
		out[i] = b.at(start + i).text
	}
	return out
}

// Dump returns the full buffer contents as plain 7-bit ASCII bytes
// (stripping the copper-color high bit), suitable for writing condump.txt.
func (b *Buffer) Dump() []byte {
	b.mu.RLock()
	n := len(b.lines)
	totalLen := 0
	for i := range n {
		totalLen += len(b.at(i).text)
	}
	out := make([]byte, 0, totalLen)
	for i := range n {
		out = append(out, b.at(i).text...)
	}
	b.mu.RUnlock()

	for i := range out {
		out[i] &= 0x7f
	}
	return out
}
