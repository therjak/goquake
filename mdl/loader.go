// SPDX-License-Identifier: GPL-2.0-or-later

package mdl

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"log/slog"
	"math"

	"goquake/filesystem"
	"goquake/math/vec"
	qm "goquake/model"
	"goquake/texture"
)

const (
	NoLerp         = 256
	NoShadow       = 512
	FullBrightHack = 1024
)

func init() {
	qm.Register(Magic, loadM)
}

type Model struct {
	name  string
	mins  vec.Vec3
	maxs  vec.Vec3
	flags int

	Scale     vec.Vec3
	Translate vec.Vec3
	SkinCount int
	// VerticeCount is the number of vertices in the vertex buffer
	VerticeCount int
	// IndiceCount is the number of indices in the element index buffer
	IndiceCount int
	// STOffset is the byte offset inside the vertex buffer to the st values
	STOffset int
	SyncType int

	poseCount int32

	Textures      [][]*texture.Texture
	FBTextures    [][]*texture.Texture
	SkinIntervals [][]float32
	Frames        []Frame
	Radius        float32
	YawRadius     float32

	vertexElementArrayBufferData []uint16

	// vertexArrayBufferData has the following data layout:
	// ([ 4 uint8 xyzw, 4 int8 normal(xyzw) ] * numverts ) * posecount
	// (2 float32 s,t texcoord)
	// use an offset to jump to correct pose, afterwards you have numverts
	// vertices with normals as the actual 'model'
	// the texcoords are consecutive at the end of the vbo (use STOffset) and
	// match the order of the verts inside a pose
	vertexArrayBufferData []byte
}

type textureCoord struct {
	onSeam bool
	s      float32
	t      float32
}

const (
	MaxAliasVerts      = 2000
	MaxAliasFrames     = 256
	MaxAliasPoses      = 2048
	MaxAliasTris       = 2048
	MaxAliasSkins      = 32
	MaxAliasGroupSkins = 256
	MaxSkinDimension   = 4096
)

func (q *Model) Mins() vec.Vec3 {
	return q.mins
}

func (q *Model) Maxs() vec.Vec3 {
	return q.maxs
}

func (q *Model) Name() string {
	return q.name
}

func (q *Model) Flags() int {
	return q.flags
}

func (q *Model) AddFlag(f int) {
	q.flags |= f
}

// PoseCount returns the total number of poses across all frames of the model.
func (q *Model) PoseCount() int {
	if q.poseCount > 0 {
		return int(q.poseCount)
	}
	if len(q.Frames) == 0 {
		return 0
	}
	last := q.Frames[len(q.Frames)-1]
	return last.FirstPose + last.NumPoses
}

func loadM(name string, file filesystem.File, opts qm.LoadOptions) ([]qm.Model, error) {
	mod, err := loadWithOptions(name, file, opts)
	if err != nil {
		return nil, err
	}
	return []qm.Model{mod}, nil
}

func fullBright(data []byte) bool {
	for _, d := range data {
		if d > 223 {
			return true
		}
	}
	return false
}

// floodFillSkin replaces background pixels (4-connected to (0,0) with the same
// palette index as skin[0]) so bilinear filtering does not bleed background
// colors across UV island seams. Background pixels bordering non-background
// pixels take an adjacent border color; interior background pixels become 0
// (opaque black).
func floodFillSkin(skin []byte, width, height int) {
	if width <= 0 || height <= 0 || int64(width)*int64(height) > math.MaxInt32 || len(skin) < width*height {
		return
	}
	const filledColor = 0 // opaque black in Quake palette
	fillColor := skin[0]
	if fillColor == filledColor || fillColor == 255 {
		return
	}

	visited := make([]bool, width*height)
	visited[0] = true
	curr := make([]int32, 1, 64)
	curr[0] = 0
	next := make([]int32, 0, 64)
	w := int32(width)

	for len(curr) > 0 {
		next = next[:0]
		for _, idx := range curr {
			x := int(idx) % width
			y := int(idx) / width
			fdc := byte(filledColor)

			step := func(nidx int32) {
				if visited[nidx] {
					return
				}
				if skin[nidx] == fillColor {
					visited[nidx] = true
					next = append(next, nidx)
				} else if skin[nidx] != 255 {
					fdc = skin[nidx]
				}
			}

			if x > 0 {
				step(idx - 1)
			}
			if x < width-1 {
				step(idx + 1)
			}
			if y > 0 {
				step(idx - w)
			}
			if y < height-1 {
				step(idx + w)
			}
			skin[idx] = fdc
		}
		curr, next = next, curr
	}
}

func loadSkin(name string, width, height int32, buf io.Reader) (*texture.Texture, *texture.Texture, error) {
	data := make([]byte, int64(width)*int64(height))
	if _, err := io.ReadFull(buf, data); err != nil {
		return nil, nil, err
	}
	floodFillSkin(data, int(width), int(height))
	if fullBright(data) {
		fbtn := name + "_glow"
		fbtf := texture.TexPrefPad | texture.TexPrefFullBright
		tf := texture.TexPrefPad | texture.TexPrefNoBright
		t := texture.NewTexture(width, height, tf, name, texture.ColorTypeIndexed, data)
		fbt := texture.NewTexture(width, height, fbtf, fbtn, texture.ColorTypeIndexed, data)
		return t, fbt, nil
	}
	tf := texture.TexPrefPad
	t := texture.NewTexture(width, height, tf, name, texture.ColorTypeIndexed, data)
	return t, nil, nil
}

// SkinFrame returns the index within Textures[skin] active at time t.
func (q *Model) SkinFrame(skin int, t float64) int {
	if skin < 0 || skin >= len(q.Textures) || len(q.Textures[skin]) <= 1 {
		return 0
	}
	if math.IsNaN(t) || math.IsInf(t, 0) {
		return 0
	}
	n := len(q.Textures[skin])
	if skin < len(q.SkinIntervals) && len(q.SkinIntervals[skin]) == n {
		intervals := q.SkinIntervals[skin]
		fullInterval := float64(intervals[n-1])
		if fullInterval > 0 && !math.IsNaN(fullInterval) && !math.IsInf(fullInterval, 0) {
			qVal := t / fullInterval
			if math.IsNaN(qVal) || math.IsInf(qVal, 0) {
				return 0
			}
			target := t - math.Floor(qVal)*fullInterval
			for i, iv := range intervals {
				if target < float64(iv) {
					return i
				}
			}
			return n - 1
		}
	}
	const fallbackInterval = 0.1
	fullInterval := fallbackInterval * float64(n)
	qVal := t / fullInterval
	if math.IsNaN(qVal) || math.IsInf(qVal, 0) {
		return 0
	}
	rem := t - math.Floor(qVal)*fullInterval
	idx := int(rem / fallbackInterval)
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

// Pose returns the pose index within the model's pose array for the given frame at time t.
func (q *Model) Pose(frame int, t float64) int {
	if len(q.Frames) == 0 {
		return 0
	}
	if frame < 0 || frame >= len(q.Frames) {
		frame = 0
	}
	f := &q.Frames[frame]
	if f.NumPoses <= 1 {
		return f.FirstPose
	}
	interval := float64(f.Interval)
	if interval <= 0 || math.IsNaN(interval) || math.IsInf(interval, 0) {
		interval = 0.1
	}
	fullInterval := interval * float64(f.NumPoses)
	if fullInterval <= 0 || math.IsNaN(fullInterval) || math.IsInf(fullInterval, 0) {
		return f.FirstPose
	}
	qVal := t / fullInterval
	if math.IsNaN(qVal) || math.IsInf(qVal, 0) {
		return f.FirstPose
	}
	rem := t - math.Floor(qVal)*fullInterval
	offset := int(rem / interval)
	if offset < 0 {
		offset = 0
	} else if offset >= f.NumPoses {
		offset = f.NumPoses - 1
	}
	return f.FirstPose + offset
}

type Frame struct {
	FirstPose int
	NumPoses  int
	Interval  float32
}

type frame struct {
	fg       []frameGroup
	interval float32
}

type frameGroup struct {
	af aliasFrame
	fv []frameVertex
}

func isFiniteVec3(v [3]float32) bool {
	for _, c := range v {
		f := float64(c)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return false
		}
	}
	return true
}

func load(name string, buf io.ReadSeeker) (*Model, error) {
	return loadWithOptions(name, buf, qm.LoadOptions{})
}

func loadWithOptions(name string, buf io.ReadSeeker, opts qm.LoadOptions) (*Model, error) {
	mod := &Model{
		name: name,
	}

	h := header{}
	err := binary.Read(buf, binary.LittleEndian, &h)
	if err != nil {
		return nil, err
	}
	if h.ID != Magic {
		return nil, fmt.Errorf("%s has wrong magic number (0x%x should be 0x%x)", name, uint32(h.ID), uint32(Magic))
	}
	if h.Version != aliasVersion {
		return nil, fmt.Errorf("%s has wrong version number (%d should be %d)", name, h.Version, aliasVersion)
	}
	if h.SkinWidth <= 0 || h.SkinHeight <= 0 || h.SkinWidth > MaxSkinDimension || h.SkinHeight > MaxSkinDimension {
		return nil, fmt.Errorf("model %s has invalid skin dimensions: %dx%d", name, h.SkinWidth, h.SkinHeight)
	}
	if h.SkinHeight > 480 {
		slog.Debug("model has a skin taller than 480", slog.String("name", name))
	}
	if h.VerticeCount <= 0 {
		return nil, fmt.Errorf("model %s has no vertices", name)
	}
	if h.VerticeCount > MaxAliasVerts {
		return nil, fmt.Errorf("model %s has too many vertices", name)
	}
	if h.TriangleCount <= 0 {
		return nil, fmt.Errorf("model %s has no triangles", name)
	}
	if h.TriangleCount > MaxAliasTris {
		return nil, fmt.Errorf("model %s has too many triangles", name)
	}
	if h.FrameCount < 1 || h.FrameCount > MaxAliasFrames {
		return nil, fmt.Errorf("model %s has invalid # of frames: %d", name, h.FrameCount)
	}
	if h.SkinCount < 1 || h.SkinCount > MaxAliasSkins {
		return nil, fmt.Errorf("model %s has invalid # of skins: %d", name, h.SkinCount)
	}
	if !isFiniteVec3(h.Scale) {
		return nil, fmt.Errorf("model %s has non-finite scale: %v", name, h.Scale)
	}
	if !isFiniteVec3(h.Translate) {
		return nil, fmt.Errorf("model %s has non-finite translate: %v", name, h.Translate)
	}
	mod.SkinCount = int(h.SkinCount)
	mod.Scale = vec.Vec3{h.Scale[0], h.Scale[1], h.Scale[2]}
	mod.Translate = vec.Vec3{h.Translate[0], h.Translate[1], h.Translate[2]}
	mod.SyncType = int(h.SyncType)
	mod.flags = (int(h.Flags & 0xff))

	skinSize := int64(h.SkinWidth) * int64(h.SkinHeight)
	for i := int32(0); i < h.SkinCount; i++ { // See Mod_LoadAllSkins
		skinType := int32(0)
		err := binary.Read(buf, binary.LittleEndian, &skinType)
		if err != nil {
			return nil, err
		}
		if skinType == ALIAS_SKIN_SINGLE {
			if opts.SkipRenderData {
				if _, err := buf.Seek(skinSize, io.SeekCurrent); err != nil {
					return nil, err
				}
				continue
			}
			tn := fmt.Sprintf("%s:frame%d", name, i)
			t, fbt, err := loadSkin(tn, h.SkinWidth, h.SkinHeight, buf)
			if err != nil {
				return nil, err
			}
			mod.Textures = append(mod.Textures, []*texture.Texture{t})
			if fbt != nil {
				mod.FBTextures = append(mod.FBTextures, []*texture.Texture{fbt})
			} else {
				mod.FBTextures = append(mod.FBTextures, []*texture.Texture{})
			}
			mod.SkinIntervals = append(mod.SkinIntervals, nil)
		} else {
			skinCount := int32(1)
			err = binary.Read(buf, binary.LittleEndian, &skinCount)
			if err != nil {
				return nil, err
			}
			if skinCount < 1 || skinCount > MaxAliasGroupSkins {
				return nil, fmt.Errorf("model %s has invalid # of group skins: %d", name, skinCount)
			}
			if opts.SkipRenderData {
				// Skip skinCount float32 intervals plus skinCount raw skins.
				if _, err := buf.Seek(int64(skinCount)*(4+skinSize), io.SeekCurrent); err != nil {
					return nil, err
				}
				continue
			}
			skinInterval := make([]float32, skinCount)
			if err := binary.Read(buf, binary.LittleEndian, &skinInterval); err != nil {
				return nil, err
			}
			skins := make([]*texture.Texture, skinCount)
			fbSkins := make([]*texture.Texture, skinCount)
			hasFB := false
			for j := int32(0); j < skinCount; j++ {
				tn := fmt.Sprintf("%s:frame%d_%d", name, i, j)
				t, fbt, err := loadSkin(tn, h.SkinWidth, h.SkinHeight, buf)
				if err != nil {
					return nil, err
				}
				skins[j] = t
				fbSkins[j] = fbt
				if fbt != nil {
					hasFB = true
				}
			}
			mod.Textures = append(mod.Textures, skins)
			if hasFB {
				mod.FBTextures = append(mod.FBTextures, fbSkins)
			} else {
				mod.FBTextures = append(mod.FBTextures, []*texture.Texture{})
			}
			mod.SkinIntervals = append(mod.SkinIntervals, skinInterval)
		}
	}

	var texCoords []textureCoord
	var triangles []triangle
	if opts.SkipRenderData {
		skipBytes := int64(h.VerticeCount)*int64(binary.Size(skinVertex{})) +
			int64(h.TriangleCount)*int64(binary.Size(triangle{}))
		if _, err := buf.Seek(skipBytes, io.SeekCurrent); err != nil {
			return nil, err
		}
	} else {
		rawCoords := make([]skinVertex, h.VerticeCount)
		if err := binary.Read(buf, binary.LittleEndian, rawCoords); err != nil {
			return nil, err
		}
		texCoords = make([]textureCoord, h.VerticeCount)
		for i := int32(0); i < h.VerticeCount; i++ {
			texCoords[i] = textureCoord{
				onSeam: rawCoords[i].OnSeam != 0,
				s:      (float32(rawCoords[i].S) + 0.5) / float32(h.SkinWidth),
				t:      (float32(rawCoords[i].T) + 0.5) / float32(h.SkinHeight),
			}
		}

		triangles = make([]triangle, h.TriangleCount)
		if err := binary.Read(buf, binary.LittleEndian, triangles); err != nil {
			return nil, err
		}
		for i := range triangles {
			t := &triangles[i]
			for _, v := range t.Vertices {
				if v < 0 || v >= h.VerticeCount {
					return nil, fmt.Errorf("model %s has triangle vertex index out of bounds: %d", name, v)
				}
			}
		}
	}

	mod.poseCount = 0
	fs := make([]frame, h.FrameCount)
	for i := int32(0); i < h.FrameCount; i++ {
		frameType := int32(0)
		if err := binary.Read(buf, binary.LittleEndian, &frameType); err != nil {
			slog.Warn("TODO: ERR")
			return nil, err
		}
		groupFrames := int32(1)
		fs[i].interval = 0.1
		if frameType != ALIAS_SINGLE {
			slog.Debug("Load", slog.Any("FrameType", frameType), slog.String("Name", name))
			fg := aliasFrameGroup{}
			if err := binary.Read(buf, binary.LittleEndian, &fg); err != nil {
				slog.Warn("TODO: ERR")
				return nil, err
			}
			if fg.FrameCount < 1 || fg.FrameCount > MaxAliasFrames {
				return nil, fmt.Errorf("model %s has invalid # of group frames: %d", name, fg.FrameCount)
			}
			groupFrames = fg.FrameCount
			intervals := make([]float32, fg.FrameCount)
			if err := binary.Read(buf, binary.LittleEndian, intervals); err != nil {
				slog.Warn("TODO: ERR")
				return nil, err
			}
			// This should be able to support variable frame rates. It does not look
			// like any engine supports it but all just read the first.
			if intervals[0] > 0 && !math.IsInf(float64(intervals[0]), 0) {
				fs[i].interval = intervals[0]
			}
		}
		if mod.poseCount+groupFrames > MaxAliasPoses {
			return nil, fmt.Errorf("model %s has too many poses: %d", name, mod.poseCount+groupFrames)
		}
		mod.poseCount += groupFrames
		fs[i].fg = make([]frameGroup, groupFrames)
		for fgi := range fs[i].fg {
			fg := &fs[i].fg[fgi]
			if err := binary.Read(buf, binary.LittleEndian, &(fg.af)); err != nil {
				slog.Warn("TODO: ERR")
				return nil, err
			}
			fg.fv = make([]frameVertex, h.VerticeCount)
			if err := binary.Read(buf, binary.LittleEndian, fg.fv); err != nil {
				slog.Warn("TODO: ERR", slog.Any("fgi", fgi), slog.Any("groupFrames", groupFrames))
				return nil, err
			}
			for _, v := range fg.fv {
				if int(v.LightNormalIndex) >= len(avertexNormals) {
					return nil, fmt.Errorf("Normals out of bounds")
				}
			}
		}
	}

	if err := calcFrames(mod, &h, fs); err != nil {
		return nil, err
	}
	if !opts.SkipRenderData {
		mod.setupBuffers(fs, texCoords, triangles)
	}

	return mod, nil
}

type aliasmesh struct {
	s         float32
	t         float32
	vertindex uint16
}

func aNormal(f float32) byte {
	return byte(int8(math.Round(127 * float64(f))))
}

func (m *Model) setupBuffers(frames []frame, texCoords []textureCoord, triangles []triangle) {
	maxVerts := len(triangles) * 3
	indices := make([]uint16, 0, maxVerts)
	desc := make([]aliasmesh, 0, min(maxVerts, len(texCoords)*2))
	// Each original vertex can produce at most two mesh vertices: unmodified
	// (slot 0) and back-side seam-shifted (slot 1). Entries store index+1 so
	// 0 means unassigned.
	lookup := make([][2]uint32, len(texCoords))

	for i := range triangles {
		t := &triangles[i]
		for j := range 3 {
			idx := uint16(t.Vertices[j])
			tcoord := texCoords[idx]
			seam := 0
			// Check for back side
			if t.FacesFront == 0 && tcoord.onSeam {
				tcoord.s += 0.5
				seam = 1
			}

			if v := lookup[idx][seam]; v != 0 {
				indices = append(indices, uint16(v-1))
			} else {
				v = uint32(len(desc))
				lookup[idx][seam] = v + 1
				indices = append(indices, uint16(v))
				desc = append(desc, aliasmesh{
					vertindex: idx,
					s:         tcoord.s,
					t:         tcoord.t,
				})
			}
		}
	}

	m.IndiceCount = len(indices)
	m.vertexElementArrayBufferData = indices

	m.VerticeCount = len(desc)
	sizeofMeshPos := int(m.poseCount) * m.VerticeCount * 8 // 4 uint8 + 4 int8
	sizeofTS := m.VerticeCount * 8                         // 2 float32
	vboBuf := bytes.NewBuffer(make([]byte, 0, sizeofMeshPos+sizeofTS))
	for fi := range frames {
		f := &frames[fi]
		for gi := range f.fg {
			fg := &f.fg[gi]
			for _, d := range desc {
				fv := &fg.fv[d.vertindex]
				av := avertexNormals[fv.LightNormalIndex]
				buf := [8]byte{
					fv.PackedPosition[0], fv.PackedPosition[1], fv.PackedPosition[2], 1,
					aNormal(av[0]), aNormal(av[1]), aNormal(av[2]), 0}
				vboBuf.Write(buf[:])
			}
		}
	}

	m.STOffset = vboBuf.Len()
	for _, d := range desc {
		var buf [8]byte
		binary.NativeEndian.PutUint32(buf[0:4], math.Float32bits(d.s))
		binary.NativeEndian.PutUint32(buf[4:8], math.Float32bits(d.t))
		vboBuf.Write(buf[:])
	}

	m.vertexArrayBufferData = vboBuf.Bytes()
}

// TakeBuffers returns the CPU-side vertex and element index buffer data
// and clears the internal staging slices so they can be garbage collected.
func (m *Model) TakeBuffers() (vertices []byte, indices []uint16) {
	vertices = m.vertexArrayBufferData
	indices = m.vertexElementArrayBufferData
	m.vertexArrayBufferData = nil
	m.vertexElementArrayBufferData = nil
	return vertices, indices
}

func calcFrames(mod *Model, pheader *header, frames []frame) error {
	mins := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	maxs := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}

	mod.Frames = make([]Frame, len(frames))

	var radius float64
	var yawRadius float64
	firstPose := 0
	for i := range frames {
		f := &frames[i]
		mod.Frames[i] = Frame{
			FirstPose: firstPose,
			NumPoses:  len(f.fg),
			Interval:  f.interval,
		}
		firstPose += len(f.fg)
		for j := range f.fg {
			fg := &f.fg[j]
			for k := range fg.fv {
				fv := &fg.fv[k]
				vx := float64(fv.PackedPosition[0])*float64(pheader.Scale[0]) + float64(pheader.Translate[0])
				vy := float64(fv.PackedPosition[1])*float64(pheader.Scale[1]) + float64(pheader.Translate[1])
				vz := float64(fv.PackedPosition[2])*float64(pheader.Scale[2]) + float64(pheader.Translate[2])

				mins[0] = min(mins[0], vx)
				mins[1] = min(mins[1], vy)
				mins[2] = min(mins[2], vz)
				maxs[0] = max(maxs[0], vx)
				maxs[1] = max(maxs[1], vy)
				maxs[2] = max(maxs[2], vz)

				dist := vx*vx + vy*vy
				if yawRadius < dist {
					yawRadius = dist
				}
				dist += vz * vz
				if radius < dist {
					radius = dist
				}
			}
		}
	}
	mod.mins = vec.Vec3{float32(mins[0]), float32(mins[1]), float32(mins[2])}
	mod.maxs = vec.Vec3{float32(maxs[0]), float32(maxs[1]), float32(maxs[2])}
	mod.Radius = float32(math.Sqrt(radius))
	mod.YawRadius = float32(math.Sqrt(yawRadius))

	if !isFiniteVec3(mod.mins) || !isFiniteVec3(mod.maxs) ||
		math.IsNaN(float64(mod.Radius)) || math.IsInf(float64(mod.Radius), 0) ||
		math.IsNaN(float64(mod.YawRadius)) || math.IsInf(float64(mod.YawRadius), 0) {
		return fmt.Errorf("model %s has non-finite bounds", mod.name)
	}
	return nil
}
