// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"math"
	"testing"
	"time"

	"goquake/cvars"
	"goquake/net"
	"goquake/server"
)

func TestNetMessageTimeoutCvarCallback(t *testing.T) {
	orig := cvars.NetMessageTimeout.String()
	defer cvars.NetMessageTimeout.SetByString(orig)

	cases := []struct {
		value string
		want  time.Duration
	}{
		{value: "120", want: 120 * time.Second},
		{value: "0.5", want: 500 * time.Millisecond},
		{value: "0", want: 0},
		{value: "-5", want: 0},
		{value: "nan", want: 0},
		{value: "inf", want: 0},
		{value: "-inf", want: 0},
		{value: "1e20", want: math.MaxInt64},
	}

	for _, tc := range cases {
		cvars.NetMessageTimeout.SetByString(tc.value)
		if got := net.MessageTimeout(); got != tc.want {
			t.Errorf("net_messagetimeout=%q: net.MessageTimeout() = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestPortCmdBoundaries(t *testing.T) {
	origServer := svTODO
	svTODO = server.NewServer()
	t.Cleanup(func() { svTODO = origServer })

	origPort := net.Port()
	t.Cleanup(func() { net.SetPort(origPort) })

	cases := []struct {
		arg      string
		initial  int
		wantPort int
	}{
		{arg: "0", initial: 26000, wantPort: 26000},
		{arg: "1", initial: 26000, wantPort: 1},
		{arg: "65535", initial: 26000, wantPort: 65535},
		{arg: "65536", initial: 26000, wantPort: 26000},
	}

	for _, tc := range cases {
		net.SetPort(tc.initial)
		cmdBuf.AddText("port " + tc.arg + "\n")
		if err := cmdBuf.Execute(); err != nil {
			t.Fatalf("port %s: cmdBuf.Execute() err = %v", tc.arg, err)
		}
		if got := net.Port(); got != tc.wantPort {
			t.Errorf("port %s: net.Port() = %d, want %d", tc.arg, got, tc.wantPort)
		}
	}
}
