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
