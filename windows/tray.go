package main

import (
	"image"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/art"
)

// tray menu command ids
const (
	cmdNone        = 0
	cmdOpen        = 1
	cmdDisconnect  = 2
	cmdStopAlert   = 3
	cmdDemoFull    = 4
	cmdDemoEdge    = 5
	cmdPause       = 6
	cmdAutoStart   = 7
	cmdExit        = 8
	cmdDemoCorner  = 9
	cmdCheckUpdate = 10
	hotkeyId       = 0x5151
)

func hiconFromRGBA(img *image.RGBA) uintptr {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	bi := bitmapInfo{Header: bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}}
	screenDC, _, _ := pGetDC.Call(0)
	dc, _, _ := pCreateCompatibleDC.Call(screenDC)
	var bits uintptr
	hbmColor, _, _ := pCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmColor == 0 {
		pDeleteDC.Call(dc)
		pReleaseDC.Call(0, screenDC)
		return 0
	}
	px := unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x, y)
			a := int(c.A)
			i := (y*w + x) * 4
			px[i] = byte(int(c.B) * a / 255)
			px[i+1] = byte(int(c.G) * a / 255)
			px[i+2] = byte(int(c.R) * a / 255)
			px[i+3] = byte(a)
		}
	}
	hbmMask, _, _ := pCreateBitmap.Call(uintptr(w), uintptr(h), 1, 1, 0)
	ii := iconInfo{fIcon: 1, hbmMask: hbmMask, hbmColor: hbmColor}
	hIcon, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(hbmMask)
	pDeleteObject.Call(hbmColor)
	pDeleteDC.Call(dc)
	pReleaseDC.Call(0, screenDC)
	return hIcon
}

func premulSurfaceFromRGBA(img *image.RGBA) *Surface {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	s := NewSurface(w, h)
	b := s.Bits
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := img.RGBAAt(x, y)
			a := float64(c.A) / 255
			i := (y*w + x) * 4
			b[i] = byte(float64(c.B)*a + 0.5)
			b[i+1] = byte(float64(c.G)*a + 0.5)
			b[i+2] = byte(float64(c.R)*a + 0.5)
			b[i+3] = byte(c.A)
		}
	}
	return s
}

func blendSurface(dst, src *Surface, x, y, w, h int) {
	if dst == nil || src == nil {
		return
	}
	gdiFlush()
	pSetStretchBltMode.Call(dst.DC, HALFTONE)
	bf := uint32(0) | 0<<8 | 255<<16 | 1<<24
	pAlphaBlendGdi.Call(dst.DC, uintptr(x), uintptr(y), uintptr(w), uintptr(h), src.DC, 0, 0, uintptr(src.W), uintptr(src.H), uintptr(bf))
	dst.EnsureOpaque(x, y, w, h)
}

func (a *App) initTrayIcons() {
	a.trayIcons[0] = hiconFromRGBA(art.Icon(32, art.Idle))
	a.trayIcons[1] = hiconFromRGBA(art.Icon(32, art.Alert))
	a.trayIcons[2] = hiconFromRGBA(art.Icon(32, art.AlertDim))
	a.trayIcons[3] = hiconFromRGBA(art.Icon(32, art.Watch))
	// images for the main window
	a.imgBadgeIdle = premulSurfaceFromRGBA(art.Icon(96, art.Idle))
	a.imgBadgeAlert = premulSurfaceFromRGBA(art.Icon(96, art.Alert))
	a.imgBadgeWatch = premulSurfaceFromRGBA(art.Icon(96, art.Watch))
	a.imgLogo = premulSurfaceFromRGBA(art.Icon(128, art.Alert))
	a.imgLogo64 = premulSurfaceFromRGBA(art.Icon(64, art.Idle))
}

func (a *App) initTray() {
	hwnd := createWindowEx(0, classNameTray, "UURemoteGuardTray", WS_POPUP, 0, 0, 0, 0, 0, 0, 0)
	a.hwndTray = hwnd
	a.taskbarMsg, _, _ = pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16p("TaskbarCreated"))))
	pRegisterHotKey.Call(hwnd, hotkeyId, MOD_CONTROL|MOD_ALT|MOD_NOREPEAT, 'G')
	pSetTimer.Call(hwnd, 1, 1000, 0)
	pSetTimer.Call(hwnd, 2, 200, 0)
	pSetTimer.Call(hwnd, 3, 45, 0)
	a.updateTray(time.Now())
}

func (a *App) fillNid(nid *notifyIconDataW, flags uint32, icon uintptr, tip string) {
	nid.cbSize = uint32(unsafe.Sizeof(notifyIconDataW{}))
	nid.hWnd = a.hwndTray
	nid.uID = 1
	nid.uFlags = flags
	nid.uCallbackMessage = WM_TRAYICON
	nid.hIcon = icon
	copyUTF16(nid.szTip[:], tip)
}

func (a *App) updateTray(now time.Time) {
	if a.hwndTray == 0 {
		return
	}
	icon := a.trayIcons[0]
	tip := "被控守卫 — 守护中（未被控制）"
	switch {
	case a.mon.Paused:
		icon = a.trayIcons[0]
		tip = "被控守卫 — 守护已暂停"
	case a.mon.Controlled || (a.alert.Active && !a.alert.Demo):
		icon = a.trayIcons[1]
		if !a.trayBlinkOn {
			icon = a.trayIcons[2]
		}
		el := int(now.Sub(a.mon.Since).Seconds())
		if el < 0 {
			el = 0
		}
		if a.mon.Controlled {
			tip = "被控守卫 — 本机正在被远程控制 " + fmtDuration(el)
		} else {
			tip = "被控守卫 — 提醒显示中"
		}
	case a.alert.Active && a.alert.Demo:
		icon = a.trayIcons[1]
		if !a.trayBlinkOn {
			icon = a.trayIcons[2]
		}
		tip = "被控守卫 — 演示提醒中"
	case a.mon.Controlling:
		icon = a.trayIcons[3]
		tip = "被控守卫 — 正在控制其他设备"
	}
	if icon == a.trayCurIcon && tip == a.trayCurTip && a.trayAdded {
		return
	}
	var nid notifyIconDataW
	if !a.trayAdded {
		a.fillNid(&nid, NIF_MESSAGE|NIF_ICON|NIF_TIP, icon, tip)
		r, _, _ := pShell_NotifyIconW.Call(NIM_ADD, uintptr(unsafe.Pointer(&nid)))
		if r != 0 {
			a.trayAdded = true
		}
	} else {
		a.fillNid(&nid, NIF_ICON|NIF_TIP, icon, tip)
		pShell_NotifyIconW.Call(NIM_MODIFY, uintptr(unsafe.Pointer(&nid)))
	}
	a.trayCurIcon = icon
	a.trayCurTip = tip
}

func (a *App) removeTray() {
	if !a.trayAdded || a.hwndTray == 0 {
		return
	}
	var nid notifyIconDataW
	a.fillNid(&nid, NIF_ICON|NIF_TIP, a.trayIcons[0], "")
	pShell_NotifyIconW.Call(NIM_DELETE, uintptr(unsafe.Pointer(&nid)))
	a.trayAdded = false
}

func (a *App) showTrayMenu() {
	now := time.Now()
	hmenu, _, _ := pCreatePopupMenu.Call()
	add := func(id uintptr, flags uint32, text string) {
		pAppendMenuW.Call(hmenu, uintptr(flags), id, uintptr(unsafe.Pointer(u16p(text))))
	}
	stateTxt := "● 守护中 · 未被远程控制"
	switch {
	case a.mon.Paused:
		stateTxt = "⏸ 守护已暂停"
	case a.mon.Controlled:
		stateTxt = "⚠ 本机被控中 " + fmtDuration(int(now.Sub(a.mon.Since).Seconds()))
	case a.mon.Controlling:
		stateTxt = "● 正在控制其他设备"
	}
	add(0, MF_STRING|MF_GRAYED, stateTxt)
	add(0, MF_SEPARATOR, "")
	add(cmdOpen, MF_STRING, "打开主界面")
	if a.mon.Controlled {
		add(cmdDisconnect, MF_STRING, "立即断开远控")
	}
	if a.alert.Active {
		add(cmdStopAlert, MF_STRING, "停止当前提醒")
	}
	add(0, MF_SEPARATOR, "")
	add(cmdDemoFull, MF_STRING, "测试提醒：全屏（8 秒演示）")
	add(cmdDemoEdge, MF_STRING, "测试提醒：屏幕边缘（8 秒演示）")
	add(cmdDemoCorner, MF_STRING, "测试提醒：屏幕角落红点（8 秒演示）")
	add(0, MF_SEPARATOR, "")
	fPause := uint32(MF_STRING)
	if a.mon.Paused {
		fPause |= MF_CHECKED
	}
	add(cmdPause, fPause, "暂停守护")
	fAuto := uint32(MF_STRING)
	if a.cfg.LaunchAtLogin {
		fAuto |= MF_CHECKED
	}
	add(cmdAutoStart, fAuto, "开机自动启动")
	add(cmdCheckUpdate, MF_STRING, "检查软件更新…")
	add(0, MF_SEPARATOR, "")
	add(cmdExit, MF_STRING, "退出被控守卫")

	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(a.hwndTray)
	cmd, _, _ := pTrackPopupMenu.Call(hmenu, TPM_RETURNCMD|TPM_RIGHTBUTTON, uintptr(pt.X), uintptr(pt.Y), 0, a.hwndTray, 0)
	pPostMessageW.Call(a.hwndTray, WM_NULL, 0, 0)
	pDestroyMenu.Call(hmenu)
	a.onTrayCommand(int(cmd))
}

func (a *App) onTrayCommand(cmd int) {
	switch cmd {
	case cmdOpen:
		a.showMainWindow()
	case cmdDisconnect:
		a.disconnectRemote()
	case cmdStopAlert:
		a.dismissAlert(false)
	case cmdDemoFull:
		a.startDemo("full")
	case cmdDemoEdge:
		a.startDemo("edge")
	case cmdDemoCorner:
		a.startDemo("corner")
	case cmdPause:
		a.togglePause()
	case cmdAutoStart:
		a.cfg.LaunchAtLogin = !a.cfg.LaunchAtLogin
		a.saveAndApply()
		a.onStateChanged()
	case cmdCheckUpdate:
		a.page = 3
		a.scrollHist = 0
		a.scrollMain = 0
		a.showMainWindow()
		a.startUpdateCheck(true)
	case cmdExit:
		a.quitApp()
	}
}

func (a *App) startDemo(mode string) {
	if a.alert.Active {
		a.dismissAlert(true)
	}
	a.startAlert(true, mode)
}

func (a *App) togglePause() {
	a.mon.Paused = !a.mon.Paused
	if a.mon.Paused {
		if a.alert.Active {
			a.dismissAlert(true)
		}
		a.hideHud()
		logf("guard-paused")
	} else {
		logf("guard-resumed")
		a.mon.HighStreak = 0
		a.mon.LowStreak = 0
	}
	a.onStateChanged()
}

func (a *App) onHotkey() {
	if a.alert.Active {
		a.dismissAlert(false)
	} else if a.mon.Controlled && !a.mon.Paused {
		a.reopenAlert()
	}
}

func (a *App) quitApp() {
	if a.exiting {
		return
	}
	a.exiting = true
	a.sound.Stop()
	now := time.Now()
	a.closePendingEvents(now)
	if a.alert.Active {
		a.alert.Active = false
		a.destroyOverlays()
	}
	if a.hud != nil {
		a.hud.hide()
	}
	if a.dots != nil {
		a.dots.destroyWins()
	}
	if a.hwndTray != 0 {
		pUnregisterHotKey.Call(a.hwndTray, hotkeyId)
		pKillTimer.Call(a.hwndTray, 1)
		pKillTimer.Call(a.hwndTray, 2)
		pKillTimer.Call(a.hwndTray, 3)
	}
	a.removeTray()
	if a.hwndMain != 0 {
		a.mainVisible = false
		pDestroyWindow.Call(a.hwndMain)
		a.hwndMain = 0
	}
	if a.hwndTray != 0 {
		pDestroyWindow.Call(a.hwndTray)
		a.hwndTray = 0
	}
	logf("app-exit")
	pPostQuitMessage.Call(0)
}

func trayWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	a := theApp
	switch msg {
	case WM_TRAYICON:
		ev := int(lp & 0xffff)
		if ev == WM_RBUTTONUP || ev == 0x007B { // WM_CONTEXTMENU
			a.showTrayMenu()
		} else if ev == WM_LBUTTONUP || ev == WM_LBUTTONDBLCLK {
			a.showMainWindow()
		}
		return 0
	case WM_TIMER:
		switch wp {
		case 1:
			a.monitorTick(time.Now())
		case 2:
			a.housekeeping(time.Now())
		case 3:
			if a.dots != nil && a.dots.visible {
				a.dots.tick()
			}
		}
		return 0
	case WM_HOTKEY:
		if wp == hotkeyId {
			a.onHotkey()
		}
		return 0
	case WM_APP + 2:
		a.showMainWindow()
		return 0
	case WM_APP + 3:
		a.quitApp()
		return 0
	case WM_APP + 4:
		if a.shotPath != "" {
			captureScreenToPNG(a.shotPath)
		}
		return 0
	case WM_APP + 5:
		switch wp {
		case 2:
			a.startDemo("edge")
		case 3:
			a.startDemo("corner")
		default:
			a.startDemo("full")
		}
		return 0
	case WM_APP + 11:
		a.onUpdateEvent(int(wp))
		return 0
	case WM_CLOSE:
		return 0
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
		return 0
	}
	if a != nil && a.taskbarMsg != 0 && uintptr(msg) == uintptr(a.taskbarMsg) {
		a.trayAdded = false
		a.trayCurIcon = 0
		a.updateTray(time.Now())
		return 0
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var trayWndProcPtr = syscall.NewCallback(trayWndProc)
