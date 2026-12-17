// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"fmt"

	cmdl "goquake/commandline"
	kc "goquake/keycode"
	"goquake/keys"
	"goquake/maps"
	"goquake/menu"
)

func enterGameOptionsMenu() {
	IN_Deactivate()
	keyDestination = keys.Menu
	qmenu.state = menu.GameOptions
	qmenu.playEnterSound = true
	gameOptionsMenu.Update()
}

var (
	gameOptionsMenu = qGameOptionsMenu{
		items: makeGameOptionsMenuItems(),
	}
)

type mapSelector struct {
	episodes []maps.Episode
	episode  int
	level    int
}

func (m *mapSelector) Accept() {
	cmdBuf.AddText(fmt.Sprintf("map %s\n", m.Level().ID))
}

func (m *mapSelector) NextLevel() {
	e := &m.Episode().Maps
	m.level = (m.level + 1) % len(*e)
}

func (m *mapSelector) PreviousLevel() {
	e := &m.Episode().Maps
	m.level = (m.level + len(*e) - 1) % len(*e)
}

func (m *mapSelector) NextEpisode() {
	m.level = 0
	m.episode = (m.episode + 1) % len(m.episodes)
}

func (m *mapSelector) PreviousEpisode() {
	m.level = 0
	m.episode = (m.episode + len(m.episodes) - 1) % len(m.episodes)
}

func (m *mapSelector) Episode() *maps.Episode {
	return &m.episodes[m.episode]
}

func (m *mapSelector) Level() *maps.Map {
	return &m.Episode().Maps[m.level]
}

func NewMapSelector() *mapSelector {
	e := func() []maps.Episode {
		if cmdl.Rogue() {
			return maps.Rogue()
		}
		if cmdl.Hipnotic() || cmdl.Quoth() {
			return maps.Hipnotic()
		}
		return maps.Base()
	}()
	return &mapSelector{e, 0, 0}
}

func makeGameOptionsMenuItems() []MenuItem {
	selector := NewMapSelector()
	return []MenuItem{
		&beginGameMenuItem{qMenuItem: qMenuItem{144, 40}, accepter: nil},
		&maxPlayersMenuItem{qMenuItem: qMenuItem{144, 56}, maxPlayers: 1},
		&gameTypeMenuItem{qMenuItem: qMenuItem{144, 64}},
		&teamPlayMenuItem{qMenuItem: qMenuItem{144, 72}},
		&skillMenuItem{qMenuItem: qMenuItem{144, 80}},
		&fragLimitMenuItem{qMenuItem: qMenuItem{144, 88}},
		&timeLimitMenuItem{qMenuItem: qMenuItem{144, 96}},
		&episodeMenuItem{qMenuItem: qMenuItem{144, 112}, selector: selector},
		&levelMenuItem{qMenuItem: qMenuItem{144, 120}, selector: selector},
	}
}

type beginGameMenuItem struct {
	accepter qAccept
	qMenuItem
}
type maxPlayersMenuItem struct {
	qMenuItem
	maxPlayers int
}
type gameTypeMenuItem struct {
	qMenuItem
	coop bool
}
type teamPlayMenuItem struct {
	qMenuItem
	teamPlay int
}
type skillMenuItem struct {
	qMenuItem
	skill int
}
type fragLimitMenuItem struct {
	qMenuItem
	fragLimit int
}
type timeLimitMenuItem struct {
	qMenuItem
	timeLimit int
}
type episodeMenuItem struct {
	selector *mapSelector
	qMenuItem
}
type levelMenuItem struct {
	selector *mapSelector
	qMenuItem
}

func (m *beginGameMenuItem) Update(a qAccept) {
	m.accepter = a
}

func (m *beginGameMenuItem) Draw() {
	drawTextbox(152, m.Y-8, 10, 1)
	drawString(160, m.Y, "begin game")
}

func (m *maxPlayersMenuItem) Update(a qAccept) {
	if m.maxPlayers == 0 {
		m.maxPlayers = svTODO.MaxClients()
	}
	if m.maxPlayers < 2 {
		m.maxPlayers = svTODO.MaxClientsLimit()
	}
}

func (m *maxPlayersMenuItem) Accept() {
	cmdBuf.AddText(fmt.Sprintf("maxplayers %d\n", m.maxPlayers))
}

func (m *maxPlayersMenuItem) Draw() {
	drawString(0, m.Y, "      Max players")
	drawString(160, m.Y, fmt.Sprintf("%d", m.maxPlayers))
}

func (m *gameTypeMenuItem) Update(_ qAccept) {
	m.coop = svTODO.GameConfig().Coop
}

func (m *gameTypeMenuItem) Draw() {
	drawString(0, m.Y, "        Game Type")
	t := func() string {
		if !m.coop {
			return "Deathmatch"
		}
		return "Cooperative"
	}()
	drawString(160, m.Y, t)
}

func (m *teamPlayMenuItem) Update(_ qAccept) {
	m.teamPlay = svTODO.GameConfig().TeamPlay
}

func (m *teamPlayMenuItem) Draw() {
	drawString(0, m.Y, "        Teamplay")
	drawString(160, m.Y, teamPlayMessage(m.teamPlay))
}

func teamPlayMessage(tp int) string {
	if cmdl.Rogue() {
		switch tp {
		case 1:
			return "No Friendly Fire"
		case 2:
			return "Friendly Fire"
		case 3:
			return "Tag"
		case 4:
			return "Capture the Flag"
		case 5:
			return "One Flag CTF"
		case 6:
			return "Three Team CTF"
		default:
			return "Off"
		}
	} else {
		switch tp {
		case 1:
			return "No Friendly Fire"
		case 2:
			return "Friendly Fire"
		default:
			return "Off"
		}
	}
}

func (m *skillMenuItem) Update(_ qAccept) {
	m.skill = svTODO.GameConfig().Skill
}

func (m *skillMenuItem) Draw() {
	drawString(0, m.Y, "            Skill")
	l := func() string {
		switch m.skill {
		case 0:
			return "Easy difficulty"
		case 1:
			return "Normal difficulty"
		case 2:
			return "Hard difficulty"
		default:
			return "Nightmare difficulty"
		}
	}()
	drawString(160, m.Y, l)
}

func (m *fragLimitMenuItem) Update(_ qAccept) {
	m.fragLimit = svTODO.GameConfig().FragLimit
}

func (m *fragLimitMenuItem) Draw() {
	drawString(0, m.Y, "       Frag Limit")
	l := func() string {
		if m.fragLimit == 0 {
			return "none"
		}
		return fmt.Sprintf("%d frags", m.fragLimit)
	}()
	drawString(160, m.Y, l)
}

func (m *timeLimitMenuItem) Update(_ qAccept) {
	m.timeLimit = svTODO.GameConfig().TimeLimit
}

func (m *timeLimitMenuItem) Draw() {
	drawString(0, m.Y, "       Time Limit")
	l := func() string {
		if m.timeLimit == 0 {
			return "none"
		}
		return fmt.Sprintf("%d minutes", m.timeLimit)
	}()
	drawString(160, m.Y, l)
}

func (m *episodeMenuItem) Draw() {
	drawString(0, m.Y, "         Episode")
	drawString(160, m.Y, m.selector.Episode().Name)
}

func (m *levelMenuItem) Draw() {
	drawString(0, m.Y, "           Level")
	drawString(160, m.Y, m.selector.Level().Name)
	drawString(160, m.Y+8, m.selector.Level().ID)
}

type qGameOptionsMenu struct {
	items         []MenuItem
	selectedIndex int
}

func (m *qGameOptionsMenu) Update() {
	for _, item := range m.items {
		item.Update(m)
	}
}

func (m *qGameOptionsMenu) HandleKey(key kc.KeyCode) {
	switch key {
	case kc.ESCAPE, kc.BBUTTON:
		enterNetSetupMenu()
	case kc.UPARROW:
		localSound(lsMenu1)
		m.selectedIndex = (m.selectedIndex + len(m.items) - 1) % len(m.items)
	case kc.DOWNARROW:
		localSound(lsMenu1)
		m.selectedIndex = (m.selectedIndex + 1) % len(m.items)
	case kc.LEFTARROW:
		m.items[m.selectedIndex].Left()
	case kc.RIGHTARROW:
		m.items[m.selectedIndex].Right()
	case kc.ENTER, kc.KP_ENTER, kc.ABUTTON:
		m.items[m.selectedIndex].Enter()
	}
}

func (m *beginGameMenuItem) Enter() {
	m.accepter.Accept()
}

func (m *qGameOptionsMenu) Accept() {
	localSound(lsMenu2)
	if ServerActive() {
		cmdBuf.AddText("disconnect\n")
	}
	cmdBuf.AddText("listen 0\n") // this seems to be a workaround to get the port set

	m.items[1].Accept() // maxPlayersMenuItem
	screen.BeginLoadingPlaque()
	m.items[7].Accept() // episodeMenuItem
}

func (m *episodeMenuItem) Accept() {
	m.selector.Accept()
}

func (m *qGameOptionsMenu) Draw() {
	DrawPicture(16, 4, GetCachedPicture("gfx/qplaque.lmp"))
	p := GetCachedPicture("gfx/p_multi.lmp")
	DrawPicture((320-p.Width)/2, 4, p)

	for _, item := range m.items {
		item.Draw()
	}
	m.items[m.selectedIndex].DrawCursor()
	/*
		if (m_serverInfoMessage) {
		  if (Time() - m_serverInfoMessageTime) < 5.0) {
			  x = (320 - 26 * 8) / 2;
				M_DrawTextBox(x, 138, 24, 4);
				x += 8;
				M_Print(x, 146, "  More than 4 players   ");
				M_Print(x, 154, " requires using command ");
				M_Print(x, 162, "line parameters; please ");
				M_Print(x, 170, "   see techinfo.txt.    ");
		  } else {
		    m_serverInfoMessage = false;
		  }
		}
	*/
}

func (m *maxPlayersMenuItem) Left() {
	localSound(lsMenu3)
	if m.maxPlayers <= 2 {
		m.maxPlayers = 2
		return
	}
	m.maxPlayers -= 1
}

func (m *maxPlayersMenuItem) Right() {
	localSound(lsMenu3)
	if m.maxPlayers >= svTODO.MaxClientsLimit() {
		m.maxPlayers = svTODO.MaxClientsLimit()
		return
	}
	m.maxPlayers += 1
}

func (m *gameTypeMenuItem) toggle() {
	m.coop = !m.coop
	if m.coop {
		svTODO.EnqueueCommand("coop 1")
	} else {
		svTODO.EnqueueCommand("coop 0")
	}
}

func (m *gameTypeMenuItem) Left() {
	localSound(lsMenu3)
	m.toggle()
}
func (m *gameTypeMenuItem) Right() {
	localSound(lsMenu3)
	m.toggle()
}

func maxTeamPlayItems() int {
	if cmdl.Rogue() {
		return 6
	}
	return 2
}

func (m *teamPlayMenuItem) Left() {
	localSound(lsMenu3)
	max := maxTeamPlayItems()
	m.teamPlay = (m.teamPlay + max - 1) % max
	svTODO.EnqueueCommand(fmt.Sprintf("teamplay %d", m.teamPlay))
}

func (m *teamPlayMenuItem) Right() {
	localSound(lsMenu3)
	max := maxTeamPlayItems()
	m.teamPlay = (m.teamPlay + 1) % max
	svTODO.EnqueueCommand(fmt.Sprintf("teamplay %d", m.teamPlay))
}

func (m *skillMenuItem) Left() {
	localSound(lsMenu3)
	max := 3
	m.skill = (m.skill + max - 1) % max
	svTODO.EnqueueCommand(fmt.Sprintf("skill %d", m.skill))
}
func (m *skillMenuItem) Right() {
	localSound(lsMenu3)
	max := 3
	m.skill = (m.skill + 1) % max
	svTODO.EnqueueCommand(fmt.Sprintf("skill %d", m.skill))
}
func (m *fragLimitMenuItem) Left() {
	localSound(lsMenu3)
	max := 11
	v := m.fragLimit / 10
	m.fragLimit = ((v + max - 1) % max) * 10
	svTODO.EnqueueCommand(fmt.Sprintf("fraglimit %d", m.fragLimit))
}
func (m *fragLimitMenuItem) Right() {
	localSound(lsMenu3)
	max := 11
	v := m.fragLimit / 10
	m.fragLimit = ((v + 1) % max) * 10
	svTODO.EnqueueCommand(fmt.Sprintf("fraglimit %d", m.fragLimit))
}
func (m *timeLimitMenuItem) Left() {
	// 0-60 in steps of 5
	localSound(lsMenu3)
	max := 13
	v := m.timeLimit / 5
	m.timeLimit = ((v + max - 1) % max) * 5
	svTODO.EnqueueCommand(fmt.Sprintf("timelimit %d", m.timeLimit))
}
func (m *timeLimitMenuItem) Right() {
	localSound(lsMenu3)
	max := 13
	v := m.timeLimit / 5
	m.timeLimit = ((v + 1) % max) * 5
	svTODO.EnqueueCommand(fmt.Sprintf("timelimit %d", m.timeLimit))
}

func (m *episodeMenuItem) Left() {
	localSound(lsMenu3)
	m.selector.PreviousEpisode()
}

func (m *episodeMenuItem) Right() {
	localSound(lsMenu3)
	m.selector.NextEpisode()
}

func (m *levelMenuItem) Left() {
	localSound(lsMenu3)
	m.selector.PreviousLevel()
}

func (m *levelMenuItem) Right() {
	localSound(lsMenu3)
	m.selector.NextLevel()
}
