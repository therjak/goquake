// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"fmt"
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

	"github.com/veandco/go-sdl2/sdl"
)

type videoState struct {
	width             int32
	height            int32
	fullscreen        bool
	vsync             bool
	borderless        bool
	desktopFullscreen bool
}

var (
	videoChanged     = false
	glSwapControl    = false
	videoInitialized = false
	videoLocked      = false
	activeVideoState videoState
)

func videoSetMode(width, height int32, fullscreen bool) error {
	temp := screen.disabled
	screen.disabled = true
	defer func() {
		screen.disabled = temp
	}()

	borderless := cvars.VideoBorderLess.Bool()
	desktopFullscreen := cvars.VideoDesktopFullscreen.Bool()

	if err := window.SetMode(window.Mode{
		Width:             width,
		Height:            height,
		Fullscreen:        fullscreen,
		FSAA:              int(cvars.VideoFsaa.Value()),
		Borderless:        borderless,
		DesktopFullscreen: desktopFullscreen,
	}); err != nil {
		return err
	}
	// setupGLState should get called whenever a new gl context gets created
	// and window.SetMode could have created a context
	// TODO: This window stuff needs a cleanup.
	setupGLState()
	w, h := window.Size()
	screen.UpdateSize(w, h)

	glSwapControl = true
	vsync := func() int {
		if cvars.VideoVerticalSync.Value() == 0 {
			return 0
		}
		return 1
	}()
	if err := sdl.GLSetSwapInterval(vsync); err != nil {
		glSwapControl = false
	}
	screen.numPages = 2

	modestate = func() int {
		if window.Fullscreen() {
			return MS_FULLSCREEN
		}
		return MS_WINDOWED
	}()

	stateW, stateH := width, height
	if !window.DesktopFullscreen() {
		stateW, stateH = int32(w), int32(h)
	}
	activeVideoState = videoState{
		width:             stateW,
		height:            stateH,
		fullscreen:        window.Fullscreen(),
		vsync:             window.VSync(),
		borderless:        borderless,
		desktopFullscreen: desktopFullscreen,
	}

	Key_ClearStates()

	screen.RecalcViewRect()
	videoChanged = true
	return nil
}

type DisplayMode struct {
	Width  int32
	Height int32
}

var (
	// sorted alphabetically by width, height
	availableDisplayModes []DisplayMode
)

func updateAvailableDisplayModes() {
	const display = 0
	availableDisplayModes = availableDisplayModes[:0]
	// SDL says the returned modes are ordered by width,height,bpp,...
	num, err := sdl.GetNumDisplayModes(display)
	if err != nil {
		return
	}
	for i := range num {
		mode, err := sdl.GetDisplayMode(display, i)
		if err != nil {
			continue
		}
		addMode(mode.W, mode.H)
	}
}

func appendMode(w, h int32) {
	availableDisplayModes = append(availableDisplayModes,
		DisplayMode{
			Width:  w,
			Height: h,
		})
}

func addMode(w, h int32) {
	if len(availableDisplayModes) == 0 {
		appendMode(w, h)
		return
	}
	last := availableDisplayModes[len(availableDisplayModes)-1]
	if last.Width != w || last.Height != h {
		appendMode(w, h)
	}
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
	if fullscreen {
		if cvars.VideoDesktopFullscreen.Value() != 0 {
			return true
		}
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
	screen.UpdateSize(w, h)
	if window.Get() != nil && !window.DesktopFullscreen() {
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
	if window.Get() == nil {
		return
	}
	wantFullscreen := !window.Fullscreen()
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
	if window.Get() != nil {
		if !window.DesktopFullscreen() {
			w, h := window.Size()
			cvars.VideoWidth.SetByString(strconv.FormatInt(int64(w), 10))
			cvars.VideoHeight.SetByString(strconv.FormatInt(int64(h), 10))
		}
		cvars.VideoFullscreen.SetByString(b2s(window.Fullscreen()))
		cvars.VideoVerticalSync.SetByString(b2s(window.VSync()))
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
	if window.Get() != nil {
		w, h := window.Size()
		fs := func() string {
			if window.Fullscreen() {
				return "fullscreen"
			}
			return "windowed"
		}()
		conlog.Printf("%dx%dx%d %s\n", w, h, window.BPP(), fs)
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

	ok, err := screen.ModalMessage("Would you like to keep this\nvideo mode? (y/n)\n", time.Second*5)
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
		window.Shutdown()
		sdl.QuitSubSystem(sdl.INIT_VIDEO)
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

func videoInit() (retErr error) {
	if err := sdl.InitSubSystem(sdl.INIT_VIDEO); err != nil {
		return fmt.Errorf("Couldn't init SDL video: %v", err)
	}
	defer func() {
		if retErr != nil {
			window.Shutdown()
			sdl.QuitSubSystem(sdl.INIT_VIDEO)
		}
	}()
	mode, err := sdl.GetDesktopDisplayMode(0) // TODO: fix multi monitor support
	if err != nil {
		return fmt.Errorf("Could not get desktop display mode: %w", err)
	}

	readEarlyVideoCvars()

	updateAvailableDisplayModes()
	width := int32(cvars.VideoWidth.Value())
	height := int32(cvars.VideoHeight.Value())
	fullscreen := cvars.VideoFullscreen.Bool()

	if cmdl.Current() {
		width = mode.W
		height = mode.H
		fullscreen = true
	} else {
		clWidth := cmdl.Width()
		clHeight := cmdl.Height()
		if clWidth >= 0 {
			width = int32(clWidth)
			if clHeight < 0 {
				height = width * 3 / 4
			}
		}
		if clHeight >= 0 {
			height = int32(clHeight)
			if clWidth < 0 {
				width = height * 4 / 3
			}
		}
		if cmdl.Window() {
			fullscreen = false
		} else if cmdl.Fullscreen() {
			fullscreen = true
		}
	}
	if !validDisplayMode(width, height, fullscreen) {
		width = int32(cvars.VideoWidth.Value())
		height = int32(cvars.VideoHeight.Value())
		fullscreen = cvars.VideoFullscreen.Bool()
	}
	if !validDisplayMode(width, height, fullscreen) {
		width = 640
		height = 480
		fullscreen = false
	}
	if err := videoSetMode(width, height, fullscreen); err != nil {
		return err
	}
	videoInitialized = true

	window.InitIcon()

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
		slog.Warn("vertical sync not supported (SDL_GL_SetSwapInterval failed)\n")
		return
	}
	i, _ := sdl.GLGetSwapInterval()
	wantVSync := cvars.VideoVerticalSync.Bool()
	switch {
	case i == -1:
		glSwapControl = false
		slog.Warn("vertical sync not supported (SDL_GL_GetSwapInterval failed)")
	case i == 0 && wantVSync, i == 1 && !wantVSync:
		glSwapControl = false
		slog.Warn("vertical sync not supported (swap_control doesn't match vid_vsync)")
	default:
		slog.Info("FOUND: SDL_GL_SetSwapInterval")
	}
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
