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

func TestAliasLoopDetection(t *testing.T) {
	tests := []struct {
		name  string
		setup string
		run   string
	}{
		{
			name:  "self recursion",
			setup: "alias loop loop\n",
			run:   "loop; after\n",
		},
		{
			name:  "mutual recursion",
			setup: "alias a b\nalias b a\n",
			run:   "a; after\n",
		},
		{
			name:  "branching recursion",
			setup: "alias fork \"fork; fork\"\n",
			run:   "fork; after\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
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
			afterCount := 0
			p := func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
				if a.Args()[0].String() == "after" {
					afterCount++
					return true, nil
				}
				return false, nil
			}
			cb.SetCommandExecutors([]cbuf.Efunc{
				cmds.Execute(),
				al.Execute(),
				p,
			})

			cb.AddText(tc.setup)
			if err := cb.Execute(); err != nil {
				t.Fatalf("setup Execute() err = %v", err)
			}
			cb.AddText(tc.run)
			if err := cb.Execute(); err != nil {
				t.Fatalf("run Execute() err = %v", err)
			}
			if got := string(buf.Dump()); got != "Alias loop detected\n" {
				t.Errorf("log = %q, want %q", got, "Alias loop detected\n")
			}
			if afterCount != 1 {
				t.Errorf("afterCount = %d, want 1", afterCount)
			}

			// Normal aliases continue working on subsequent Execute calls.
			buf.Clear()
			cb.AddText("alias ok after\nok\n")
			if err := cb.Execute(); err != nil {
				t.Fatalf("recovery Execute() err = %v", err)
			}
			if got := string(buf.Dump()); got != "" {
				t.Errorf("recovery log = %q, want empty", got)
			}
			if afterCount != 2 {
				t.Errorf("afterCount after recovery = %d, want 2", afterCount)
			}
		})
	}
}

func TestAliasWaitLoopAllowed(t *testing.T) {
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
	ticks := 0
	p := func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		if a.Args()[0].String() == "tick" {
			ticks++
			return true, nil
		}
		return false, nil
	}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(),
		al.Execute(),
		p,
	})

	cb.AddText("alias loop \"tick; wait; loop\"\nloop\n")
	frames := maxAliasLoops + 10
	for range frames {
		if err := cb.Execute(); err != nil {
			t.Fatalf("Execute() err = %v", err)
		}
	}
	if ticks != frames {
		t.Errorf("ticks = %d, want %d", ticks, frames)
	}
	if got := string(buf.Dump()); got != "" {
		t.Errorf("log = %q, want empty", got)
	}
}

func TestAliasCaseInsensitive(t *testing.T) {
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
	var ran []string
	p := func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		ran = append(ran, a.Full())
		return true, nil
	}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(),
		al.Execute(),
		p,
	})

	cb.AddText("alias Foo one\nfoo\nFOO\nFoo\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(ran) != 3 || ran[0] != "one" || ran[1] != "one" || ran[2] != "one" {
		t.Fatalf("ran = %v, want [one one one]", ran)
	}

	// Overwrite with different casing updates the same entry.
	cb.AddText("alias FOO two\nalias fOo\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(al.m) != 1 {
		t.Fatalf("len(al.m) = %d, want 1", len(al.m))
	}
	if got := string(buf.Dump()); got != "  foo: two\n" {
		t.Errorf("log = %q, want %q", got, "  foo: two\n")
	}

	// Unalias with different casing deletes the entry.
	buf.Clear()
	cb.AddText("unalias FoO\nalias\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(al.m) != 0 {
		t.Fatalf("len(al.m) = %d, want 0", len(al.m))
	}
	if got := string(buf.Dump()); got != "no alias commands found\n" {
		t.Errorf("log = %q, want %q", got, "no alias commands found\n")
	}
}

func TestListAliasesSorted(t *testing.T) {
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
		cmds.Execute(),
		al.Execute(),
	})

	cb.AddText("alias zeta cmd3\nalias alpha cmd1\nalias mid cmd2\nalias\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	want := "  alpha: cmd1\n  mid: cmd2\n  zeta: cmd3\n3 alias command(s)\n"
	if got := string(buf.Dump()); got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

func TestEmptyAliasName(t *testing.T) {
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
		cmds.Execute(),
		al.Execute(),
	})

	cb.AddText("alias \"\" \"echo hi\"\nalias \"   \" \"echo hi\"\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(al.m) != 0 {
		t.Fatalf("len(al.m) = %d, want 0", len(al.m))
	}
	want := "Alias name cannot be empty\nAlias name cannot be empty\n"
	if got := string(buf.Dump()); got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}

func TestZeroValueAliases(t *testing.T) {
	buf := conlog.NewBuffer(16)
	orig := conlog.Default()
	conlog.SetDefault(buf)
	t.Cleanup(func() { conlog.SetDefault(orig) })

	var al Aliases
	cmds := cmd.New()
	if err := al.Commands(cmds); err != nil {
		t.Fatal(err)
	}
	cb := cbuf.CommandBuffer{}
	ran := 0
	p := func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		if a.Full() == "ping" {
			ran++
			return true, nil
		}
		return false, nil
	}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(),
		al.Execute(),
		p,
	})

	// Operations on zero-value Aliases before any alias is defined.
	cb.AddText("alias\nalias missing\nunalias missing\nunaliasall\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}

	// Defining, executing, and clearing via unaliasall.
	cb.AddText("alias a ping\na\nunaliasall\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if ran != 1 {
		t.Errorf("ran = %d, want 1", ran)
	}
	if len(al.m) != 0 {
		t.Errorf("len(al.m) = %d, want 0", len(al.m))
	}
}

func TestUnaliasErrors(t *testing.T) {
	tests := []struct {
		name string
		cmd  string
		want string
	}{
		{
			name: "missing alias",
			cmd:  "unalias missing\n",
			want: "No alias named missing\n",
		},
		{
			name: "no args",
			cmd:  "unalias\n",
			want: "unalias <name> : delete alias\n",
		},
		{
			name: "too many args",
			cmd:  "unalias a b\n",
			want: "unalias <name> : delete alias\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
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
				cmds.Execute(),
				al.Execute(),
			})

			cb.AddText(tc.cmd)
			if err := cb.Execute(); err != nil {
				t.Fatalf("Execute() err = %v", err)
			}
			if got := string(buf.Dump()); got != tc.want {
				t.Errorf("log = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestUnaliasAll(t *testing.T) {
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
		cmds.Execute(),
		al.Execute(),
	})

	cb.AddText("alias a one\nalias b two\nunaliasall\nalias\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(al.m) != 0 {
		t.Fatalf("len(al.m) = %d, want 0", len(al.m))
	}
	if got := string(buf.Dump()); got != "no alias commands found\n" {
		t.Errorf("log = %q, want %q", got, "no alias commands found\n")
	}
}

func TestPrintNonexistentAlias(t *testing.T) {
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
		cmds.Execute(),
		al.Execute(),
	})

	cb.AddText("alias missing\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if got := string(buf.Dump()); got != "" {
		t.Errorf("log = %q, want empty", got)
	}
}

func TestAliasBodyForms(t *testing.T) {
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
	var ran []string
	p := func(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		ran = append(ran, a.Full())
		return true, nil
	}
	cb.SetCommandExecutors([]cbuf.Efunc{
		cmds.Execute(),
		al.Execute(),
		p,
	})

	// Multi-token unquoted command body and empty no-op command body.
	cb.AddText("alias greet echo a b\nalias nop \"\"\ngreet\nnop\nalias\n")
	if err := cb.Execute(); err != nil {
		t.Fatalf("Execute() err = %v", err)
	}
	if len(ran) != 1 || ran[0] != "echo a b" {
		t.Errorf("ran = %v, want [echo a b]", ran)
	}
	want := "  greet: echo a b\n  nop: \n2 alias command(s)\n"
	if got := string(buf.Dump()); got != want {
		t.Errorf("log = %q, want %q", got, want)
	}
}
