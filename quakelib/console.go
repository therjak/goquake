// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"fmt"
	"log"
	"log/slog"
	"os"
	"path"
	"strings"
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
	maxNotifyLines = 4
)

type qconsole struct {
	buf              *conlog.Buffer
	wrapped          []string
	wrappedBuf       *conlog.Buffer
	wrappedWidth     int
	wrappedVersion   uint64
	lastCenter       string // just a temporary to prevent double print
	backScroll       int    // lines up from bottom to display
	width            int    // pixels
	height           int    // pixels
	lineWidth        int    // characters
	visibleLines     int    // con_vislines
	chatTeam         bool
	initialized      bool
	forceDuplication bool // because no entities to refresh
}

func (c *qconsole) buffer() *conlog.Buffer {
	if c.buf != nil {
		return c.buf
	}
	return conlog.Default()
}

func (c *qconsole) effectiveLineWidth() int {
	if c.lineWidth > 0 {
		return c.lineWidth
	}
	return 38
}

func wrapLines(lines []string, width int) []string {
	if width <= 0 {
		width = 38
	}
	out := make([]string, 0, len(lines))
	for _, s := range lines {
		s = strings.TrimSuffix(s, "\n")
		if len(s) == 0 {
			out = append(out, "")
			continue
		}
		for len(s) > width {
			out = append(out, s[:width])
			s = s[width:]
		}
		out = append(out, s)
	}
	return out
}

func (c *qconsole) ensureWrapped() []string {
	buf := c.buffer()
	w := c.effectiveLineWidth()
	v := buf.Version()
	if c.wrappedBuf == buf && c.wrappedWidth == w && c.wrappedVersion == v && c.wrapped != nil {
		return c.wrapped
	}
	lines, ver := buf.LinesWithVersion()
	c.wrapped = wrapLines(lines, w)
	c.wrappedBuf = buf
	c.wrappedWidth = w
	c.wrappedVersion = ver
	return c.wrapped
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
	if w < 1 || w == c.lineWidth { // ConsoleWidth
		return
	}
	c.lineWidth = w
	c.wrapped = nil

	c.ClearNotify()
	c.backScroll = 0
}

func consoleInit() {
	console.lineWidth = 38
	slog.Info("Console initialized")

	console.initialized = true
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
		if keyDestination == keys.Menu {
			leaveVideoMenu()
		}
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
	max := len(c.ensureWrapped()) - (c.visibleLines / 8) + 2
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
	b := c.buffer().Dump()
	err = os.WriteFile(fn, b, os.ModePerm)
	if err != nil {
		conlog.Printf("ERROR: couln't write file %s.\n", fn)
		return
	}
	conlog.Printf("Dumped console text to %s.\n", fn)
}

func (c *qconsole) Clear() {
	c.buffer().Clear()
	c.backScroll = 0
}

func (c *qconsole) ClearNotify() {
	c.buffer().ClearNotify()
}

// Con_MessageMode_f and Con_MessageMode2_f
func (c *qconsole) messageMode(team bool) {
	if cls.state != ca_connected || cls.demoPlayback {
		return
	}
	c.chatTeam = team
	keyDestination = keys.Message
}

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
	parts := strings.SplitSeq(txt, "\n")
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
			c.Print(p + "\n")
		}
	}
}

func (c *qconsole) Print(txt string) {
	if !c.initialized {
		return
	}
	if cmdl.Dedicated() {
		// no graphics mode
		return
	}

	c.buffer().Print(txt)
}

func (c *qconsole) PlayPendingSounds() {
	if c.buffer().ConsumeTalkSound() {
		localSound(lsTalk)
	}
}

func (c *qconsole) DrawNotify() {
	qCanvas.Set(CANVAS_CONSOLE)
	y := c.height
	maxAge := time.Duration(float64(cvars.ConsoleNotifyTime.Value()) * float64(time.Second))
	raw := c.buffer().NotifyLines(maxNotifyLines, maxAge)
	lines := wrapLines(raw, c.effectiveLineWidth())
	if len(lines) > maxNotifyLines {
		lines = lines[len(lines)-maxNotifyLines:]
	}
	for _, line := range lines {
		DrawStringWhite(8, y, line)
		y += 8
		screen.tileClearUpdates = 0
	}

	// TODO(therjak): add missing chat functionality again
}

func (c *qconsole) Draw(lines int) {
	if lines <= 0 {
		return
	}
	c.visibleLines = lines * c.height / screen.Height()
	qCanvas.Set(CANVAS_CONSOLE)

	DrawConsoleBackground()

	rows := (c.visibleLines + 7) / 8
	y := c.height - rows*8
	rows -= 2 // for input and version line
	sb := 0
	if c.backScroll != 0 {
		sb = 2
	}
	wrapped := c.ensureWrapped()
	want := rows - sb
	var visible []string
	if want > 0 {
		end := len(wrapped) - (sb + c.backScroll)
		if end > 0 {
			start := max(0, end-want)
			visible = wrapped[start:end]
		}
	}
	if pad := want - len(visible); pad > 0 {
		y += pad * 8
	}
	for _, line := range visible {
		DrawStringWhite(8, y, line)
		y += 8
	}
	if c.backScroll != 0 {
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

func init() {
	conlog.SetMirror(func(s string) {
		log.Print(s)
	})
}

const (
	// 40 chars, starts with 1d, ends with 1f, 1e between
	quakeBar = "\x1d\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1e\x1f\n"
)

func (c *qconsole) printBar() {
	// TODO(therjak): we need a conlog.PrintBar
	if c.lineWidth >= len(quakeBar)-1 {
		c.Print(quakeBar)
	} else {
		var b strings.Builder
		b.WriteByte('\x1d')
		for i := 2; i < c.lineWidth; i++ {
			b.WriteByte('\x1e')
		}
		b.WriteByte('\x1f')
		b.WriteByte('\n')
		c.Print(b.String())
	}
}
