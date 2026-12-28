// SPDX-License-Identifier: GPL-2.0-or-later

package cvar

import (
	"testing"

	"goquake/cbuf"
	"goquake/cmd"
)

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

func TestSetaArchivesExistingCvar(t *testing.T) {
	cvs := make(Cvars)
	cs := cmd.New()
	if err := cvs.Commands(cs); err != nil {
		t.Fatalf("Commands() err = %v", err)
	}
	var cb cbuf.CommandBuffer
	cb.SetCommandExecutors([]cbuf.Efunc{
		cs.Execute(),
		cvs.Execute(),
	})

	existing := New("fov", "90", NONE)
	var cbSawArchive bool
	existing.SetCallback(func(cv *Cvar) {
		cbSawArchive = cv.Archive() && cv.SetA()
	})
	if err := cvs.Add(existing); err != nil {
		t.Fatalf("Add(fov) err = %v", err)
	}

	romVar := New("registered", "1", ROM)
	if err := cvs.Add(romVar); err != nil {
		t.Fatalf("Add(registered) err = %v", err)
	}

	cb.AddText("seta fov 105\n")
	cb.AddText("seta registered 0\n")
	cb.AddText("seta custom_var hello\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}

	if existing.String() != "105" {
		t.Errorf("fov = %q, want %q", existing.String(), "105")
	}
	if !existing.Archive() || !existing.SetA() {
		t.Errorf("fov Archive=%v SetA=%v, want true/true", existing.Archive(), existing.SetA())
	}
	if !cbSawArchive {
		t.Errorf("fov callback did not see Archive() && SetA() == true")
	}

	if romVar.String() != "1" || romVar.Archive() || romVar.SetA() {
		t.Errorf("ROM cvar modified by seta: val=%q Archive=%v SetA=%v", romVar.String(), romVar.Archive(), romVar.SetA())
	}

	custom, ok := cvs["custom_var"]
	if !ok {
		t.Fatal("custom_var not created by seta")
	}
	if custom.String() != "hello" || !custom.Archive() || !custom.SetA() || !custom.UserDefined() {
		t.Errorf("custom_var = (%q, Archive=%v, SetA=%v, User=%v), want (hello, true, true, true)",
			custom.String(), custom.Archive(), custom.SetA(), custom.UserDefined())
	}
}

func TestCvarsCaseInsensitive(t *testing.T) {
	cvs := make(Cvars)
	cs := cmd.New()
	if err := cvs.Commands(cs); err != nil {
		t.Fatalf("Commands() err = %v", err)
	}
	var cb cbuf.CommandBuffer
	cb.SetCommandExecutors([]cbuf.Efunc{
		cs.Execute(),
		cvs.Execute(),
	})

	fov := New("fov", "90", NONE)
	if err := cvs.Add(fov); err != nil {
		t.Fatalf("Add(fov) err = %v", err)
	}
	if err := cvs.Add(New("FOV", "90", NONE)); err == nil {
		t.Fatal("Add(FOV) succeeded, want duplicate error")
	}

	cb.AddText("FOV 100\n")
	cb.AddText("INC FoV 5\n")
	cb.AddText("SET MyVar 1\n")
	cb.AddText("TOGGLE MYVAR\n")
	cb.AddText("CYCLE fov 90 105 120\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}

	if fov.String() != "120" {
		t.Errorf("fov = %q, want %q", fov.String(), "120")
	}
	mv, ok := cvs.Get("MYVAR")
	if !ok {
		t.Fatal("Get(MYVAR) = false, want true")
	}
	if mv.String() != "0" {
		t.Errorf("myvar = %q, want %q", mv.String(), "0")
	}

	cb.AddText("RESET FOV\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}
	if fov.String() != "90" {
		t.Errorf("after RESET FOV: fov = %q, want %q", fov.String(), "90")
	}
}

func TestCvarCallbackOnlyOnChange(t *testing.T) {
	cv := New("sv_gravity", "800", NONE)
	calls := 0
	cv.SetCallback(func(*Cvar) {
		calls++
	})

	cv.SetByString("800")
	cv.SetValue(800)
	if calls != 0 {
		t.Fatalf("callback fired %d times for unchanged value, want 0", calls)
	}

	cv.SetByString("400")
	if calls != 1 {
		t.Fatalf("callback fired %d times after change, want 1", calls)
	}

	cv.SetByString("400")
	if calls != 1 {
		t.Fatalf("callback fired %d times after repeat change, want 1", calls)
	}
}
