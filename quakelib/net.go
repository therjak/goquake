// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"math"
	"time"

	"goquake/cbuf"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/net"
)

var (
	tcpipAvailable = true // TODO: better start with false
)

func init() {
	addCommand("listen", listenCmd)
	addCommand("port", portCmd)
	addCommand("maxplayers", maxPlayersCmd)

	setNetMessageTimeout := func(cv *cvar.Cvar) {
		v := float64(cv.Value())
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			net.SetMessageTimeout(0)
			return
		}
		ns := v * float64(time.Second)
		if ns >= float64(math.MaxInt64) {
			net.SetMessageTimeout(math.MaxInt64)
			return
		}
		net.SetMessageTimeout(time.Duration(ns))
	}
	cvars.NetMessageTimeout.SetCallback(setNetMessageTimeout)
	setNetMessageTimeout(cvars.NetMessageTimeout)
}

func listenCmd(a cbuf.Arguments) error {
	svTODO.EnqueueCommand(a.Full())
	return nil
}

func portCmd(a cbuf.Arguments) error {
	args := a.Args()[1:]
	switch c := len(args); c {
	default:
		conlog.Printf("port is %d", net.Port())
	case 1:
		arg := args[0].Int()
		if arg < 1 || 65534 < arg {
			conlog.Printf("Bad value, must be between 1 and 65534")
			return nil
		}
		net.SetPort(arg)
		if svTODO.Listening() {
			// Force a change to the new port
			svTODO.EnqueueCommand("listen 1")
		}
	}
	return nil
}

func maxPlayersCmd(a cbuf.Arguments) error {
	svTODO.EnqueueCommand(a.Full())
	return nil
}
