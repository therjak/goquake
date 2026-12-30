// SPDX-License-Identifier: GPL-2.0-or-later

package cbuf

import (
	"strings"
)

type CommandBuffer struct {
	// original: buffer of 8192 byte size
	buf string

	ex executors
	// toogle to add a wait to Cbuf_Execute,
	// causing the following commands to be executed one frame later
	wait bool

	execGen uint64
}

func (c *CommandBuffer) Execute() error {
	c.execGen++
	for len(c.buf) > 0 {
		i := 0
		quote := false
	LineLoop:
		for i = 0; i < len(c.buf); i++ {
			switch c.buf[i] {
			case '"':
				quote = !quote
				continue LineLoop
			case ';':
				if quote {
					continue LineLoop
				}
				break LineLoop
			case '\n':
				break LineLoop
			}
		}
		// do not put ';' or '\n' in line
		line := c.buf[:i]
		// but remove this char as well
		if i < len(c.buf) {
			i++
		}
		c.buf = c.buf[i:]

		if err := c.ex.execute(c, line); err != nil {
			return err
		}

		if c.wait {
			// wait for the next frame to continue executing
			c.wait = false
			return nil
		}
	}
	return nil
}

func (c *CommandBuffer) AddText(text string) {
	c.buf = c.buf + text
}

func (c *CommandBuffer) InsertText(text string) {
	c.buf = text + "\n" + c.buf
}

func (c *CommandBuffer) SetCommandExecutors(e []Efunc) {
	var wait Efunc = func(cb *CommandBuffer, a Arguments) (bool, error) {
		n := a.Args()
		if len(n) == 0 {
			return false, nil
		}
		name := strings.ToLower(n[0].String())
		if name == "wait" {
			cb.wait = true
			return true, nil
		}
		return false, nil
	}
	c.ex = append([]Efunc{wait}, e...)
}

func (c *CommandBuffer) Buf() string {
	return c.buf
}

func (c *CommandBuffer) Clear() {
	c.buf = ""
	c.wait = false
}

func (c *CommandBuffer) ExecutionGen() uint64 {
	return c.execGen
}

func (c *CommandBuffer) ExecuteCommand(s string) error {
	c.execGen++
	return c.ex.execute(c, s)
}
