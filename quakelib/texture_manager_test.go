// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"runtime"
	"testing"
	"weak"

	"goquake/texture"
)

func TestTexMgrWeakActiveTexturesGC(t *testing.T) {
	tm := &texMgr{
		activeTextures: make(map[weak.Pointer[texture.Texture]]struct{}),
	}

	kept := texture.NewTexture(16, 16, texture.TexPrefNone, "kept", texture.ColorTypeRGBA, nil)
	tm.addActiveTexture(kept)

	func() {
		ephemeral := texture.NewTexture(32, 32, texture.TexPrefNone, "ephemeral", texture.ColorTypeRGBA, nil)
		tm.addActiveTexture(ephemeral)
	}()

	// Trigger GC cycles so the ephemeral texture is collected and its weak pointer becomes nil.
	for range 5 {
		runtime.GC()
	}

	texels, _ := tm.getTextureUsage()
	if got := len(tm.activeTextures); got != 1 {
		t.Fatalf("expected 1 active texture after GC, got %d", got)
	}
	if want := kept.Texels(); texels != want {
		t.Fatalf("expected %d texels for kept texture, got %d", want, texels)
	}

	tm.currentTexture[0] = kept
	tm.FreeTexture(kept)
	if got := len(tm.activeTextures); got != 0 {
		t.Fatalf("expected 0 active textures after FreeTexture, got %d", got)
	}
	if tm.currentTexture[0] != nil {
		t.Fatalf("expected currentTexture[0] to be cleared after FreeTexture")
	}

	runtime.KeepAlive(kept)
}
