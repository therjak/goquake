// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"os"
	"path/filepath"
	"testing"

	"goquake/cbuf"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/filesystem"
	kc "goquake/keycode"
	"goquake/keys"
)

func TestApplyEarlyCvars(t *testing.T) {
	w := cvar.New("vid_width", "800", cvar.ARCHIVE)
	h := cvar.New("vid_height", "600", cvar.ARCHIVE)
	fs := cvar.New("vid_fullscreen", "0", cvar.ARCHIVE)
	vsync := cvar.New("vid_vsync", "0", cvar.ARCHIVE)
	fsaa := cvar.New("vid_fsaa", "0", cvar.ARCHIVE)
	other := cvar.New("sensitivity", "3", cvar.ARCHIVE)

	allowed := map[string]*cvar.Cvar{
		"vid_width":      w,
		"vid_height":     h,
		"vid_fullscreen": fs,
		"vid_vsync":      vsync,
		"vid_fsaa":       fsaa,
	}

	script := `
unbindall
bind "SPACE" "+jump"
sensitivity "10"
// vid_width "640"
vid_width "1920"
vid_height "1080"; wait; set vid_fullscreen "1"
seta vid_vsync "1"
VID_FSAA 4
vid_restart
`

	applyEarlyCvars(script, allowed)

	if got := w.String(); got != "1920" {
		t.Errorf("vid_width = %q, want %q", got, "1920")
	}
	if got := h.String(); got != "1080" {
		t.Errorf("vid_height = %q, want %q", got, "1080")
	}
	if got := fs.String(); got != "1" {
		t.Errorf("vid_fullscreen = %q, want %q", got, "1")
	}
	if got := vsync.String(); got != "1" {
		t.Errorf("vid_vsync = %q, want %q", got, "1")
	}
	if got := fsaa.String(); got != "4" {
		t.Errorf("vid_fsaa = %q, want %q", got, "4")
	}
	if got := other.String(); got != "3" {
		t.Errorf("sensitivity = %q, want %q (unlisted cvar should not be modified)", got, "3")
	}
}

func TestReadEarlyVideoCvarsPrecedence(t *testing.T) {
	baseDir := t.TempDir()
	id1Dir := filepath.Join(baseDir, "id1")
	if err := os.MkdirAll(id1Dir, 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	if err := os.WriteFile(filepath.Join(id1Dir, "config.cfg"), []byte(
		"vid_width \"1280\"\nvid_height \"720\"\nvid_fullscreen \"1\"\nvid_vsync \"1\"\nvid_borderless \"1\"\nvid_desktopfullscreen \"1\"\nvid_fsaa \"4\"\n",
	), 0o644); err != nil {
		t.Fatalf("WriteFile config.cfg: %v", err)
	}
	if err := os.WriteFile(filepath.Join(id1Dir, "autoexec.cfg"), []byte(
		"vid_width \"1600\"\nvid_height \"900\"\n",
	), 0o644); err != nil {
		t.Fatalf("WriteFile autoexec.cfg: %v", err)
	}

	prevBase := filesystem.BaseDir()
	filesystem.UseBaseDir(baseDir)
	t.Cleanup(func() {
		if prevBase != "" {
			filesystem.UseBaseDir(prevBase)
		}
	})

	origVals := map[*cvar.Cvar]string{
		cvars.VideoBorderLess:        cvars.VideoBorderLess.String(),
		cvars.VideoDesktopFullscreen: cvars.VideoDesktopFullscreen.String(),
		cvars.VideoFsaa:              cvars.VideoFsaa.String(),
		cvars.VideoFullscreen:        cvars.VideoFullscreen.String(),
		cvars.VideoHeight:            cvars.VideoHeight.String(),
		cvars.VideoVerticalSync:      cvars.VideoVerticalSync.String(),
		cvars.VideoWidth:             cvars.VideoWidth.String(),
	}
	t.Cleanup(func() {
		for cv, v := range origVals {
			cv.SetByString(v)
		}
	})

	for cv := range origVals {
		cv.Reset()
	}

	readEarlyVideoCvars()

	if got := cvars.VideoWidth.String(); got != "1600" {
		t.Errorf("vid_width = %q, want %q", got, "1600")
	}
	if got := cvars.VideoHeight.String(); got != "900" {
		t.Errorf("vid_height = %q, want %q", got, "900")
	}
	if got := cvars.VideoFullscreen.String(); got != "1" {
		t.Errorf("vid_fullscreen = %q, want %q", got, "1")
	}
	if got := cvars.VideoVerticalSync.String(); got != "1" {
		t.Errorf("vid_vsync = %q, want %q", got, "1")
	}
	if got := cvars.VideoBorderLess.String(); got != "1" {
		t.Errorf("vid_borderless = %q, want %q", got, "1")
	}
	if got := cvars.VideoDesktopFullscreen.String(); got != "1" {
		t.Errorf("vid_desktopfullscreen = %q, want %q", got, "1")
	}
	if got := cvars.VideoFsaa.String(); got != "4" {
		t.Errorf("vid_fsaa = %q, want %q", got, "4")
	}
}

func TestAddModeDeduplicatesExactMatchesOnly(t *testing.T) {
	prev := append([]DisplayMode(nil), availableDisplayModes...)
	t.Cleanup(func() {
		availableDisplayModes = prev
	})
	availableDisplayModes = nil

	inputs := []DisplayMode{
		{1920, 1200},
		{1920, 1200}, // duplicate (e.g. different refresh rate)
		{1920, 1080}, // same width, different height
		{1440, 900},
		{1280, 1024},
		{1280, 960},  // same width, different height
		{1280, 720},  // same width, different height
		{1280, 720},  // duplicate
		{960, 720},   // different width, same height
	}
	for _, m := range inputs {
		addMode(m.Width, m.Height)
	}

	want := []DisplayMode{
		{1920, 1200},
		{1920, 1080},
		{1440, 900},
		{1280, 1024},
		{1280, 960},
		{1280, 720},
		{960, 720},
	}
	if len(availableDisplayModes) != len(want) {
		t.Fatalf("len(availableDisplayModes) = %d, want %d (%v)", len(availableDisplayModes), len(want), availableDisplayModes)
	}
	for i := range want {
		if availableDisplayModes[i] != want[i] {
			t.Errorf("availableDisplayModes[%d] = %v, want %v", i, availableDisplayModes[i], want[i])
		}
	}
}

func TestCheckDisplayMode(t *testing.T) {
	origModes := availableDisplayModes
	origDesktopFS := cvars.VideoDesktopFullscreen.String()
	t.Cleanup(func() {
		availableDisplayModes = origModes
		cvars.VideoDesktopFullscreen.SetByString(origDesktopFS)
	})

	availableDisplayModes = []DisplayMode{
		{Width: 1920, Height: 1080},
		{Width: 1280, Height: 720},
	}

	tests := []struct {
		name              string
		width             int32
		height            int32
		fullscreen        bool
		desktopFullscreen string
		want              bool
	}{
		{
			name:              "valid windowed custom size",
			width:             1000,
			height:            700,
			fullscreen:        false,
			desktopFullscreen: "0",
			want:              true,
		},
		{
			name:              "too small windowed",
			width:             300,
			height:            200,
			fullscreen:        false,
			desktopFullscreen: "0",
			want:              false,
		},
		{
			name:              "valid exclusive fullscreen",
			width:             1280,
			height:            720,
			fullscreen:        true,
			desktopFullscreen: "0",
			want:              true,
		},
		{
			name:              "invalid exclusive fullscreen custom size",
			width:             1000,
			height:            700,
			fullscreen:        true,
			desktopFullscreen: "0",
			want:              false,
		},
		{
			name:              "desktop fullscreen allows custom size",
			width:             1000,
			height:            700,
			fullscreen:        true,
			desktopFullscreen: "1",
			want:              true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cvars.VideoDesktopFullscreen.SetByString(tc.desktopFullscreen)
			if got := checkDisplayMode(tc.width, tc.height, tc.fullscreen); got != tc.want {
				t.Errorf("checkDisplayMode(%d, %d, %v) = %v, want %v", tc.width, tc.height, tc.fullscreen, got, tc.want)
			}
		})
	}
}

func TestApplyVideoStateToCvars(t *testing.T) {
	origVals := map[*cvar.Cvar]string{
		cvars.VideoBorderLess:        cvars.VideoBorderLess.String(),
		cvars.VideoDesktopFullscreen: cvars.VideoDesktopFullscreen.String(),
		cvars.VideoFullscreen:        cvars.VideoFullscreen.String(),
		cvars.VideoHeight:            cvars.VideoHeight.String(),
		cvars.VideoVerticalSync:      cvars.VideoVerticalSync.String(),
		cvars.VideoWidth:             cvars.VideoWidth.String(),
	}
	origChanged := videoChanged
	t.Cleanup(func() {
		for cv, v := range origVals {
			cv.SetByString(v)
		}
		videoChanged = origChanged
	})

	cvars.VideoWidth.SetByString("1920")
	cvars.VideoHeight.SetByString("1080")
	cvars.VideoFullscreen.SetByString("1")
	cvars.VideoVerticalSync.SetByString("1")
	cvars.VideoBorderLess.SetByString("1")
	cvars.VideoDesktopFullscreen.SetByString("1")

	applyVideoStateToCvars(videoState{
		width:             1280,
		height:            720,
		fullscreen:        false,
		vsync:             false,
		borderless:        false,
		desktopFullscreen: false,
	})

	if got := cvars.VideoWidth.String(); got != "1280" {
		t.Errorf("vid_width = %q, want %q", got, "1280")
	}
	if got := cvars.VideoHeight.String(); got != "720" {
		t.Errorf("vid_height = %q, want %q", got, "720")
	}
	if got := cvars.VideoFullscreen.String(); got != "0" {
		t.Errorf("vid_fullscreen = %q, want %q", got, "0")
	}
	if got := cvars.VideoVerticalSync.String(); got != "0" {
		t.Errorf("vid_vsync = %q, want %q", got, "0")
	}
	if got := cvars.VideoBorderLess.String(); got != "0" {
		t.Errorf("vid_borderless = %q, want %q", got, "0")
	}
	if got := cvars.VideoDesktopFullscreen.String(); got != "0" {
		t.Errorf("vid_desktopfullscreen = %q, want %q", got, "0")
	}
}

func TestVidRestartAndTestRejectInvalidMode(t *testing.T) {
	origW := cvars.VideoWidth.String()
	origH := cvars.VideoHeight.String()
	origFS := cvars.VideoFullscreen.String()
	origDesktopFS := cvars.VideoDesktopFullscreen.String()
	origLocked := videoLocked
	origChanged := videoChanged
	t.Cleanup(func() {
		cvars.VideoWidth.SetByString(origW)
		cvars.VideoHeight.SetByString(origH)
		cvars.VideoFullscreen.SetByString(origFS)
		cvars.VideoDesktopFullscreen.SetByString(origDesktopFS)
		videoLocked = origLocked
		videoChanged = origChanged
	})

	cvars.VideoDesktopFullscreen.SetByString("0")
	cvars.VideoFullscreen.SetByString("0")
	cvars.VideoWidth.SetByString("100")
	cvars.VideoHeight.SetByString("100")
	videoLocked = false
	videoChanged = true

	applied, err := vidRestart()
	if err != nil {
		t.Fatalf("vidRestart() unexpected error: %v", err)
	}
	if applied {
		t.Fatalf("vidRestart() applied = true, want false for invalid mode")
	}

	if err := vidTest(cbuf.Arguments{}); err != nil {
		t.Fatalf("vidTest() unexpected error: %v", err)
	}
}

func TestShouldGrabMouse(t *testing.T) {
	tests := []struct {
		name string
		dest keys.Destination
		mode int
		want bool
	}{
		{"game windowed", keys.Game, MS_WINDOWED, true},
		{"game fullscreen", keys.Game, MS_FULLSCREEN, true},
		{"message windowed", keys.Message, MS_WINDOWED, true},
		{"console windowed", keys.Console, MS_WINDOWED, false},
		{"console fullscreen", keys.Console, MS_FULLSCREEN, true},
		{"menu windowed", keys.Menu, MS_WINDOWED, false},
		{"menu fullscreen", keys.Menu, MS_FULLSCREEN, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldGrabMouse(tc.dest, tc.mode); got != tc.want {
				t.Errorf("shouldGrabMouse(%v, %d) = %v, want %v", tc.dest, tc.mode, got, tc.want)
			}
		})
	}
}

func TestShouldApplyWindowResize(t *testing.T) {
	tests := []struct {
		name       string
		w, h       int
		curW, curH int
		want       bool
	}{
		{"zero width", 0, 600, 800, 600, false},
		{"zero height", 800, 0, 800, 600, false},
		{"negative size", -1, -1, 800, 600, false},
		{"unchanged size", 800, 600, 800, 600, false},
		{"width changed", 1280, 600, 800, 600, true},
		{"height changed", 800, 720, 800, 600, true},
		{"both changed", 1280, 720, 800, 600, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := shouldApplyWindowResize(tc.w, tc.h, tc.curW, tc.curH); got != tc.want {
				t.Errorf("shouldApplyWindowResize(%d, %d, %d, %d) = %v, want %v", tc.w, tc.h, tc.curW, tc.curH, got, tc.want)
			}
		})
	}
}

func TestFocusLostClearsHeldKeys(t *testing.T) {
	origDown := keyDown
	t.Cleanup(func() {
		keyDown = origDown
	})

	keyDown[kc.ALT] = true
	keyDown[kc.KeyCode('w')] = true

	Key_ClearStates()

	if keyDown[kc.ALT] || keyDown[kc.KeyCode('w')] {
		t.Fatalf("expected held keys to be cleared on focus loss")
	}
}
