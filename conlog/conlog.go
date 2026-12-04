// SPDX-License-Identifier: GPL-2.0-or-later

package conlog

import "sync"

var (
	mu sync.RWMutex
	p  func(string, ...any)
)

func SetPrintf(f func(string, ...any)) {
	mu.Lock()
	p = f
	mu.Unlock()
}

func Printf(format string, v ...any) {
	mu.RLock()
	fn := p
	mu.RUnlock()
	if fn != nil {
		fn(format, v...)
	}
}
