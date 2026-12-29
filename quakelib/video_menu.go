// SPDX-License-Identifier: GPL-2.0-or-later
package quakelib

import (
	"fmt"
	"log/slog"

	"goquake/cvars"
	kc "goquake/keycode"
)

type qVideoMenu struct {
	items         []MenuItem
	selectedIndex int
}

func (m *qVideoMenu) HandleKey(key kc.KeyCode) {
	switch key {
	case kc.ESCAPE, kc.BBUTTON:
		syncVideoCvars()
		localSound(lsMenu1)
		enterMenuOptions()
	case kc.UPARROW:
		localSound(lsMenu1)
		m.selectedIndex = (m.selectedIndex + len(m.items) - 1) % len(m.items)
	case kc.DOWNARROW:
		localSound(lsMenu1)
		m.selectedIndex = (m.selectedIndex + 1) % len(m.items)
	case kc.LEFTARROW:
		localSound(lsMenu3)
		m.items[m.selectedIndex].Left()
	case kc.RIGHTARROW:
		localSound(lsMenu3)
		m.items[m.selectedIndex].Right()
	case kc.ENTER, kc.KP_ENTER, kc.ABUTTON:
		qmenu.playEnterSound = true
		m.items[m.selectedIndex].Enter()
	}
}

func (m *qVideoMenu) Draw() {
	// We draw on a 320x200 screen
	DrawPicture(16, 4, GetCachedPicture("gfx/qplaque.lmp"))

	p := GetCachedPicture("gfx/p_option.lmp")
	DrawPicture((320-p.Width)/2, 4, p)

	title := "Video Options"
	DrawStringWhite((320-8*len(title))/2, 32, title)

	for _, item := range m.items {
		item.Draw()
	}
	m.items[m.selectedIndex].DrawCursor()
}

var (
	videoMenu = qVideoMenu{
		items: makeVideoMenuItems(),
	}
)

func makeVideoMenuItems() []MenuItem {
	return []MenuItem{
		&MenuItemResolution{qMenuItem{168, 8 * 6}},
		&MenuItemFullscreen{qMenuItem{168, 8 * 8}},
		&MenuItemVerticalSync{qMenuItem{168, 8 * 9}},
		&MenuItemVideoTest{qMenuItem{168, 8 * 11}},
		&MenuItemVideoAccept{qMenuItem{168, 8 * 12}},
	}
}

type MenuItemResolution struct{ qMenuItem }

func (m *MenuItemResolution) Left()  { chooseNextMode() }
func (m *MenuItemResolution) Right() { choosePrevMode() }
func (m *MenuItemResolution) Enter() { chooseNextMode() }
func (m *MenuItemResolution) Draw() {
	drawString(16, m.Y, "        Video mode")
	drawString(184, m.Y, fmt.Sprintf("%.fx%.f", cvars.VideoWidth.Value(), cvars.VideoHeight.Value()))
}

type MenuItemFullscreen struct{ qMenuItem }

func (m *MenuItemFullscreen) toggle() {
	cvars.VideoFullscreen.SetByString(b2s(!cvars.VideoFullscreen.Bool()))
}

func (m *MenuItemFullscreen) Left()  { m.toggle() }
func (m *MenuItemFullscreen) Right() { m.toggle() }
func (m *MenuItemFullscreen) Enter() { m.toggle() }
func (m *MenuItemFullscreen) Draw() {
	drawString(16, m.Y, "        Fullscreen")
	drawCheckbox(184, m.Y, cvars.VideoFullscreen.Value() != 0)
}

type MenuItemVerticalSync struct{ qMenuItem }

func (m *MenuItemVerticalSync) toggle() {
	if !glSwapControl {
		return
	}
	cvars.VideoVerticalSync.SetByString(b2s(!cvars.VideoVerticalSync.Bool()))
}

func (m *MenuItemVerticalSync) Left()  { m.toggle() }
func (m *MenuItemVerticalSync) Right() { m.toggle() }
func (m *MenuItemVerticalSync) Enter() { m.toggle() }
func (m *MenuItemVerticalSync) Draw() {
	drawString(16, m.Y, "     Vertical sync")
	if glSwapControl {
		drawCheckbox(184, m.Y, cvars.VideoVerticalSync.Value() != 0)
	} else {
		drawString(184, m.Y, "N/A")
	}
}

type MenuItemVideoTest struct{ qMenuItem }

func (m *MenuItemVideoTest) Enter() { cmdBuf.AddText("vid_test\n") }
func (m *MenuItemVideoTest) Draw() {
	drawString(16, m.Y, "      Test changes")
}

type MenuItemVideoAccept struct{ qMenuItem }

func (m *MenuItemVideoAccept) Enter() {
	applied, err := vidRestart()
	if err != nil {
		slog.Error("Failed to apply video mode", slog.Any("err", err))
		syncVideoCvars()
		return
	}
	if !applied && videoChanged {
		syncVideoCvars()
		return
	}
	enterMenuNone()
}
func (m *MenuItemVideoAccept) Draw() {
	drawString(16, m.Y, "     Apply changes")
}
