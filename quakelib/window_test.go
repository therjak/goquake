// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"goquake/cbuf"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/filesystem"
	kc "goquake/keycode"
	"goquake/keys"
	"goquake/menu"
	"goquake/window"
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

type fakeVideoWindow struct {
	mode          window.Mode
	width, height int
	desktopW      int
	desktopH      int
	vsync         bool
	vsyncOK       bool
	bpp           int
	minimized     bool
	focused       bool
	skipUpdates   bool
	modes         []window.DisplayMode
	setModeCalls  int
	swapCalls     int
	shutdownCalls int
}

func (f *fakeVideoWindow) SetMode(m window.Mode) (bool, error) {
	f.setModeCalls++
	f.mode = m
	if m.Fullscreen && m.DesktopFullscreen && f.desktopW > 0 && f.desktopH > 0 {
		f.width, f.height = f.desktopW, f.desktopH
	} else {
		f.width, f.height = int(m.Width), int(m.Height)
	}
	return false, nil
}

func (f *fakeVideoWindow) Size() (int, int)        { return f.width, f.height }
func (f *fakeVideoWindow) Fullscreen() bool        { return f.mode.Fullscreen }
func (f *fakeVideoWindow) DesktopFullscreen() bool { return f.mode.Fullscreen && f.mode.DesktopFullscreen }
func (f *fakeVideoWindow) VSync() bool             { return f.vsync }
func (f *fakeVideoWindow) SetVSync(enabled bool) bool {
	if !f.vsyncOK {
		return false
	}
	f.vsync = enabled
	return true
}
func (f *fakeVideoWindow) BPP() int                       { return f.bpp }
func (f *fakeVideoWindow) Minimized() bool                { return f.minimized }
func (f *fakeVideoWindow) InputFocus() bool               { return f.focused }
func (f *fakeVideoWindow) DisplayModes() []window.DisplayMode { return f.modes }
func (f *fakeVideoWindow) DesktopMode() (window.DisplayMode, error) {
	return window.DisplayMode{Width: int32(f.desktopW), Height: int32(f.desktopH)}, nil
}
func (f *fakeVideoWindow) SetSkipUpdates(skip bool) { f.skipUpdates = skip }
func (f *fakeVideoWindow) EndRendering() {
	if !f.skipUpdates {
		f.swapCalls++
	}
}
func (f *fakeVideoWindow) Shutdown() { f.shutdownCalls++ }

func setupFakeVideoWindow(t *testing.T, fw *fakeVideoWindow) {
	t.Helper()
	origWin := vidWindow
	origUpdateSize := screenUpdateSize
	origModal := modalMessageFunc
	origModes := availableDisplayModes
	origLocked := videoLocked
	origChanged := videoChanged
	origSwapControl := glSwapControl
	origState := activeVideoState
	origModestate := modestate
	origScreenW, origScreenH, origNumPages := screen.width, screen.height, screen.numPages
	origVals := map[*cvar.Cvar]string{
		cvars.VideoBorderLess:        cvars.VideoBorderLess.String(),
		cvars.VideoDesktopFullscreen: cvars.VideoDesktopFullscreen.String(),
		cvars.VideoFullscreen:        cvars.VideoFullscreen.String(),
		cvars.VideoHeight:            cvars.VideoHeight.String(),
		cvars.VideoVerticalSync:      cvars.VideoVerticalSync.String(),
		cvars.VideoWidth:             cvars.VideoWidth.String(),
	}

	vidWindow = fw
	availableDisplayModes = fw.modes
	screenUpdateSize = func(w, h int) {
		screen.width = w
		screen.height = h
	}
	videoLocked = false
	videoChanged = false

	t.Cleanup(func() {
		vidWindow = origWin
		screenUpdateSize = origUpdateSize
		modalMessageFunc = origModal
		availableDisplayModes = origModes
		videoLocked = origLocked
		glSwapControl = origSwapControl
		activeVideoState = origState
		modestate = origModestate
		screen.width = origScreenW
		screen.height = origScreenH
		screen.numPages = origNumPages
		for cv, v := range origVals {
			cv.SetByString(v)
		}
		videoChanged = origChanged
	})
}

func TestVidTestRevertsAllSettingsOnReject(t *testing.T) {
	fw := &fakeVideoWindow{
		desktopW: 1920,
		desktopH: 1080,
		vsyncOK:  true,
		bpp:      32,
		modes: []window.DisplayMode{
			{Width: 1920, Height: 1080},
			{Width: 1280, Height: 720},
		},
	}
	setupFakeVideoWindow(t, fw)

	// Start in 800x600 windowed, vsync off, borderless off, desktopfullscreen off.
	cvars.VideoWidth.SetByString("800")
	cvars.VideoHeight.SetByString("600")
	cvars.VideoFullscreen.SetByString("0")
	cvars.VideoVerticalSync.SetByString("0")
	cvars.VideoBorderLess.SetByString("0")
	cvars.VideoDesktopFullscreen.SetByString("0")
	videoChanged = true
	if applied, err := vidRestart(); err != nil || !applied {
		t.Fatalf("initial vidRestart() = (%v, %v), want (true, nil)", applied, err)
	}

	// Propose changing all settings and reject the modal prompt.
	cvars.VideoWidth.SetByString("1280")
	cvars.VideoHeight.SetByString("720")
	cvars.VideoFullscreen.SetByString("1")
	cvars.VideoVerticalSync.SetByString("1")
	cvars.VideoBorderLess.SetByString("1")
	cvars.VideoDesktopFullscreen.SetByString("1")

	prompted := false
	modalMessageFunc = func(_ string, _ time.Duration) (bool, error) {
		prompted = true
		return false, nil
	}

	if err := vidTest(cbuf.Arguments{}); err != nil {
		t.Fatalf("vidTest() error: %v", err)
	}
	if !prompted {
		t.Fatalf("expected modal confirmation prompt")
	}

	if w, h := fw.Size(); w != 800 || h != 600 {
		t.Errorf("window size = %dx%d, want 800x600", w, h)
	}
	if fw.Fullscreen() {
		t.Errorf("Fullscreen() = true, want false")
	}
	if fw.VSync() {
		t.Errorf("VSync() = true, want false")
	}
	if fw.mode.Borderless {
		t.Errorf("Borderless = true, want false")
	}
	if fw.mode.DesktopFullscreen {
		t.Errorf("DesktopFullscreen = true, want false")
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

func TestSyncVideoCvarsPreservesSizeInDesktopFullscreen(t *testing.T) {
	fw := &fakeVideoWindow{
		desktopW: 2560,
		desktopH: 1440,
		vsyncOK:  true,
		bpp:      32,
	}
	setupFakeVideoWindow(t, fw)

	cvars.VideoWidth.SetByString("1024")
	cvars.VideoHeight.SetByString("768")
	cvars.VideoFullscreen.SetByString("1")
	cvars.VideoDesktopFullscreen.SetByString("1")
	videoChanged = true

	if applied, err := vidRestart(); err != nil || !applied {
		t.Fatalf("vidRestart() = (%v, %v), want (true, nil)", applied, err)
	}

	if w, h := fw.Size(); w != 2560 || h != 1440 {
		t.Errorf("window size = %dx%d, want 2560x1440", w, h)
	}
	if got := cvars.VideoWidth.String(); got != "1024" {
		t.Errorf("vid_width = %q, want %q (should preserve windowed size)", got, "1024")
	}
	if got := cvars.VideoHeight.String(); got != "768" {
		t.Errorf("vid_height = %q, want %q (should preserve windowed size)", got, "768")
	}

	// Unapplied resolution edits while in desktop fullscreen must be reverted on syncVideoCvars.
	cvars.VideoWidth.SetByString("640")
	cvars.VideoHeight.SetByString("480")
	syncVideoCvars()
	if got := cvars.VideoWidth.String(); got != "1024" {
		t.Errorf("vid_width after syncVideoCvars = %q, want %q", got, "1024")
	}
	if got := cvars.VideoHeight.String(); got != "768" {
		t.Errorf("vid_height after syncVideoCvars = %q, want %q", got, "768")
	}
	if videoChanged {
		t.Errorf("videoChanged = true after syncVideoCvars, want false")
	}
}

func TestToggleFullScreenWithFakeWindow(t *testing.T) {
	fw := &fakeVideoWindow{
		desktopW: 1920,
		desktopH: 1080,
		vsyncOK:  true,
		bpp:      32,
		modes:    []window.DisplayMode{{Width: 1280, Height: 720}},
	}
	setupFakeVideoWindow(t, fw)

	cvars.VideoWidth.SetByString("1280")
	cvars.VideoHeight.SetByString("720")
	cvars.VideoFullscreen.SetByString("0")
	cvars.VideoDesktopFullscreen.SetByString("0")
	videoChanged = true
	if _, err := vidRestart(); err != nil {
		t.Fatalf("vidRestart() error: %v", err)
	}

	toggleFullScreen()
	if !fw.Fullscreen() || cvars.VideoFullscreen.String() != "1" {
		t.Fatalf("expected fullscreen after first toggle, got fw=%v cvar=%q", fw.Fullscreen(), cvars.VideoFullscreen.String())
	}

	toggleFullScreen()
	if fw.Fullscreen() || cvars.VideoFullscreen.String() != "0" {
		t.Fatalf("expected windowed after second toggle, got fw=%v cvar=%q", fw.Fullscreen(), cvars.VideoFullscreen.String())
	}
}

func TestVidRestartFailsWithoutWindow(t *testing.T) {
	origWin := vidWindow
	origW := cvars.VideoWidth.String()
	origH := cvars.VideoHeight.String()
	origFS := cvars.VideoFullscreen.String()
	origLocked := videoLocked
	origChanged := videoChanged
	t.Cleanup(func() {
		vidWindow = origWin
		cvars.VideoWidth.SetByString(origW)
		cvars.VideoHeight.SetByString(origH)
		cvars.VideoFullscreen.SetByString(origFS)
		videoLocked = origLocked
		videoChanged = origChanged
	})

	vidWindow = nil
	cvars.VideoWidth.SetByString("800")
	cvars.VideoHeight.SetByString("600")
	cvars.VideoFullscreen.SetByString("0")
	videoLocked = false
	videoChanged = true

	applied, err := vidRestart()
	if applied || err == nil {
		t.Fatalf("vidRestart() = (%v, %v), want (false, non-nil error)", applied, err)
	}
}

func TestResolveInitVideoMode(t *testing.T) {
	origModes := availableDisplayModes
	t.Cleanup(func() {
		availableDisplayModes = origModes
	})
	availableDisplayModes = []DisplayMode{
		{Width: 1920, Height: 1080},
		{Width: 1280, Height: 720},
		{Width: 800, Height: 600},
	}

	baseCfg := func() initVideoConfig {
		return initVideoConfig{
			desktop:        DisplayMode{Width: 1920, Height: 1080},
			cvarWidth:      800,
			cvarHeight:     600,
			cvarFullscreen: false,
			cvarDesktopFS:  false,
			cvarFsaa:       0,
			cmdWidth:       -1,
			cmdHeight:      -1,
			cmdFsaa:        -1,
		}
	}

	tests := []struct {
		name  string
		setup func(*initVideoConfig)
		want  resolvedVideoMode
	}{
		{
			name: "cmd fsaa overrides cvar fsaa",
			setup: func(c *initVideoConfig) {
				c.cvarFsaa = 2
				c.cmdFsaa = 8
			},
			want: resolvedVideoMode{width: 800, height: 600, fullscreen: false, desktopFullscreen: false, fsaa: 8},
		},
		{
			name: "cmd fsaa zero disables cvar fsaa",
			setup: func(c *initVideoConfig) {
				c.cvarFsaa = 4
				c.cmdFsaa = 0
			},
			want: resolvedVideoMode{width: 800, height: 600, fullscreen: false, desktopFullscreen: false, fsaa: 0},
		},
		{
			name: "negative cvar fsaa clamped to zero",
			setup: func(c *initVideoConfig) {
				c.cvarFsaa = -2
			},
			want: resolvedVideoMode{width: 800, height: 600, fullscreen: false, desktopFullscreen: false, fsaa: 0},
		},
		{
			name: "explicit fullscreen dimensions disable desktop fullscreen",
			setup: func(c *initVideoConfig) {
				c.cvarDesktopFS = true
				c.cmdWidth = 1280
				c.cmdHeight = 720
				c.cmdFullscreen = true
			},
			want: resolvedVideoMode{width: 1280, height: 720, fullscreen: true, desktopFullscreen: false, fsaa: 0},
		},
		{
			name: "invalid explicit fullscreen dimensions fall back to cvar desktop fullscreen",
			setup: func(c *initVideoConfig) {
				c.cvarWidth = 1024
				c.cvarHeight = 768
				c.cvarFullscreen = true
				c.cvarDesktopFS = true
				c.cmdWidth = 1000
				c.cmdHeight = 700
				c.cmdFullscreen = true
			},
			want: resolvedVideoMode{width: 1024, height: 768, fullscreen: true, desktopFullscreen: true, fsaa: 0},
		},
		{
			name: "explicit windowed dimensions preserve desktop fullscreen preference",
			setup: func(c *initVideoConfig) {
				c.cvarDesktopFS = true
				c.cmdWidth = 1024
				c.cmdHeight = 768
				c.cmdWindow = true
			},
			want: resolvedVideoMode{width: 1024, height: 768, fullscreen: false, desktopFullscreen: true, fsaa: 0},
		},
		{
			name: "fullscreen flag without dimensions preserves desktop fullscreen",
			setup: func(c *initVideoConfig) {
				c.cvarDesktopFS = true
				c.cmdFullscreen = true
			},
			want: resolvedVideoMode{width: 800, height: 600, fullscreen: true, desktopFullscreen: true, fsaa: 0},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			tc.setup(&cfg)
			got := resolveInitVideoMode(cfg)
			if got != tc.want {
				t.Errorf("resolveInitVideoMode() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestMenuItemVerticalSyncRespectsSwapControl(t *testing.T) {
	origSwapControl := glSwapControl
	origVSync := cvars.VideoVerticalSync.String()
	origChanged := videoChanged
	t.Cleanup(func() {
		glSwapControl = origSwapControl
		cvars.VideoVerticalSync.SetByString(origVSync)
		videoChanged = origChanged
	})

	item := &MenuItemVerticalSync{}

	cvars.VideoVerticalSync.SetByString("0")
	videoChanged = false
	glSwapControl = false
	item.Left()
	item.Right()
	item.Enter()
	if cvars.VideoVerticalSync.Bool() {
		t.Fatalf("expected vid_vsync unchanged when glSwapControl=false")
	}
	if videoChanged {
		t.Fatalf("expected videoChanged=false when glSwapControl=false")
	}

	glSwapControl = true
	item.Enter()
	if !cvars.VideoVerticalSync.Bool() {
		t.Fatalf("expected vid_vsync=true after toggle when glSwapControl=true")
	}
	if !videoChanged {
		t.Fatalf("expected videoChanged=true after toggle")
	}
	item.Right()
	if cvars.VideoVerticalSync.Bool() {
		t.Fatalf("expected vid_vsync=false after second toggle")
	}
}

func TestVideoMenuAcceptAndLeaveSyncCvars(t *testing.T) {
	fw := &fakeVideoWindow{
		desktopW: 1920,
		desktopH: 1080,
		vsyncOK:  true,
		bpp:      32,
		modes: []window.DisplayMode{
			{Width: 1920, Height: 1080},
			{Width: 1280, Height: 720},
		},
	}
	setupFakeVideoWindow(t, fw)

	origMenuState := qmenu.state
	origKeyDest := keyDestination
	t.Cleanup(func() {
		qmenu.state = origMenuState
		keyDestination = origKeyDest
	})

	// Establish active 1280x720 windowed mode.
	cvars.VideoWidth.SetByString("1280")
	cvars.VideoHeight.SetByString("720")
	cvars.VideoFullscreen.SetByString("0")
	cvars.VideoDesktopFullscreen.SetByString("0")
	videoChanged = true
	if applied, err := vidRestart(); err != nil || !applied {
		t.Fatalf("initial vidRestart() = (%v, %v), want (true, nil)", applied, err)
	}

	// Leaving video menu via toggleMenu discards unapplied cvar edits.
	qmenu.state = menu.Video
	keyDestination = keys.Menu
	cvars.VideoWidth.SetByString("1920")
	cvars.VideoHeight.SetByString("1080")
	toggleMenu()
	if got := cvars.VideoWidth.String(); got != "1280" {
		t.Errorf("vid_width after toggleMenu = %q, want %q", got, "1280")
	}
	if videoChanged {
		t.Errorf("videoChanged = true after toggleMenu, want false")
	}

	// MenuItemVideoAccept rejects invalid mode, syncs cvars, and keeps video menu open.
	qmenu.state = menu.Video
	keyDestination = keys.Menu
	cvars.VideoWidth.SetByString("100")
	cvars.VideoHeight.SetByString("100")
	(&MenuItemVideoAccept{}).Enter()
	if qmenu.state != menu.Video {
		t.Errorf("qmenu.state = %d after invalid accept, want menu.Video (%d)", qmenu.state, menu.Video)
	}
	if got := cvars.VideoWidth.String(); got != "1280" {
		t.Errorf("vid_width after invalid accept = %q, want %q", got, "1280")
	}
	if videoChanged {
		t.Errorf("videoChanged = true after invalid accept, want false")
	}

	// MenuItemVideoAccept applies valid mode and exits menu.
	cvars.VideoWidth.SetByString("1920")
	cvars.VideoHeight.SetByString("1080")
	(&MenuItemFullscreen{}).Enter()
	(&MenuItemVerticalSync{}).Enter()
	(&MenuItemVideoAccept{}).Enter()
	if qmenu.state != menu.None || keyDestination != keys.Game {
		t.Errorf("after valid accept: menu=%d dest=%v, want None/Game", qmenu.state, keyDestination)
	}
	if w, h := fw.Size(); w != 1920 || h != 1080 {
		t.Errorf("window size = %dx%d, want 1920x1080", w, h)
	}
	if !fw.Fullscreen() {
		t.Errorf("Fullscreen() = false after same-frame toggle + accept, want true")
	}
	if !fw.VSync() {
		t.Errorf("VSync() = false after same-frame toggle + accept, want true")
	}
	if videoChanged {
		t.Errorf("videoChanged = true after valid accept, want false")
	}
}
