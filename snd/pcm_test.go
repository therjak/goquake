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

	// Unsupported format combination must return (0, false) without advancing.
	unsupported := newSound(&pcmSound{
		numChans:      4,
		bytesPerFrame: 8,
		bitsPerSample: 16,
		data:          make([]byte, 16),
		dataSize:      16,
	})
	if n, ok := unsupported.Stream(buf); n != 0 || ok {
		t.Fatalf("expected (0, false) for unsupported format, got (%d, %v)", n, ok)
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

	t.Run("ignores trailing junk bytes at EOF", func(t *testing.T) {
		wav := buildWAV(1, 8, 1, 11025, []byte{10, 20, 30, 40})
		wav = append(wav, 0x00, 0x01, 0x02) // 3 trailing bytes (< 8 byte chunk header)
		pcm, err := parseWAV("trailing.wav", bytes.NewReader(wav))
		if err != nil {
			t.Fatalf("parseWAV failed with trailing bytes: %v", err)
		}
		if len(pcm.data) != 4 {
			t.Fatalf("expected 4 data bytes, got %d", len(pcm.data))
		}
	})

	t.Run("ignores trailing non-RIFF data after RIFF size", func(t *testing.T) {
		wav := buildWAV(1, 8, 1, 11025, []byte{10, 20, 30, 40})
		// Append a 128-byte ID3v1-like trailer after the RIFF chunk.
		trailer := make([]byte, 128)
		copy(trailer, "TAGTitle")
		wav = append(wav, trailer...)
		pcm, err := parseWAV("id3_trailer.wav", bytes.NewReader(wav))
		if err != nil {
			t.Fatalf("parseWAV failed with trailing non-RIFF data: %v", err)
		}
		if len(pcm.data) != 4 {
			t.Fatalf("expected 4 data bytes, got %d", len(pcm.data))
		}
	})

	t.Run("rejects missing data chunk", func(t *testing.T) {
		var buf bytes.Buffer
		buf.WriteString("RIFF")
		binary.Write(&buf, binary.LittleEndian, uint32(28))
		buf.WriteString("WAVE")
		buf.WriteString("fmt ")
		binary.Write(&buf, binary.LittleEndian, uint32(16))
		binary.Write(&buf, binary.LittleEndian, uint16(1))
		binary.Write(&buf, binary.LittleEndian, uint16(1))
		binary.Write(&buf, binary.LittleEndian, uint32(11025))
		binary.Write(&buf, binary.LittleEndian, uint32(11025))
		binary.Write(&buf, binary.LittleEndian, uint16(1))
		binary.Write(&buf, binary.LittleEndian, uint16(8))

		if _, err := parseWAV("nodata.wav", bytes.NewReader(buf.Bytes())); err == nil {
			t.Fatal("expected error for missing data chunk")
		}
	})

	t.Run("rejects chunk size exceeding file size", func(t *testing.T) {
		wav := buildWAV(1, 8, 1, 11025, []byte{10, 20, 30, 40})
		// Corrupt the data chunk size to be larger than the file.
		dataSizeOffset := 12 + 8 + 16 + 4
		binary.LittleEndian.PutUint32(wav[dataSizeOffset:dataSizeOffset+4], 999999)
		if _, err := parseWAV("oversized.wav", bytes.NewReader(wav)); err == nil {
			t.Fatal("expected error for chunk size exceeding file size")
		}
	})

	t.Run("finds ltxt mark after preceding labl subchunk in LIST adtl", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(buildWAV(1, 8, 1, 11025, []byte{1, 2, 3, 4, 5, 6, 7, 8}))

		// Append cue chunk with 1 cue point at sample offset 2.
		buf.WriteString("cue ")
		binary.Write(&buf, binary.LittleEndian, uint32(4+24))
		binary.Write(&buf, binary.LittleEndian, uint32(1)) // numCuePoints
		binary.Write(&buf, binary.LittleEndian, uint32(1)) // ID
		binary.Write(&buf, binary.LittleEndian, uint32(2)) // Pos
		buf.WriteString("data")                            // DataChunkID
		binary.Write(&buf, binary.LittleEndian, uint32(0)) // ChunkStart
		binary.Write(&buf, binary.LittleEndian, uint32(0)) // BlockStart
		binary.Write(&buf, binary.LittleEndian, uint32(2)) // SampleOffset

		// Append unknown JUNK chunk between cue and LIST.
		buf.WriteString("JUNK")
		binary.Write(&buf, binary.LittleEndian, uint32(2))
		buf.Write([]byte{0, 0})

		// Append LIST/adtl with odd-sized labl subchunk followed by ltxt mark.
		var adtl bytes.Buffer
		adtl.WriteString("adtl")
		adtl.WriteString("labl")
		binary.Write(&adtl, binary.LittleEndian, uint32(5)) // odd size: 4-byte ID + 1-byte label
		binary.Write(&adtl, binary.LittleEndian, uint32(1))
		adtl.WriteByte('a')
		adtl.WriteByte(0) // word alignment padding

		adtl.WriteString("ltxt")
		binary.Write(&adtl, binary.LittleEndian, uint32(12))
		binary.Write(&adtl, binary.LittleEndian, uint32(1)) // CuePointID
		binary.Write(&adtl, binary.LittleEndian, uint32(5)) // SampleLength
		adtl.WriteString("mark")                            // PurposeID

		buf.WriteString("LIST")
		binary.Write(&buf, binary.LittleEndian, uint32(adtl.Len()))
		buf.Write(adtl.Bytes())

		b := buf.Bytes()
		binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))

		pcm, err := parseWAV("adtl.wav", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("parseWAV failed: %v", err)
		}
		if pcm.loopStart != 2 || pcm.loopSamples != 5 {
			t.Fatalf("expected loopStart=2 loopSamples=5, got loopStart=%d loopSamples=%d", pcm.loopStart, pcm.loopSamples)
		}
	})

	t.Run("ignores short or empty LIST chunk", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(buildWAV(1, 8, 1, 11025, []byte{10, 20, 30, 40}))

		// Append empty LIST chunk (size 0) and short LIST chunk (size 2).
		buf.WriteString("LIST")
		binary.Write(&buf, binary.LittleEndian, uint32(0))
		buf.WriteString("LIST")
		binary.Write(&buf, binary.LittleEndian, uint32(2))
		buf.Write([]byte{0x01, 0x02})

		b := buf.Bytes()
		binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))

		pcm, err := parseWAV("short_list.wav", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("parseWAV failed with short LIST chunk: %v", err)
		}
		if len(pcm.data) != 4 {
			t.Fatalf("expected 4 data bytes, got %d", len(pcm.data))
		}
	})

	t.Run("matches ltxt mark to cue point by ID across multiple cues and LIST before cue", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(buildWAV(1, 8, 1, 11025, []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10}))

		// Place LIST/adtl before cue chunk, with an unmatched mark followed by a mark for cue ID 20.
		var adtl bytes.Buffer
		adtl.WriteString("adtl")
		adtl.WriteString("ltxt")
		binary.Write(&adtl, binary.LittleEndian, uint32(12))
		binary.Write(&adtl, binary.LittleEndian, uint32(99)) // unmatched CuePointID
		binary.Write(&adtl, binary.LittleEndian, uint32(2))
		adtl.WriteString("mark")
		adtl.WriteString("ltxt")
		binary.Write(&adtl, binary.LittleEndian, uint32(12))
		binary.Write(&adtl, binary.LittleEndian, uint32(20)) // matches second cue point
		binary.Write(&adtl, binary.LittleEndian, uint32(4))
		adtl.WriteString("mark")

		buf.WriteString("LIST")
		binary.Write(&buf, binary.LittleEndian, uint32(adtl.Len()))
		buf.Write(adtl.Bytes())

		// Append cue chunk with 2 cue points: ID 10 at offset 1, ID 20 at offset 4.
		buf.WriteString("cue ")
		binary.Write(&buf, binary.LittleEndian, uint32(4+2*24))
		binary.Write(&buf, binary.LittleEndian, uint32(2))
		for _, cp := range []struct{ id, off uint32 }{{10, 1}, {20, 4}} {
			binary.Write(&buf, binary.LittleEndian, cp.id)
			binary.Write(&buf, binary.LittleEndian, cp.off)
			buf.WriteString("data")
			binary.Write(&buf, binary.LittleEndian, uint32(0))
			binary.Write(&buf, binary.LittleEndian, uint32(0))
			binary.Write(&buf, binary.LittleEndian, cp.off)
		}

		b := buf.Bytes()
		binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))

		pcm, err := parseWAV("multicue.wav", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("parseWAV failed: %v", err)
		}
		if pcm.loopStart != 4 || pcm.loopSamples != 4 {
			t.Fatalf("expected loopStart=4 loopSamples=4, got loopStart=%d loopSamples=%d", pcm.loopStart, pcm.loopSamples)
		}
	})

	t.Run("unmatched ltxt mark falls back to first cue point without loopSamples", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(buildWAV(1, 8, 1, 11025, []byte{1, 2, 3, 4, 5, 6}))

		buf.WriteString("cue ")
		binary.Write(&buf, binary.LittleEndian, uint32(4+24))
		binary.Write(&buf, binary.LittleEndian, uint32(1))
		binary.Write(&buf, binary.LittleEndian, uint32(10))
		binary.Write(&buf, binary.LittleEndian, uint32(2))
		buf.WriteString("data")
		binary.Write(&buf, binary.LittleEndian, uint32(0))
		binary.Write(&buf, binary.LittleEndian, uint32(0))
		binary.Write(&buf, binary.LittleEndian, uint32(2))

		var adtl bytes.Buffer
		adtl.WriteString("adtl")
		adtl.WriteString("ltxt")
		binary.Write(&adtl, binary.LittleEndian, uint32(12))
		binary.Write(&adtl, binary.LittleEndian, uint32(99)) // does not match cue ID 10
		binary.Write(&adtl, binary.LittleEndian, uint32(3))
		adtl.WriteString("mark")

		buf.WriteString("LIST")
		binary.Write(&buf, binary.LittleEndian, uint32(adtl.Len()))
		buf.Write(adtl.Bytes())

		b := buf.Bytes()
		binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))

		pcm, err := parseWAV("unmatched_mark.wav", bytes.NewReader(b))
		if err != nil {
			t.Fatalf("parseWAV failed: %v", err)
		}
		if pcm.loopStart != 2 || pcm.loopSamples != 0 {
			t.Fatalf("expected loopStart=2 loopSamples=0, got loopStart=%d loopSamples=%d", pcm.loopStart, pcm.loopSamples)
		}
	})

	t.Run("rejects cue point count exceeding cue chunk size", func(t *testing.T) {
		var buf bytes.Buffer
		buf.Write(buildWAV(1, 8, 1, 11025, []byte{1, 2, 3, 4}))

		buf.WriteString("cue ")
		binary.Write(&buf, binary.LittleEndian, uint32(4))
		binary.Write(&buf, binary.LittleEndian, uint32(5)) // claims 5 cue points in 4-byte chunk

		b := buf.Bytes()
		binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))

		if _, err := parseWAV("bad_cue_count.wav", bytes.NewReader(b)); err == nil {
			t.Fatal("expected error for cue point count exceeding chunk size")
		}
	})
}
