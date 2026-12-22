package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/art"
	"uurguard/internal/version"
)

// App is the single global application object (all UI runs on one OS thread).
type App struct {
	hInst uintptr
	cfg   Config

	hwndMain    uintptr
	mainVisible bool
	mainSurf    *Surface
	dpi         int
	page        int

	hits        []Hit
	hoverID     string
	downID      string
	dragID      string
	mouseDown   bool
	mouseTrack  bool
	note        string
	noteUntil   time.Time
	scrollHist  int
	histRowsVisible int
	trackEdge   rect
	trackVol    rect
	trackCorner rect

	hwndTray    uintptr
	trayAdded   bool
	trayIcons   [4]uintptr
	trayCurIcon uintptr
	trayCurTip  string
	trayBlinkOn bool
	trayBlinkAt time.Time
	taskbarMsg  uintptr
	titleIcon   uintptr

	imgBadgeIdle  *Surface
	imgBadgeAlert *Surface
	imgBadgeWatch *Surface
	imgLogo       *Surface
	imgLogo64     *Surface

	samp *Sampler
	mon  MonState
	hist []HistEvent

	alert          AlertRuntime
	hud            *HudWindow
	dots           *CornerDots
	scrollMain     int
	layerSurf      *Surface
	sound          *Alarm
	manualKillAt   time.Time
	manualKillByMe bool
	adminAskAt     time.Time

	startedAt time.Time
	exiting   bool
	trace     bool
	shotPath  string
	devHoldCtrl bool // dev flag: --test-controlled keeps the simulated controlled state for UI testing

	// auto update
	singleMutex      uintptr
	updMu            sync.Mutex
	upd              UpdateState
	updBusy          bool
	updNextAutoCheck time.Time
	oldExeCleanup    string
}

var theApp *App

func newApp() *App {
	return &App{
		dpi:        96,
		trayBlinkOn: true,
		cfg:        defaultConfig(),
	}
}

func hasArg(args []string, name string) bool {
	for _, a := range args {
		if a == name || len(a) > len(name) && a[:len(name)] == name && a[len(name)] == '=' {
			return true
		}
	}
	return false
}

func argVal(args []string, name string) (string, bool) {
	for _, a := range args {
		if len(a) > len(name) && a[:len(name)] == name && a[len(name)] == '=' {
			return a[len(name)+1:], true
		}
	}
	return "", false
}

func argValDefault(args []string, name, def string) string {
	if v, ok := argVal(args, name); ok {
		return v
	}
	return def
}

func argIntDefault(args []string, name string, def int) int {
	if v, ok := argVal(args, name); ok {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			return n
		}
	}
	return def
}

func registerAllClasses() {
	cs := uint32(3) // CS_VREDRAW | CS_HREDRAW
	registerClassEx(classNameMain, mainWndProcPtr, gCursorArrow, 0, cs)
	registerClassEx(classNameTray, trayWndProcPtr, gCursorArrow, 0, 0)
	registerClassEx(classNameFull, fullWndProcPtr, gCursorArrow, 0, cs)
	registerClassEx(classNameEdge, edgeWndProcPtr, gCursorArrow, 0, cs)
	registerClassEx(classNameHud, hudWndProcPtr, gCursorArrow, 0, cs)
	registerClassEx(classNameCorner, cornerWndProcPtr, gCursorArrow, 0, 0)
}

func (a *App) writeAutostart() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	cmd := `"` + exe + `" --autostart`
	if err := regSetString(runKeyPath, version.RunKeyName, cmd); err != nil {
		logf("autostart write failed: %v", err)
	}
}

func (a *App) saveAndApply() {
	a.cfg.sanitize()
	if err := saveConfigToDisk(a.cfg); err != nil {
		logf("config save failed: %v", err)
	}
	if a.cfg.LaunchAtLogin {
		a.writeAutostart()
	} else {
		regDeleteValue(runKeyPath, version.RunKeyName)
	}
	a.onStateChanged()
}

func (a *App) initImages() {
	a.imgBadgeIdle = premulSurfaceFromRGBA(art.Icon(96, art.Idle))
	a.imgBadgeAlert = premulSurfaceFromRGBA(art.Icon(96, art.Alert))
	a.imgBadgeWatch = premulSurfaceFromRGBA(art.Icon(96, art.Watch))
	a.imgLogo = premulSurfaceFromRGBA(art.Icon(128, art.Alert))
	a.imgLogo64 = premulSurfaceFromRGBA(art.Icon(64, art.Idle))
}

func realMain() {
	runtime.LockOSThread()
	args := os.Args[1:]

	// console probe build (信号探针.exe) runs the probe directly
	base := strings.ToLower(filepath.Base(os.Args[0]))
	if strings.Contains(base, "探针") || strings.Contains(base, "probe") {
		attachConsole()
		os.Exit(runProbe(args))
	}

	// ---- special CLI modes (before single-instance check) ----
	if hasArg(args, "--kill-server") {
		os.Exit(killServerCLI())
	}
	if hasArg(args, "--uninstall") {
		os.Exit(runUninstallCLI(hasArg(args, "--silent")))
	}
	if hasArg(args, "--version") {
		os.Exit(0)
	}
	if hasArg(args, "--probe") {
		attachConsole()
		os.Exit(runProbe(args))
	}
	if v, ok := argVal(args, "--render-ui"); ok {
		renderUIShot(args, v)
		return
	}
	if v, ok := argVal(args, "--render-overlay"); ok {
		renderOverlayShot(args, v)
		return
	}

	// ---- single instance (UUG_DEV_NEW_INSTANCE=1 lets automated UI tests run alongside a real instance) ----
	var singleMutex uintptr
	if os.Getenv("UUG_DEV_NEW_INSTANCE") != "1" {
	mutex, _, mErr := pCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(u16p(`Local\UURemoteGuard_Win_SingleInstance`))))
	_ = mutex
	singleMutex = mutex
	if errno, ok := mErr.(syscall.Errno); ok && errno == ERROR_ALREADY_EXISTS {
		if hw := findTrayWindow(); hw != 0 {
			if hasArg(args, "--demo") {
				pPostMessageW.Call(hw, WM_APP+5, 1, 0)
			} else if hasArg(args, "--demo-edge") {
				pPostMessageW.Call(hw, WM_APP+5, 2, 0)
			} else if hasArg(args, "--demo-corner") {
				pPostMessageW.Call(hw, WM_APP+5, 3, 0)
			} else {
				pPostMessageW.Call(hw, WM_APP+2, 0, 0)
			}
		}
		return
	}
	}

	// ---- init ----
	a := newApp()
	theApp = a
	a.singleMutex = singleMutex
	a.startedAt = time.Now()
	a.trace = hasArg(args, "--trace")
	a.initUpdateCleanup()
	a.cfg = loadConfig()
	a.hist = loadHistory()
	a.samp = newSampler()
	a.sound = newAlarm()
	a.mon = MonState{Learning: true}
	a.dpi = 96

	pSetProcessDpiAwarenessContext.Call(^uintptr(3)) // PER_MONITOR_AWARE_V2 (-4)
	pCoInitializeEx.Call(0, 2)                       // COINIT_APARTMENTTHREADED
	loadCursors()
	registerAllClasses()
	a.initImages()
	a.initTrayIcons()
	// title icon from tray Icons
	a.initTray()

	if a.cfg.LaunchAtLogin {
		a.writeAutostart()
	}

	if hasArg(args, "--test-controlled") { // dev helper: simulate a controlled session for visual tests
		a.devHoldCtrl = true
		if v := argIntDefault(args, "--corner-mask", 0); v > 0 {
			a.cfg.CornerMask = v & 15
			if a.cfg.CornerMask == 0 {
				a.cfg.CornerMask = 15
			}
		}
		if hasArg(args, "--nocorner") {
			a.cfg.CornerDots = false
		}
		a.mon.Learning = false
		a.mon.Base = BaseState{Has: true, UDPCount: 1, UDPPorts: map[int]bool{62355: true}, EstabCount: 1, EstabRemotes: map[string]bool{"42.186.98.140:443": true}, Threads: 100}
		a.mon.Controlled = true
		a.mon.Since = time.Now().Add(-75 * time.Second)
		a.mon.Score = 6.0
		a.mon.PeakScore = 6.0
		a.mon.Detail = ScoreDetail{UDPExtra: 1, TCPExtra: 1, ThreadExtra: 3, UDPPts: 3, TCPPts: 2, CPUPts: 1, Total: 6.0}
		a.startAlert(false, a.cfg.AlertMode)
	}

	if hasArg(args, "--demo") {
		a.startDemo("full")
	} else if hasArg(args, "--demo-edge") {
		a.startDemo("edge")
	} else if hasArg(args, "--demo-corner") {
		a.startDemo("corner")
	}

	showMain := false
	switch {
	case hasArg(args, "--show"):
		showMain = true
	case hasArg(args, "--autostart"):
		showMain = false // started by Windows at login: stay quietly in the tray
	default:
		showMain = !a.cfg.StartMinimized
	}
	if showMain {
		a.showMainWindow()
	}

	// screenshot helper (debug): --shot=path --shot-delay-ms=1200 --run-seconds=4
	shotPath, _ := argVal(args, "--shot")
	a.shotPath = shotPath
	shotDelay := argIntDefault(args, "--shot-delay-ms", 1200)
	runSeconds := argIntDefault(args, "--run-seconds", 0)
	if shotPath != "" {
		time.AfterFunc(time.Duration(shotDelay)*time.Millisecond, func() {
			pPostMessageW.Call(a.hwndTray, WM_APP+4, 0, 0)
		})
		if runSeconds == 0 {
			runSeconds = shotDelay/1000 + 2
		}
	}
	if runSeconds > 0 {
		time.AfterFunc(time.Duration(runSeconds)*time.Second, func() {
			if a.hwndTray != 0 {
				pPostMessageW.Call(a.hwndTray, WM_APP+3, 0, 0)
			}
		})
	}

	logf("app-start version=%s args=%v", version.Version, args)

	// ---- message loop ----
	var msg msgStruct
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

type syscallErrno = syscall.Errno

func findTrayWindow() uintptr {	r, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16p(classNameTray))), 0)
	return r
}
