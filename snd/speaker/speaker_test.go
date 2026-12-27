// SPDX-License-Identifier: GPL-2.0-or-later

package speaker

import (
	"encoding/binary"
	"math"
	"testing"
)

type sliceStreamer struct {
	samples [][2]float64
	pos     int
}

func (s *sliceStreamer) Stream(out [][2]float64) (int, bool) {
	if s.pos >= len(s.samples) {
		return 0, false
	}
	n := copy(out, s.samples[s.pos:])
	s.pos += n
	return n, true
}

func (s *sliceStreamer) Err() error { return nil }

func TestSampleReaderSanitizesNaNAndClamps(t *testing.T) {
	sr := newReaderFromStreamer(&sliceStreamer{
		samples: [][2]float64{
			{math.NaN(), math.NaN()},
			{-2.0, 2.0},
			{math.Inf(-1), math.Inf(1)},
		},
	})
	buf := make([]byte, 3*bytesPerSample)
	n, err := sr.Read(buf)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n != len(buf) {
		t.Fatalf("expected %d bytes, got %d", len(buf), n)
	}

	got := func(frame, ch int) int16 {
		off := frame*bytesPerSample + ch*bitDepthInBytes
		return int16(binary.LittleEndian.Uint16(buf[off : off+2]))
	}
	if got(0, 0) != 0 || got(0, 1) != 0 {
		t.Fatalf("expected NaN samples to become (0, 0), got (%d, %d)", got(0, 0), got(0, 1))
	}
	if got(1, 0) != -32767 || got(1, 1) != 32767 {
		t.Fatalf("expected out-of-range samples to clamp to (-32767, 32767), got (%d, %d)", got(1, 0), got(1, 1))
	}
	if got(2, 0) != -32767 || got(2, 1) != 32767 {
		t.Fatalf("expected +/-Inf samples to clamp to (-32767, 32767), got (%d, %d)", got(2, 0), got(2, 1))
	}
}

func TestUninitializedNoPanic(t *testing.T) {
	if context != nil || player != nil {
		t.Skip("speaker already initialized")
	}

	if v := Volume(); v != 0 {
		t.Fatalf("expected Volume() == 0 when uninitialized, got %v", v)
	}
	SetVolume(0.5)
	if err := Suspend(); err != nil {
		t.Fatalf("Suspend() returned unexpected error: %v", err)
	}
	if err := Resume(); err != nil {
		t.Fatalf("Resume() returned unexpected error: %v", err)
	}
	Clear()
	Close()
}
