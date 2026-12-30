// SPDX-License-Identifier: GPL-2.0-or-later

package alias

import (
	"maps"
	"slices"
	"strings"

	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
)

type Aliases struct {
	m map[string]string
}

func (al *Aliases) alias() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch c := len(args); c {
		case 0:
			al.listAliases()
		case 1:
			al.printAlias(args[0])
		default:
			al.setAlias(args)
		}
		return nil
	}
}

func (al *Aliases) listAliases() {
	if len(al.m) == 0 {
		conlog.Printf("no alias commands found\n")
		return
	}
	for _, k := range slices.Sorted(maps.Keys(al.m)) {
		// each alias value ends with a '\n'
		conlog.Printf("  %s: %s", k, al.m[k])
	}
	conlog.Printf("%v alias command(s)\n", len(al.m))
}

func (al *Aliases) printAlias(arg cbuf.QArg) {
	name := strings.ToLower(arg.String())
	if v, ok := al.m[name]; ok {
		conlog.Printf("  %s: %s", name, v)
	}
}

func join(a []cbuf.QArg, sep string) string {
	switch len(a) {
	case 0:
		return ""
	case 1:
		return a[0].String()
	}
	n := len(sep) * (len(a) - 1)
	for i := range a {
		n += len(a[i].String())
	}

	b := make([]byte, n)
	bp := copy(b, a[0].String())
	for _, s := range a[1:] {
		bp += copy(b[bp:], sep)
		bp += copy(b[bp:], s.String())
	}
	return string(b)
}

func (al *Aliases) setAlias(args []cbuf.QArg) {
	// join the parts, the parts have '"' already removed
	// len(args) > 1,
	name := strings.ToLower(args[0].String())
	if strings.TrimSpace(name) == "" {
		conlog.Printf("Alias name cannot be empty\n")
		return
	}
	command := join(args[1:], " ")
	if al.m == nil {
		al.m = make(map[string]string)
	}
	al.m[name] = strings.TrimSpace(command) + "\n"
}

func (al *Aliases) unalias() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch c := len(args); c {
		case 1:
			name := strings.ToLower(args[0].String())
			if _, ok := al.m[name]; ok {
				delete(al.m, name)
			} else {
				conlog.Printf("No alias named %s\n", name)
			}
		default:
			conlog.Printf("unalias <name> : delete alias\n")
		}
		return nil
	}
}

func (al *Aliases) unaliasAll() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		clear(al.m)
		return nil
	}
}

const maxAliasLoops = 64

func (al *Aliases) Execute() func(cb *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
	var (
		lastCB     *cbuf.CommandBuffer
		lastGen    uint64
		aliasCount int
	)
	return func(cb *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		args := a.Args()
		if len(args) < 1 {
			return false, nil
		}
		name := strings.ToLower(args[0].String())
		if v, ok := al.m[name]; ok {
			gen := cb.ExecutionGen()
			if cb != lastCB || gen != lastGen {
				lastCB = cb
				lastGen = gen
				aliasCount = 0
			}
			if aliasCount >= maxAliasLoops {
				if aliasCount == maxAliasLoops {
					conlog.Printf("Alias loop detected\n")
					aliasCount++
				}
				return true, nil
			}
			aliasCount++
			cb.InsertText(v)
			return true, nil
		}
		return false, nil
	}
}

func (al *Aliases) Commands(c *cmd.Commands) error {
	if err := c.Add("alias", al.alias()); err != nil {
		return err
	}
	if err := c.Add("unalias", al.unalias()); err != nil {
		return err
	}
	if err := c.Add("unaliasall", al.unaliasAll()); err != nil {
		return err
	}
	return nil
}

func New() *Aliases {
	return &Aliases{
		m: make(map[string]string),
	}
}
