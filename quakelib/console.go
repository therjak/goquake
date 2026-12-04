// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"fmt"
	"log"
	"log/slog"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"goquake/cbuf"
	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvar"
	"goquake/cvars"
	"goquake/filesystem"
	"goquake/keys"
	"goquake/math"
	svc "goquake/protocol/server"
	"goquake/version"
)

const (
	CON_TEXTSIZE = 65536
	CON_MINSIZE  = 16384
)

type qconsole struct {
	mu               sync.Mutex
	times            [4]time.Time
	lastCenter       string // just a temporary to prevent double print
	text             []byte
	origText         []string
	backScroll       int // lines up from bottom to display
	totalLines       int // total lines in console scrollback
	current          int // where next message will be printed
	x                int // offset in current line for next print
	width            int // pixels
	height           int // pixels
	lineWidth        int // characters
	visibleLines     int // con_vislines
	chatTeam         bool
	initialized      bool
	forceDuplication bool // because no entities to refresh
}

func (c *qconsole) Height() int {
	return c.height
}

func (c *qconsole) Width() int {
	return c.width
}

func init() {
	f := func(_ *cvar.Cvar) {
		screen.RecalcViewRect()
		console.UpdateSize(screen.Width(), screen.Height())
	}
	cvars.ScreenConsoleWidth.SetCallback(f)
	cvars.ScreenConsoleScale.SetCallback(f)
}

func (c *qconsole) UpdateSize(width, height int) {
	w := func() int {
		if cvars.ScreenConsoleWidth.Value() > 0 {
			return int(cvars.ScreenConsoleWidth.Value())
		}
		if cvars.ScreenConsoleScale.Value() > 0 {
			return int(float32(width) / cvars.ScreenConsoleScale.Value())
		}
		return width
	}()
	w = math.Clamp(320, w, width)
	w &= 0xFFFFFFF8

	c.width = w
	c.height = c.width * height / width
}

// produce new line breaks in case of a new width
func (c *qconsole) CheckResize() {
	w := (c.width / 8) - 2
	if w == c.lineWidth { // ConsoleWidth
		return
	}
	c.lineWidth = w
	// do the reflow
	// TODO

	c.ClearNotify()
	c.backScroll = 0
}

func consoleInit() {
	console.mu.Lock()
	console.lineWidth = 38
	console.initialized = true
	console.mu.Unlock()
	slog.Info("Console initialized")
}

func (c *qconsole) Toggle() {
	if keyDestination == keys.Console {
		// TODO(therjak): clear typing area
		c.backScroll = 0
		// TODO(therjak): return to the bottom of the command history

		if cls.state == ca_connected {
			inputActivate()
			keyDestination = keys.Game
		} else {
			enterMenuMain()
		}
	} else {
		IN_Deactivate()
		keyDestination = keys.Console
	}

	screen.EndLoadingPlaque()
	c.ClearNotify()
}

func (c *qconsole) BackScrollEnd() {
	c.backScroll = 0
}

func (c *qconsole) BackScrollHome() {
	c.backScroll = c.maxBackScroll()
}

func (c *qconsole) scrollStep(page bool) int {
	if page {
		return (c.visibleLines / 8) - 4
	}
	return 1
}

func (c *qconsole) maxBackScroll() int {
	// TODO(therjak): this should not be origText
	max := len(c.origText) - (c.visibleLines / 8) + 2
	if max < 0 {
		return 0
	}
	return max
}

func (c *qconsole) clampBackScroll() {
	c.backScroll = math.Clamp(0, c.backScroll, c.maxBackScroll())
}

func (c *qconsole) BackScrollUp(page bool) {
	c.backScroll += c.scrollStep(page)
	c.clampBackScroll()
}

func (c *qconsole) BackScrollDown(page bool) {
	c.backScroll -= c.scrollStep(page)
	c.clampBackScroll()
}

var (
	console = qconsole{
		lineWidth: 38,
	}
)

func (c *qconsole) currentHeight() int {
	return screen.consoleLines
}

func init() {
	addCommand("toggleconsole", func(a cbuf.Arguments) error {
		console.Toggle()
		return nil
	})
	addCommand("clear", func(a cbuf.Arguments) error {
		console.Clear()
		return nil
	})
	addCommand("messagemode", func(a cbuf.Arguments) error {
		console.messageMode(false)
		return nil
	})
	addCommand("messagemode2", func(a cbuf.Arguments) error {
		console.messageMode(true)
		return nil
	})

	addCommand("condump", func(a cbuf.Arguments) error {
		console.dump()
		return nil
	})
}

func (c *qconsole) dump() {
	fn := path.Join(filesystem.GameDir(), "condump.txt")
	err := os.MkdirAll(filesystem.GameDir(), os.ModePerm)
	if err != nil {
		conlog.Printf("Could not create directory")
		return
	}
	c.mu.Lock()
	s := strings.Join(c.origText, "")
	c.mu.Unlock()
	b := []byte(s)
	for i := range b {
		b[i] &= 0x7f
	}
	err = os.WriteFile(fn, b, os.ModePerm)
	if err != nil {
		conlog.Printf("ERROR: couln't write file %s.\n", fn)
		return
	}
	conlog.Printf("Dumped console text to %s.\n", fn)
}

func (c *qconsole) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.text = []byte{}
	c.origText = []string{}
	c.backScroll = 0
}

func (q *qconsole) ClearNotify() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.times = [4]time.Time{}
}

// Con_MessageMode_f and Con_MessageMode2_f
func (q *qconsole) messageMode(team bool) {
	if cls.state != ca_connected || cls.demoPlayback {
		return
	}
	q.chatTeam = team
	keyDestination = keys.Message
}

var (
	printRecursionProtection = false
)

func (c *qconsole) Printf(format string, v ...any) {
	c.Print(fmt.Sprintf(format, v...))
}

func (c *qconsole) CenterPrint(txt string) {
	// TODO(therjak): this is the function to pass to conlog.CenterPrint
	if cl.gameType == svc.GameDeathmatch &&
		cvars.ConsoleLogCenterPrint.Value() != 2 {
		return
	}
	if txt == c.lastCenter {
		return
	}
	c.lastCenter = txt
	if cvars.ConsoleLogCenterPrint.Bool() {
		c.printBar()
		c.centerPrint(txt) // '\n' is not needed as centerPrint adds it
		c.printBar()
		// clear the notify times to make sure the txt is not shown
		// twice: in the center and in the notification line at the
		// top of the screen.
		c.ClearNotify()
	}
}

const (
	centerPrintWhitespace = "                    " // 20x 'x20'
)

func (c *qconsole) centerPrint(txt string) {
	w := min(40, c.lineWidth)
	parts := strings.SplitSeq(txt, "\\n")
	// Split removes the '\n' so we can not forget to add it again.
	// Its probably ok to use Split and create new strings afterwards
	// as we add whitespace in most cases. The special case where we
	// could avoid a new string should be rare.
	for p := range parts {
		l := len(p)
		if l < w {
			wl := (w - l) / 2
			c.Print(centerPrintWhitespace[:wl] + p + "\n")
		} else {
			c.Print(txt + "\n")
		}
	}
}

func (c *qconsole) Print(txt string) {
	if cmdl.Dedicated() {
		// no graphics mode
		return
	}
	c.mu.Lock()
	if !c.initialized {
		c.mu.Unlock()
		return
	}
	talkSound := len(txt) > 0 && txt[0] == 1
	c.printLocked(txt)
	c.mu.Unlock()
	if talkSound {
		localSound(lsTalk)
	}
}

func (c *qconsole) DrawNotify() {
	qCanvas.Set(CANVAS_CONSOLE)
	y := c.height
	lines := 0
	delta := float64(cvars.ConsoleNotifyTime.Value()) // #sec to display
	c.mu.Lock()
	for _, t := range c.times {
		diff := time.Since(t).Seconds()
		if diff < delta {
			lines++
		}
	}

	l := len(c.origText)
	var toDraw []string
	if lines > 0 && lines <= l {
		toDraw = make([]string, lines)
		copy(toDraw, c.origText[l-lines:l])
	}
	c.mu.Unlock()

	for _, line := range toDraw {
		DrawStringWhite(8, y, line)
		y += 8
		screen.tileClearUpdates = 0
	}

	// TODO(therjak): add missing chat functionality again
}

func (c *qconsole) Draw(lines int) {
	// TODO(therjak): add line break functionality and respect '\n'
	// i.a. do not draw origText but a derived version
	if lines <= 0 {
		return
	}
	c.visibleLines = lines * c.height / screen.Height()
	qCanvas.Set(CANVAS_CONSOLE)

	DrawConsoleBackground()

	rows := (c.visibleLines + 7) / 8
	y := c.height - rows*8
	rows -= 2 // for input and version line
	c.mu.Lock()
	backScroll := c.backScroll
	sb := 0
	if backScroll != 0 {
		sb = 2
	}
	total := len(c.origText)
	start := total - rows
	end := total - sb
	drawLines := make([]string, 0, max(0, end-start))
	emptyPrefix := 0
	for i := start; i < end; i++ {
		j := i - backScroll
		if j < 0 {
			emptyPrefix++
			continue
		}
		if j < total {
			drawLines = append(drawLines, c.origText[j])
		}
	}
	c.mu.Unlock()

	y += emptyPrefix * 8
	for _, line := range drawLines {
		// draw the actual text
		DrawStringWhite(8, y, line)
		y += 8
	}
	if backScroll != 0 {
		y += 8 // blank line
		nx := 8
		for i := 0; i < c.lineWidth; i++ {
			DrawCharacterWhite(nx, y, '^')
			nx += 8
		}
	}

	c.drawInput()
	version := fmt.Sprintf("GoQuake %1.2f.%d", version.Base, version.Patch)
	y += 8
	x := (c.lineWidth - len(version) + 2) * 8
	DrawStringWhite(x, y, version)
}

func (c *qconsole) drawInput() {
	if keyDestination != keys.Console && !c.forceDuplication {
		return
	}
	// TODO(therjak): some kind of scrolling in case of len(keyInput.text > lineWidth
	DrawStringWhite(8, c.height-16, keyInput.String())

	// TODO(therjak): cursor blinking
	// depending on con_cursorspeed and key_blinktime
	DrawPicture(8+keyInput.cursorXPos*8, c.height-16, keyInput.Cursor())
}

// Con_Print
func (q *qconsole) print(txt string) {
	if len(txt) < 1 {
		return
	}
	talkSound := txt[0] == 1
	q.mu.Lock()
	q.printLocked(txt)
	q.mu.Unlock()
	if talkSound {
		localSound(lsTalk)
	}
}

// Con_Print (caller must hold q.mu)
func (q *qconsole) printLocked(txt string) {
	if len(txt) < 1 {
		return
	}
	switch txt[0] {
	case 1, 2:
		// make the string copper color
		b := []byte(txt[1:])
		for i := range b {
			if b[i] != '\n' {
				b[i] = b[i] | 128
			}
		}
		txt = string(b)
	}

	var a []string
	for {
		// TODO(therjak): why do we need to check for \r?
		// if yes, change to IndexAny(txt, "\n\r")
		m := strings.Index(txt, "\n")
		if m < 0 {
			break
		}
		a = append(a, txt[:m+1]) // Dropping the '\n' would break the code below
		txt = txt[m+1:]
	}
	if len(txt) > 0 {
		a = append(a, txt)
	}

	times := 0
	// FIXME(therjak): We are only allowed to make a line break if we find
	// a '\n'. Otherwise we break text output originating from the vm.
	// This also means we need to verify we did not remove a '\n' in
	// conlog.Print
	ol := len(q.origText)
	if ol == 0 || strings.HasSuffix(q.origText[ol-1], "\n") {
		q.origText = append(q.origText, a...)
		times = len(a)
	} else {
		q.origText[ol-1] = q.origText[ol-1] + a[0]
		q.origText = append(q.origText, a[1:]...)
		times = len(a[1:]) // only add a time if actually a new line was added
	}

	t := time.Now()
	newTimes := q.times[:]
	for i := 0; i < times; i++ {
		newTimes = append(newTimes, t)
	}
	copy(q.times[:], newTimes[len(newTimes)-4:])
}

// do not use. use conlog.Printf
func conPrintf(format string, v ...any) {
	s := fmt.Sprintf(format, v...)
	log.Print(s)
	console.Print(s)
}

func init() {
	conlog.SetPrintf(conPrintf)
}

const (
	// 40 chars, starts with 1d, ends with 1f, 1e between
	quakeBar = "\x1d\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1f\n"
)

func (c *qconsole) printBar() {
	// TODO(therjak): we need a conlog.PrintBar
	if c.lineWidth >= len(quakeBar) {
		c.Print(quakeBar)
	} else {
		var b strings.Builder
		b.WriteByte('\x1d')
		for i := 2; i < console.lineWidth; i++ {
			b.WriteByte('\x1e')
		}
		b.WriteByte('\x1f')
		b.WriteByte('\n')
		c.Print(b.String())
	}
}
