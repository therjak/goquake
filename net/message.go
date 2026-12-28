// SPDX-License-Identifier: GPL-2.0-or-later

package net

import (
	"bytes"
	"encoding/binary"
	"math"

	"goquake/protocol"
)

type Message struct {
	buf bytes.Buffer
}

func (m *Message) Bytes() []byte {
	return m.buf.Bytes()
}

func (m *Message) Len() int {
	return m.buf.Len()
}

func (m *Message) Write(data any) {
	binary.Write(&m.buf, binary.LittleEndian, data)
}

func (m *Message) WriteChar(c int) {
	m.buf.WriteByte(byte(c))
}

func (m *Message) WriteByte(c int) {
	m.buf.WriteByte(byte(c))
}

func (m *Message) WriteInt8(c int8) {
	m.buf.WriteByte(byte(c))
}

func (m *Message) WriteUint8(c uint8) {
	m.buf.WriteByte(c)
}

func (m *Message) WriteShort(c int) {
	m.WriteUint16(uint16(int16(c)))
}

func (m *Message) WriteInt16(c int16) {
	m.WriteUint16(uint16(c))
}

func (m *Message) WriteUint16(c uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], c)
	m.buf.Write(b[:])
}

func (m *Message) WriteLong(c int) {
	m.WriteUint32(uint32(int32(c)))
}

func (m *Message) WriteInt32(c int32) {
	m.WriteUint32(uint32(c))
}

func (m *Message) WriteUint32(c uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], c)
	m.buf.Write(b[:])
}

func (m *Message) WriteFloat(c float32) {
	m.WriteUint32(math.Float32bits(c))
}

func (m *Message) WriteString(c string) {
	if len(c) != 0 {
		m.buf.WriteString(c)
	}
	m.buf.WriteByte(0)
}

func rint(x float32) int {
	if x > 0 {
		return int(x + 0.5)
	}
	return int(x - 0.5)
}

func (m *Message) WriteCoord(f float32, flags uint32) {
	if flags&protocol.PRFL_FLOATCOORD != 0 {
		m.WriteFloat(f)
	} else if flags&protocol.PRFL_INT32COORD != 0 {
		m.WriteInt32(int32(rint(f * 16)))
	} else if flags&protocol.PRFL_24BITCOORD != 0 {
		whole := int(math.Floor(float64(f)))
		frac := int(math.Round((float64(f) - float64(whole)) * 255.0))
		if frac == 255 && whole < math.MaxInt16 {
			whole++
			frac = 0
		}
		m.WriteInt16(int16(whole))
		m.WriteUint8(uint8(frac))
	} else {
		m.WriteInt16(int16(rint(f * 8)))
	}
}

func (m *Message) WriteAngle(f float32, flags uint32) {
	if flags&protocol.PRFL_FLOATANGLE != 0 {
		m.WriteFloat(f)
	} else if flags&protocol.PRFL_SHORTANGLE != 0 {
		m.WriteInt16(int16(rint(f*65536.0/360) & 0xffff))
	} else {
		m.WriteUint8(uint8(rint(f*256.0/360.0) & 0xff))
	}
}

func (m *Message) WriteAngle16(f float32, flags uint32) {
	if flags&protocol.PRFL_FLOATANGLE != 0 {
		m.WriteFloat(f)
	} else {
		m.WriteInt16(int16(rint(f*65536.0/360.0) & 0xffff))
	}
}

func (m *Message) WriteBytes(b []byte) {
	m.buf.Write(b)
}

func (m *Message) HasMessage() bool {
	return m.buf.Len() > 0
}

// Deprecated: use Reset()
func (m *Message) ClearMessage() {
	m.buf.Reset()
}

func (m *Message) Reset() {
	m.buf.Reset()
}
