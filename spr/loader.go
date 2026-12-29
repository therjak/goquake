// SPDX-License-Identifier: GPL-2.0-or-later

package spr

import (
	"encoding/binary"
	"fmt"
	"io"

	"goquake/filesystem"
	"goquake/math/vec"
	qm "goquake/model"
	"goquake/palette"
	"goquake/texture"

	"github.com/chewxy/math32"
)

func init() {
	qm.Register(Magic, loadM)
}

type Model struct {
	name string
	mins vec.Vec3
	maxs vec.Vec3

	FrameCount int // numframes
	SyncType   int

	Data Sprite
}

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
	return 0
}

func loadM(name string, file filesystem.File, opts qm.LoadOptions) ([]qm.Model, error) {
	mod, err := loadWithOptions(name, file, opts)
	if err != nil {
		return nil, err
	}
	return []qm.Model{mod}, nil
}

// TODO: move into Model
type Sprite struct {
	Type      SpriteType
	MaxWidth  int32
	MaxHeight int32
	// FrameCount int32 -> just look at len(Frames)
	Frames []*RawFrame
}

type RawFrame struct {
	// if len(Frames) == 1 => Frame otherwise FrameGroup
	Frames []*Frame
}

func (r *RawFrame) Frame(t float32) *Frame {
	if len(r.Frames) == 0 {
		return nil
	}
	if len(r.Frames) == 1 {
		// SPR_SINGLE
		return r.Frames[0]
	}
	lastFrame := r.Frames[len(r.Frames)-1]
	fullInterval := lastFrame.interval
	if fullInterval <= 0 {
		return r.Frames[0]
	}
	target := t - math32.Floor(t/fullInterval)*fullInterval
	for _, f := range r.Frames {
		if target < f.interval {
			return f
		}
	}
	return lastFrame
}

type Frame struct {
	interval float32
	Up       float32
	Down     float32
	Left     float32
	Right    float32
	Texture  *texture.Texture
}

const (
	maxSpriteDimension = 4096
	maxSpriteFrames    = 4096
)

func load(name string, buf io.Reader) (*Model, error) {
	return loadWithOptions(name, buf, qm.LoadOptions{})
}

func loadWithOptions(name string, buf io.Reader, opts qm.LoadOptions) (*Model, error) {
	mod := &Model{
		name: name,
	}
	h := header{}
	err := binary.Read(buf, binary.LittleEndian, &h)
	if err != nil {
		return nil, err
	}
	if h.Name != [4]byte{'I', 'D', 'S', 'P'} {
		return nil, fmt.Errorf("%s has wrong magic (%q should be %q)", name, h.Name, "IDSP")
	}
	if h.Version != spriteVersion {
		return nil, fmt.Errorf("%s has wrong version number (%d should be %d)", name, h.Version, spriteVersion)
	}
	if h.FrameCount < 1 || h.FrameCount > maxSpriteFrames {
		return nil, fmt.Errorf("Mod_LoadSpriteModel: Invalid # of frames: %v", h.FrameCount)
	}
	if h.MaxWidth <= 0 || h.MaxHeight <= 0 || h.MaxWidth > maxSpriteDimension || h.MaxHeight > maxSpriteDimension {
		return nil, fmt.Errorf("%s has invalid max dimensions (%dx%d)", name, h.MaxWidth, h.MaxHeight)
	}
	switch SpriteType(h.Typ) {
	case SPR_VP_PARALLEL_UPRIGHT, SPR_FACING_UPRIGHT, SPR_VP_PARALLEL, SPR_ORIENTED, SPR_VP_PARALLEL_ORIENTED:
	default:
		return nil, fmt.Errorf("%s has invalid sprite type (%d)", name, h.Typ)
	}
	mod.mins = vec.Vec3{
		float32(-h.MaxWidth / 2),
		float32(-h.MaxWidth / 2),
		float32(-h.MaxHeight / 2),
	}
	mod.maxs = vec.Vec3{
		float32(h.MaxWidth / 2),
		float32(h.MaxWidth / 2),
		float32(h.MaxHeight / 2),
	}
	mod.FrameCount = int(h.FrameCount)
	mod.SyncType = int(h.SyncType)

	sprite := &mod.Data
	sprite.Type = SpriteType(h.Typ)
	sprite.MaxWidth = h.MaxWidth
	sprite.MaxHeight = h.MaxHeight
	if opts.SkipRenderData {
		return mod, nil
	}
	sprite.Frames = make([]*RawFrame, 0, mod.FrameCount)

	for i := 0; i < mod.FrameCount; i++ {
		var t FrameType
		err := binary.Read(buf, binary.LittleEndian, &t)
		if err != nil {
			return nil, err
		}
		switch t {
		case SPR_SINGLE:
			r, err := readSingleFrame(buf, name, i)
			if err != nil {
				return nil, err
			}
			sprite.Frames = append(sprite.Frames, r)
		default: // SPR_GROUP
			g, err := readFrameGroup(buf, name, i)
			if err != nil {
				return nil, err
			}
			sprite.Frames = append(sprite.Frames, g)
		}
	}

	return mod, nil
}

func readSingleFrame(buf io.Reader, name string, index int) (*RawFrame, error) {
	f, err := readFrame(buf, fmt.Sprintf("%s:frame%d", name, index))
	if err != nil {
		return nil, err
	}
	r := &RawFrame{
		Frames: []*Frame{f},
	}
	return r, nil
}

func readFrameGroup(buf io.Reader, name string, index int) (*RawFrame, error) {
	var numFrames int32
	if err := binary.Read(buf, binary.LittleEndian, &numFrames); err != nil {
		return nil, err
	}
	if numFrames < 1 || numFrames > maxSpriteFrames {
		return nil, fmt.Errorf("readFrameGroup: invalid # of frames %d for %s", numFrames, name)
	}
	intervals := make([]float32, numFrames)
	if err := binary.Read(buf, binary.LittleEndian, intervals); err != nil {
		return nil, err
	}
	for i, iv := range intervals {
		if iv <= 0 || math32.IsNaN(iv) || math32.IsInf(iv, 0) {
			return nil, fmt.Errorf("readFrameGroup: invalid interval %v at index %d for %s", iv, i, name)
		}
	}
	r := &RawFrame{
		Frames: make([]*Frame, 0, numFrames),
	}
	for i := range numFrames {
		f, err := readFrame(buf, fmt.Sprintf("%s:frame%d_%d", name, index, i))
		if err != nil {
			return nil, err
		}
		f.interval = intervals[i]
		r.Frames = append(r.Frames, f)
	}
	return r, nil
}

func readFrame(buf io.Reader, frameName string) (*Frame, error) {
	var f frame
	err := binary.Read(buf, binary.LittleEndian, &f)
	if err != nil {
		return nil, err
	}
	if f.Width <= 0 || f.Height <= 0 || f.Width > maxSpriteDimension || f.Height > maxSpriteDimension {
		return nil, fmt.Errorf("readFrame: invalid frame dimensions %dx%d for %s", f.Width, f.Height, frameName)
	}
	out := &Frame{
		Up:    float32(f.Origin[1]),
		Down:  float32(f.Origin[1] - f.Height),
		Left:  float32(f.Origin[0]),
		Right: float32(f.Origin[0] + f.Width),
	}
	size := int64(f.Width) * int64(f.Height)
	data := make([]byte, size)
	if _, err := io.ReadFull(buf, data); err != nil {
		return nil, err
	}
	rgba := palette.Table.Convert(data)
	palette.AlphaEdgeFixClamp(f.Width, f.Height, rgba)
	flags := texture.TexPrefPad | texture.TexPrefAlpha | texture.TexPrefNoPicMip | texture.TexPrefClamp
	out.Texture = texture.NewTexture(f.Width, f.Height, flags, frameName, texture.ColorTypeRGBA, rgba)
	return out, nil
}
