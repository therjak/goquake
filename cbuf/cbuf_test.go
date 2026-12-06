// SPDX-License-Identifier: GPL-2.0-or-later

package cbuf

import (
	"errors"
	"testing"
)

func TestWait(t *testing.T) {
	c := CommandBuffer{}
	runCount := 0
	c.SetCommandExecutors([]Efunc{
		func(cb *CommandBuffer, a Arguments) (bool, error) {
			runCount++
			return true, nil
		}})
	c.AddText("wait\n")
	c.AddText("test\n")
	c.AddText("test\n")
	c.AddText("wait\n")
	c.AddText("test\n")
	c.Execute()
	if runCount != 0 {
		t.Errorf("runCount=%v, want %v", runCount, 0)
	}
	c.Execute()
	if runCount != 2 {
		t.Errorf("runCount=%v, want %v", runCount, 2)
	}
	c.Execute()
	if runCount != 3 {
		t.Errorf("runCount=%v, want %v", runCount, 3)
	}
}

func TestClear(t *testing.T) {
	c := CommandBuffer{}
	runCount := 0
	c.SetCommandExecutors([]Efunc{
		func(cb *CommandBuffer, a Arguments) (bool, error) {
			runCount++
			return true, nil
		}})
	c.AddText("wait\n")
	c.AddText("test\n")
	c.Clear()
	if c.Buf() != "" {
		t.Fatalf("Buf()=%q, want empty", c.Buf())
	}
	c.AddText("test\n")
	c.Execute()
	if runCount != 1 {
		t.Errorf("runCount=%v, want %v", runCount, 1)
	}
}

func TestExecuteError(t *testing.T) {
	c := CommandBuffer{}
	wantErr := errors.New("boom")
	runCount := 0
	c.SetCommandExecutors([]Efunc{
		func(cb *CommandBuffer, a Arguments) (bool, error) {
			runCount++
			if a.Args()[0].String() == "fail" {
				return true, wantErr
			}
			return true, nil
		}})
	c.AddText("ok\nfail\nafter\n")
	err := c.Execute()
	if !errors.Is(err, wantErr) {
		t.Fatalf("Execute() err = %v, want %v", err, wantErr)
	}
	if runCount != 2 {
		t.Errorf("runCount = %d, want 2", runCount)
	}
	if c.Buf() != "after\n" {
		t.Errorf("Buf() = %q, want %q", c.Buf(), "after\n")
	}
}
