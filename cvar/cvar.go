// SPDX-License-Identifier: GPL-2.0-or-later

package cvar

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"

	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
)

type Cvars map[string]*Cvar

type flag uint64

const (
	// cvar flags bitfield
	NONE        flag = 0
	ARCHIVE     flag = 1
	NOTIFY      flag = 1 << 1
	SERVERINFO  flag = 1 << 2
	USERINFO    flag = 1 << 3
	CHANGED     flag = 1 << 4
	ROM         flag = 1 << 6
	LOCKED      flag = 1 << 8 // locked temporarily
	REGISTERED  flag = 1 << 10
	CALLBACK    flag = 1 << 16
	USERDEFINED flag = 1 << 17 // cvar was created by the user/mod, and needs to be saved a bit differently.
	AUTOCVAR    flag = 1 << 18 // cvar changes need to feed back to qc global changes.
	SETA        flag = 1 << 19 // cvar will be saved with seta.
)

type CallbackFunc func(cv *Cvar)

type Cvar struct {
	callback CallbackFunc
	name     string
	// stringValue is the truth, value the derived one
	stringValue  string
	defaultValue string
	value        float32
	archive      bool
	notify       bool
	serverinfo   bool
	rom          bool
	user         bool
	seta         bool
}

func (cv *Cvar) Archive() bool {
	return cv.archive
}

func (cv *Cvar) Notify() bool {
	return cv.notify
}

func (cv *Cvar) UserDefined() bool {
	return cv.user
}

func (cv *Cvar) SetA() bool {
	return cv.seta
}

func (cv *Cvar) Callback() CallbackFunc {
	return cv.callback
}

func (cv *Cvar) SetCallback(cb CallbackFunc) {
	cv.callback = cb
}

func (cv *Cvar) SetByString(s string) {
	if cv.rom || cv.stringValue == s {
		return
	}
	cv.stringValue = s
	pf, err := strconv.ParseFloat(cv.stringValue, 32)
	if err != nil || math.IsNaN(pf) || math.IsInf(pf, 0) {
		cv.value = 0
	} else {
		cv.value = float32(pf)
	}
	if cv.callback != nil {
		cv.callback(cv)
	}
}

func (cv *Cvar) Reset() {
	cv.SetByString(cv.defaultValue)
}

func (cv *Cvar) String() string {
	return cv.stringValue
}

func (cv *Cvar) Name() string {
	return cv.name
}

func (cv *Cvar) Value() float32 {
	return cv.value
}

func (cv *Cvar) SetValue(value float32) {
	f := float64(value)
	if math.IsNaN(f) || math.IsInf(f, 0) || value == 0 {
		cv.SetByString("0")
		return
	}
	if math.Trunc(f) == f && f >= math.MinInt64 && f < float64(1<<63) {
		v := strconv.FormatInt(int64(f), 10)
		cv.SetByString(v)
	} else {
		v := strconv.FormatFloat(f, 'f', -1, 32)
		cv.SetByString(v)
	}
}

func (cv *Cvar) Toggle() {
	if cv.Bool() {
		cv.SetByString("0")
	} else {
		cv.SetByString("1")
	}
}

func (cv *Cvar) Bool() bool {
	return cv.value != 0
}

func New(name, value string, flags flag) *Cvar {
	cv := &Cvar{name: name, defaultValue: value}
	cv.SetByString(value)

	if flags&ARCHIVE != 0 {
		cv.archive = true
	}
	if flags&NOTIFY != 0 {
		cv.notify = true
	}
	if flags&SERVERINFO != 0 {
		cv.serverinfo = true
	}
	if flags&ROM != 0 {
		cv.rom = true
	}
	// registered 1<<10, callback 1<<16

	return cv
}

var configValueSanitizer = strings.NewReplacer("\"", "", "\r", "", "\n", "")

func isValidConfigName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if r <= ' ' || r == '"' || r == ';' {
			return false
		}
	}
	return true
}

func (c *Cvars) WriteArchived(w io.Writer) error {
	for _, cv := range c.All() {
		if !cv.Archive() || !isValidConfigName(cv.Name()) {
			continue
		}
		val := configValueSanitizer.Replace(cv.String())
		if cv.UserDefined() || cv.SetA() {
			if _, err := fmt.Fprintf(w, "seta %s \"%s\"\n", cv.Name(), val); err != nil {
				return err
			}
		} else {
			if _, err := fmt.Fprintf(w, "%s \"%s\"\n", cv.Name(), val); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Cvars) All() []*Cvar {
	var r []*Cvar
	for _, cv := range *c {
		r = append(r, cv)
	}
	sort.Slice(r, func(i, j int) bool { return (r)[i].name < (r)[j].name })
	return r
}

func (c *Cvars) Get(name string) (*Cvar, bool) {
	cv, ok := (*c)[strings.ToLower(name)]
	return cv, ok
}

func (c *Cvars) Add(cv *Cvar) error {
	ln := strings.ToLower(cv.name)
	if _, ok := (*c)[ln]; ok {
		return fmt.Errorf("Can't register variable %s, already defined\n", cv.name)
	}
	(*c)[ln] = cv
	return nil
}

func (c *Cvars) Execute() func(cb *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
	return func(cb *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
		args := a.Args()
		if len(args) == 0 {
			return false, nil
		}
		n := args[0].String()
		cv, ok := c.Get(n)
		if !ok {
			return false, nil
		}
		if len(args) == 1 {
			conlog.Printf("\"%s\" is \"%s\"\n", cv.Name(), cv.String())
			slog.Info("shown cvar")
			return true, nil
		}
		cv.SetByString(args[1].String())
		return true, nil
	}
}

func (c *Cvars) set(cs *cmd.Commands) func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch {
		case len(args) >= 2:
			name, value := args[0].String(), args[1].String()
			if !isValidConfigName(name) {
				conlog.Printf("invalid cvar name %q\n", name)
				return nil
			}
			if cs.Exists(name) {
				conlog.Printf("conflict with command\n")
				return nil
			}
			if cv, ok := c.Get(name); ok {
				cv.SetByString(value)
			} else {
				ln := strings.ToLower(name)
				cv := New(ln, value, NONE)
				(*c)[ln] = cv
				cv.user = true
			}
		default:
			conlog.Printf("set <cvar> <value>\n")
		}
		return nil
	}
}

func (c *Cvars) seta(cs *cmd.Commands) func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch {
		case len(args) >= 2:
			name, value := args[0].String(), args[1].String()
			if !isValidConfigName(name) {
				conlog.Printf("invalid cvar name %q\n", name)
				return nil
			}
			if cs.Exists(name) {
				conlog.Printf("conflict with command\n")
				return nil
			}
			if cv, ok := c.Get(name); ok {
				if !cv.rom {
					cv.seta = true
					cv.archive = true
				}
				cv.SetByString(value)
			} else {
				ln := strings.ToLower(name)
				cv := New(ln, value, NONE)
				(*c)[ln] = cv
				cv.seta = true
				cv.archive = true
				cv.user = true
			}
		default:
			conlog.Printf("seta <cvar> <value>\n")
		}
		return nil
	}
}

func (c *Cvars) toggle() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch len(args) {
		case 1:
			arg := args[0].String()
			if cv, ok := c.Get(arg); ok {
				cv.Toggle()
			} else {
				slog.Debug("toggle: Cvar not found", slog.String("cvar", arg))
				conlog.Printf("toggle: variable %v not found\n", arg)
			}
		default:
			conlog.Printf("toggle <cvar> : toggle cvar\n")
		}
		return nil
	}
}

func (c *Cvars) incr(n string, v float32) {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return
	}
	if cv, ok := c.Get(n); ok {
		sum := cv.Value() + v
		if math.IsNaN(float64(sum)) || math.IsInf(float64(sum), 0) {
			return
		}
		cv.SetValue(sum)
	} else {
		slog.Debug("Incr: Cvar not found", slog.String("cvar", n))
		conlog.Printf("Cvar_SetValue: variable %v not found\n", n)
	}
}

func (c *Cvars) inc() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch len(args) {
		case 1:
			arg := args[0].String()
			c.incr(arg, 1)
		case 2:
			arg := args[0].String()
			c.incr(arg, args[1].Float32())
		default:
			conlog.Printf("inc <cvar> [amount] : increment cvar\n")
		}
		return nil
	}
}

func (c *Cvars) reset() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		switch len(args) {
		case 1:
			arg := args[0].String()
			if cv, ok := c.Get(arg); ok {
				cv.Reset()
			} else {
				slog.Debug("Reset: Cvar not found", slog.String("cvar", arg))
				conlog.Printf("Cvar_Reset: variable %v not found\n", arg)
			}
		default:
			conlog.Printf("reset <cvar> : reset cvar to default\n")
		}
		return nil
	}
}

func (c *Cvars) resetAll() func(_ cbuf.Arguments) error {
	return func(_ cbuf.Arguments) error {
		// bail if args not empty?
		for _, cv := range c.All() {
			cv.Reset()
		}
		return nil
	}
}

func (c *Cvars) resetCfg() func(_ cbuf.Arguments) error {
	return func(_ cbuf.Arguments) error {
		// bail if args not empty?
		for _, cv := range c.All() {
			if cv.Archive() {
				cv.Reset()
			}
		}
		return nil
	}
}

func (c *Cvars) list() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()
		switch len(args) {
		case 0, 1:
			c.fullList()
		case 2:
			c.partialList(args[1])
		default:
			conlog.Printf("cvarlist [prefix] : list cvars\n")
		}
		return nil
	}
}

func printCvar(v *Cvar) {
	archive := " "
	if v.Archive() {
		archive = "*"
	}
	notify := " "
	if v.Notify() {
		notify = "s"
	}
	conlog.Printf("%s%s %s \"%s\"\n", archive, notify, v.Name(), v.String())
}

func (c *Cvars) fullList() {
	all := c.All()
	for _, v := range all {
		printCvar(v)
	}
	conlog.Printf("%v cvars\n", len(all))
}

func (c *Cvars) partialList(p cbuf.QArg) {
	prefix := p.String()
	lowerPrefix := strings.ToLower(prefix)
	count := 0
	for _, v := range c.All() {
		if strings.HasPrefix(strings.ToLower(v.Name()), lowerPrefix) {
			printCvar(v)
			count++
		}
	}
	conlog.Printf("%v cvars beginning with \"%s\"\n", count, prefix)
}

func (c *Cvars) cycle() func(a cbuf.Arguments) error {
	return func(a cbuf.Arguments) error {
		args := a.Args()[1:]
		if len(args) < 2 {
			conlog.Printf("cycle <cvar> <value list>: cycle cvar through a list of values\n")
			return nil
		}
		cv, ok := c.Get(args[0].String())
		if !ok {
			conlog.Printf("Cvar_Set: variable %v not found\n", args[0].String())
			return nil
		}
		vals := make([]string, 0, len(args)-1)
		seen := make(map[string]struct{}, len(args)-1)
		for _, arg := range args[1:] {
			v := arg.String()
			if _, dup := seen[v]; !dup {
				seen[v] = struct{}{}
				vals = append(vals, v)
			}
		}
		oldValue := cv.String()
		next := 0
		for i, v := range vals {
			if oldValue == v {
				next = (i + 1) % len(vals)
				break
			}
		}
		cv.SetByString(vals[next])
		return nil
	}
}

func (cvs *Cvars) Commands(c *cmd.Commands) error {
	if err := c.Add("cvarlist", cvs.list()); err != nil {
		return err
	}
	if err := c.Add("cycle", cvs.cycle()); err != nil {
		return err
	}
	if err := c.Add("inc", cvs.inc()); err != nil {
		return err
	}
	if err := c.Add("reset", cvs.reset()); err != nil {
		return err
	}
	if err := c.Add("resetall", cvs.resetAll()); err != nil {
		return err
	}
	if err := c.Add("resetcfg", cvs.resetCfg()); err != nil {
		return err
	}
	if err := c.Add("set", cvs.set(c)); err != nil {
		return err
	}
	if err := c.Add("seta", cvs.seta(c)); err != nil {
		return err
	}
	if err := c.Add("toggle", cvs.toggle()); err != nil {
		return err
	}
	return nil
}
