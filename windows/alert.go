package main

import (
	"os"
	"time"
)

// AlertRuntime holds the state of the currently displayed alert session.
type AlertRuntime struct {
	Active     bool
	Mode       string // "full" | "edge" | "corner"
	Demo       bool
	Start      time.Time
	Deadline   time.Time // visual alert auto-dismiss time (full/edge); zero = none
	SoundUntil time.Time // when the alarm tone should stop; zero = until dismissed
	soundDone  bool
	Focus      bool
	fullWins   []*FullOverlay
	edgeWins   []*EdgeOverlay
	status     string // status line override (e.g. waiting for UAC)
}

func (a *App) alertElapsed(now time.Time) time.Duration {
	ar := &a.alert
	if ar.Active {
		if ar.Demo {
			return now.Sub(ar.Start)
		}
		if ar.Start.After(a.mon.Since) {
			return now.Sub(ar.Start)
		}
	}
	if a.mon.Controlled {
		return now.Sub(a.mon.Since)
	}
	if ar.Active {
		return now.Sub(ar.Start)
	}
	return 0
}

// displayDuration returns the configured visual duration for a style (0 = until dismissed).
func (a *App) displayDuration(mode string) int {
	switch mode {
	case "full":
		return a.cfg.FullDurationSec
	case "edge":
		return a.cfg.EdgeDurationSec
	}
	return 0
}

// startAlert shows the alert (per style) and starts the alarm tone.
func (a *App) startAlert(demo bool, mode string) {
	if mode != "edge" && mode != "corner" {
		mode = "full"
	}
	if a.alert.Active {
		a.destroyOverlays()
		a.sound.Stop()
		a.alert.Active = false
	}
	now := time.Now()
	mons := getMonitors()
	if !a.cfg.AllMonitors {
		var only []MonitorInfo
		for _, m := range mons {
			if m.Primary {
				only = append(only, m)
				break
			}
		}
		if len(only) == 0 {
			only = mons[:1]
		}
		mons = only
	}

	ar := &a.alert
	ar.Active = true
	ar.Mode = mode
	ar.Demo = demo
	ar.Start = now
	ar.Focus = a.cfg.TakeFocus
	ar.status = ""
	ar.Deadline = time.Time{}
	ar.SoundUntil = time.Time{}
	ar.soundDone = false
	ar.fullWins = nil
	ar.edgeWins = nil

	if mode == "full" || mode == "edge" {
		for i, m := range mons {
			primary := m.Primary || (i == 0 && !anyPrimary(mons))
			if mode == "full" {
				ov := createFullOverlay(a, m, primary, demo)
				if ov != nil {
					ar.fullWins = append(ar.fullWins, ov)
				}
			} else {
				ov := createEdgeOverlay(a, m, primary, demo)
				if ov != nil {
					ar.edgeWins = append(ar.edgeWins, ov)
				}
			}
		}
	}

	// display (auto-dismiss) duration: full & edge have independent settings; corner dots persist
	if demo {
		ar.Deadline = now.Add(8 * time.Second)
	} else if dsec := a.displayDuration(mode); dsec > 0 {
		ar.Deadline = now.Add(time.Duration(dsec) * time.Second)
	}

	// alarm tone
	soundOn := a.cfg.SoundEnabled && a.cfg.Volume > 0
	if soundOn {
		a.sound.Start(a.cfg.Volume)
		if a.cfg.SoundDurationSec > 0 {
			ar.SoundUntil = now.Add(time.Duration(a.cfg.SoundDurationSec) * time.Second)
		}
	} else if mode == "corner" && !demo {
		// corner style without sound: dots alone are the reminder; nothing to keep "active"
		ar.Active = false
	}

	a.snoozeUntil = time.Time{}
	logf("alert-shown mode=%s screens=%d demo=%v focus=%v duration=%ds soundUntil=%v", mode, len(mons), demo, ar.Focus, a.displayDuration(mode), !ar.SoundUntil.IsZero())
	a.hideHud()
	a.onStateChanged()
}

func anyPrimary(mons []MonitorInfo) bool {
	for _, m := range mons {
		if m.Primary {
			return true
		}
	}
	return false
}

func (a *App) destroyOverlays() {
	for _, ov := range a.alert.fullWins {
		ov.destroy()
	}
	for _, ov := range a.alert.edgeWins {
		ov.destroy()
	}
	a.alert.fullWins = nil
	a.alert.edgeWins = nil
}

func (a *App) refreshOverlays() {
	now := time.Now()
	for _, ov := range a.alert.fullWins {
		ov.render(now)
	}
}

// dismissAlert ends the alert session, stops the sound and (if still controlled)
// keeps the persistent indicators (HUD pill for full/edge styles, corner dots).
func (a *App) dismissAlert(auto bool) {
	ar := &a.alert
	if !ar.Active {
		return
	}
	wasDemo := ar.Demo
	wasMode := ar.Mode
	ar.Active = false
	ar.Demo = false
	ar.status = ""
	ar.SoundUntil = time.Time{}
	a.sound.Stop()
	a.destroyOverlays()
	logf("alert-dismissed mode=%s demo=%v auto=%v", wasMode, wasDemo, auto)
	if wasDemo {
		a.onStateChanged()
		return
	}
	if a.mon.Controlled {
		if wasMode != "corner" {
			a.showHud()
		} else {
			a.hideHud()
		}
		if a.cfg.ReAlert && !a.mon.Paused {
			a.snoozeUntil = time.Now().Add(time.Duration(a.cfg.ReAlertIntervalSec) * time.Second)
		} else {
			a.snoozeUntil = time.Time{}
		}
	} else {
		a.hideHud()
		a.snoozeUntil = time.Time{}
	}
	a.onStateChanged()
}

// reopenAlert re-displays the alert (HUD click or hotkey when idle-controlled).
func (a *App) reopenAlert() {
	if !a.mon.Controlled || a.mon.Paused || a.alert.Active {
		return
	}
	a.hideHud()
	a.snoozeUntil = time.Time{}
	a.startAlert(false, a.cfg.AlertMode)
}

// tryKillServerPID terminates the UU helper process. Returns false when access is denied.
func tryKillServerPID(pid uint32) bool {
	if pid == 0 {
		return false
	}
	h, _, _ := pOpenProcess.Call(PROCESS_TERMINATE, 0, uintptr(pid))
	if h == 0 {
		return false
	}
	defer pCloseHandle.Call(h)
	r, _, _ := pTerminateProcess.Call(h, 1)
	return r != 0
}

// disconnectRemote handles the "立即断开远控" button.
func (a *App) disconnectRemote() {
	if !a.mon.Sig.ServerFound || a.mon.Sig.ServerPID == 0 {
		if a.alert.Demo {
			a.alert.status = "演示模式：真实被控时会在这里断开远控"
			a.refreshOverlays()
		}
		return
	}
	pid := a.mon.Sig.ServerPID
	if tryKillServerPID(pid) {
		a.manualKillAt = time.Now()
		a.manualKillByMe = true
		logf("disconnect: terminated server pid=%d", pid)
		a.alert.status = "已发送断开指令，正在等待远控结束…"
		a.refreshOverlays()
		return
	}
	// Access denied (helper runs with higher privileges) -> request elevation via UAC.
	if time.Since(a.adminAskAt) < 5*time.Second {
		return
	}
	a.adminAskAt = time.Now()
	logf("disconnect: access denied for pid=%d, requesting elevation", pid)
	a.alert.status = "需要管理员权限，请在系统弹窗中点击「是」…"
	a.refreshOverlays()
	exe, err := os.Executable()
	if err != nil {
		a.alert.status = "无法定位程序路径，断开失败"
		a.refreshOverlays()
		return
	}
	ok := shellExecute(0, "runas", exe, "--kill-server", SW_SHOWNORMAL)
	if !ok {
		a.alert.status = "未获得管理员权限，无法断开远控（可手动在任务管理器结束 GameViewerServer.exe）"
		a.refreshOverlays()
	}
}

// killServerCLI implements "--kill-server" (runs elevated): kill the UU helper and exit.
func killServerCLI() int {
	killed := 0
	for _, p := range listProcesses() {
		if isHelperProcessName(p.name) {
			if tryKillServerPID(p.pid) {
				killed++
			}
		}
	}
	return killed
}

func normalizeProcName(n string) string {
	b := []byte(n)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// housekeeping runs frequently (200ms): deadlines, sound timeout, re-alerts, corner dots, tray blink.
func (a *App) housekeeping(now time.Time) {
	ar := &a.alert
	if ar.Active && !ar.Deadline.IsZero() && now.After(ar.Deadline) {
		a.dismissAlert(true)
	}
	ar = &a.alert
	if ar.Active && !ar.SoundUntil.IsZero() && now.After(ar.SoundUntil) && !ar.soundDone {
		ar.soundDone = true
		a.sound.Stop()
		logf("sound-timeup after %ds", a.cfg.SoundDurationSec)
		if ar.Mode == "corner" {
			// corner style: the ring session ends, persistent dots continue
			a.dismissAlert(true)
		}
	}
	ar = &a.alert
	if a.mon.Controlled && !a.mon.Paused && !ar.Active && a.cfg.ReAlert && !a.snoozeUntil.IsZero() && now.After(a.snoozeUntil) {
		a.snoozeUntil = time.Time{}
		a.startAlert(false, a.cfg.AlertMode)
	}
	// tray icon blink while alert / controlled
	blinkPeriod := 420 * time.Millisecond
	if now.Sub(a.trayBlinkAt) >= blinkPeriod {
		a.trayBlinkAt = now
		a.trayBlinkOn = !a.trayBlinkOn
	}
	a.updateTray(now)
	a.syncCornerDots(now)
}

// afterMonitorTick is called once per second after the monitor tick.
func (a *App) afterMonitorTick(now time.Time) {
	if a.hud != nil && a.hud.visible {
		a.hud.update(a.hudText(now))
	}
	a.updateTray(now)
	a.syncCornerDots(now)
	if a.hwndMain != 0 && a.mainVisible {
		pInvalidateRect.Call(a.hwndMain, 0, 0)
	}
}

func (a *App) hudText(now time.Time) string {
	if a.mon.Controlled {
		el := int(now.Sub(a.mon.Since).Seconds())
		if el < 0 {
			el = 0
		}
		if a.alert.status != "" && !a.alert.Active {
			return a.alert.status
		}
		return "本机被控中 " + fmtDuration(el) + " · 点击查看"
	}
	if a.mon.Paused {
		return "守护已暂停 · 点击查看"
	}
	return "本机被控中 · 点击查看"
}

func (a *App) onStateChanged() {
	a.updateTray(time.Now())
	a.syncCornerDots(time.Now())
	if a.hwndMain != 0 && a.mainVisible {
		pInvalidateRect.Call(a.hwndMain, 0, 0)
	}
}

func (a *App) showHud() {
	if a.hud == nil {
		a.hud = createHudWindow(a)
	}
	if a.hud == nil {
		return
	}
	a.hud.update(a.hudText(time.Now()))
	a.hud.show()
}

func (a *App) hideHud() {
	if a.hud != nil {
		a.hud.hide()
	}
}
