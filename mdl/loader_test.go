// SPDX-License-Identifier: GPL-2.0-or-later

package mdl

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"testing"

	qm "goquake/model"
)

var _ qm.Model = (*Model)(nil)

type testMDL struct {
	hdr         header
	skinType    int32
	skinCount   int32
	skinData    []byte
	st          []skinVertex
	tris        []triangle
	frameType   int32
	groupFrames int32
	intervals   []float32
	verts       []frameVertex
}

func validTestMDL() testMDL {
	return testMDL{
		hdr: header{
			ID:            Magic,
			Version:       aliasVersion,
			Scale:         [3]float32{1, 1, 1},
			SkinCount:     1,
			SkinWidth:     2,
			SkinHeight:    2,
			VerticeCount:  3,
			TriangleCount: 1,
			FrameCount:    1,
		},
		skinType: ALIAS_SKIN_SINGLE,
		skinData: make([]byte, 4),
		st: []skinVertex{
			{S: 0, T: 0},
			{S: 1, T: 0},
			{S: 0, T: 1},
		},
		tris: []triangle{
			{FacesFront: 1, Vertices: [3]int32{0, 1, 2}},
		},
		frameType: ALIAS_SINGLE,
		verts: []frameVertex{
			{PackedPosition: [3]byte{0, 0, 0}, LightNormalIndex: 0},
			{PackedPosition: [3]byte{1, 0, 0}, LightNormalIndex: 1},
			{PackedPosition: [3]byte{0, 1, 0}, LightNormalIndex: 2},
		},
	}
}

func (m testMDL) encode(t *testing.T) *bytes.Reader {
	t.Helper()
	var buf bytes.Buffer
	mustWrite := func(v any) {
		if err := binary.Write(&buf, binary.LittleEndian, v); err != nil {
			t.Fatalf("binary.Write: %v", err)
		}
	}

	mustWrite(m.hdr)
	for i := int32(0); i < m.hdr.SkinCount; i++ {
		mustWrite(m.skinType)
		if m.skinType == ALIAS_SKIN_SINGLE {
			buf.Write(m.skinData)
		} else {
			mustWrite(m.skinCount)
			if m.skinCount > 0 {
				intervals := make([]float32, m.skinCount)
				mustWrite(intervals)
				for j := int32(0); j < m.skinCount; j++ {
					buf.Write(m.skinData)
				}
			}
		}
	}
	if len(m.st) > 0 {
		mustWrite(m.st)
	}
	if len(m.tris) > 0 {
		mustWrite(m.tris)
	}
	for i := int32(0); i < m.hdr.FrameCount; i++ {
		mustWrite(m.frameType)
		poses := int32(1)
		if m.frameType != ALIAS_SINGLE {
			mustWrite(aliasFrameGroup{FrameCount: m.groupFrames})
			if m.groupFrames > 0 {
				mustWrite(m.intervals)
				poses = m.groupFrames
			} else {
				poses = 0
			}
		}
		for p := int32(0); p < poses; p++ {
			mustWrite(aliasFrame{})
			mustWrite(m.verts)
		}
	}
	return bytes.NewReader(buf.Bytes())
}

func TestLoadValidation(t *testing.T) {
	t.Run("valid single frame", func(t *testing.T) {
		mod, err := load("test.mdl", validTestMDL().encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(mod.Frames) != 1 || mod.Frames[0].Interval != 0.1 {
			t.Fatalf("unexpected frames: %+v", mod.Frames)
		}
	})

	errCases := []struct {
		name   string
		mutate func(*testMDL)
	}{
		{"zero skin width", func(m *testMDL) { m.hdr.SkinWidth = 0 }},
		{"negative skin width", func(m *testMDL) { m.hdr.SkinWidth = -4 }},
		{"zero skin height", func(m *testMDL) { m.hdr.SkinHeight = 0 }},
		{"negative skin height", func(m *testMDL) { m.hdr.SkinHeight = -4 }},
		{"both skin dimensions negative", func(m *testMDL) { m.hdr.SkinWidth = -4; m.hdr.SkinHeight = -4 }},
		{"too many triangles", func(m *testMDL) { m.hdr.TriangleCount = MaxAliasTris + 1 }},
		{"too many frames", func(m *testMDL) { m.hdr.FrameCount = MaxAliasFrames + 1 }},
		{"skin group zero skins", func(m *testMDL) { m.skinType = ALIAS_SKIN_GROUP; m.skinCount = 0 }},
		{"skin group negative skins", func(m *testMDL) { m.skinType = ALIAS_SKIN_GROUP; m.skinCount = -2 }},
		{"triangle vertex negative", func(m *testMDL) { m.tris[0].Vertices[1] = -1 }},
		{"triangle vertex out of bounds", func(m *testMDL) { m.tris[0].Vertices[2] = 3 }},
		{"frame group zero frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = 0 }},
		{"frame group negative frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = -1 }},
		{"frame group too many frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = MaxAliasFrames + 1 }},
	}

	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			m := validTestMDL()
			tc.mutate(&m)
			if _, err := load("bad.mdl", m.encode(t)); err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestLoadGroupFrameIntervalFallback(t *testing.T) {
	cases := []struct {
		name     string
		interval float32
		want     float32
	}{
		{"positive interval", 0.25, 0.25},
		{"zero interval falls back to default", 0, 0.1},
		{"negative interval falls back to default", -0.5, 0.1},
		{"NaN interval falls back to default", float32(math.NaN()), 0.1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validTestMDL()
			m.frameType = ALIAS_GROUP
			m.groupFrames = 2
			m.intervals = []float32{tc.interval, 0.5}
			mod, err := load("group.mdl", m.encode(t))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := mod.Frames[0].Interval; got != tc.want {
				t.Fatalf("interval = %v, want %v", got, tc.want)
			}
		})
	}
}

type oneByteReadSeeker struct {
	r *bytes.Reader
}

func (o *oneByteReadSeeker) Read(p []byte) (int, error) {
	if len(p) > 1 {
		p = p[:1]
	}
	return o.r.Read(p)
}

func (o *oneByteReadSeeker) Seek(offset int64, whence int) (int64, error) {
	return o.r.Seek(offset, whence)
}

type errSeekReadSeeker struct {
	r   io.ReadSeeker
	err error
}

func (e *errSeekReadSeeker) Read(p []byte) (int, error) {
	return e.r.Read(p)
}

func (e *errSeekReadSeeker) Seek(int64, int) (int64, error) {
	return 0, e.err
}

func TestLoadReadAndSeekErrors(t *testing.T) {
	t.Run("short reads on skin data succeed", func(t *testing.T) {
		m := validTestMDL()
		m.skinData = []byte{1, 2, 3, 4}
		mod, err := load("short.mdl", &oneByteReadSeeker{r: m.encode(t)})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := mod.Textures[0][0].Data; !bytes.Equal(got, m.skinData) {
			t.Fatalf("skin data = %v, want %v", got, m.skinData)
		}
	})

	t.Run("truncated skin data fails", func(t *testing.T) {
		m := validTestMDL()
		m.skinData = []byte{1, 2} // shorter than SkinWidth*SkinHeight (4)
		m.st = nil
		m.tris = nil
		m.hdr.FrameCount = 1
		// Build truncated stream containing only header + skinType + partial skin
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.LittleEndian, m.hdr)
		_ = binary.Write(&buf, binary.LittleEndian, int32(ALIAS_SKIN_SINGLE))
		buf.Write(m.skinData)
		if _, err := load("truncated.mdl", bytes.NewReader(buf.Bytes())); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("err = %v, want %v", err, io.ErrUnexpectedEOF)
		}
	})

	t.Run("skin group seek error is returned", func(t *testing.T) {
		m := validTestMDL()
		m.skinType = ALIAS_SKIN_GROUP
		m.skinCount = 2
		seekErr := errors.New("seek failed")
		_, err := load("seekerr.mdl", &errSeekReadSeeker{r: m.encode(t), err: seekErr})
		if !errors.Is(err, seekErr) {
			t.Fatalf("err = %v, want %v", err, seekErr)
		}
	})
}
