// SPDX-License-Identifier: GPL-2.0-or-later

package cvar

import (
	"bytes"
	"math"
	"testing"

	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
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

func TestWriteArchivedSanitizesValues(t *testing.T) {
	cvs := make(Cvars)
	nameVar := New("_cl_name", "player", ARCHIVE)
	nameVar.SetByString("bad\"name\nquit\r")
	if err := cvs.Add(nameVar); err != nil {
		t.Fatalf("Add(_cl_name) err = %v", err)
	}
	if err := cvs.Add(New("non_archived", "1", NONE)); err != nil {
		t.Fatalf("Add(non_archived) err = %v", err)
	}
	if err := cvs.Add(New("bad;name", "1", ARCHIVE)); err != nil {
		t.Fatalf("Add(bad;name) err = %v", err)
	}
	userVar := New("custom", "a\"b\nc", ARCHIVE)
	userVar.user = true
	if err := cvs.Add(userVar); err != nil {
		t.Fatalf("Add(custom) err = %v", err)
	}

	var buf bytes.Buffer
	if err := cvs.WriteArchived(&buf); err != nil {
		t.Fatalf("WriteArchived() err = %v", err)
	}

	want := "_cl_name \"badnamequit\"\nseta custom \"abc\"\n"
	if got := buf.String(); got != want {
		t.Errorf("WriteArchived() =\n%q\nwant:\n%q", got, want)
	}
}

func TestCvarList(t *testing.T) {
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

	for _, cv := range []*Cvar{
		New("sv_gravity", "800", NOTIFY),
		New("cl_bob", "0.02", NONE),
		New("sv_altnoclip", "1", ARCHIVE),
		New("gamma", "1", ARCHIVE|NOTIFY),
	} {
		if err := cvs.Add(cv); err != nil {
			t.Fatalf("Add(%s) err = %v", cv.Name(), err)
		}
	}

	run := func(command string) string {
		t.Helper()
		buf := conlog.NewBuffer(32)
		origLog := conlog.Default()
		conlog.SetDefault(buf)
		t.Cleanup(func() { conlog.SetDefault(origLog) })

		cb.AddText(command + "\n")
		if err := cb.Execute(); err != nil {
			t.Fatalf("cb.Execute(%q) err = %v", command, err)
		}
		return string(buf.Dump())
	}

	wantFull := "   cl_bob \"0.02\"\n" +
		"*s gamma \"1\"\n" +
		"*  sv_altnoclip \"1\"\n" +
		" s sv_gravity \"800\"\n" +
		"4 cvars\n"
	if got := run("cvarlist"); got != wantFull {
		t.Errorf("cvarlist =\n%q\nwant:\n%q", got, wantFull)
	}

	wantPartial := "*  sv_altnoclip \"1\"\n" +
		" s sv_gravity \"800\"\n" +
		"2 cvars beginning with \"SV_\"\n"
	if got := run("cvarlist SV_"); got != wantPartial {
		t.Errorf("cvarlist SV_ =\n%q\nwant:\n%q", got, wantPartial)
	}

	wantNone := "0 cvars beginning with \"zzz\"\n"
	if got := run("cvarlist zzz"); got != wantNone {
		t.Errorf("cvarlist zzz =\n%q\nwant:\n%q", got, wantNone)
	}

	wantUsage := "cvarlist [prefix] : list cvars\n"
	if got := run("cvarlist a b"); got != wantUsage {
		t.Errorf("cvarlist a b =\n%q\nwant:\n%q", got, wantUsage)
	}
}

func TestCvarSetValue(t *testing.T) {
	negZero := float32(math.Copysign(0, -1))
	tests := []struct {
		name    string
		val     float32
		wantStr string
		wantVal float32
	}{
		{"zero", 0, "0", 0},
		{"neg_zero", negZero, "0", 0},
		{"int", 42, "42", 42},
		{"neg_int", -7, "-7", -7},
		{"frac", 0.5, "0.5", 0.5},
		{"nan", float32(math.NaN()), "0", 0},
		{"pos_inf", float32(math.Inf(1)), "0", 0},
		{"neg_inf", float32(math.Inf(-1)), "0", 0},
		{"large_float", 1e20, "100000000000000000000", 1e20},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cv := New("test", "99", NONE)
			cv.SetValue(tc.val)
			if got := cv.String(); got != tc.wantStr {
				t.Errorf("SetValue(%v): String() = %q, want %q", tc.val, got, tc.wantStr)
			}
			if got := cv.Value(); got != tc.wantVal {
				t.Errorf("SetValue(%v): Value() = %v, want %v", tc.val, got, tc.wantVal)
			}
		})
	}
}

func TestCvarInc(t *testing.T) {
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

	cb.AddText("inc fov\n")
	cb.AddText("inc fov -1.5\n")
	cb.AddText("inc fov nan\n")
	cb.AddText("inc fov inf\n")
	cb.AddText("inc fov -inf\n")
	cb.AddText("inc fov 1e100\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}

	if got := fov.String(); got != "89.5" {
		t.Errorf("fov.String() = %q, want %q", got, "89.5")
	}
	if got := fov.Value(); got != 89.5 {
		t.Errorf("fov.Value() = %v, want 89.5", got)
	}

	// Overflowing sum should leave the cvar unchanged.
	big := New("big", "3e38", NONE)
	if err := cvs.Add(big); err != nil {
		t.Fatalf("Add(big) err = %v", err)
	}
	cb.AddText("inc big 3e38\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}
	if got := big.String(); got != "3e38" {
		t.Errorf("big.String() after overflow = %q, want %q", got, "3e38")
	}
}

func TestCvarResetAllAndResetCfgDeterministicOrder(t *testing.T) {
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

	var order []string
	record := func(cv *Cvar) {
		order = append(order, cv.Name())
	}

	cVars := []*Cvar{
		New("z_arch", "1", ARCHIVE),
		New("m_nonarch", "2", NONE),
		New("a_arch", "3", ARCHIVE),
		New("b_nonarch", "4", NONE),
	}
	for _, cv := range cVars {
		if err := cvs.Add(cv); err != nil {
			t.Fatalf("Add(%s) err = %v", cv.Name(), err)
		}
		cv.SetByString("99")
		cv.SetCallback(record)
	}

	// resetcfg should reset only archived cvars in sorted order.
	cb.AddText("resetcfg\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute(resetcfg) err = %v", err)
	}
	wantCfgOrder := []string{"a_arch", "z_arch"}
	if len(order) != len(wantCfgOrder) || order[0] != wantCfgOrder[0] || order[1] != wantCfgOrder[1] {
		t.Fatalf("resetcfg callback order = %v, want %v", order, wantCfgOrder)
	}
	if cVars[1].String() != "99" || cVars[3].String() != "99" {
		t.Errorf("resetcfg modified non-archived cvars: m_nonarch=%q b_nonarch=%q", cVars[1].String(), cVars[3].String())
	}

	// Dirty all cvars again and test resetall order.
	for _, cv := range cVars {
		cv.SetByString("88")
	}
	order = nil
	cb.AddText("resetall\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute(resetall) err = %v", err)
	}
	wantAllOrder := []string{"a_arch", "b_nonarch", "m_nonarch", "z_arch"}
	if len(order) != len(wantAllOrder) {
		t.Fatalf("resetall callback order = %v, want %v", order, wantAllOrder)
	}
	for i := range wantAllOrder {
		if order[i] != wantAllOrder[i] {
			t.Fatalf("resetall callback order = %v, want %v", order, wantAllOrder)
		}
	}
}

func TestSetAndSetaRejectInvalidNames(t *testing.T) {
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

	cb.AddText("set \"\" 1\n")
	cb.AddText("seta \"\" 1\n")
	cb.AddText("set \"bad name\" 1\n")
	cb.AddText("seta \"bad;name\" 1\n")
	cb.AddText("seta valid_name 42\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("cb.Execute() err = %v", err)
	}

	if got := len(cvs); got != 1 {
		t.Fatalf("len(cvs) = %d, want 1 (only valid_name)", got)
	}
	cv, ok := cvs.Get("valid_name")
	if !ok || cv.String() != "42" || !cv.Archive() {
		t.Errorf("valid_name = (%v, %v), want value \"42\" archived", cv, ok)
	}
}

func TestCvarCycleDuplicates(t *testing.T) {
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

	run := func(command string) string {
		t.Helper()
		cb.AddText(command + "\n")
		if err := cb.Execute(); err != nil {
			t.Fatalf("cb.Execute(%q) err = %v", command, err)
		}
		return fov.String()
	}

	// Consecutive duplicates: 90 -> 120 -> 90.
	if got := run("cycle fov 90 90 120"); got != "120" {
		t.Fatalf("step 1: fov = %q, want %q", got, "120")
	}
	if got := run("cycle fov 90 90 120"); got != "90" {
		t.Fatalf("step 2: fov = %q, want %q", got, "90")
	}

	// Non-consecutive duplicates: 90 -> 105 -> 120 -> 90.
	for _, want := range []string{"105", "120", "90"} {
		if got := run("cycle fov 90 105 90 120"); got != want {
			t.Fatalf("non-consecutive cycle: fov = %q, want %q", got, want)
		}
	}

	// Value not in list resets to first entry.
	fov.SetByString("70")
	if got := run("cycle fov 90 90 120"); got != "90" {
		t.Fatalf("not-in-list cycle: fov = %q, want %q", got, "90")
	}

	// All identical entries stays on that entry.
	if got := run("cycle fov 90 90"); got != "90" {
		t.Fatalf("identical entries cycle: fov = %q, want %q", got, "90")
	}
}
