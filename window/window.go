// SPDX-License-Identifier: GPL-2.0-or-later

package window

import (
	"log"
	"unsafe"

	"goquake/glh"

	"github.com/go-gl/gl/v4.6-core/gl"
	"github.com/veandco/go-sdl2/sdl"
)

var (
	window      *sdl.Window
	context     sdl.GLContext
	skipUpdates bool
)

func Get() *sdl.Window {
	return window
}

func Size() (int, int) {
	w, h := window.GetSize()
	return int(w), int(h)
}

func Shutdown() {
	glh.SetContextActive(false)
	if context != nil {
		sdl.GLDeleteContext(context)
		context = nil
	}
	if window != nil {
		window.Destroy()
		window = nil
	}
}

func InitIcon() {
	rwop, err := sdl.RWFromMem(icon)
	if err != nil {
		log.Printf("Could not create icon: %v", err)
		return
	}
	bmp, err := sdl.LoadBMPRW(rwop, true)
	if err != nil {
		log.Printf("Could not load icon bmp: %v", err)
		return
	}
	ck := sdl.MapRGB(bmp.Format, 255, 0, 255)
	bmp.SetColorKey(true, ck)
	window.SetIcon(bmp)
	bmp.Free()
}

func isFullscreen(flags uint32) bool {
	return flags&sdl.WINDOW_FULLSCREEN != 0
}

func isDesktopFullscreen(flags uint32) bool {
	return flags&sdl.WINDOW_FULLSCREEN_DESKTOP == sdl.WINDOW_FULLSCREEN_DESKTOP
}

func Fullscreen() bool {
	return isFullscreen(window.GetFlags())
}

func DesktopFullscreen() bool {
	return isDesktopFullscreen(window.GetFlags())
}

func VSync() bool {
	i, _ := sdl.GLGetSwapInterval()
	return i == 1
}

func InputFocus() bool {
	return window.GetFlags()&(sdl.WINDOW_MOUSE_FOCUS|sdl.WINDOW_INPUT_FOCUS) != 0
}

func Minimized() bool {
	return window.GetFlags()&sdl.WINDOW_SHOWN == 0
}

func BPP() int {
	pf, err := window.GetPixelFormat()
	if err != nil {
		return 32
	}
	return int((pf >> 8) & 0xff)
}

func findDisplayMode(width, height int32) *sdl.DisplayMode {
	num, _ := sdl.GetNumDisplayModes(0)
	current, _ := sdl.GetDesktopDisplayMode(0)
	for i := range num {
		m, err := sdl.GetDisplayMode(0, i)
		if err != nil {
			continue
		}
		if m.W == width && m.H == height && m.Format == current.Format {
			return &m
		}
	}
	return nil
}

type Mode struct {
	FSAA              int
	Width             int32
	Height            int32
	Fullscreen        bool
	Borderless        bool
	DesktopFullscreen bool
}

func SetMode(m Mode) {
	sdl.GLSetAttribute(sdl.GL_DEPTH_SIZE, 24)
	sdl.GLSetAttribute(sdl.GL_STENCIL_SIZE, 8)

	sdl.GLSetAttribute(sdl.GL_MULTISAMPLEBUFFERS, func() int {
		if m.FSAA > 0 {
			return 1
		}
		return 0
	}())
	sdl.GLSetAttribute(sdl.GL_MULTISAMPLESAMPLES, m.FSAA)

	if window == nil {
		flags := uint32(sdl.WINDOW_OPENGL | sdl.WINDOW_HIDDEN)
		if m.Borderless {
			flags |= sdl.WINDOW_BORDERLESS
		}
		sdl.GLSetAttribute(sdl.GL_CONTEXT_MAJOR_VERSION, 3)
		sdl.GLSetAttribute(sdl.GL_CONTEXT_MINOR_VERSION, 3)
		sdl.GLSetAttribute(sdl.GL_CONTEXT_PROFILE_MASK, sdl.GL_CONTEXT_PROFILE_CORE)
		window = func() *sdl.Window {
			w, err := sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, m.Width, m.Height, flags)
			if err == nil {
				return w
			}
			sdl.GLSetAttribute(sdl.GL_MULTISAMPLEBUFFERS, 0)
			sdl.GLSetAttribute(sdl.GL_MULTISAMPLESAMPLES, 0)
			w, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, m.Width, m.Height, flags)
			if err == nil {
				return w
			}
			sdl.GLSetAttribute(sdl.GL_DEPTH_SIZE, 16)
			w, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, m.Width, m.Height, flags)
			if err == nil {
				return w
			}
			sdl.GLSetAttribute(sdl.GL_STENCIL_SIZE, 0)
			w, err = sdl.CreateWindow("GoQuake", sdl.WINDOWPOS_UNDEFINED, sdl.WINDOWPOS_UNDEFINED, m.Width, m.Height, flags)
			if err == nil {
				return w
			}
			log.Fatalf("Couldn't create window")
			return nil
		}()
	}
	if Fullscreen() {
		if err := window.SetFullscreen(0); err != nil {
			log.Fatalf("Couln't set fullscreen state mode")
		}
	}
	window.SetSize(m.Width, m.Height)
	window.SetPosition(sdl.WINDOWPOS_CENTERED, sdl.WINDOWPOS_CENTERED)
	window.SetDisplayMode(findDisplayMode(m.Width, m.Height))
	window.SetBordered(!m.Borderless)
	if m.Fullscreen {
		flags := func() uint32 {
			if m.DesktopFullscreen {
				return sdl.WINDOW_FULLSCREEN_DESKTOP
			}
			return sdl.WINDOW_FULLSCREEN
		}()
		if err := window.SetFullscreen(flags); err != nil {
			log.Fatalf("Couln't set fullscreen state mode: %v", err)
		}
	}

	window.Show()

	if context == nil {
		var err error
		context, err = window.GLCreateContext()
		if err != nil {
			log.Fatalf("Couln't create GL context: %v", err)
		}
		// Initialize Glow
		if err := gl.Init(); err != nil {
			log.Fatalf("Couln't init gl: %v", err)
		}
		glh.SetContextActive(true)
		gl.DebugMessageCallback(debugCb, unsafe.Pointer(nil))
	}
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
		log.Panicf("[GL_DEBUG] source %d gltype %d id %d severity %d length %d: %s", source, gltype, id, severity, length, message)
	} else {
		log.Printf("[GL_DEBUG] source %d gltype %d id %d severity %d length %d: %s", source, gltype, id, severity, length, message)
	}
}

func SetSkipUpdates(skip bool) {
	skipUpdates = skip
}

func EndRendering() {
	if skipUpdates {
		return
	}
	window.GLSwap()
}
