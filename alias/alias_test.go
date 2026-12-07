// SPDX-License-Identifier: GPL-2.0-or-later

package alias

import (
	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
	"testing"
)

func TestAliasCommands(t *testing.T) {
	al := New()
	cmds := cmd.New()
	if err := al.Commands(cmds); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteAlias(t *testing.T) {
	al := New()
	cmds := cmd.New()
	if err := al.Commands(cmds); err != nil {
		t.Fatal(err)
	}
	cb := cbuf.CommandBuffer{}
	worldCount := 0
	p := func(cb *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		if a.Full() != "world" {
			t.Errorf("Print() = %q, want %q", a.Full(), "world")
		} else {
			worldCount++
		}
		return true, nil
	}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(), // execute 'alias'
		al.Execute(),   // execute 'hello'
		p,              // execute 'world'
	})

	cb.AddText("alias hello world\n")
	cb.Execute()
	cb.AddText("hello\n")
	cb.AddText("world\n")
	cb.Execute()
	if worldCount != 2 {
		// for 'hello' -> 'world' and 'world'
		t.Errorf("Executed 'world' %d times, want %d", worldCount, 2)
	}
}

func TestPrintAlias(t *testing.T) {
	buf := conlog.NewBuffer(16)
	orig := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(orig) })

	al := New()
	cmds := cmd.New()
	if err := al.Commands(cmds); err != nil {
		t.Fatal(err)
	}
	cb := cbuf.CommandBuffer{}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(), // execute 'alias'
		al.Execute(),   // execute 'hello'
	})

	cb.AddText("alias hello world\n")
	cb.Execute()
	cb.AddText("alias")
	cb.Execute()
	if got := string(buf.Dump()); got != "  hello: world\n1 alias command(s)\n" {
		t.Errorf("%q", got)
	}
	buf.Clear()
	cb.AddText("alias hello")
	cb.Execute()
	if got := string(buf.Dump()); got != "  hello: world\n" {
		t.Errorf("%q", got)
	}
}
