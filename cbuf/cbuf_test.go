// SPDX-License-Identifier: GPL-2.0-or-later

package cbuf

import (
	"sync"
	"sync/atomic"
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

func TestCommandBufferConcurrent(t *testing.T) {
	c := &CommandBuffer{}
	var count atomic.Int64
	c.SetCommandExecutors([]Efunc{
		func(cb *CommandBuffer, a Arguments) (bool, error) {
			args := a.Args()
			if len(args) > 0 && args[0].String() == "reentrant" {
				cb.AddText("nested\n")
			}
			count.Add(1)
			return true, nil
		},
	})

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := range 100 {
			if i%10 == 0 {
				c.AddText("reentrant\n")
			} else {
				c.AddText("cmd\n")
			}
		}
	}()
	go func() {
		defer wg.Done()
		for range 100 {
			c.Execute()
		}
	}()
	wg.Wait()
	c.Execute()
	if got := count.Load(); got != 110 {
		t.Errorf("executed %d commands, want 110", got)
	}
}
