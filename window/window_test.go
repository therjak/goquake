// SPDX-License-Identifier: GPL-2.0-or-later

package window

import (
	"errors"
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

type fakeModeWindow struct {
	flags           uint32
	width, height   int32
	x, y            int32
	displayMode     sdl.DisplayMode
	failFullscreen  func(flags uint32) error
	failDisplayMode func(mode *sdl.DisplayMode) error
	setSizeCalls    int
}

func (f *fakeModeWindow) GetFlags() uint32              { return f.flags }
func (f *fakeModeWindow) GetSize() (int32, int32)       { return f.width, f.height }
func (f *fakeModeWindow) GetPosition() (int32, int32)   { return f.x, f.y }
func (f *fakeModeWindow) GetDisplayMode() (sdl.DisplayMode, error) {
	return f.displayMode, nil
}
func (f *fakeModeWindow) SetFullscreen(flags uint32) error {
	if f.failFullscreen != nil {
		if err := f.failFullscreen(flags); err != nil {
			return err
		}
	}
	f.flags &^= sdl.WINDOW_FULLSCREEN_DESKTOP
	f.flags |= flags
	return nil
}
func (f *fakeModeWindow) SetSize(w, h int32) {
	f.setSizeCalls++
	f.width, f.height = w, h
}
func (f *fakeModeWindow) SetPosition(x, y int32) { f.x, f.y = x, y }
func (f *fakeModeWindow) SetDisplayMode(mode *sdl.DisplayMode) error {
	if f.failDisplayMode != nil {
		if err := f.failDisplayMode(mode); err != nil {
			return err
		}
	}
	if mode != nil {
		f.displayMode = *mode
	}
	return nil
}
func (f *fakeModeWindow) SetBordered(bordered bool) {
	if bordered {
		f.flags &^= sdl.WINDOW_BORDERLESS
	} else {
		f.flags |= sdl.WINDOW_BORDERLESS
	}
}

func TestApplyWindowModeRollbackOnSetDisplayModeError(t *testing.T) {
	origDM := sdl.DisplayMode{W: 1920, H: 1080, RefreshRate: 60}
	fw := &fakeModeWindow{
		flags:       sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_FULLSCREEN,
		width:       1920,
		height:      1080,
		x:           0,
		y:           0,
		displayMode: origDM,
		failDisplayMode: func(mode *sdl.DisplayMode) error {
			if mode.W == 1280 {
				return errors.New("display mode failed")
			}
			return nil
		},
	}

	err := applyWindowMode(fw, Mode{
		Width:      1280,
		Height:     720,
		Fullscreen: true,
		Borderless: true,
	}, func(w, h int32) *sdl.DisplayMode {
		return &sdl.DisplayMode{W: w, H: h, RefreshRate: 60}
	}, true)
	if err == nil {
		t.Fatalf("expected error from applyWindowMode")
	}

	if fw.width != 1920 || fw.height != 1080 {
		t.Errorf("size = %dx%d, want 1920x1080", fw.width, fw.height)
	}
	if fw.x != 0 || fw.y != 0 {
		t.Errorf("pos = (%d,%d), want (0,0)", fw.x, fw.y)
	}
	if !isFullscreen(fw.flags) || isDesktopFullscreen(fw.flags) {
		t.Errorf("flags = %#x, want exclusive fullscreen restored", fw.flags)
	}
	if fw.flags&sdl.WINDOW_BORDERLESS != 0 {
		t.Errorf("expected bordered state restored")
	}
	if fw.displayMode != origDM {
		t.Errorf("displayMode = %+v, want %+v", fw.displayMode, origDM)
	}
}

func TestApplyWindowModeRollbackOnSetFullscreenError(t *testing.T) {
	fw := &fakeModeWindow{
		flags:  sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_BORDERLESS,
		width:  1024,
		height: 768,
		x:      120,
		y:      80,
		failFullscreen: func(flags uint32) error {
			if flags != 0 {
				return errors.New("fullscreen failed")
			}
			return nil
		},
	}

	err := applyWindowMode(fw, Mode{
		Width:             1920,
		Height:            1080,
		Fullscreen:        true,
		DesktopFullscreen: true,
		Borderless:        false,
	}, func(int32, int32) *sdl.DisplayMode { return nil }, true)
	if err == nil {
		t.Fatalf("expected error from applyWindowMode")
	}

	if fw.width != 1024 || fw.height != 768 {
		t.Errorf("size = %dx%d, want 1024x768", fw.width, fw.height)
	}
	if fw.x != 120 || fw.y != 80 {
		t.Errorf("pos = (%d,%d), want (120,80)", fw.x, fw.y)
	}
	if isFullscreen(fw.flags) {
		t.Errorf("flags = %#x, want windowed restored", fw.flags)
	}
	if fw.flags&sdl.WINDOW_BORDERLESS == 0 {
		t.Errorf("expected borderless flag restored")
	}
}

func TestApplyWindowModeNoRollbackBeforeMutation(t *testing.T) {
	fw := &fakeModeWindow{
		flags:  sdl.WINDOW_OPENGL | sdl.WINDOW_SHOWN | sdl.WINDOW_FULLSCREEN,
		width:  1920,
		height: 1080,
		failFullscreen: func(flags uint32) error {
			return errors.New("exit fullscreen failed")
		},
	}

	err := applyWindowMode(fw, Mode{Width: 800, Height: 600}, func(int32, int32) *sdl.DisplayMode { return nil }, true)
	if err == nil {
		t.Fatalf("expected error from applyWindowMode")
	}
	if fw.setSizeCalls != 0 {
		t.Errorf("setSizeCalls = %d, want 0 when exiting fullscreen failed before mutation", fw.setSizeCalls)
	}
}
