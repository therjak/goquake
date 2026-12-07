// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import (
	"fmt"
	"sync/atomic"
)

var (
	defaultBuf   atomic.Pointer[Buffer]
	mirrorFn     atomic.Pointer[func(string)]
	customPrintf atomic.Pointer[func(string, ...any)]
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

// SetPrintf overrides Printf and Print with a custom handler.
// Passing nil clears the override and restores routing to Default().
//
// Deprecated: prefer SetDefault and SetMirror.
func SetPrintf(f func(string, ...any)) {
	if f == nil {
		customPrintf.Store(nil)
		return
	}
	customPrintf.Store(&f)
}

// Print writes txt to the default console buffer (and mirror, if configured).
func Print(txt string) {
	if fp := customPrintf.Load(); fp != nil {
		(*fp)("%s", txt)
		return
	}
	if mp := mirrorFn.Load(); mp != nil {
		(*mp)(txt)
	}
	defaultBuf.Load().Print(txt)
}

// Printf formats according to a format specifier and writes to the default
// console buffer (and mirror, if configured).
func Printf(format string, v ...any) {
	if fp := customPrintf.Load(); fp != nil {
		(*fp)(format, v...)
		return
	}
	Print(fmt.Sprintf(format, v...))
}
