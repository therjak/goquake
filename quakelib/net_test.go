// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"math"
	"testing"
	"time"

	"goquake/cvars"
	"goquake/net"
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
