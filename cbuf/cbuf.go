// SPDX-License-Identifier: GPL-2.0-or-later

package cbuf

import (
	"strings"
	"sync"
)

var (
	cbuf CommandBuffer
)

type CommandBuffer struct {
	mu sync.Mutex
	// original: buffer of 8192 byte size
	buf string

	ex executors
	// toogle to add a wait to Cbuf_Execute,
	// causing the following commands to be executed one frame later
	wait bool
}

func (c *CommandBuffer) Execute() {
	for {
		c.mu.Lock()
		if len(c.buf) == 0 {
			c.mu.Unlock()
			return
		}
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
		ex := c.ex
		c.mu.Unlock()

		ex.execute(c, line)

		c.mu.Lock()
		if c.wait {
			// wait for the next frame to continue executing
			c.wait = false
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
	}
}

func (c *CommandBuffer) AddText(text string) {
	c.mu.Lock()
	c.buf = c.buf + text
	c.mu.Unlock()
}

func (c *CommandBuffer) InsertText(text string) {
	c.mu.Lock()
	c.buf = text + "\n" + c.buf
	c.mu.Unlock()
}

func (c *CommandBuffer) SetCommandExecutors(e []Efunc) {
	var wait Efunc = func(cb *CommandBuffer, a Arguments) (bool, error) {
		n := a.Args()
		if len(n) == 0 {
			return false, nil
		}
		name := strings.ToLower(n[0].String())
		if name == "wait" {
			cb.mu.Lock()
			cb.wait = true
			cb.mu.Unlock()
			return true, nil
		}
		return false, nil
	}
	c.mu.Lock()
	c.ex = append([]Efunc{wait}, e...)
	c.mu.Unlock()
}

func (c *CommandBuffer) Buf() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf
}

// TODO(therjak): the following functions are deprecated and should be removed

func Execute() {
	cbuf.Execute()
}

func InsertText(text string) {
	cbuf.InsertText(text)
}

func AddText(text string) {
	cbuf.AddText(text)
}

func SetCommandExecutors(e []Efunc) {
	cbuf.SetCommandExecutors(e)
}

func ExecuteCommand(s string) error {
	return cbuf.ex.execute(&cbuf, s)
}
