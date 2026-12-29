// SPDX-License-Identifier: GPL-2.0-or-later

package window

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestFullscreenFlags(t *testing.T) {
	tests := []struct {
		name               string
		flags              uint32
		wantFullscreen     bool
		wantDesktopFullscr bool
	}{
		{
			name:               "windowed",
			flags:              sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN,
			wantFullscreen:     false,
			wantDesktopFullscr: false,
		},
		{
			name:               "exclusive fullscreen",
			flags:              sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_FULLSCREEN,
			wantFullscreen:     true,
			wantDesktopFullscr: false,
		},
		{
			name:               "desktop fullscreen",
			flags:              sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_FULLSCREEN_DESKTOP,
			wantFullscreen:     true,
			wantDesktopFullscr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isFullscreen(tc.flags); got != tc.wantFullscreen {
				t.Errorf("isFullscreen(%#x) = %v, want %v", tc.flags, got, tc.wantFullscreen)
			}
			if got := isDesktopFullscreen(tc.flags); got != tc.wantDesktopFullscr {
				t.Errorf("isDesktopFullscreen(%#x) = %v, want %v", tc.flags, got, tc.wantDesktopFullscr)
			}
		})
	}
}

func TestFullscreenFlagsSelection(t *testing.T) {
	tests := []struct {
		name              string
		fullscreen        bool
		desktopFullscreen bool
		want              uint32
	}{
		{
			name:              "windowed with desktop fullscreen disabled",
			fullscreen:        false,
			desktopFullscreen: false,
			want:              0,
		},
		{
			name:              "windowed with desktop fullscreen enabled",
			fullscreen:        false,
			desktopFullscreen: true,
			want:              0,
		},
		{
			name:              "exclusive fullscreen",
			fullscreen:        true,
			desktopFullscreen: false,
			want:              sdl.WINDOW_FULLSCREEN,
		},
		{
			name:              "desktop fullscreen",
			fullscreen:        true,
			desktopFullscreen: true,
			want:              sdl.WINDOW_FULLSCREEN_DESKTOP,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := fullscreenFlags(tc.fullscreen, tc.desktopFullscreen); got != tc.want {
				t.Errorf("fullscreenFlags(%v, %v) = %#x, want %#x", tc.fullscreen, tc.desktopFullscreen, got, tc.want)
			}
		})
	}
}

func TestMinimizedFlags(t *testing.T) {
	tests := []struct {
		name  string
		flags uint32
		want  bool
	}{
		{
			name:  "shown and not minimized",
			flags: sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN,
			want:  false,
		},
		{
			name:  "minimized while shown flag still set",
			flags: sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_MINIMIZED,
			want:  true,
		},
		{
			name:  "minimized without shown flag",
			flags: sdl.WINDOW_OPENGL | sdl.WINDOW_MINIMIZED,
			want:  true,
		},
		{
			name:  "hidden",
			flags: sdl.WINDOW_OPENGL | sdl.WINDOW_HIDDEN,
			want:  true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isMinimized(tc.flags); got != tc.want {
				t.Errorf("isMinimized(%#x) = %v, want %v", tc.flags, got, tc.want)
			}
		})
	}
}

func TestHasGLDebug(t *testing.T) {
	tests := []struct {
		name        string
		major       int32
		minor       int32
		hasKHRDebug bool
		want        bool
	}{
		{
			name:        "gl 3.3 without KHR_debug",
			major:       3,
			minor:       3,
			hasKHRDebug: false,
			want:        false,
		},
		{
			name:        "gl 3.3 with KHR_debug",
			major:       3,
			minor:       3,
			hasKHRDebug: true,
			want:        true,
		},
		{
			name:        "gl 4.2 without KHR_debug",
			major:       4,
			minor:       2,
			hasKHRDebug: false,
			want:        false,
		},
		{
			name:        "gl 4.3 without KHR_debug",
			major:       4,
			minor:       3,
			hasKHRDebug: false,
			want:        true,
		},
		{
			name:        "gl 4.6 without KHR_debug",
			major:       4,
			minor:       6,
			hasKHRDebug: false,
			want:        true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := hasGLDebug(tc.major, tc.minor, tc.hasKHRDebug); got != tc.want {
				t.Errorf("hasGLDebug(%d, %d, %v) = %v, want %v", tc.major, tc.minor, tc.hasKHRDebug, got, tc.want)
			}
		})
	}
}

func TestDedupeDisplayModes(t *testing.T) {
	in := []DisplayMode{
		{1920, 1200},
		{1920, 1200}, // duplicate (e.g. different refresh rate)
		{1280, 720},  // out of order
		{1920, 1080}, // same width, different height
		{1440, 900},
		{1280, 1024},
		{1280, 960}, // same width, different height
		{1280, 720}, // non-adjacent duplicate
		{960, 720},  // different width, same height
		{1920, 1080}, // non-adjacent duplicate
	}
	got := dedupeDisplayModes(in)
	want := []DisplayMode{
		{1920, 1200},
		{1920, 1080},
		{1440, 900},
		{1280, 1024},
		{1280, 960},
		{1280, 720},
		{960, 720},
	}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("got[%d] = %v, want %v", i, got[i], want[i])
		}
	}
}

func TestFilterDisplayModes(t *testing.T) {
	in := []sdl.DisplayMode{
		{Format: sdl.PIXELFORMAT_RGB888, W: 1920, H: 1080, RefreshRate: 144},
		{Format: sdl.PIXELFORMAT_RGB888, W: 1920, H: 1080, RefreshRate: 60},
		{Format: sdl.PIXELFORMAT_RGB888, W: 1280, H: 720, RefreshRate: 60},
		{Format: sdl.PIXELFORMAT_RGB565, W: 1920, H: 1080, RefreshRate: 60},
		{Format: sdl.PIXELFORMAT_RGB565, W: 1024, H: 768, RefreshRate: 60},
	}

	got := filterDisplayModes(in, sdl.PIXELFORMAT_RGB888, true)
	want := []DisplayMode{
		{1920, 1080},
		{1280, 720},
	}
	if len(got) != len(want) {
		t.Fatalf("filtered len = %d, want %d (%v)", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("filtered[%d] = %v, want %v", i, got[i], want[i])
		}
	}

	gotUnfiltered := filterDisplayModes(in, 0, false)
	wantUnfiltered := []DisplayMode{
		{1920, 1080},
		{1280, 720},
		{1024, 768},
	}
	if len(gotUnfiltered) != len(wantUnfiltered) {
		t.Fatalf("unfiltered len = %d, want %d (%v)", len(gotUnfiltered), len(wantUnfiltered), gotUnfiltered)
	}
	for i := range wantUnfiltered {
		if gotUnfiltered[i] != wantUnfiltered[i] {
			t.Errorf("unfiltered[%d] = %v, want %v", i, gotUnfiltered[i], wantUnfiltered[i])
		}
	}
}

func TestVsyncEnabled(t *testing.T) {
	if vsyncEnabled(0) {
		t.Errorf("vsyncEnabled(0) = true, want false")
	}
	if !vsyncEnabled(1) {
		t.Errorf("vsyncEnabled(1) = false, want true")
	}
	if !vsyncEnabled(-1) {
		t.Errorf("vsyncEnabled(-1) = false, want true (adaptive vsync)")
	}
}

func TestNilAndZeroWindowSafety(t *testing.T) {
	for _, w := range []*Window{nil, {}} {
		if width, height := w.Size(); width != 0 || height != 0 {
			t.Errorf("Size() = (%d, %d), want (0, 0)", width, height)
		}
		if w.Fullscreen() {
			t.Errorf("Fullscreen() = true, want false")
		}
		if w.DesktopFullscreen() {
			t.Errorf("DesktopFullscreen() = true, want false")
		}
		if w.VSync() {
			t.Errorf("VSync() = true, want false")
		}
		if w.SetVSync(true) {
			t.Errorf("SetVSync(true) = true, want false")
		}
		if w.InputFocus() {
			t.Errorf("InputFocus() = true, want false")
		}
		if w.Minimized() {
			t.Errorf("Minimized() = true, want false")
		}
		if bpp := w.BPP(); bpp != 32 {
			t.Errorf("BPP() = %d, want 32", bpp)
		}
		w.SetSkipUpdates(true)
		w.EndRendering()
		w.Shutdown()
	}
	var nilWin *Window
	if created, err := nilWin.SetMode(Mode{Width: 640, Height: 480}); created || err == nil {
		t.Errorf("(*Window)(nil).SetMode() = (%v, %v), want (false, non-nil error)", created, err)
	}
}
