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
