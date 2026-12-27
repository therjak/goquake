// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"goquake/cbuf"
	"goquake/conlog"
	"goquake/net"
)

var (
	tcpipAvailable = true // TODO: better start with false
)

func init() {
	addCommand("listen", listenCmd)
	addCommand("port", portCmd)
	addCommand("maxplayers", maxPlayersCmd)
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
