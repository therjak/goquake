// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"goquake/cbuf"
	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/filesystem"
	"goquake/keys"
	"goquake/menu"
	"goquake/window"

	"github.com/go-gl/gl/v4.6-core/gl"
)

type videoWindow interface {
	SetMode(m window.Mode) (createdContext bool, err error)
	Size() (int, int)
	Fullscreen() bool
	DesktopFullscreen() bool
	VSync() bool
	SetVSync(enabled bool) bool
	BPP() int
	Minimized() bool
	InputFocus() bool
	DisplayModes() []window.DisplayMode
	DesktopMode() (window.DisplayMode, error)
	SetSkipUpdates(skip bool)
	EndRendering()
	Shutdown()
}

type videoState struct {
	width             int32
	height            int32
	fullscreen        bool
	vsync             bool
	borderless        bool
	desktopFullscreen bool
}

var (
	vidWindow        videoWindow
	newVideoWindow   = func() (videoWindow, error) { return window.New() }
	screenUpdateSize = func(w, h int) { screen.UpdateSize(w, h) }
	modalMessageFunc = func(msg string, timeout time.Duration) (bool, error) {
		return screen.ModalMessage(msg, timeout)
	}

	videoChanged     = false
	glSwapControl    = false
	videoInitialized = false
	videoLocked      = false
	activeVideoState videoState
)

func pollWindowState() windowState {
	if vidWindow == nil {
		return windowState{}
	}
	minimized := vidWindow.Minimized()
	vidWindow.SetSkipUpdates(minimized)
	return windowState{
		focused:   vidWindow.InputFocus(),
		minimized: minimized,
	}
}

func endWindowRendering() {
	if vidWindow != nil {
		vidWindow.EndRendering()
	}
}

func videoSetMode(width, height int32, fullscreen bool) error {
	if vidWindow == nil {
		return errors.New("video window not initialized")
	}
	temp := screen.disabled
	screen.disabled = true
	defer func() {
		screen.disabled = temp
	}()

	borderless := cvars.VideoBorderLess.Bool()
	desktopFullscreen := cvars.VideoDesktopFullscreen.Bool()

	createdContext, err := vidWindow.SetMode(window.Mode{
		Width:             width,
		Height:            height,
		Fullscreen:        fullscreen,
		FSAA:              int(cvars.VideoFsaa.Value()),
		Borderless:        borderless,
		DesktopFullscreen: desktopFullscreen,
	})
	if err != nil {
		return err
	}
	if createdContext {
		setupGLState()
	}
	w, h := vidWindow.Size()
	screenUpdateSize(w, h)

	glSwapControl = vidWindow.SetVSync(cvars.VideoVerticalSync.Bool())
	screen.numPages = 2

	if vidWindow.Fullscreen() {
		modestate = MS_FULLSCREEN
	} else {
		modestate = MS_WINDOWED
	}

	stateW, stateH := width, height
	if !vidWindow.DesktopFullscreen() {
		stateW, stateH = int32(w), int32(h)
	}
	activeVideoState = videoState{
		width:             stateW,
		height:            stateH,
		fullscreen:        vidWindow.Fullscreen(),
		vsync:             vidWindow.VSync(),
		borderless:        borderless,
		desktopFullscreen: desktopFullscreen,
	}

	Key_ClearStates()

	videoChanged = true
	return nil
}

type DisplayMode = window.DisplayMode

var (
	// sorted descending by width, height
	availableDisplayModes []DisplayMode
)

func updateAvailableDisplayModes() {
	if vidWindow == nil {
		availableDisplayModes = nil
		return
	}
	availableDisplayModes = vidWindow.DisplayModes()
}

func hasDisplayMode(width, height int32) bool {
	for _, m := range availableDisplayModes {
		if m.Height == height && m.Width == width {
			return true
		}
	}
	return false
}

func validDisplayMode(width, height int32, fullscreen bool) bool {
	return validDisplayModeWithDesktop(width, height, fullscreen, cvars.VideoDesktopFullscreen.Bool())
}

func validDisplayModeWithDesktop(width, height int32, fullscreen, desktopFullscreen bool) bool {
	if fullscreen && desktopFullscreen {
		return true
	}

	if width < 320 || height < 200 {
		return false
	}

	if fullscreen && !hasDisplayMode(width, height) {
		return false
	}

	return true
}

const (
	MS_UNINIT = iota
	MS_WINDOWED
	MS_FULLSCREEN
)

var (
	modestate = MS_UNINIT
)

func shouldGrabMouse(dest keys.Destination, mode int) bool {
	switch dest {
	case keys.Console, keys.Menu:
		return mode == MS_FULLSCREEN
	case keys.Game, keys.Message:
		return true
	default:
		return false
	}
}

func updateMouseGrab() {
	if shouldGrabMouse(keyDestination, modestate) {
		inputActivate()
	} else {
		inputDeactivate(true)
	}
}

func shouldApplyWindowResize(w, h, curW, curH int) bool {
	return w > 0 && h > 0 && (w != curW || h != curH)
}

func handleWindowResize(w, h int) {
	if !shouldApplyWindowResize(w, h, screen.Width(), screen.Height()) {
		return
	}
	screenUpdateSize(w, h)
	if vidWindow != nil && !vidWindow.DesktopFullscreen() {
		activeVideoState.width = int32(w)
		activeVideoState.height = int32(h)
	}
}

func checkDisplayMode(width, height int32, fullscreen bool) bool {
	if validDisplayMode(width, height, fullscreen) {
		return true
	}
	mode := "fullscreen"
	if !fullscreen {
		mode = "windowed"
	}
	conlog.Printf("%dx%d %s is not a valid mode\n", width, height, mode)
	return false
}

func toggleFullScreen() {
	if vidWindow == nil {
		return
	}
	wantFullscreen := !vidWindow.Fullscreen()
	width := int32(cvars.VideoWidth.Value())
	height := int32(cvars.VideoHeight.Value())

	if !checkDisplayMode(width, height, wantFullscreen) {
		return
	}

	if err := videoSetMode(width, height, wantFullscreen); err != nil {
		slog.Error("Failed to toggle fullscreen", slog.Any("err", err))
		return
	}

	StatusbarChanged()
	syncVideoCvars()
	updateMouseGrab()
}

func b2s(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func init() {
	f := func(_ *cvar.Cvar) { videoChanged = true }
	cvars.VideoFullscreen.SetCallback(f)
	cvars.VideoWidth.SetCallback(f)
	cvars.VideoHeight.SetCallback(f)
	cvars.VideoVerticalSync.SetCallback(f)
	cvars.VideoDesktopFullscreen.SetCallback(f)
	cvars.VideoBorderLess.SetCallback(f)
	cvars.VideoFsaa.SetCallback(func(cv *cvar.Cvar) {
		if !videoInitialized {
			return
		}
		conlog.Printf("%s %d requires engine restart to take effect\n",
			cv.Name(), int(cv.Value()))
	})
}

func syncVideoCvars() {
	if vidWindow != nil {
		if vidWindow.DesktopFullscreen() {
			if activeVideoState.width > 0 && activeVideoState.height > 0 {
				cvars.VideoWidth.SetByString(strconv.FormatInt(int64(activeVideoState.width), 10))
				cvars.VideoHeight.SetByString(strconv.FormatInt(int64(activeVideoState.height), 10))
			}
		} else {
			w, h := vidWindow.Size()
			cvars.VideoWidth.SetByString(strconv.FormatInt(int64(w), 10))
			cvars.VideoHeight.SetByString(strconv.FormatInt(int64(h), 10))
		}
		cvars.VideoFullscreen.SetByString(b2s(vidWindow.Fullscreen()))
		cvars.VideoVerticalSync.SetByString(b2s(vidWindow.VSync()))
		cvars.VideoBorderLess.SetByString(b2s(activeVideoState.borderless))
		cvars.VideoDesktopFullscreen.SetByString(b2s(activeVideoState.desktopFullscreen))
	}

	videoChanged = false
}

func applyVideoStateToCvars(s videoState) {
	cvars.VideoWidth.SetByString(strconv.FormatInt(int64(s.width), 10))
	cvars.VideoHeight.SetByString(strconv.FormatInt(int64(s.height), 10))
	cvars.VideoFullscreen.SetByString(b2s(s.fullscreen))
	cvars.VideoVerticalSync.SetByString(b2s(s.vsync))
	cvars.VideoBorderLess.SetByString(b2s(s.borderless))
	cvars.VideoDesktopFullscreen.SetByString(b2s(s.desktopFullscreen))
}

func describeCurrentMode(_ cbuf.Arguments) error {
	if vidWindow != nil {
		w, h := vidWindow.Size()
		fs := "windowed"
		if vidWindow.Fullscreen() {
			fs = "fullscreen"
		}
		conlog.Printf("%dx%dx%d %s\n", w, h, vidWindow.BPP(), fs)
	}
	return nil
}

func describeModes(_ cbuf.Arguments) error {
	count := 0
	for _, m := range availableDisplayModes {
		conlog.Printf("  %4d x %4d\n", m.Width, m.Height)
		count++
	}
	conlog.Printf("%d modes\n", count)
	return nil
}

func init() {
	addCommand("vid_describecurrentmode", describeCurrentMode)
	addCommand("vid_describemodes", describeModes)
	addCommand("vid_unlock", vidUnlock)
	addCommand("vid_restart", func(_ cbuf.Arguments) error {
		_, err := vidRestart()
		return err
	})
	addCommand("vid_test", vidTest)
}

func vidRestart() (bool, error) {
	if videoLocked || !videoChanged {
		return false, nil
	}

	width := int32(cvars.VideoWidth.Value())
	height := int32(cvars.VideoHeight.Value())
	fullscreen := cvars.VideoFullscreen.Bool()

	if !checkDisplayMode(width, height, fullscreen) {
		return false, nil
	}

	if err := videoSetMode(width, height, fullscreen); err != nil {
		return false, err
	}

	syncVideoCvars()
	updateMouseGrab()
	return true, nil
}

func vidTest(_ cbuf.Arguments) error {
	if videoLocked || !videoChanged {
		return nil
	}
	oldState := activeVideoState

	applied, err := vidRestart()
	if err != nil {
		return err
	}
	if !applied {
		return nil
	}

	ok, err := modalMessageFunc("Would you like to keep this\nvideo mode? (y/n)\n", time.Second*5)
	if err != nil {
		return err
	}
	if !ok {
		applyVideoStateToCvars(oldState)
		videoChanged = true
		if _, err := vidRestart(); err != nil {
			return err
		}
	}
	return nil
}

func vidUnlock(_ cbuf.Arguments) error {
	videoLocked = false
	syncVideoCvars()
	return nil
}

func videoShutdown() {
	inputDeactivate(true) // from IN_Shutdown
	if videoInitialized {
		videoInitialized = false
		if vidWindow != nil {
			vidWindow.Shutdown()
			vidWindow = nil
		}
	}
}

func enterMenuVideo() {
	inputDeactivate(modestate == MS_WINDOWED)
	keyDestination = keys.Menu
	qmenu.state = menu.Video
	qmenu.playEnterSound = true

	syncVideoCvars()
}

func getIndexCurrentDisplayMode() (int, bool) {
	cw := int32(cvars.VideoWidth.Value())
	ch := int32(cvars.VideoHeight.Value())
	for i, m := range availableDisplayModes {
		if m.Width == cw && m.Height == ch {
			return i, true
		}
	}
	return 0, false
}

func chooseDisplayMode(w, h int32) {
	ws := strconv.FormatInt(int64(w), 10)
	hs := strconv.FormatInt(int64(h), 10)
	cvars.VideoWidth.SetByString(ws)
	cvars.VideoHeight.SetByString(hs)
}

func chooseMode(f func(int) int) {
	mi, ok := getIndexCurrentDisplayMode()
	if !ok {
		if len(availableDisplayModes) != 0 {
			m := availableDisplayModes[0]
			chooseDisplayMode(m.Width, m.Height)
		}
		return
	}
	ni := f(mi)
	mode := availableDisplayModes[ni]
	chooseDisplayMode(mode.Width, mode.Height)
}

func chooseNextMode() {
	chooseMode(func(i int) int {
		return (i + 1) % len(availableDisplayModes)
	})
}

func choosePrevMode() {
	chooseMode(func(i int) int {
		return ((i - 1) + len(availableDisplayModes)) % len(availableDisplayModes)
	})
}

func earlyVideoCvars() map[string]*cvar.Cvar {
	list := []*cvar.Cvar{
		cvars.VideoBorderLess,
		cvars.VideoDesktopFullscreen,
		cvars.VideoFsaa,
		cvars.VideoFullscreen,
		cvars.VideoHeight,
		cvars.VideoVerticalSync,
		cvars.VideoWidth,
	}
	m := make(map[string]*cvar.Cvar, len(list))
	for _, cv := range list {
		m[strings.ToLower(cv.Name())] = cv
	}
	return m
}

func applyEarlyCvars(script string, allowed map[string]*cvar.Cvar) {
	var cb cbuf.CommandBuffer
	cb.SetCommandExecutors([]cbuf.Efunc{
		func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
			args := a.Args()
			if len(args) < 2 {
				return true, nil
			}
			name := strings.ToLower(args[0].String())
			valIdx := 1
			if name == "set" || name == "seta" {
				if len(args) < 3 {
					return true, nil
				}
				name = strings.ToLower(args[1].String())
				valIdx = 2
			}
			if cv, ok := allowed[name]; ok {
				cv.SetByString(args[valIdx].String())
			}
			return true, nil
		},
	})
	cb.AddText(script)
	for len(cb.Buf()) > 0 {
		_ = cb.Execute()
	}
}

func readEarlyVideoCvars() {
	allowed := earlyVideoCvars()
	for _, name := range []string{"default.cfg", "config.cfg", "autoexec.cfg"} {
		b, err := filesystem.ReadFile(name)
		if err != nil {
			continue
		}
		applyEarlyCvars(string(b), allowed)
	}
}

type initVideoConfig struct {
	desktop        DisplayMode
	cvarWidth      int32
	cvarHeight     int32
	cvarFullscreen bool
	cvarDesktopFS  bool
	cvarFsaa       int
	cmdCurrent     bool
	cmdWidth       int
	cmdHeight      int
	cmdWindow      bool
	cmdFullscreen  bool
	cmdFsaa        int
}

type resolvedVideoMode struct {
	width             int32
	height            int32
	fullscreen        bool
	desktopFullscreen bool
	fsaa              int
}

func resolveInitVideoMode(cfg initVideoConfig) resolvedVideoMode {
	width := cfg.cvarWidth
	height := cfg.cvarHeight
	fullscreen := cfg.cvarFullscreen
	desktopFS := cfg.cvarDesktopFS
	fsaa := max(cfg.cvarFsaa, 0)
	if cfg.cmdFsaa >= 0 {
		fsaa = cfg.cmdFsaa
	}

	if cfg.cmdCurrent {
		width = cfg.desktop.Width
		height = cfg.desktop.Height
		fullscreen = true
	} else {
		if cfg.cmdWidth >= 0 {
			width = int32(cfg.cmdWidth)
			if cfg.cmdHeight < 0 {
				height = width * 3 / 4
			}
		}
		if cfg.cmdHeight >= 0 {
			height = int32(cfg.cmdHeight)
			if cfg.cmdWidth < 0 {
				width = height * 4 / 3
			}
		}
		if cfg.cmdWindow {
			fullscreen = false
		} else if cfg.cmdFullscreen {
			fullscreen = true
		}
		if fullscreen && (cfg.cmdWidth >= 0 || cfg.cmdHeight >= 0) {
			desktopFS = false
		}
	}

	if !validDisplayModeWithDesktop(width, height, fullscreen, desktopFS) {
		width = cfg.cvarWidth
		height = cfg.cvarHeight
		fullscreen = cfg.cvarFullscreen
		desktopFS = cfg.cvarDesktopFS
	}
	if !validDisplayModeWithDesktop(width, height, fullscreen, desktopFS) {
		width = 640
		height = 480
		fullscreen = false
		desktopFS = false
	}

	return resolvedVideoMode{
		width:             width,
		height:            height,
		fullscreen:        fullscreen,
		desktopFullscreen: desktopFS,
		fsaa:              fsaa,
	}
}

func videoInit() (retErr error) {
	w, err := newVideoWindow()
	if err != nil {
		return err
	}
	vidWindow = w
	defer func() {
		if retErr != nil {
			vidWindow.Shutdown()
			vidWindow = nil
		}
	}()

	mode, err := vidWindow.DesktopMode()
	if err != nil {
		return err
	}

	readEarlyVideoCvars()

	updateAvailableDisplayModes()
	resolved := resolveInitVideoMode(initVideoConfig{
		desktop:        mode,
		cvarWidth:      int32(cvars.VideoWidth.Value()),
		cvarHeight:     int32(cvars.VideoHeight.Value()),
		cvarFullscreen: cvars.VideoFullscreen.Bool(),
		cvarDesktopFS:  cvars.VideoDesktopFullscreen.Bool(),
		cvarFsaa:       int(cvars.VideoFsaa.Value()),
		cmdCurrent:     cmdl.Current(),
		cmdWidth:       cmdl.Width(),
		cmdHeight:      cmdl.Height(),
		cmdWindow:      cmdl.Window(),
		cmdFullscreen:  cmdl.Fullscreen(),
		cmdFsaa:        cmdl.Fsaa(),
	})
	cvars.VideoDesktopFullscreen.SetByString(b2s(resolved.desktopFullscreen))
	cvars.VideoFsaa.SetByString(strconv.Itoa(resolved.fsaa))

	if err := videoSetMode(resolved.width, resolved.height, resolved.fullscreen); err != nil {
		return err
	}
	videoInitialized = true

	// QuakeSpasm: current vid settings should override config file settings.
	// so we have to lock the vid mode from now until after all config files are
	// read.
	videoLocked = true

	inputInit()
	printGLInfo()
	checkVSync()
	return nil
}

func checkVSync() {
	if !glSwapControl {
		slog.Warn("vertical sync not supported")
		return
	}
	slog.Info("FOUND: SDL_GL_SetSwapInterval")
}

func printGLInfo() {
	vendor := gl.GoStr(gl.GetString(gl.VENDOR))
	renderer := gl.GoStr(gl.GetString(gl.RENDERER))
	version := gl.GoStr(gl.GetString(gl.VERSION))

	slog.Info("GLInfo",
		slog.String("GL_VENDOR", vendor),
		slog.String("GL_RENDERER", renderer),
		slog.String("GL_VERSION", version))

	if vendor == "Intel" {
		slog.Info("Intel Display Adapter detected, enabling gl_clear")
		cmdBuf.AddText("gl_clear 1\n") // queue to override config file setting
	}
}
