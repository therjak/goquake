// SPDX-License-Identifier: GPL-2.0-or-later

package spr

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
	"testing/iotest"

	qm "goquake/model"
)

var m qm.Model = &Model{}

func TestRawFrameInterval(t *testing.T) {
	f0 := &Frame{interval: 0.5}
	f1 := &Frame{interval: 1.5}
	f2 := &Frame{interval: 2.0}
	rf := &RawFrame{Frames: []*Frame{f0, f1, f2}}

	tests := []struct {
		t    float32
		want *Frame
	}{
		{0.0, f0},
		{0.49, f0},
		{0.5, f1},
		{1.49, f1},
		{1.5, f2},
		{2.0, f0},   // exact wrap
		{2.75, f1},  // wrapped > fullInterval
		{-0.25, f2}, // negative t wraps into [1.5, 2.0)
		{-1.75, f0}, // negative t wraps into [0.0, 0.5)
	}

	for _, tc := range tests {
		got := rf.Frame(tc.t)
		if got != tc.want {
			t.Errorf("Frame(%v) = %v, want %v", tc.t, got, tc.want)
		}
	}

	t.Run("empty frames", func(t *testing.T) {
		empty := &RawFrame{}
		if got := empty.Frame(1.0); got != nil {
			t.Errorf("empty.Frame(1.0) = %v, want nil", got)
		}
	})

	t.Run("non-positive fullInterval", func(t *testing.T) {
		a := &Frame{interval: 0}
		b := &Frame{interval: 0}
		zero := &RawFrame{Frames: []*Frame{a, b}}
		if got := zero.Frame(1.0); got != a {
			t.Errorf("zero.Frame(1.0) = %v, want first frame", got)
		}

		c := &Frame{interval: -1}
		d := &Frame{interval: -2}
		neg := &RawFrame{Frames: []*Frame{c, d}}
		if got := neg.Frame(1.0); got != c {
			t.Errorf("neg.Frame(1.0) = %v, want first frame", got)
		}
	})
}

func TestReadFrameShortReads(t *testing.T) {
	var buf bytes.Buffer
	f := frame{
		Origin: [2]int32{-2, 3},
		Width:  4,
		Height: 3,
	}
	if err := binary.Write(&buf, binary.LittleEndian, f); err != nil {
		t.Fatalf("binary.Write: %v", err)
	}
	pixels := make([]byte, f.Width*f.Height)
	for i := range pixels {
		pixels[i] = byte(i)
	}
	buf.Write(pixels)

	got, err := readFrame(iotest.OneByteReader(&buf), "test.spr", 0)
	if err != nil {
		t.Fatalf("readFrame with OneByteReader failed: %v", err)
	}
	if got.Texture == nil {
		t.Fatal("expected non-nil Texture")
	}
	if got.Texture.Width != f.Width || got.Texture.Height != f.Height {
		t.Errorf("got dimensions %dx%d, want %dx%d", got.Texture.Width, got.Texture.Height, f.Width, f.Height)
	}
}

func TestReadFrameTruncatedData(t *testing.T) {
	var buf bytes.Buffer
	f := frame{
		Origin: [2]int32{0, 0},
		Width:  4,
		Height: 3,
	}
	if err := binary.Write(&buf, binary.LittleEndian, f); err != nil {
		t.Fatalf("binary.Write: %v", err)
	}
	buf.Write([]byte{1, 2, 3})

	_, err := readFrame(&buf, "test.spr", 0)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("got err %v, want %v", err, io.ErrUnexpectedEOF)
	}
}

func TestReadFrameInvalidDimensions(t *testing.T) {
	tests := []struct {
		name   string
		width  int32
		height int32
	}{
		{"zero width", 0, 4},
		{"zero height", 4, 0},
		{"negative width", -4, 4},
		{"negative height", 4, -4},
		{"both negative", -4, -4},
		{"int32 overflow", 65536, 65536},
		{"exceeds max", maxSpriteDimension + 1, 4},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			f := frame{
				Origin: [2]int32{0, 0},
				Width:  tc.width,
				Height: tc.height,
			}
			if err := binary.Write(&buf, binary.LittleEndian, f); err != nil {
				t.Fatalf("binary.Write: %v", err)
			}
			if _, err := readFrame(&buf, "test.spr", 0); err == nil {
				t.Errorf("expected error for dimensions %dx%d, got nil", tc.width, tc.height)
			}
		})
	}
}

func TestLoadValidation(t *testing.T) {
	validHeader := func() header {
		return header{
			Name:       [4]byte{'I', 'D', 'S', 'P'},
			Version:    spriteVersion,
			Typ:        int32(SPR_VP_PARALLEL),
			MaxWidth:   4,
			MaxHeight:  4,
			FrameCount: 1,
			SyncType:   ST_SYNC,
		}
	}

	t.Run("valid sprite", func(t *testing.T) {
		var buf bytes.Buffer
		h := validHeader()
		_ = binary.Write(&buf, binary.LittleEndian, h)
		_ = binary.Write(&buf, binary.LittleEndian, SPR_SINGLE)
		_ = binary.Write(&buf, binary.LittleEndian, frame{Width: 4, Height: 4})
		buf.Write(make([]byte, 16))

		mod, err := load("valid.spr", &buf)
		if err != nil {
			t.Fatalf("load failed: %v", err)
		}
		if len(mod.Data.Frames) != 1 {
			t.Errorf("got %d frames, want 1", len(mod.Data.Frames))
		}
	})

	invalidCases := []struct {
		name   string
		mutate func(*header)
	}{
		{"zero max width", func(h *header) { h.MaxWidth = 0 }},
		{"negative max width", func(h *header) { h.MaxWidth = -8 }},
		{"zero max height", func(h *header) { h.MaxHeight = 0 }},
		{"negative max height", func(h *header) { h.MaxHeight = -8 }},
		{"oversized max width", func(h *header) { h.MaxWidth = maxSpriteDimension + 1 }},
		{"negative sprite type", func(h *header) { h.Typ = -1 }},
		{"unknown sprite type", func(h *header) { h.Typ = 99 }},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			h := validHeader()
			tc.mutate(&h)
			_ = binary.Write(&buf, binary.LittleEndian, h)

			if _, err := load("bad.spr", &buf); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
