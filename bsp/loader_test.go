// SPDX-License-Identifier: GPL-2.0-or-later

package bsp

import (
	"bytes"
	"encoding/binary"
	"testing"

	qm "goquake/model"
)

func TestQLit(t *testing.T) {
	litData := make([]byte, 4)
	litData[0] = 'Q'
	litData[1] = 'L'
	litData[2] = 'I'
	litData[3] = 'T'
	buf := bytes.NewReader(litData)
	var magic uint32
	binary.Read(buf, binary.LittleEndian, &magic)
	if qlit != magic {
		t.Error("qlit != litdata")
	}
}

var m qm.Model = &Model{}

func TestHandleAnimations_NormalCycle(t *testing.T) {
	f0 := &Texture{name: "+0wall"}
	f1 := &Texture{name: "+1wall"}
	f2 := &Texture{name: "+2wall"}
	plain := &Texture{name: "brick"}

	if err := handleAnimations([]*Texture{nil, plain, f2, f0, f1, nil}); err != nil {
		t.Fatalf("handleAnimations returned error: %v", err)
	}

	if plain.AnimTotal != 0 || plain.AnimNext != nil || plain.AlternateAnims != nil {
		t.Fatalf("non-animated texture was modified: %+v", plain)
	}

	frames := []*Texture{f0, f1, f2}
	for i, f := range frames {
		if f.AnimTotal != 6 {
			t.Errorf("frame %d: AnimTotal = %d, want 6", i, f.AnimTotal)
		}
		if f.AnimMin != i*2 || f.AnimMax != (i+1)*2 {
			t.Errorf("frame %d: AnimMin/Max = %d/%d, want %d/%d", i, f.AnimMin, f.AnimMax, i*2, (i+1)*2)
		}
		wantNext := frames[(i+1)%len(frames)]
		if f.AnimNext != wantNext {
			t.Errorf("frame %d: AnimNext = %v, want %v", i, f.AnimNext, wantNext)
		}
		if f.AlternateAnims != nil {
			t.Errorf("frame %d: AlternateAnims = %v, want nil", i, f.AlternateAnims)
		}
	}
}

func TestHandleAnimations_NormalAndAlternateCaseInsensitive(t *testing.T) {
	n0 := &Texture{name: "+0butn"}
	n1 := &Texture{name: "+1BUTN"}
	a0 := &Texture{name: "+AButn"}
	a1 := &Texture{name: "+bbutn"}

	if err := handleAnimations([]*Texture{n0, n1, a0, a1}); err != nil {
		t.Fatalf("handleAnimations returned error: %v", err)
	}

	for i, f := range []*Texture{n0, n1} {
		if f.AnimTotal != 4 || f.AnimMin != i*2 || f.AnimMax != (i+1)*2 {
			t.Errorf("normal frame %d: got total=%d min=%d max=%d", i, f.AnimTotal, f.AnimMin, f.AnimMax)
		}
		if f.AlternateAnims != a0 {
			t.Errorf("normal frame %d: AlternateAnims = %v, want %v", i, f.AlternateAnims, a0)
		}
	}
	if n0.AnimNext != n1 || n1.AnimNext != n0 {
		t.Errorf("normal AnimNext cycle broken: n0->%v, n1->%v", n0.AnimNext, n1.AnimNext)
	}

	for i, f := range []*Texture{a0, a1} {
		if f.AnimTotal != 4 || f.AnimMin != i*2 || f.AnimMax != (i+1)*2 {
			t.Errorf("alt frame %d: got total=%d min=%d max=%d", i, f.AnimTotal, f.AnimMin, f.AnimMax)
		}
		if f.AlternateAnims != n0 {
			t.Errorf("alt frame %d: AlternateAnims = %v, want %v", i, f.AlternateAnims, n0)
		}
	}
	if a0.AnimNext != a1 || a1.AnimNext != a0 {
		t.Errorf("alt AnimNext cycle broken: a0->%v, a1->%v", a0.AnimNext, a1.AnimNext)
	}
}

func TestHandleAnimations_AlternateOnly(t *testing.T) {
	a0 := &Texture{name: "+afoo"}
	a1 := &Texture{name: "+bfoo"}

	if err := handleAnimations([]*Texture{a0, a1}); err != nil {
		t.Fatalf("handleAnimations returned error: %v", err)
	}
	if a0.AnimTotal != 4 || a0.AnimNext != a1 || a1.AnimNext != a0 {
		t.Fatalf("unexpected alt-only chain: a0=%+v a1=%+v", a0, a1)
	}
	if a0.AlternateAnims != nil || a1.AlternateAnims != nil {
		t.Errorf("expected nil AlternateAnims for alt-only sequence")
	}
}

func TestHandleAnimations_Errors(t *testing.T) {
	tests := []struct {
		name     string
		textures []*Texture
	}{
		{
			name:     "invalid frame char",
			textures: []*Texture{{name: "+zfoo"}},
		},
		{
			name:     "short name",
			textures: []*Texture{{name: "+"}},
		},
		{
			name:     "missing normal frame",
			textures: []*Texture{{name: "+0foo"}, {name: "+2foo"}},
		},
		{
			name:     "missing alternate frame",
			textures: []*Texture{{name: "+afoo"}, {name: "+cfoo"}},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if err := handleAnimations(tc.textures); err == nil {
				t.Errorf("expected error for %s, got nil", tc.name)
			}
		})
	}
}
