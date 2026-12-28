// SPDX-License-Identifier: GPL-2.0-or-later

package net

import (
	"errors"
	"io"
	"math"
	"testing"

	"goquake/protocol"
)

func TestReadString(t *testing.T) {
	tests := []struct {
		reader     *QReader
		shouldFail bool
		result     string
	}{
		{
			NewQReader([]byte{'h', 'e', 'l', 'l', 'o', 0, 's', 't', 'u', 'f', 'f'}),
			false,
			string([]byte{'h', 'e', 'l', 'l', 'o'}),
		},
		{
			NewQReader([]byte{'h', 'e', 'l', 'l', 'o'}),
			true,
			"",
		},
	}
	for i, tc := range tests {
		s, err := tc.reader.ReadString()
		if err != nil {
			if !tc.shouldFail {
				t.Errorf("Testcase %d should not return error: %v", i, err)
			} else {
				continue
			}
		}
		if tc.shouldFail {
			t.Errorf("Testcase %d should return error", i)
			continue
		}
		if s != tc.result {
			t.Errorf("Testcase %d. got: %v, want %v", i, s, tc.result)
		}
	}
}

func TestCoord24RoundTrip(t *testing.T) {
	values := []float32{
		0,
		1,
		-1,
		-2,
		1.5,
		-1.5,
		-1.25,
		1.999,
		-0.001,
		1234.567,
		-1234.567,
		32767.0,
		32767.999,
		-32767.5,
		-32768.0,
	}
	const maxErr = 0.5/255.0 + 1e-4

	for _, want := range values {
		var msg Message
		msg.WriteCoord(want, protocol.PRFL_24BITCOORD)
		if msg.Len() != 3 {
			t.Fatalf("WriteCoord(%v, 24bit) len = %d, want 3", want, msg.Len())
		}
		r := NewQReader(msg.Bytes())
		got, err := r.ReadCoord(protocol.COORD24BIT)
		if err != nil {
			t.Fatalf("ReadCoord(%v) failed: %v", want, err)
		}
		if diff := math.Abs(float64(got - want)); diff > maxErr {
			t.Errorf("24bit coord round-trip(%v) = %v (diff %v > %v)", want, got, diff, maxErr)
		}
	}
}

func TestMessageQReaderPrimitivesRoundTrip(t *testing.T) {
	var m Message
	m.WriteChar(-5)
	m.WriteByte(200)
	m.WriteInt8(-128)
	m.WriteUint8(255)
	m.WriteShort(-12345)
	m.WriteInt16(32767)
	m.WriteUint16(0xfedc)
	m.WriteLong(-123456789)
	m.WriteInt32(2147483647)
	m.WriteUint32(0xdeadbeef)
	m.WriteFloat(-123.5)
	m.WriteString("quake")

	r := NewQReader(m.Bytes())

	if got, err := r.ReadInt8(); err != nil || got != -5 {
		t.Fatalf("ReadInt8(char) = %d, %v; want -5", got, err)
	}
	if got, err := r.ReadByte(); err != nil || got != 200 {
		t.Fatalf("ReadByte = %d, %v; want 200", got, err)
	}
	if got, err := r.ReadInt8(); err != nil || got != -128 {
		t.Fatalf("ReadInt8 = %d, %v; want -128", got, err)
	}
	if got, err := r.ReadUint8(); err != nil || got != 255 {
		t.Fatalf("ReadUint8 = %d, %v; want 255", got, err)
	}
	if got, err := r.ReadInt16(); err != nil || got != -12345 {
		t.Fatalf("ReadInt16(short) = %d, %v; want -12345", got, err)
	}
	if got, err := r.ReadInt16(); err != nil || got != 32767 {
		t.Fatalf("ReadInt16 = %d, %v; want 32767", got, err)
	}
	if got, err := r.ReadUint16(); err != nil || got != 0xfedc {
		t.Fatalf("ReadUint16 = %#x, %v; want 0xfedc", got, err)
	}
	if got, err := r.ReadInt32(); err != nil || got != -123456789 {
		t.Fatalf("ReadInt32(long) = %d, %v; want -123456789", got, err)
	}
	if got, err := r.ReadInt32(); err != nil || got != 2147483647 {
		t.Fatalf("ReadInt32 = %d, %v; want 2147483647", got, err)
	}
	if got, err := r.ReadUint32(); err != nil || got != 0xdeadbeef {
		t.Fatalf("ReadUint32 = %#x, %v; want 0xdeadbeef", got, err)
	}
	if got, err := r.ReadFloat32(); err != nil || got != -123.5 {
		t.Fatalf("ReadFloat32 = %v, %v; want -123.5", got, err)
	}
	if got, err := r.ReadString(); err != nil || got != "quake" {
		t.Fatalf("ReadString = %q, %v; want %q", got, err, "quake")
	}
	if r.Len() != 0 {
		t.Fatalf("remaining Len() = %d, want 0", r.Len())
	}
}

func TestQReaderEOFErrors(t *testing.T) {
	empty := NewQReader(nil)
	if _, err := empty.ReadByte(); !errors.Is(err, io.EOF) {
		t.Errorf("empty.ReadByte err = %v, want io.EOF", err)
	}
	if _, err := empty.ReadUint16(); !errors.Is(err, io.EOF) {
		t.Errorf("empty.ReadUint16 err = %v, want io.EOF", err)
	}
	if _, err := empty.ReadUint32(); !errors.Is(err, io.EOF) {
		t.Errorf("empty.ReadUint32 err = %v, want io.EOF", err)
	}

	if _, err := NewQReader([]byte{0x01}).ReadUint16(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("short ReadUint16 err = %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := NewQReader([]byte{0x01, 0x02}).ReadUint32(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("short ReadUint32 err = %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := NewQReader([]byte{0x01, 0x02, 0x03}).ReadFloat32(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("short ReadFloat32 err = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestMessageAndQReaderZeroAllocs(t *testing.T) {
	var m Message
	m.WriteBytes(make([]byte, 64))
	m.Reset()

	writeAllocs := testing.AllocsPerRun(100, func() {
		m.Reset()
		m.WriteUint8(1)
		m.WriteInt16(-2)
		m.WriteUint32(3)
		m.WriteFloat(4.5)
	})
	if writeAllocs != 0 {
		t.Errorf("Message primitive writes allocated %v times/run, want 0", writeAllocs)
	}

	data := append([]byte(nil), m.Bytes()...)
	r := NewQReader(data)
	readAllocs := testing.AllocsPerRun(100, func() {
		r.r.Reset(data)
		_, _ = r.ReadUint8()
		_, _ = r.ReadInt16()
		_, _ = r.ReadUint32()
		_, _ = r.ReadFloat32()
	})
	if readAllocs != 0 {
		t.Errorf("QReader primitive reads allocated %v times/run, want 0", readAllocs)
	}
}

func TestCoordRoundTrip(t *testing.T) {
	tests := []struct {
		name       string
		writeFlags uint32
		readFlags  uint32
		wantLen    int
		maxErr     float64
		values     []float32
	}{
		{
			name:       "16bit",
			writeFlags: 0,
			readFlags:  0,
			wantLen:    2,
			maxErr:     0.5/8.0 + 1e-4,
			values:     []float32{0, 1, -1, 12.125, -12.375, 1234.5, -1234.5, 4095.875, -4096.0},
		},
		{
			name:       "int32",
			writeFlags: protocol.PRFL_INT32COORD,
			readFlags:  protocol.COORDINT32,
			wantLen:    4,
			maxErr:     0.5/16.0 + 1e-4,
			values:     []float32{0, 1, -1, 12.0625, -12.1875, 100000.25, -100000.25},
		},
		{
			name:       "float",
			writeFlags: protocol.PRFL_FLOATCOORD,
			readFlags:  protocol.COORDFLOAT,
			wantLen:    4,
			maxErr:     0,
			values:     []float32{0, 1, -1, 123.456, -98765.43, 0.000125},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range tc.values {
				var m Message
				m.WriteCoord(want, tc.writeFlags)
				if m.Len() != tc.wantLen {
					t.Fatalf("WriteCoord(%v) len = %d, want %d", want, m.Len(), tc.wantLen)
				}
				r := NewQReader(m.Bytes())
				got, err := r.ReadCoord(tc.readFlags)
				if err != nil {
					t.Fatalf("ReadCoord(%v) failed: %v", want, err)
				}
				if r.Len() != 0 {
					t.Fatalf("remaining Len() = %d, want 0", r.Len())
				}
				if diff := math.Abs(float64(got - want)); diff > tc.maxErr {
					t.Errorf("coord round-trip(%v) = %v (diff %v > %v)", want, got, diff, tc.maxErr)
				}
			}
		})
	}
}

func angleDiff(a, b float32) float64 {
	d := math.Mod(float64(a-b)+180.0, 360.0)
	if d < 0 {
		d += 360.0
	}
	return math.Abs(d - 180.0)
}

func TestAngleRoundTrip(t *testing.T) {
	values := []float32{0, 45, -45, 90, -90, 135.5, -135.5, 180, -180, 270, 359.5}

	tests := []struct {
		name       string
		writeFlags uint32
		readFlags  uint32
		angle16    bool
		wantLen    int
		maxErr     float64
	}{
		{
			name:       "angle_byte",
			writeFlags: 0,
			readFlags:  0,
			wantLen:    1,
			maxErr:     0.5*(360.0/256.0) + 1e-4,
		},
		{
			name:       "angle_short",
			writeFlags: protocol.PRFL_SHORTANGLE,
			readFlags:  protocol.ANGLESHORT,
			wantLen:    2,
			maxErr:     0.5*(360.0/65536.0) + 1e-4,
		},
		{
			name:       "angle_float",
			writeFlags: protocol.PRFL_FLOATANGLE,
			readFlags:  protocol.ANGLEFLOAT,
			wantLen:    4,
			maxErr:     0,
		},
		{
			name:       "angle16_short",
			writeFlags: 0,
			readFlags:  0,
			angle16:    true,
			wantLen:    2,
			maxErr:     0.5*(360.0/65536.0) + 1e-4,
		},
		{
			name:       "angle16_float",
			writeFlags: protocol.PRFL_FLOATANGLE,
			readFlags:  protocol.ANGLEFLOAT,
			angle16:    true,
			wantLen:    4,
			maxErr:     0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			for _, want := range values {
				var m Message
				if tc.angle16 {
					m.WriteAngle16(want, tc.writeFlags)
				} else {
					m.WriteAngle(want, tc.writeFlags)
				}
				if m.Len() != tc.wantLen {
					t.Fatalf("len = %d, want %d", m.Len(), tc.wantLen)
				}
				r := NewQReader(m.Bytes())
				var (
					got float32
					err error
				)
				if tc.angle16 {
					got, err = r.ReadAngle16(tc.readFlags)
				} else {
					got, err = r.ReadAngle(tc.readFlags)
				}
				if err != nil {
					t.Fatalf("read(%v) failed: %v", want, err)
				}
				if r.Len() != 0 {
					t.Fatalf("remaining Len() = %d, want 0", r.Len())
				}
				if tc.maxErr == 0 {
					if got != want {
						t.Errorf("float angle round-trip(%v) = %v, want exact match", want, got)
					}
				} else if diff := angleDiff(got, want); diff > tc.maxErr {
					t.Errorf("angle round-trip(%v) = %v (diff %v > %v)", want, got, diff, tc.maxErr)
				}
			}
		})
	}
}
