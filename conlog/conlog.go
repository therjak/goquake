// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import (
	"fmt"
	"sync/atomic"
)

var (
	defaultBuf atomic.Pointer[Buffer]
	mirrorFn   atomic.Pointer[func(string)]
)

func init() {
	defaultBuf.Store(NewBuffer(DefaultMaxLines))
}

// Default returns the package-level console log Buffer.
func Default() *Buffer {
	return defaultBuf.Load()
}

// SetDefault replaces the package-level console log Buffer.
// If b is nil, a fresh Buffer with DefaultMaxLines is installed.
func SetDefault(b *Buffer) {
	if b == nil {
		b = NewBuffer(DefaultMaxLines)
	}
	defaultBuf.Store(b)
}

// SetMirror registers an optional callback invoked with each message written
// via Print or Printf (for example, to mirror output to log.Print or stdout).
// Passing nil disables mirroring.
func SetMirror(fn func(string)) {
	if fn == nil {
		mirrorFn.Store(nil)
		return
	}
	mirrorFn.Store(&fn)
}

// Print writes txt to the default console buffer (and mirror, if configured).
func Print(txt string) {
	if mp := mirrorFn.Load(); mp != nil {
		(*mp)(txt)
	}
	defaultBuf.Load().Print(txt)
}

// Printf formats according to a format specifier and writes to the default
// console buffer (and mirror, if configured).
func Printf(format string, v ...any) {
	Print(fmt.Sprintf(format, v...))
}
