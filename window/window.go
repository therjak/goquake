// SPDX-License-Identifier: GPL-2.0-or-later

package window

import (
	"cmp"
	"fmt"
	"log/slog"
	"slices"
	"unsafe"

	"goquake/glh"

	"github.com/go-gl/gl/v4.6-core/gl"
	"github.com/veandco/go-sdl2/sdl"
)

type DisplayMode struct {
	Width  int32
	Height int32
}

type Mode struct {
	FSAA              int
	Width             int32
	Height            int32
	Fullscreen        bool
	Borderless        bool
	DesktopFullscreen bool
}

type Window struct {
	win         *sdl.Window
	ctx         sdl.GLContext
	skipUpdates bool
	videoInit   bool
}

func New() (*Window, error) {
	if err := sdl.InitSubSystem(sdl.INIT_VIDEO); err != nil {
		return nil, fmt.Errorf("couldn't init SDL video: %w", err)
	}
	return &Window{videoInit: true}, nil
}

func (w *Window) Shutdown() {
	if w == nil {
		return
	}
	if w.ctx != nil {
		glh.SetContextActive(false)
		sdl.GLDeleteContext(w.ctx)
		w.ctx = nil
	}
	if w.win != nil {
		w.win.Destroy()
		w.win = nil
	}
	if w.videoInit {
		w.videoInit = false
		sdl.QuitSubSystem(sdl.INIT_VIDEO)
	}
}

func (w *Window) Size() (int, int) {
	if w == nil || w.win == nil {
		return 0, 0
	}
	width, height := w.win.GetSize()
	return int(width), int(height)
}

func (w *Window) initIcon() {
	if w == nil || w.win == nil {
		return
	}
	rwop, err := sdl.RWFromMem(icon)
	if err != nil {
		slog.Warn("Could not create icon", slog.Any("err", err))
		return
	}
	bmp, err := sdl.LoadBMPRW(rwop, true)
	if err != nil {
		slog.Warn("Could not load icon bmp", slog.Any("err", err))
		return
	}
	defer bmp.Free()
	ck := sdl.MapRGB(bmp.Format, 255, 0, 255)
	if err := bmp.SetColorKey(true, ck); err != nil {
		slog.Warn("Could not set icon color key", slog.Any("err", err))
	}
	w.win.SetIcon(bmp)
}

func (w *Window) displayIndex() int {
	if w != nil && w.win != nil {
		if idx, err := w.win.GetDisplayIndex(); err == nil && idx >= 0 {
			return idx
		}
	}
	return 0
}

func (w *Window) DesktopMode() (DisplayMode, error) {
	mode, err := sdl.GetDesktopDisplayMode(w.displayIndex())
	if err != nil {
		return DisplayMode{}, fmt.Errorf("could not get desktop display mode: %w", err)
	}
	return DisplayMode{Width: mode.W, Height: mode.H}, nil
}

func (w *Window) DisplayModes() []DisplayMode {
	display := w.displayIndex()
	num, err := sdl.GetNumDisplayModes(display)
	if err != nil || num <= 0 {
		return nil
	}
	current, curErr := sdl.GetDesktopDisplayMode(display)
	raw := make([]sdl.DisplayMode, 0, num)
	for i := range num {
		m, err := sdl.GetDisplayMode(display, i)
		if err != nil {
			continue
		}
		raw = append(raw, m)
	}
	return filterDisplayModes(raw, current.Format, curErr == nil)
}

func filterDisplayModes(modes []sdl.DisplayMode, format uint32, filterFormat bool) []DisplayMode {
	filtered := make([]DisplayMode, 0, len(modes))
	for _, m := range modes {
		if filterFormat && m.Format != format {
			continue
		}
		filtered = append(filtered, DisplayMode{Width: m.W, Height: m.H})
	}
	return dedupeDisplayModes(filtered)
}

func dedupeDisplayModes(modes []DisplayMode) []DisplayMode {
	seen := make(map[DisplayMode]struct{}, len(modes))
	out := make([]DisplayMode, 0, len(modes))
	for _, m := range modes {
		if _, ok := seen[m]; ok {
			continue
		}
		seen[m] = struct{}{}
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b DisplayMode) int {
		if a.Width != b.Width {
			return cmp.Compare(b.Width, a.Width)
		}
		return cmp.Compare(b.Height, a.Height)
	})
	return out
}

func fullscreenFlags(fullscreen, desktopFullscreen bool) uint32 {
	if !fullscreen {
		return 0
	}
	if desktopFullscreen {
		return sdl.WINDOW_FULLSCREEN_DESKTOP
	}
	return sdl.WINDOW_FULLSCREEN
}

func isFullscreen(flags uint32) bool {
	return flags&sdl.WINDOW_FULLSCREEN != 0
}

func isDesktopFullscreen(flags uint32) bool {
	return flags&sdl.WINDOW_FULLSCREEN_DESKTOP == sdl.WINDOW_FULLSCREEN_DESKTOP
}

func (w *Window) Fullscreen() bool {
	if w == nil || w.win == nil {
		return false
	}
	return isFullscreen(w.win.GetFlags())
}

func (w *Window) DesktopFullscreen() bool {
	if w == nil || w.win == nil {
		return false
	}
	return isDesktopFullscreen(w.win.GetFlags())
}

func vsyncEnabled(interval int) bool {
	return interval != 0
}

func (w *Window) VSync() bool {
	if w == nil || w.ctx == nil {
		return false
	}
	i, err := sdl.GLGetSwapInterval()
	if err != nil {
		return false
	}
	return vsyncEnabled(i)
}

func (w *Window) SetVSync(enabled bool) bool {
	if w == nil || w.ctx == nil {
		return false
	}
	want := 0
	if enabled {
		want = 1
	}
	if err := sdl.GLSetSwapInterval(want); err != nil {
		return false
	}
	got, err := sdl.GLGetSwapInterval()
	if err != nil {
		return false
	}
	return vsyncEnabled(got) == enabled
}

func (w *Window) InputFocus() bool {
	if w == nil || w.win == nil {
		return false
	}
	return w.win.GetFlags()&(sdl.WINDOW_MOUSE_FOCUS|sdl.WINDOW_INPUT_FOCUS) != 0
}

func isMinimized(flags uint32) bool {
	return flags&sdl.WINDOW_MINIMIZED != 0 || flags&sdl.WINDOW_SHOWN == 0
}

func (w *Window) Minimized() bool {
	if w == nil || w.win == nil {
		return false
	}
	return isMinimized(w.win.GetFlags())
}

func (w *Window) BPP() int {
	if w == nil || w.win == nil {
		return 32
	}
	pf, err := w.win.GetPixelFormat()
	if err != nil {
		return 32
	}
	return int((pf >> 8) & 0xff)
}

func (w *Window) findDisplayMode(width, height int32) *sdl.DisplayMode {
	display := w.displayIndex()
	num, err := sdl.GetNumDisplayModes(display)
	if err != nil {
		return nil
	}
	current, err := sdl.GetDesktopDisplayMode(display)
	if err != nil {
		return nil
	}
	for i := range num {
		m, err := sdl.GetDisplayMode(display, i)
		if err != nil {
			continue
		}
		if m.W == width && m.H == height && m.Format == current.Format {
			return &m
		}
	}
	return nil
}

func createWindow(width, height int32, flags uint32) (*sdl.Window, error) {
	win, err := sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, width, height, flags)
	if err == nil {
		return win, nil
	}
	sdl.GLSetAttribute(sdl.GL_MULTISAMPLEBUFFERS, 0)
	sdl.GLSetAttribute(sdl.GL_MULTISAMPLESAMPLES, 0)
	win, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, width, height, flags)
	if err == nil {
		return win, nil
	}
	sdl.GLSetAttribute(sdl.GL_DEPTH_SIZE, 16)
	win, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, width, height, flags)
	if err == nil {
		return win, nil
	}
	sdl.GLSetAttribute(sdl.GL_STENCIL_SIZE, 0)
	win, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, width, height, flags)
	if err == nil {
		return win, nil
	}
	return nil, err
}

type modeWindow interface {
	GetFlags() uint32
	GetSize() (w, h int32)
	GetPosition() (x, y int32)
	GetDisplayMode() (sdl.DisplayMode, error)
	SetFullscreen(flags uint32) error
	SetSize(w, h int32)
	SetPosition(x, y int32)
	SetDisplayMode(mode *sdl.DisplayMode) error
	SetBordered(bordered bool)
}

type windowSnapshot struct {
	width          int32
	height         int32
	x              int32
	y              int32
	fullscreen     uint32
	bordered       bool
	displayMode    sdl.DisplayMode
	hasDisplayMode bool
}

func captureWindowSnapshot(win modeWindow) windowSnapshot {
	w, h := win.GetSize()
	x, y := win.GetPosition()
	flags := win.GetFlags()
	dm, err := win.GetDisplayMode()
	return windowSnapshot{
		width:          w,
		height:         h,
		x:              x,
		y:              y,
		fullscreen:     fullscreenFlags(isFullscreen(flags), isDesktopFullscreen(flags)),
		bordered:       flags&sdl.WINDOW_BORDERLESS == 0,
		displayMode:    dm,
		hasDisplayMode: err == nil,
	}
}

func restoreWindowSnapshot(win modeWindow, snap windowSnapshot) {
	if isFullscreen(win.GetFlags()) {
		if err := win.SetFullscreen(0); err != nil {
			slog.Warn("Could not exit fullscreen while rolling back video mode", slog.Any("err", err))
		}
	}
	win.SetSize(snap.width, snap.height)
	win.SetPosition(snap.x, snap.y)
	if snap.fullscreen == sdl.WINDOW_FULLSCREEN && snap.hasDisplayMode {
		dm := snap.displayMode
		if err := win.SetDisplayMode(&dm); err != nil {
			slog.Warn("Could not restore display mode while rolling back video mode", slog.Any("err", err))
		}
	}
	win.SetBordered(snap.bordered)
	if snap.fullscreen != 0 {
		if err := win.SetFullscreen(snap.fullscreen); err != nil {
			slog.Warn("Could not restore fullscreen state while rolling back video mode", slog.Any("err", err))
		}
	}
}

func applyWindowMode(win modeWindow, m Mode, findDisplayMode func(width, height int32) *sdl.DisplayMode, rollbackOnErr bool) (retErr error) {
	var snap windowSnapshot
	mutated := false
	if rollbackOnErr {
		snap = captureWindowSnapshot(win)
		defer func() {
			if retErr != nil && mutated {
				restoreWindowSnapshot(win, snap)
			}
		}()
	}

	if isFullscreen(win.GetFlags()) {
		if err := win.SetFullscreen(0); err != nil {
			return fmt.Errorf("couldn't set fullscreen state mode: %w", err)
		}
		mutated = true
	}
	mutated = true
	win.SetSize(m.Width, m.Height)
	win.SetPosition(sdl.WINDOWPOS_CENTERED, sdl.WINDOWPOS_CENTERED)
	if m.Fullscreen && !m.DesktopFullscreen {
		if dm := findDisplayMode(m.Width, m.Height); dm != nil {
			if err := win.SetDisplayMode(dm); err != nil {
				return fmt.Errorf("couldn't set display mode: %w", err)
			}
		}
	}
	win.SetBordered(!m.Borderless)
	if flags := fullscreenFlags(m.Fullscreen, m.DesktopFullscreen); flags != 0 {
		if err := win.SetFullscreen(flags); err != nil {
			return fmt.Errorf("couldn't set fullscreen state mode: %w", err)
		}
	}
	return nil
}

func (w *Window) SetMode(m Mode) (_ bool, retErr error) {
	if w == nil {
		return false, fmt.Errorf("window is nil")
	}
	createdWindow := false
	createdContext := false
	defer func() {
		if retErr == nil {
			return
		}
		if createdContext {
			glh.SetContextActive(false)
			if w.ctx != nil {
				sdl.GLDeleteContext(w.ctx)
				w.ctx = nil
			}
		}
		if createdWindow && w.win != nil {
			w.win.Destroy()
			w.win = nil
		}
	}()

	if w.win == nil {
		sdl.GLSetAttribute(sdl.GL_DEPTH_SIZE, 24)
		sdl.GLSetAttribute(sdl.GL_STENCIL_SIZE, 8)
		msBuffers := 0
		if m.FSAA > 0 {
			msBuffers = 1
		}
		sdl.GLSetAttribute(sdl.GL_MULTISAMPLEBUFFERS, msBuffers)
		sdl.GLSetAttribute(sdl.GL_MULTISAMPLESAMPLES, m.FSAA)
		sdl.GLSetAttribute(sdl.GL_CONTEXT_MAJOR_VERSION, 3)
		sdl.GLSetAttribute(sdl.GL_CONTEXT_MINOR_VERSION, 3)
		sdl.GLSetAttribute(sdl.GL_CONTEXT_PROFILE_MASK, sdl.GL_CONTEXT_PROFILE_CORE)

		flags := uint32(sdl.WINDOW_OPENGL | sdl.WINDOW_HIDDEN)
		if m.Borderless {
			flags |= sdl.WINDOW_BORDERLESS
		}
		var err error
		w.win, err = createWindow(m.Width, m.Height, flags)
		if err != nil {
			return false, fmt.Errorf("couldn't create window: %w", err)
		}
		createdWindow = true
		w.initIcon()
	}

	if err := applyWindowMode(w.win, m, w.findDisplayMode, !createdWindow); err != nil {
		return false, err
	}

	w.win.Show()

	if w.ctx == nil {
		var err error
		w.ctx, err = w.win.GLCreateContext()
		if err != nil {
			return false, fmt.Errorf("couldn't create GL context: %w", err)
		}
		createdContext = true
		if err := gl.Init(); err != nil {
			return false, fmt.Errorf("couldn't init gl: %w", err)
		}
		glh.SetContextActive(true)
		if supportsGLDebug() {
			gl.DebugMessageCallback(debugCb, unsafe.Pointer(nil))
			gl.Enable(gl.DEBUG_OUTPUT)
		}
	}
	return createdContext, nil
}

func hasGLDebug(major, minor int32, hasKHRDebug bool) bool {
	return major > 4 || (major == 4 && minor >= 3) || hasKHRDebug
}

func supportsGLDebug() bool {
	var major, minor int32
	gl.GetIntegerv(gl.MAJOR_VERSION, &major)
	gl.GetIntegerv(gl.MINOR_VERSION, &minor)
	if !hasGLDebug(major, minor, sdl.GLExtensionSupported("GL_KHR_debug")) {
		return false
	}
	return sdl.GLGetProcAddress("glDebugMessageCallback") != nil
}

func debugCb(
	source uint32,
	gltype uint32,
	id uint32,
	severity uint32,
	length int32,
	message string,
	userParam unsafe.Pointer) {
	if severity == gl.DEBUG_SEVERITY_HIGH {
		slog.Error("GL_DEBUG",
			slog.Uint64("source", uint64(source)),
			slog.Uint64("type", uint64(gltype)),
			slog.Uint64("id", uint64(id)),
			slog.Uint64("severity", uint64(severity)),
			slog.Int("length", int(length)),
			slog.String("message", message))
	} else {
		slog.Info("GL_DEBUG",
			slog.Uint64("source", uint64(source)),
			slog.Uint64("type", uint64(gltype)),
			slog.Uint64("id", uint64(id)),
			slog.Uint64("severity", uint64(severity)),
			slog.Int("length", int(length)),
			slog.String("message", message))
	}
}

func (w *Window) SetSkipUpdates(skip bool) {
	if w == nil {
		return
	}
	w.skipUpdates = skip
}

func (w *Window) EndRendering() {
	if w == nil || w.win == nil || w.skipUpdates {
		return
	}
	w.win.GLSwap()
}
