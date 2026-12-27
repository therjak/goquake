// SPDX-License-Identifier: GPL-2.0-or-later

package quakelib

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"goquake/cbuf"
	cmdl "goquake/commandline"
	"goquake/conlog"
	"goquake/cvars"
	"goquake/filesystem"
	"goquake/gametime"
	"goquake/input"
	"goquake/math/vec"
	"goquake/net"
	"goquake/protocol"
	"goquake/server"
	"goquake/wad"
	"goquake/window"

	"github.com/gopxl/mainthread/v2"
)

var (
	hostInitialized     bool
	pendingLocalConnect bool
	commandVars         = cvars.New()
	svTODO              = server.NewServer()
)

func svProtocol(a cbuf.Arguments) error {
	svTODO.EnqueueCommand(a.Full())
	return nil
}

func init() {
	addCommand("sv_protocol", svProtocol)
}

var protocolMap = map[int]string{
	protocol.NetQuake:  "NetQuake",
	protocol.FitzQuake: "FitzQuake",
	protocol.RMQ:       "RMQ",
	protocol.GoQuake:   "GoQuake",
}

func serverInit() error {
	pcl := cmdl.Protocol()
	if err := svTODO.SetProtocol(pcl); err != nil {
		return err
	}
	log.Printf("Server using protocol %v (%s)", pcl, protocolMap[pcl])
	return nil
}

func ServerActive() bool {
	return svTODO.Active()
}

func CallCMain() error {
	stop := make(chan struct{})
	defer close(stop)

	h := slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: programLevel})
	slog.SetDefault(slog.New(h))

	filesystemInit()
	// TODO(therjak): this should get the cmdl passed in
	//  this is probably also the correct place to create the svTODO instead of
	//  above and call HostInit within NewServer
	svTODO.HostInit()
	if err := wad.Load(); err != nil {
		return err
	}
	if !cmdl.Dedicated() {
		if err := history.Load(); err != nil {
			log.Printf("%v\n", err)
		}
		consoleInit()
	}

	net.SetPort(cmdl.Port())
	clients := svTODO.MaxClientsLimit()
	if !cmdl.Dedicated() {
		clients++
	}
	if cmdl.Listen() || cmdl.Dedicated() {
		log.Printf("Listening to network")
		net.Listen(clients)
		defer net.StopListen()
	}

	if err := serverInit(); err != nil {
		return err
	}

	if !cmdl.Dedicated() {
		// ExtraMaps_Init();
		// Modlist_Init();
		// DemoList_Init();
		if err := mainthread.CallErr(func() error {
			if err := videoInit(); err != nil {
				return err
			}
			if err := shaderInit(); err != nil {
				return err
			}
			textureManagerInit()
			if err := drawInit(); err != nil {
				return err
			}
			screen.initialized = true
			particlesInit()
			setClearColor(cvars.RClearColor)
			statusbar.LoadPictures()
			return nil
		}); err != nil {
			return err
		}
		soundInit(stop)
		clientInit()
	}

	hostInitialized = true
	conlog.Printf("\n========= Quake Initialized =========\n\n")

	if !cmdl.Dedicated() {
		cmdBuf.InsertText("exec quake.rc\n")
		// two leading newlines because the command buffer swallows one of them.
		cmdBuf.AddText("\n\nvid_unlock\n")
	} else {
		cmdBuf.AddText("exec autoexec.cfg\n")
		cmdBuf.AddText("stuffcmds")
		if err := cmdBuf.Execute(); err != nil {
			return err
		}
		if err := svTODO.ServerFrame(); err != nil {
			return err
		}
		if !svTODO.Active() {
			cmdBuf.AddText("map start\n")
		}
	}

	svTODO.Start()
	defer svTODO.Stop()
	defer shutdown()

	r := newRunner(cmdl.Dedicated())
	return r.run()
}

func shaderInit() error {
	// All our shaders:
	if err := CreateAliasDrawer(); err != nil {
		return err
	}
	if err := CreateBrushDrawer(); err != nil {
		return err
	}
	if err := CreateSpriteDrawer(); err != nil {
		return err
	}
	CreateSkyDrawer()
	if err := CreateParticleDrawer(); err != nil {
		return err
	}
	if err := CreatePostProcess(); err != nil {
		return err
	}
	if err := CreateConeDrawer(); err != nil {
		return err
	}
	CreateUiDrawer()
	return nil
}

var (
	quitChan chan bool
)

func init() {
	quitChan = make(chan bool, 2)
}

type windowState struct {
	focused   bool
	minimized bool
}

func runWindow() {
	st := mainthread.CallVal(func() windowState {
		minimized := window.Minimized()
		window.SetSkipUpdates(minimized)
		return windowState{
			focused:   window.InputFocus(),
			minimized: minimized,
		}
	})
	// If we have no input focus at all, sleep a bit
	if !st.focused || cl.paused {
		time.Sleep(16 * time.Millisecond)
	}
	// If we're minimised, sleep a bit more
	if st.minimized {
		time.Sleep(32 * time.Millisecond)
	}
}

type runner struct {
	dedicated    bool
	handleWindow func()
}

func newRunner(dedicated bool) *runner {
	switch dedicated {
	case true:
		return &runner{
			dedicated:    true,
			handleWindow: func() {},
		}
	default:
		return &runner{
			dedicated:    false,
			handleWindow: runWindow,
		}
	}
}

func (r *runner) run() error {
	oldtime := time.Now()
	for {
		select {
		case <-quitChan:
			return nil
		default:
			r.handleWindow()
			timediff := time.Since(oldtime)
			oldtime = time.Now()
			if !cls.timeDemo {
				w := time.Duration(cvars.Throttle.Value()*float32(time.Second)) - timediff
				time.Sleep(w)
			}
			if err := r.frame(); err != nil {
				if r.dedicated {
					slog.Error("Host error", slog.Any("err", err))
					if svTODO.Active() {
						if serr := hostShutdownServer(); serr != nil {
							slog.Error("Server shutdown failed during host error", slog.Any("err", serr))
						}
					}
					return fmt.Errorf("host error: %w", err)
				}
				handleFrameError(err)
			}
		}
	}
}

func (r *runner) frame() error {
	if r.dedicated {
		return executeFrame()
	}
	return mainthread.CallErr(executeFrame)
}

func handleFrameError(err error) {
	screen.EndLoadingPlaque() // reenable screen updates
	pendingLocalConnect = false
	drainSpawnEvents()
	drainServerErrors()

	slog.Error("Host error", slog.Any("err", err))
	conlog.Printf("Host_Error: %v\n", err)

	if svTODO.Active() {
		if serr := hostShutdownServer(); serr != nil {
			slog.Error("Server shutdown failed during host error", slog.Any("err", serr))
		}
	}

	if derr := cls.Disconnect(); derr != nil {
		slog.Error("Disconnect failed during host error", slog.Any("err", derr))
	}
	cls.demoNum = -1

	// for errors during intermissions
	// (changelevel with no map found, etc.)
	cl.intermission = 0
}

var (
	executeFrameTime time.Time
)

// Runs all active servers
func executeFrame() error {
	timeUp := gametime.Update{
		TimeDemo:  cls.timeDemo,
		TimeScale: float64(cvars.HostTimeScale.Value()),
		FrameRate: float64(cvars.HostFrameRate.Value()),
		MaxFPS:    float64(cvars.HostMaxFps.Value()),
	}
	// decide the simulation time
	if !host.UpdateTime(timeUp) {
		return nil // don't run too fast, or packets will flood out
	}

	// get new key events
	if !cmdl.Dedicated() {
		updateKeyDest()
	}
	updateInputMode()
	sendKeyEvents()

	// process console commands
	if err := cmdBuf.Execute(); err != nil {
		return err
	}

	// check for commands typed to the host
	if cmdl.Dedicated() {
		hostGetConsoleCommands()
	}

	if err, ok := svTODO.PollError(); ok {
		return err
	}
	if err := completePendingLocalConnect(); err != nil {
		return err
	}

	// client operations

	if err := CL_SendCmd(); err != nil {
		return err
	}

	// fetch results from server
	if cls.state == ca_connected {
		if s, err := cl.ReadFromServer(); err != nil {
			return err
		} else if s == serverDisconnected {
			return nil
		}
	}

	var time1, time2, time3 time.Time

	// update video
	if cvars.HostSpeeds.Bool() {
		time1 = time.Now()
	}

	// THERJAK: screenUpdate
	if err := screen.Update(); err != nil {
		QError(err.Error())
	}

	particlesRun(cl.time, cl.oldTime) // separated from rendering

	if cvars.HostSpeeds.Bool() {
		time2 = time.Now()
	}

	// update audio
	listenerID := cl.viewentity
	var listenerOrigin vec.Vec3
	var listenerRight vec.Vec3
	if cls.signon == 4 {
		listenerOrigin = qRefreshRect.viewOrg
		listenerRight = qRefreshRect.viewRight
		cl.DecayLights()
	}
	snd.Update(listenerID, listenerOrigin, listenerRight)

	if cvars.HostSpeeds.Bool() {
		pass1 := time1.Sub(executeFrameTime)
		executeFrameTime = time.Now()
		pass2 := time2.Sub(time1)
		pass3 := time3.Sub(time2)
		conlog.Printf("%3d tot %3d server %3d gfx %3d snd\n",
			(pass1 + pass2 + pass3).Milliseconds(),
			pass1.Milliseconds(), pass2.Milliseconds(), pass3.Milliseconds())
	}

	// this is for demo syncing
	host.FrameIncrease()
	return nil
}

func drainSpawnEvents() {
	for {
		if _, ok := svTODO.PollSpawnEvent(); !ok {
			return
		}
	}
}

func drainServerErrors() {
	for {
		if _, ok := svTODO.PollError(); !ok {
			return
		}
	}
}

func completePendingLocalConnect() error {
	var latest server.SpawnEvent
	gotEvent := false
	for {
		ev, ok := svTODO.PollSpawnEvent()
		if !ok {
			break
		}
		latest = ev
		gotEvent = true
	}
	if !gotEvent || !pendingLocalConnect {
		return nil
	}
	pendingLocalConnect = false
	if !latest.OK {
		screen.EndLoadingPlaque()
		if cls.state == ca_disconnected && ServerActive() {
			if err := hostShutdownServer(); err != nil {
				return err
			}
		}
		return nil
	}
	if err := clEstablishConnection(net.LocalAddress); err != nil {
		return err
	}
	clientReconnect()
	return nil
}

// Writes key bindings and archived cvars to config.cfg
func HostWriteConfiguration() error {
	// dedicated servers initialize the host but don't parse and set the
	// config.cfg cvars
	if cmdl.Dedicated() {
		return nil
	}

	var b bytes.Buffer
	if err := writeKeyBindings(&b); err != nil {
		return fmt.Errorf("Couldn't write config.cfg: %w\n", err)
	}
	if err := writeCvarVariables(&b); err != nil {
		return fmt.Errorf("Couldn't write config.cfg: %w\n", err)
	}

	b.WriteString("vid_restart\n")
	if input.MLook.Down() {
		b.WriteString("+mlook\n")
	}

	filename := filepath.Join(filesystem.GameDir(), "config.cfg")
	err := os.WriteFile(filename, b.Bytes(), 0644)
	if err != nil {
		return fmt.Errorf("Couldn't write config.cfg: %w\n", err)
	}
	return nil
}

func shutdown() {
	shutdownInternal(false)
}

func shutdownOnMainThread() {
	shutdownInternal(true)
}

func shutdownInternal(onMainThread bool) {
	screen.disabled = true
	if hostInitialized {
		if err := svTODO.FlushCommands(); err != nil {
			log.Print(err.Error())
		}
		if err := HostWriteConfiguration(); err != nil {
			log.Print(err.Error())
		}
	}
	svTODO.Stop()
	net.Shutdown()
	if !cmdl.Dedicated() {
		if console.initialized {
			if err := history.Save(); err != nil {
				conlog.Printf("%v\n", err)
			}
		}
		snd.Shutdown()
		if onMainThread {
			videoShutdown()
		} else {
			mainthread.Call(videoShutdown)
		}
	}
}

func writeCvarVariables(w io.Writer) error {
	for _, c := range commandVars.All() {
		if c.Archive() {
			if c.UserDefined() || c.SetA() {
				if _, err := w.Write([]byte("seta ")); err != nil {
					return err
				}
			}
			if _, err := w.Write([]byte(fmt.Sprintf("%s \"%s\"\n", c.Name(), c.String()))); err != nil {
				return err
			}
		}
	}
	return svTODO.WriteArchivedCvars(w)
}
