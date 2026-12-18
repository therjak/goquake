// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"testing"

	"goquake/bsp"
)

func TestTextureAnimation_NonAnimated(t *testing.T) {
	tex := &bsp.Texture{}
	if got := textureAnimation(tex, 0, 1.5); got != tex {
		t.Errorf("frame 0: got %p, want %p", got, tex)
	}
	if got := textureAnimation(tex, 1, 1.5); got != tex {
		t.Errorf("frame 1: got %p, want %p", got, tex)
	}
}

func TestTextureAnimation_NormalCycle(t *testing.T) {
	f0 := &bsp.Texture{AnimTotal: 6, AnimMin: 0, AnimMax: 2}
	f1 := &bsp.Texture{AnimTotal: 6, AnimMin: 2, AnimMax: 4}
	f2 := &bsp.Texture{AnimTotal: 6, AnimMin: 4, AnimMax: 6}
	f0.AnimNext = f1
	f1.AnimNext = f2
	f2.AnimNext = f0

	tests := []struct {
		clTime float64
		want   *bsp.Texture
	}{
		{-0.5, f0},
		{0.0, f0},
		{0.19, f0},
		{0.2, f1},
		{0.39, f1},
		{0.4, f2},
		{0.59, f2},
		{0.6, f0},
		{1.4, f1},
	}

	for _, tc := range tests {
		if got := textureAnimation(f0, 0, tc.clTime); got != tc.want {
			t.Errorf("clTime=%.2f: got %p, want %p", tc.clTime, got, tc.want)
		}
	}
}

func TestTextureAnimation_Alternate(t *testing.T) {
	n0 := &bsp.Texture{AnimTotal: 4, AnimMin: 0, AnimMax: 2}
	n1 := &bsp.Texture{AnimTotal: 4, AnimMin: 2, AnimMax: 4}
	a0 := &bsp.Texture{AnimTotal: 4, AnimMin: 0, AnimMax: 2}
	a1 := &bsp.Texture{AnimTotal: 4, AnimMin: 2, AnimMax: 4}
	n0.AnimNext, n1.AnimNext = n1, n0
	a0.AnimNext, a1.AnimNext = a1, a0
	n0.AlternateAnims, n1.AlternateAnims = a0, a0
	a0.AlternateAnims, a1.AlternateAnims = n0, n0

	if got := textureAnimation(n0, 0, 0.2); got != n1 {
		t.Errorf("frame 0 at 0.2s: got %p, want n1 (%p)", got, n1)
	}
	if got := textureAnimation(n0, 1, 0.0); got != a0 {
		t.Errorf("frame 1 at 0.0s: got %p, want a0 (%p)", got, a0)
	}
	if got := textureAnimation(n0, 1, 0.2); got != a1 {
		t.Errorf("frame 1 at 0.2s: got %p, want a1 (%p)", got, a1)
	}
}

func TestTextureAnimation_FallbackWhenNoAlternate(t *testing.T) {
	n0 := &bsp.Texture{AnimTotal: 4, AnimMin: 0, AnimMax: 2}
	n1 := &bsp.Texture{AnimTotal: 4, AnimMin: 2, AnimMax: 4}
	n0.AnimNext, n1.AnimNext = n1, n0

	if got := textureAnimation(n0, 1, 0.2); got != n1 {
		t.Errorf("frame 1 without AlternateAnims: got %p, want n1 (%p)", got, n1)
	}
}

func TestTextureAnimation_MalformedChainTerminates(t *testing.T) {
	broken := &bsp.Texture{AnimTotal: 4, AnimMin: 2, AnimMax: 4} // AnimNext == nil
	if got := textureAnimation(broken, 0, 0.0); got != broken {
		t.Errorf("nil AnimNext: got %p, want %p", got, broken)
	}

	loop := &bsp.Texture{AnimTotal: 4, AnimMin: 2, AnimMax: 4}
	loop.AnimNext = loop // never matches relative == 0
	if got := textureAnimation(loop, 0, 0.0); got != loop {
		t.Errorf("unmatchable cycle: got %p, want %p", got, loop)
	}
}
