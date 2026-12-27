// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"log"
	"runtime/debug"
)

/*
func init() {
	log.SetFlags(log.LstdFlags | log.Lshortfile)
}
*/

func QError(format string) {
	debug.PrintStack()
	shutdownOnMainThread()
	log.Fatal(format)
}

func QErrorf(format string, v ...any) {
	debug.PrintStack()
	shutdownOnMainThread()
	log.Fatalf(format, v...)
}

func Sys_Quit() {
	select {
	case quitChan <- true:
	default:
	}
}
