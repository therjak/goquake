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

func TestFloorExact(t *testing.T) {
	v := floor(5)
	if v != 5 {
		t.Errorf("floor(5) = %v", v)
	}
}
func TestFloorClose(t *testing.T) {
	v := floor(4.999)
	if v != 4 {
		t.Errorf("floor(4.999) = %v", v)
	}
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
