// SPDX-License-Identifier: GPL-2.0-or-later
// extension to cmd.go
// adds some explicit cmds
package quakelib

import (
	"os"
	"strings"

	"goquake/alias"
	"goquake/cbuf"
	"goquake/cmd"
	"goquake/conlog"
	"goquake/cvars"
	"goquake/filesystem"
	"goquake/input"
	"goquake/server"
)

var (
	commands = cmd.New()
	aliases  = alias.New()
	cmdBuf   cbuf.CommandBuffer
)

func must(err error) {
	if err != nil {
		panic(err.Error())
	}
}

func init() {
	must(aliases.Commands(commands))
	must(commandVars.Commands(commands))
	must(input.Commands(commands))
	must(cvars.Register(commandVars))
	cmdBuf.SetCommandExecutors([]cbuf.Efunc{
		forwardServerCvarCommands,
		commands.Execute(),
		aliases.Execute(),
		commandVars.Execute(),
	})
}

func forwardServerCvarCommands(_ *cbuf.CommandBuffer, a cbuf.Arguments) (bool, error) {
	args := a.Args()
	if len(args) == 0 {
		return false, nil
	}
	name := args[0].String()
	switch strings.ToLower(name) {
	case "set", "seta", "toggle", "inc", "reset", "cycle":
		if len(args) >= 2 {
			target := args[1].String()
			if server.IsServerCvar(target) {
				svTODO.EnqueueCommand(a.Full())
				_, inClient := commandVars.Get(target)
				return !inClient, nil
			}
		}
	case "resetall", "resetcfg", "cvarlist":
		svTODO.EnqueueCommand(a.Full())
		return false, nil
	default:
		if server.IsServerCvar(name) {
			_, inClient := commandVars.Get(name)
			if len(args) >= 2 || !inClient {
				svTODO.EnqueueCommand(a.Full())
			}
			return !inClient, nil
		}
	}
	return false, nil
}

func addCommand(name string, f cmd.QFunc) {
	must(commands.Add(name, f))
}

func echo(a cbuf.Arguments) error {
	for _, arg := range a.Args()[1:] {
		conlog.Printf("%s ", arg)
	}
	conlog.Printf("\n")
	return nil
}

// Adds command line parameters as script statements
// Commands lead with a +, and continue until a - or another +
// quake +prog jctest.qp +cmd amlev1
// quake -nosound +cmd amlev1
func executeCommandLineScripts(_ cbuf.Arguments) error {
	plus := false
	cmd := ""
	// args[0] is command name
	for _, a := range os.Args[1:] {
		switch a[0] {
		case '+':
			// we only care about what follows after the '+'
			if len(cmd) == 0 {
				cmd = a[1:]
			} else {
				cmd = "; " + a[1:]
			}
			plus = true
		case '-':
			plus = false
		default:
			if plus {
				cmd = cmd + " " + a
			}
		}
	}
	if len(cmd) > 0 {
		cmdBuf.InsertText(cmd)
	}
	return nil
}

func execFile(a cbuf.Arguments) error {
	args := a.Args()
	if len(args) != 2 {
		conlog.Printf("exec <filename> : execute a script file\n")
		return nil
	}
	b, err := filesystem.ReadFile(args[1].String())
	if err != nil {
		if args[1].String() == "default.cfg" {
			conlog.Printf("execing %v\n", args[1])
			cmdBuf.InsertText(defaultCfg)
		} else {
			conlog.Printf("couldn't exec %v\n", args[1])
		}
		return nil
	}
	conlog.Printf("execing %v\n", args[1])
	cmdBuf.InsertText(string(b))
	return nil
}

func init() {
	addCommand("echo", echo)
	addCommand("stuffcmds", executeCommandLineScripts)
	addCommand("exec", execFile)
}
