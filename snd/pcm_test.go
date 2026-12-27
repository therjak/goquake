// SPDX-License-Identifier: GPL-2.0-or-later

package snd

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func buildWAV(numChans, bitsPerSample, bytesPerFrame uint16, sampleRate uint32, pcmData []byte) []byte {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	binary.Write(&buf, binary.LittleEndian, uint32(0)) // placeholder
	buf.WriteString("WAVE")

	// fmt chunk
	buf.WriteString("fmt ")
	binary.Write(&buf, binary.LittleEndian, uint32(16))
	binary.Write(&buf, binary.LittleEndian, uint16(1)) // PCM
	binary.Write(&buf, binary.LittleEndian, numChans)
	binary.Write(&buf, binary.LittleEndian, sampleRate)
	binary.Write(&buf, binary.LittleEndian, sampleRate*uint32(bytesPerFrame))
	binary.Write(&buf, binary.LittleEndian, bytesPerFrame)
	binary.Write(&buf, binary.LittleEndian, bitsPerSample)

	// data chunk
	buf.WriteString("data")
	binary.Write(&buf, binary.LittleEndian, uint32(len(pcmData)))
	buf.Write(pcmData)
	if len(pcmData)%2 != 0 {
		buf.WriteByte(0) // word alignment padding
	}

	b := buf.Bytes()
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	return b
}

func TestSoundStreamZeroAllocsAndSeek(t *testing.T) {
	// 16-bit mono: -32768, 0, 16384, -16384
	raw := make([]byte, 8)
	binary.LittleEndian.PutUint16(raw[0:2], 0x8000)
	binary.LittleEndian.PutUint16(raw[2:4], 0)
	binary.LittleEndian.PutUint16(raw[4:6], 16384)
	binary.LittleEndian.PutUint16(raw[6:8], 0xc000)

	wav := buildWAV(1, 16, 2, 11025, raw)
	pcm, err := parseWAV("test16.wav", bytes.NewReader(wav))
	if err != nil {
		t.Fatalf("parseWAV failed: %v", err)
	}
	s := newSound(pcm)
	if s.Len() != 4 {
		t.Fatalf("expected Len() == 4, got %d", s.Len())
	}

	buf := make([][2]float64, 4)
	n, ok := s.Stream(buf)
	if n != 4 || !ok {
		t.Fatalf("expected (4, true), got (%d, %v)", n, ok)
	}
	want := []float64{-1.0, 0.0, 0.5, -0.5}
	for i, w := range want {
		if math.Abs(buf[i][0]-w) > 1e-9 || buf[i][0] != buf[i][1] {
			t.Fatalf("sample %d: got %v, want %v", i, buf[i], w)
		}
	}

	// Verify Stream does not allocate.
	allocs := testing.AllocsPerRun(100, func() {
		_ = s.Seek(0)
		s.Stream(buf)
	})
	if allocs != 0 {
		t.Fatalf("expected 0 allocs in Stream, got %v", allocs)
	}
}

func TestSoundStreamTruncatedAndZeroBytesPerFrame(t *testing.T) {
	// Truncated: header says 100 bytes, actual slice only has 2 bytes.
	truncated := &pcmSound{
		numChans:      1,
		bytesPerFrame: 1,
		bitsPerSample: 8,
		data:          []byte{128, 128},
		dataSize:      100,
	}
	s := newSound(truncated)
	buf := make([][2]float64, 8)
	n, ok := s.Stream(buf)
	if n != 2 || !ok {
		t.Fatalf("expected (2, true), got (%d, %v)", n, ok)
	}
	// Must terminate cleanly instead of returning (0, true) forever.
	n, ok = s.Stream(buf)
	if n != 0 || ok {
		t.Fatalf("expected (0, false) after truncated data ends, got (%d, %v)", n, ok)
	}

	// Zero bytesPerFrame must not divide by zero.
	bad := newSound(&pcmSound{dataSize: 10, bytesPerFrame: 0})
	if bad.Len() != 0 || bad.Position() != 0 {
		t.Fatalf("expected 0 Len/Position for bytesPerFrame==0")
	}
	if n, ok := bad.Stream(buf); n != 0 || ok {
		t.Fatalf("expected (0, false) for bytesPerFrame==0, got (%d, %v)", n, ok)
	}
}

func TestParseWAVValidationAndOddDataChunk(t *testing.T) {
	t.Run("odd-sized data chunk excludes padding byte", func(t *testing.T) {
		wav := buildWAV(1, 8, 1, 11025, []byte{10, 20, 30})
		pcm, err := parseWAV("odd.wav", bytes.NewReader(wav))
		if err != nil {
			t.Fatalf("parseWAV failed: %v", err)
		}
		if len(pcm.data) != 3 || pcm.dataSize != 3 {
			t.Fatalf("expected 3 data bytes (no padding), got len=%d dataSize=%d", len(pcm.data), pcm.dataSize)
		}
	})

	t.Run("rejects zero bytesPerFrame", func(t *testing.T) {
		wav := buildWAV(1, 8, 0, 11025, []byte{128, 128})
		if _, err := parseWAV("bad_bpf.wav", bytes.NewReader(wav)); err == nil {
			t.Fatal("expected error for bytesPerFrame == 0")
		}
	})

	t.Run("rejects zero sampleRate", func(t *testing.T) {
		wav := buildWAV(1, 8, 1, 0, []byte{128, 128})
		if _, err := parseWAV("bad_sr.wav", bytes.NewReader(wav)); err == nil {
			t.Fatal("expected error for sampleRate == 0")
		}
	})
}
