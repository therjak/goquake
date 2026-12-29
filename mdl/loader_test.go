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
	hdr           header
	skinType      int32
	skinCount     int32
	skinIntervals []float32
	skinData      []byte
	groupSkins    [][]byte
	st            []skinVertex
	tris          []triangle
	frameType     int32
	groupFrames   int32
	intervals     []float32
	verts         []frameVertex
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
				intervals := m.skinIntervals
				if len(intervals) == 0 {
					intervals = make([]float32, m.skinCount)
				}
				mustWrite(intervals)
				for j := int32(0); j < m.skinCount; j++ {
					if int(j) < len(m.groupSkins) {
						buf.Write(m.groupSkins[j])
					} else {
						buf.Write(m.skinData)
					}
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
		{"wrong magic", func(m *testMDL) { m.hdr.ID = 0x12345678 }},
		{"NaN scale", func(m *testMDL) { m.hdr.Scale[0] = float32(math.NaN()) }},
		{"+Inf scale", func(m *testMDL) { m.hdr.Scale[1] = float32(math.Inf(1)) }},
		{"-Inf scale", func(m *testMDL) { m.hdr.Scale[2] = float32(math.Inf(-1)) }},
		{"NaN translate", func(m *testMDL) { m.hdr.Translate[0] = float32(math.NaN()) }},
		{"+Inf translate", func(m *testMDL) { m.hdr.Translate[1] = float32(math.Inf(1)) }},
		{"-Inf translate", func(m *testMDL) { m.hdr.Translate[2] = float32(math.Inf(-1)) }},
		{"overflowing scale bounds", func(m *testMDL) {
			m.hdr.Scale[0] = 1e37
			m.verts[1].PackedPosition[0] = 255
		}},
		{"overflowing radius bounds", func(m *testMDL) {
			m.hdr.Translate = [3]float32{3e38, 3e38, 3e38}
		}},
		{"zero skin width", func(m *testMDL) { m.hdr.SkinWidth = 0 }},
		{"negative skin width", func(m *testMDL) { m.hdr.SkinWidth = -4 }},
		{"zero skin height", func(m *testMDL) { m.hdr.SkinHeight = 0 }},
		{"negative skin height", func(m *testMDL) { m.hdr.SkinHeight = -4 }},
		{"both skin dimensions negative", func(m *testMDL) { m.hdr.SkinWidth = -4; m.hdr.SkinHeight = -4 }},
		{"oversized skin width", func(m *testMDL) { m.hdr.SkinWidth = MaxSkinDimension + 1 }},
		{"oversized skin height", func(m *testMDL) { m.hdr.SkinHeight = MaxSkinDimension + 1 }},
		{"too many triangles", func(m *testMDL) { m.hdr.TriangleCount = MaxAliasTris + 1 }},
		{"too many frames", func(m *testMDL) { m.hdr.FrameCount = MaxAliasFrames + 1 }},
		{"skin group zero skins", func(m *testMDL) { m.skinType = ALIAS_SKIN_GROUP; m.skinCount = 0 }},
		{"skin group negative skins", func(m *testMDL) { m.skinType = ALIAS_SKIN_GROUP; m.skinCount = -2 }},
		{"skin group too many skins", func(m *testMDL) { m.skinType = ALIAS_SKIN_GROUP; m.skinCount = MaxAliasGroupSkins + 1 }},
		{"triangle vertex negative", func(m *testMDL) { m.tris[0].Vertices[1] = -1 }},
		{"triangle vertex out of bounds", func(m *testMDL) { m.tris[0].Vertices[2] = 3 }},
		{"frame group zero frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = 0 }},
		{"frame group negative frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = -1 }},
		{"frame group too many frames", func(m *testMDL) { m.frameType = ALIAS_GROUP; m.groupFrames = MaxAliasFrames + 1 }},
		{"too many total poses", func(m *testMDL) {
			m.hdr.FrameCount = MaxAliasPoses/MaxAliasFrames + 1
			m.frameType = ALIAS_GROUP
			m.groupFrames = MaxAliasFrames
			m.intervals = make([]float32, MaxAliasFrames)
		}},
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
		{"+Inf interval falls back to default", float32(math.Inf(1)), 0.1},
		{"-Inf interval falls back to default", float32(math.Inf(-1)), 0.1},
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

func TestLoadReadAndSeekErrors(t *testing.T) {
	t.Run("short reads on skin data succeed", func(t *testing.T) {
		m := validTestMDL()
		m.skinData = []byte{0, 2, 3, 4}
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

	t.Run("truncated group skin data fails", func(t *testing.T) {
		m := validTestMDL()
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.LittleEndian, m.hdr)
		_ = binary.Write(&buf, binary.LittleEndian, int32(ALIAS_SKIN_GROUP))
		_ = binary.Write(&buf, binary.LittleEndian, int32(2))
		_ = binary.Write(&buf, binary.LittleEndian, []float32{0.1, 0.2})
		buf.Write([]byte{1, 2, 3, 4}) // first skin complete
		buf.Write([]byte{5, 6})       // second skin truncated
		if _, err := load("truncgroup.mdl", bytes.NewReader(buf.Bytes())); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatalf("err = %v, want %v", err, io.ErrUnexpectedEOF)
		}
	})
}

func TestLoadSkinGroup(t *testing.T) {
	t.Run("mixed fullbright group skins and intervals", func(t *testing.T) {
		m := validTestMDL()
		m.skinType = ALIAS_SKIN_GROUP
		m.skinCount = 3
		m.skinIntervals = []float32{0.1, 0.3, 0.6}
		m.groupSkins = [][]byte{
			{0, 2, 3, 4},     // no fullbright
			{0, 240, 3, 4},   // has fullbright (>223)
			{0, 20, 30, 40},  // no fullbright
		}
		mod, err := load("skingroup.mdl", m.encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(mod.Textures) != 1 || len(mod.Textures[0]) != 3 {
			t.Fatalf("got %d skin sets / %d group skins, want 1 / 3", len(mod.Textures), len(mod.Textures[0]))
		}
		for i, want := range m.groupSkins {
			if got := mod.Textures[0][i].Data; !bytes.Equal(got, want) {
				t.Fatalf("skin %d data = %v, want %v", i, got, want)
			}
		}
		if len(mod.FBTextures) != 1 || len(mod.FBTextures[0]) != 3 {
			t.Fatalf("got %d fb sets / %d fb skins, want 1 / 3", len(mod.FBTextures), len(mod.FBTextures[0]))
		}
		if mod.FBTextures[0][0] != nil || mod.FBTextures[0][1] == nil || mod.FBTextures[0][2] != nil {
			t.Fatalf("unexpected FBTextures: %v", mod.FBTextures[0])
		}

		frameCases := []struct {
			t    float64
			want int
		}{
			{0.0, 0},
			{0.05, 0},
			{0.15, 1},
			{0.35, 2},
			{0.65, 0}, // wraps around fullInterval=0.6 -> 0.05
			{0.80, 1}, // wraps around -> 0.20
			{-0.1, 2}, // negative time wraps to 0.5 -> frame 2
			{-1e-18, 2},
			{math.NaN(), 0},
			{math.Inf(1), 0},
			{math.Inf(-1), 0},
		}
		for _, fc := range frameCases {
			if got := mod.SkinFrame(0, fc.t); got != fc.want {
				t.Fatalf("SkinFrame(0, %v) = %d, want %d", fc.t, got, fc.want)
			}
		}
		if got := mod.SkinFrame(-1, 0.2); got != 0 {
			t.Fatalf("SkinFrame(-1, 0.2) = %d, want 0", got)
		}
		if got := mod.SkinFrame(99, 0.2); got != 0 {
			t.Fatalf("SkinFrame(99, 0.2) = %d, want 0", got)
		}
	})

	t.Run("non-fullbright group leaves FBTextures empty", func(t *testing.T) {
		m := validTestMDL()
		m.skinType = ALIAS_SKIN_GROUP
		m.skinCount = 2
		m.skinIntervals = []float32{0.1, 0.2}
		m.groupSkins = [][]byte{{1, 2, 3, 4}, {5, 6, 7, 8}}
		mod, err := load("nofb.mdl", m.encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(mod.FBTextures) != 1 || len(mod.FBTextures[0]) != 0 {
			t.Fatalf("expected empty FBTextures[0], got %v", mod.FBTextures)
		}
	})

	t.Run("invalid skin intervals fall back to 10Hz", func(t *testing.T) {
		m := validTestMDL()
		m.skinType = ALIAS_SKIN_GROUP
		m.skinCount = 2
		m.skinIntervals = []float32{0, 0}
		mod, err := load("zeroiv.mdl", m.encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		cases := []struct {
			t    float64
			want int
		}{
			{0.0, 0},
			{0.15, 1},
			{-0.05, 1},
			{-1e-18, 1},
			{math.NaN(), 0},
			{math.Inf(1), 0},
			{math.Inf(-1), 0},
			{1e308, 0},
			{-1e308, 0},
		}
		for _, tc := range cases {
			if got := mod.SkinFrame(0, tc.t); got != tc.want {
				t.Fatalf("SkinFrame(0, %v) = %d, want %d", tc.t, got, tc.want)
			}
		}
	})

	t.Run("subnormal skin interval with huge time stays in bounds", func(t *testing.T) {
		m := validTestMDL()
		m.skinType = ALIAS_SKIN_GROUP
		m.skinCount = 2
		m.skinIntervals = []float32{math.SmallestNonzeroFloat32, math.SmallestNonzeroFloat32}
		mod, err := load("tinyiv.mdl", m.encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got := mod.SkinFrame(0, 1e300); got != 0 {
			t.Fatalf("SkinFrame(0, 1e300) = %d, want 0", got)
		}
	})
}

func TestModelPose(t *testing.T) {
	mod := &Model{
		Frames: []Frame{
			{FirstPose: 0, NumPoses: 1, Interval: 0.1},
			{FirstPose: 1, NumPoses: 3, Interval: 0.1},
			{FirstPose: 4, NumPoses: 3, Interval: math.SmallestNonzeroFloat32},
		},
	}

	cases := []struct {
		name  string
		frame int
		t     float64
		want  int
	}{
		{"single pose", 0, 1.5, 0},
		{"out of range frame negative", -1, 0.5, 0},
		{"out of range frame high", 99, 0.5, 0},
		{"group pose 0", 1, 0.05, 1},
		{"group pose 1", 1, 0.15, 2},
		{"group pose 2", 1, 0.25, 3},
		{"group wraps positive", 1, 0.35, 1},
		{"group wraps negative", 1, -0.05, 3},
		{"group wraps tiny negative", 1, -1e-18, 3},
		{"group NaN time", 1, math.NaN(), 1},
		{"group +Inf time", 1, math.Inf(1), 1},
		{"group -Inf time", 1, math.Inf(-1), 1},
		{"tiny interval large time stays in bounds", 2, 1e300, 4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := mod.Pose(tc.frame, tc.t)
			if got != tc.want {
				t.Fatalf("Pose(%d, %v) = %d, want %d", tc.frame, tc.t, got, tc.want)
			}
		})
	}

	// Verify subnormal interval with normal time never returns out-of-bounds pose
	for _, ts := range []float64{-10, 0, 0.5, 100, 1e10} {
		got := mod.Pose(2, ts)
		if got < 4 || got >= 7 {
			t.Fatalf("Pose(2, %v) = %d, out of [4, 7)", ts, got)
		}
	}

	empty := &Model{}
	if got := empty.Pose(0, 1.0); got != 0 {
		t.Fatalf("empty.Pose(0, 1.0) = %d, want 0", got)
	}
	if got := empty.PoseCount(); got != 0 {
		t.Fatalf("empty.PoseCount() = %d, want 0", got)
	}
	if got := mod.PoseCount(); got != 7 {
		t.Fatalf("mod.PoseCount() = %d, want 7", got)
	}
}

func TestANormalRounding(t *testing.T) {
	cases := []struct {
		in   float32
		want int8
	}{
		{0, 0},
		{1, 127},
		{-1, -127},
		{0.850651, 108},  // 108.032 -> 108
		{-0.525731, -67}, // -66.768 -> -67 (previously truncated to -66)
		{0.525731, 67},   // 66.768 -> 67 (previously truncated to 66)
	}
	for _, tc := range cases {
		if got := int8(aNormal(tc.in)); got != tc.want {
			t.Fatalf("aNormal(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestFloodFillSkin(t *testing.T) {
	t.Run("fills interior with black and border with neighbor color", func(t *testing.T) {
		// 4x4 skin: background=9 around a 2x2 island of color 42 in bottom-right,
		// with an interior pixel of color 9 inside a ring (not reachable from (0,0)).
		// Row 0: 9, 9,  9,  9
		// Row 1: 9, 9, 42, 42
		// Row 2: 9, 42, 9, 42
		// Row 3: 9, 42, 42, 42
		skin := []byte{
			9, 9, 9, 9,
			9, 9, 42, 42,
			9, 42, 9, 42,
			9, 42, 42, 42,
		}
		floodFillSkin(skin, 4, 4)

		want := []byte{
			0, 0, 42, 42,
			0, 42, 42, 42,
			42, 42, 9, 42, // (2,2) stays 9 (disconnected from (0,0))
			42, 42, 42, 42,
		}
		if !bytes.Equal(skin, want) {
			t.Fatalf("floodFillSkin =\n%v\nwant\n%v", skin, want)
		}
	})

	t.Run("skips black or transparent background", func(t *testing.T) {
		for _, bg := range []byte{0, 255} {
			orig := []byte{bg, bg, bg, 10}
			got := append([]byte(nil), orig...)
			floodFillSkin(got, 2, 2)
			if !bytes.Equal(got, orig) {
				t.Fatalf("bg=%d: got %v, want unchanged %v", bg, got, orig)
			}
		}
	})

	t.Run("fullbright background cleared before fullBright detection", func(t *testing.T) {
		m := validTestMDL()
		m.hdr.SkinWidth = 2
		m.hdr.SkinHeight = 2
		// Background is 240 (fullbright), island pixel is 10 (not fullbright)
		m.skinData = []byte{240, 240, 240, 10}
		mod, err := load("fbbg.mdl", m.encode(t))
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(mod.FBTextures[0]) != 0 {
			t.Fatalf("expected no fullbright texture after flood fill, got %v", mod.FBTextures[0])
		}
		want := []byte{0, 10, 10, 10}
		if !bytes.Equal(mod.Textures[0][0].Data, want) {
			t.Fatalf("skin data = %v, want %v", mod.Textures[0][0].Data, want)
		}
	})
}

func TestSetupBuffersSeamSplitting(t *testing.T) {
	m := validTestMDL()
	m.hdr.SkinWidth = 4
	m.hdr.SkinHeight = 4
	m.hdr.VerticeCount = 4
	m.hdr.TriangleCount = 3
	m.skinData = make([]byte, 16)
	m.st = []skinVertex{
		{OnSeam: 0, S: 0, T: 0},
		{OnSeam: 0x20, S: 1, T: 0}, // seam vertex
		{OnSeam: 0, S: 0, T: 1},
		{OnSeam: 0, S: 2, T: 2},
	}
	m.tris = []triangle{
		{FacesFront: 1, Vertices: [3]int32{0, 1, 2}}, // front: 0->0, 1(front)->1, 2->2
		{FacesFront: 0, Vertices: [3]int32{1, 2, 3}}, // back: 1(back)->3, 2->2 (reused), 3->4
		{FacesFront: 0, Vertices: [3]int32{1, 3, 0}}, // back: 1(back)->3 (reused), 3->4 (reused), 0->0 (reused)
	}
	m.verts = []frameVertex{
		{PackedPosition: [3]byte{0, 0, 0}, LightNormalIndex: 0},
		{PackedPosition: [3]byte{1, 0, 0}, LightNormalIndex: 1},
		{PackedPosition: [3]byte{0, 1, 0}, LightNormalIndex: 2},
		{PackedPosition: [3]byte{1, 1, 0}, LightNormalIndex: 3},
	}

	mod, err := load("seam.mdl", m.encode(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	wantIndices := []uint16{0, 1, 2, 3, 2, 4, 3, 4, 0}
	if mod.IndiceCount != len(wantIndices) {
		t.Fatalf("IndiceCount = %d, want %d", mod.IndiceCount, len(wantIndices))
	}
	for i, want := range wantIndices {
		if got := mod.vertexElementArrayBufferData[i]; got != want {
			t.Fatalf("indices[%d] = %d, want %d (all: %v)", i, got, want, mod.vertexElementArrayBufferData)
		}
	}
	if mod.VerticeCount != 5 {
		t.Fatalf("VerticeCount = %d, want 5", mod.VerticeCount)
	}
	if mod.STOffset != 5*8 {
		t.Fatalf("STOffset = %d, want %d", mod.STOffset, 5*8)
	}

	readST := func(vertIdx int) (float32, float32) {
		off := mod.STOffset + vertIdx*8
		s := math.Float32frombits(binary.NativeEndian.Uint32(mod.vertexArrayBufferData[off : off+4]))
		tv := math.Float32frombits(binary.NativeEndian.Uint32(mod.vertexArrayBufferData[off+4 : off+8]))
		return s, tv
	}

	sFront, tFront := readST(1)
	sBack, tBack := readST(3)
	wantSFront := (float32(1) + 0.5) / 4
	wantSBack := wantSFront + 0.5
	wantT := (float32(0) + 0.5) / 4
	if sFront != wantSFront || tFront != wantT {
		t.Fatalf("front seam ST = (%v, %v), want (%v, %v)", sFront, tFront, wantSFront, wantT)
	}
	if sBack != wantSBack || tBack != wantT {
		t.Fatalf("back seam ST = (%v, %v), want (%v, %v)", sBack, tBack, wantSBack, wantT)
	}
}

func TestCalcFramesLargeFiniteCoords(t *testing.T) {
	m := validTestMDL()
	// 1e20 fits in float32, but (1e20)^2 = 1e40 overflows float32.
	m.hdr.Scale = [3]float32{1e20, 1e20, 1e20}
	m.verts = []frameVertex{
		{PackedPosition: [3]byte{0, 0, 0}, LightNormalIndex: 0},
		{PackedPosition: [3]byte{3, 4, 0}, LightNormalIndex: 1},
		{PackedPosition: [3]byte{0, 0, 12}, LightNormalIndex: 2},
	}

	mod, err := load("large.mdl", m.encode(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := mod.YawRadius; got != 5e20 {
		t.Fatalf("YawRadius = %v, want 5e20", got)
	}
	if got := mod.Radius; got != 12e20 {
		t.Fatalf("Radius = %v, want 12e20", got)
	}
	if got := mod.Mins(); got != [3]float32{0, 0, 0} {
		t.Fatalf("Mins = %v, want [0 0 0]", got)
	}
	if got := mod.Maxs(); got != [3]float32{3e20, 4e20, 12e20} {
		t.Fatalf("Maxs = %v, want [3e20 4e20 12e20]", got)
	}
}

func TestLoadSkipRenderData(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*testMDL)
	}{
		{"single skin", func(m *testMDL) {
			m.hdr.Flags = 0x123 // upper bits masked to 0x23
			m.hdr.SyncType = ST_RAND
			m.skinData = []byte{9, 9, 9, 240}
		}},
		{"group skin and group frames", func(m *testMDL) {
			m.skinType = ALIAS_SKIN_GROUP
			m.skinCount = 2
			m.skinIntervals = []float32{0.1, 0.2}
			m.groupSkins = [][]byte{{1, 2, 3, 4}, {5, 6, 7, 240}}
			m.frameType = ALIAS_GROUP
			m.groupFrames = 2
			m.intervals = []float32{0.25, 0.5}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := validTestMDL()
			tc.mutate(&m)

			full, err := load("model.mdl", m.encode(t))
			if err != nil {
				t.Fatalf("full load error: %v", err)
			}
			meta, err := loadWithOptions("model.mdl", m.encode(t), qm.LoadOptions{SkipRenderData: true})
			if err != nil {
				t.Fatalf("SkipRenderData load error: %v", err)
			}

			if meta.Mins() != full.Mins() || meta.Maxs() != full.Maxs() {
				t.Fatalf("bounds = (%v, %v), want (%v, %v)", meta.Mins(), meta.Maxs(), full.Mins(), full.Maxs())
			}
			if meta.Radius != full.Radius || meta.YawRadius != full.YawRadius {
				t.Fatalf("radii = (%v, %v), want (%v, %v)", meta.Radius, meta.YawRadius, full.Radius, full.YawRadius)
			}
			if meta.Flags() != full.Flags() || meta.SyncType != full.SyncType || meta.PoseCount() != full.PoseCount() {
				t.Fatalf("metadata mismatch: got flags=%d sync=%d poses=%d, want %d %d %d",
					meta.Flags(), meta.SyncType, meta.PoseCount(), full.Flags(), full.SyncType, full.PoseCount())
			}
			if len(meta.Textures) != 0 || len(meta.FBTextures) != 0 || len(meta.SkinIntervals) != 0 {
				t.Fatalf("expected no skin data, got textures=%d fb=%d intervals=%d",
					len(meta.Textures), len(meta.FBTextures), len(meta.SkinIntervals))
			}
			if verts, idx := meta.TakeBuffers(); len(verts) != 0 || len(idx) != 0 {
				t.Fatalf("expected no buffer data, got verts=%d idx=%d", len(verts), len(idx))
			}
		})
	}

	t.Run("truncated stream still fails", func(t *testing.T) {
		m := validTestMDL()
		var buf bytes.Buffer
		_ = binary.Write(&buf, binary.LittleEndian, m.hdr)
		_ = binary.Write(&buf, binary.LittleEndian, int32(ALIAS_SKIN_SINGLE))
		buf.Write([]byte{1, 2}) // truncated skin, no frames
		if _, err := loadWithOptions("trunc.mdl", bytes.NewReader(buf.Bytes()), qm.LoadOptions{SkipRenderData: true}); err == nil {
			t.Fatalf("expected error for truncated stream, got nil")
		}
	})
}

func TestTakeBuffersClearsStagingData(t *testing.T) {
	mod, err := load("test.mdl", validTestMDL().encode(t))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	verts, indices := mod.TakeBuffers()
	if len(verts) == 0 || len(indices) == 0 {
		t.Fatalf("expected non-empty buffers on first TakeBuffers, got verts=%d indices=%d", len(verts), len(indices))
	}
	verts2, indices2 := mod.TakeBuffers()
	if verts2 != nil || indices2 != nil {
		t.Fatalf("expected nil buffers on second TakeBuffers, got verts=%v indices=%v", verts2, indices2)
	}
}
