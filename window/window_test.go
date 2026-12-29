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
