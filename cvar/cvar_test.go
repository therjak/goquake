// SPDX-License-Identifier: GPL-2.0-or-later

package cvar

import "testing"

func TestCvarBool(t *testing.T) {
	tests := []struct {
		val  string
		want bool
	}{
		{"0", false},
		{"0.0", false},
		{"-0", false},
		{"00", false},
		{"", false},
		{"false", false},
		{"abc", false},
		{"1", true},
		{"1.0", true},
		{"2", true},
		{"-1", true},
		{"0.5", true},
	}

	for _, tc := range tests {
		cv := New("test", tc.val, NONE)
		if got := cv.Bool(); got != tc.want {
			t.Errorf("Cvar(%q).Bool() = %v, want %v", tc.val, got, tc.want)
		}
	}
}

func TestCvarToggle(t *testing.T) {
	tests := []struct {
		initial string
		want    string
	}{
		{"0", "1"},
		{"0.0", "1"},
		{"", "1"},
		{"1", "0"},
		{"1.0", "0"},
		{"2", "0"},
		{"-1", "0"},
	}

	for _, tc := range tests {
		cv := New("test", tc.initial, NONE)
		cv.Toggle()
		if got := cv.String(); got != tc.want {
			t.Errorf("Cvar(%q).Toggle() -> %q, want %q", tc.initial, got, tc.want)
		}
	}
}

func TestCvarNonFiniteValues(t *testing.T) {
	for _, s := range []string{"nan", "NaN", "inf", "+inf", "-inf", "Infinity", "1e100"} {
		cv := New("test", "42", NONE)
		cv.SetByString(s)
		if got := cv.Value(); got != 0 {
			t.Errorf("SetByString(%q): Value() = %v, want 0", s, got)
		}
		if cv.Bool() {
			t.Errorf("SetByString(%q): Bool() = true, want false", s)
		}
	}
}
