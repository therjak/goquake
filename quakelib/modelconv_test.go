// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import "testing"

func TestModelListContains(t *testing.T) {
	const list = "progs/flame.mdl, progs/flame2.mdl,progs/boss.mdl"
	cases := []struct {
		name string
		want bool
	}{
		{"progs/flame.mdl", true},
		{"progs/flame2.mdl", true},
		{"progs/boss.mdl", true},
		{"flame.mdl", false},
		{"progs/flame", false},
		{"boss.mdl", false},
		{"", false},
	}

	for _, tc := range cases {
		if got := modelListContains(list, tc.name); got != tc.want {
			t.Errorf("modelListContains(%q, %q) = %v, want %v", list, tc.name, got, tc.want)
		}
	}
}
