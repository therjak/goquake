// SPDX-License-Identifier: GPL-2.0-or-later

package server

import (
	"strings"

	"goquake/cvar"
)

const (
	minTickRate float32 = 10
	maxTickRate float32 = 1000
)

type serverCvars struct {
	registry *cvar.Cvars

	// Gameplay / server rules (also exposed via menus or SERVERINFO)
	coop          *cvar.Cvar
	deathMatch    *cvar.Cvar
	developer     *cvar.Cvar
	fragLimit     *cvar.Cvar
	hostName      *cvar.Cvar
	maxEdicts     *cvar.Cvar
	serverGravity *cvar.Cvar
	skill         *cvar.Cvar
	teamPlay      *cvar.Cvar
	timeLimit     *cvar.Cvar

	// Server-only cvars
	noExit           *cvar.Cvar
	pausable         *cvar.Cvar
	accelerate       *cvar.Cvar
	aim              *cvar.Cvar
	altNoClip        *cvar.Cvar
	edgeFriction     *cvar.Cvar
	freezeNonClients *cvar.Cvar
	friction         *cvar.Cvar
	idealPitchScale  *cvar.Cvar
	maxSpeed         *cvar.Cvar
	maxVelocity      *cvar.Cvar
	noStep           *cvar.Cvar
	profile          *cvar.Cvar
	stopSpeed        *cvar.Cvar
	tickRate         *cvar.Cvar

	// QuakeC VM / dedicated server cvars
	campaign     *cvar.Cvar
	gameCfg      *cvar.Cvar
	noMonsters   *cvar.Cvar
	sameLevel    *cvar.Cvar
	saved1       *cvar.Cvar
	saved2       *cvar.Cvar
	saved3       *cvar.Cvar
	saved4       *cvar.Cvar
	savedGameCfg *cvar.Cvar
	scratch1     *cvar.Cvar
	scratch2     *cvar.Cvar
	scratch3     *cvar.Cvar
	scratch4     *cvar.Cvar
	temp1        *cvar.Cvar
	ticRate      *cvar.Cvar
	registered   *cvar.Cvar
}

func newServerCvars() *serverCvars {
	reg := make(cvar.Cvars)
	add := func(cv *cvar.Cvar) *cvar.Cvar {
		if err := reg.Add(cv); err != nil {
			panic(err.Error())
		}
		return cv
	}

	return &serverCvars{
		registry: &reg,

		coop:          add(cvar.New("coop", "0", cvar.NONE)),
		deathMatch:    add(cvar.New("deathmatch", "0", cvar.NONE)),
		developer:     add(cvar.New("developer", "0", cvar.NONE)),
		fragLimit:     add(cvar.New("fraglimit", "0", cvar.NOTIFY|cvar.SERVERINFO)),
		hostName:      add(cvar.New("hostname", "UNNAMED", cvar.NONE)),
		maxEdicts:     add(cvar.New("max_edicts", "15000", cvar.NONE)),
		serverGravity: add(cvar.New("sv_gravity", "800", cvar.NOTIFY|cvar.SERVERINFO)),
		skill:         add(cvar.New("skill", "1", cvar.NONE)),
		teamPlay:      add(cvar.New("teamplay", "0", cvar.NOTIFY|cvar.SERVERINFO)),
		timeLimit:     add(cvar.New("timelimit", "0", cvar.NOTIFY|cvar.SERVERINFO)),

		noExit:           add(cvar.New("noexit", "0", cvar.NOTIFY|cvar.SERVERINFO)),
		pausable:         add(cvar.New("pausable", "1", cvar.NONE)),
		accelerate:       add(cvar.New("sv_accelerate", "10", cvar.NONE)),
		aim:              add(cvar.New("sv_aim", "1", cvar.NONE)),
		altNoClip:        add(cvar.New("sv_altnoclip", "1", cvar.ARCHIVE)),
		edgeFriction:     add(cvar.New("edgefriction", "2", cvar.NONE)),
		freezeNonClients: add(cvar.New("sv_freezenonclients", "0", cvar.NONE)),
		friction:         add(cvar.New("sv_friction", "4", cvar.NOTIFY|cvar.SERVERINFO)),
		idealPitchScale:  add(cvar.New("sv_idealpitchscale", "0.8", cvar.NONE)),
		maxSpeed:         add(cvar.New("sv_maxspeed", "320", cvar.NOTIFY|cvar.SERVERINFO)),
		maxVelocity:      add(cvar.New("sv_maxvelocity", "2000", cvar.NONE)),
		noStep:           add(cvar.New("sv_nostep", "0", cvar.NONE)),
		profile:          add(cvar.New("serverprofile", "0", cvar.NONE)),
		stopSpeed:        add(cvar.New("sv_stopspeed", "100", cvar.NONE)),
		tickRate:         add(cvar.New("sv_tickrate", "72", cvar.ARCHIVE)),

		campaign:     add(cvar.New("campaign", "0", cvar.NONE)),
		gameCfg:      add(cvar.New("gamecfg", "0", cvar.NONE)),
		noMonsters:   add(cvar.New("nomonsters", "0", cvar.NONE)),
		sameLevel:    add(cvar.New("samelevel", "0", cvar.NONE)),
		saved1:       add(cvar.New("saved1", "0", cvar.ARCHIVE)),
		saved2:       add(cvar.New("saved2", "0", cvar.ARCHIVE)),
		saved3:       add(cvar.New("saved3", "0", cvar.ARCHIVE)),
		saved4:       add(cvar.New("saved4", "0", cvar.ARCHIVE)),
		savedGameCfg: add(cvar.New("savedgamecfg", "0", cvar.ARCHIVE)),
		scratch1:     add(cvar.New("scratch1", "0", cvar.NONE)),
		scratch2:     add(cvar.New("scratch2", "0", cvar.NONE)),
		scratch3:     add(cvar.New("scratch3", "0", cvar.NONE)),
		scratch4:     add(cvar.New("scratch4", "0", cvar.NONE)),
		temp1:        add(cvar.New("temp1", "0", cvar.NONE)),
		ticRate:      add(cvar.New("sys_ticrate", "0.05", cvar.NONE)),
		registered:   add(cvar.New("registered", "1", cvar.ROM)),
	}
}

var serverCvarNames = func() map[string]struct{} {
	sc := newServerCvars()
	names := make(map[string]struct{}, len(*sc.registry))
	for name := range *sc.registry {
		names[name] = struct{}{}
	}
	return names
}()

// IsServerCvar reports whether name is a built-in server cvar.
func IsServerCvar(name string) bool {
	_, ok := serverCvarNames[strings.ToLower(name)]
	return ok
}

// GameConfig is an immutable, goroutine-safe snapshot of server settings
// displayed or configured by client menus.
type GameConfig struct {
	HostName   string
	Coop       bool
	DeathMatch bool
	TeamPlay   int
	Skill      int
	FragLimit  int
	TimeLimit  int
	Gravity    float32
}
