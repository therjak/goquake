// SPDX-License-Identifier: GPL-2.0-or-later

package spr

import (
	"encoding/binary"
	"fmt"
	"io"
	"math"

	"goquake/filesystem"
	"goquake/math/vec"
	qm "goquake/model"
	"goquake/palette"
	"goquake/texture"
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

func loadM(name string, file filesystem.File) ([]qm.Model, error) {
	mod, err := load(name, file)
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

func floor(f float32) float32 {
	if f < 1 {
		return 0
	}
	x := math.Float32bits(f)
	e := uint32(x>>(32-8-1))&0xFF - 127
	// Clear the non integer bits.
	if e < 32-8-1 {
		x &^= 1<<(32-8-1-e) - 1
	}
	return math.Float32frombits(x)
}

func (r *RawFrame) Frame(t float32) *Frame {
	if len(r.Frames) == 1 {
		// SPR_SINGLE
		return r.Frames[0]
	}
	lastFrame := r.Frames[len(r.Frames)-1]
	fullInterval := lastFrame.interval
	target := t - floor(t/fullInterval)*fullInterval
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

const maxSpriteDimension = 4096

func load(name string, buf io.Reader) (*Model, error) {
	mod := &Model{
		name: name,
	}
	h := header{}
	err := binary.Read(buf, binary.LittleEndian, &h)
	if err != nil {
		return nil, err
	}
	if h.Version != spriteVersion {
		return nil, fmt.Errorf("%s has wrong version number (%d should be %d)", name, h.Version, spriteVersion)
	}
	if h.FrameCount < 1 {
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
	f, err := readFrame(buf, name, index)
	if err != nil {
		return nil, err
	}
	r := &RawFrame{
		Frames: []*Frame{f},
	}
	return r, nil
}

func readFrameGroup(buf io.Reader, name string, index int) (*RawFrame, error) {
	// See: Mod_LoadSpriteGroup
	// read int32 as numframes
	// read [numframes]float32 as intervals
	// check all interval > 0
	// for numframes
	//   read frame
	//   frame.interval = intervals[numframe]
	//   r.Frames = append(r.Frames, frame)
	return nil, fmt.Errorf("readFrameGroup: not implemented")
}

func readFrame(buf io.Reader, modName string, index int) (*Frame, error) {
	var f frame
	err := binary.Read(buf, binary.LittleEndian, &f)
	if err != nil {
		return nil, err
	}
	if f.Width <= 0 || f.Height <= 0 || f.Width > maxSpriteDimension || f.Height > maxSpriteDimension {
		return nil, fmt.Errorf("readFrame: invalid frame dimensions %dx%d for %s", f.Width, f.Height, modName)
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
	palette.AlphaEdgeFix(f.Width, f.Height, rgba)
	flags := texture.TexPrefPad | texture.TexPrefAlpha | texture.TexPrefNoPicMip
	name := fmt.Sprintf("%s:frame%d", modName, index)
	out.Texture = texture.NewTexture(f.Width, f.Height, flags, name, texture.ColorTypeRGBA, rgba)
	return out, nil
}
