package main

import (
	"math"
	"syscall"
	"time"
	"unsafe"
)

// HudWindow is the small red pill at the top of the primary screen shown after
// the alert has been dismissed while the PC is still being controlled.
type HudWindow struct {
	app     *App
	hwnd    uintptr
	surf    *Surface
	w, h    int
	k       float64
	text    string
	blinkOn bool
	visible bool
	mon     MonitorInfo
}

func hudOf(hwnd uintptr) *HudWindow {
	p := winLong(hwnd, GWLP_USERDATA)
	if p == 0 {
		return nil
	}
	return (*HudWindow)(unsafe.Pointer(p))
}

func createHudWindow(app *App) *HudWindow {
	mon := primaryMonitor()
	k := float64(mon.DPI) / 96.0
	if k < 1 {
		k = 1
	}
	fontPx := int(math.Round(13.5 * k))
	tw, _ := cachedMeasure("本机被控中 00:00:00 · 点击查看", fontPx, 700, faceUI)
	w := tw + int(math.Round(72*k))
	h := int(math.Round(38 * k))
	hud := &HudWindow{app: app, w: w, h: h, k: k, mon: mon, text: "本机被控中 · 点击查看", blinkOn: true}
	hud.surf = NewSurface(w, h)
	if hud.surf == nil {
		return nil
	}
	x := mon.Work.Left + (mon.Work.w()-int32(w))/2
	y := mon.Work.Top + int32(math.Round(10*k))
	hwnd := createWindowEx(WS_EX_TOPMOST|WS_EX_TOOLWINDOW|WS_EX_NOACTIVATE, classNameHud, "UURemoteGuardHud", WS_POPUP, x, y, int32(w), int32(h), 0, 0, uintptr(unsafe.Pointer(hud)))
	if hwnd == 0 {
		hud.surf.Free()
		return nil
	}
	hud.hwnd = hwnd
	r := int(math.Round(12 * k))
	hrgn, _, _ := pCreateRoundRectRgn.Call(0, 0, uintptr(w+1), uintptr(h+1), uintptr(r*2), uintptr(r*2))
	pSetWindowRgn.Call(hwnd, hrgn, 1)
	pSetTimer.Call(hwnd, 1, 450, 0)
	return hud
}

func (hud *HudWindow) update(text string) {
	if text == "" {
		text = "本机被控中 · 点击查看"
	}
	if hud.text == text && hud.visible {
		return
	}
	hud.text = text
	if hud.visible && hud.hwnd != 0 {
		pInvalidateRect.Call(hud.hwnd, 0, 0)
	}
}

func (hud *HudWindow) show() {
	if hud.hwnd == 0 {
		return
	}
	x := hud.mon.Work.Left + (hud.mon.Work.w()-int32(hud.w))/2
	y := hud.mon.Work.Top + int32(math.Round(10*hud.k))
	pSetWindowPos.Call(hud.hwnd, HWND_TOPMOST, uintptr(x), uintptr(y), 0, 0, SWP_NOSIZE|SWP_SHOWWINDOW|SWP_NOACTIVATE)
	hud.visible = true
	pInvalidateRect.Call(hud.hwnd, 0, 0)
}

func (hud *HudWindow) hide() {
	if hud.hwnd == 0 || !hud.visible {
		return
	}
	pShowWindow.Call(hud.hwnd, SW_HIDE)
	hud.visible = false
}

func (hud *HudWindow) paint() {
	s := hud.surf
	if s == nil {
		return
	}
	k := hud.k
	s.Clear(0xFFE5484D)
	inset := math.Max(1.5, 1.5*k)
	s.RoundRect(inset, inset, float64(hud.w)-2*inset, float64(hud.h)-2*inset, 11*k, 0xFF1B1D23)
	g := NewGC(s)
	defer g.Close()
	fontPx := int(math.Round(13.5 * k))
	cy := hud.h / 2
	dotC := uint32(0xFF6B2A2F)
	if hud.blinkOn {
		dotC = 0xFFFF5A5F
	}
	s.Circle(23*k, float64(cy), 4.6*k, dotC)
	g.TextLA(int(math.Round(36*k)), cy, hud.text, 0xFFF2F3F5, fontPx, 700, faceUI)
}

func hudWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		cs := (*createStructW)(unsafe.Pointer(lp))
		hud := (*HudWindow)(unsafe.Pointer(cs.lpCreateParams))
		if hud != nil {
			setWinLong(hwnd, GWLP_USERDATA, uintptr(unsafe.Pointer(hud)))
			hud.hwnd = hwnd
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hud := hudOf(hwnd); hud != nil && hud.surf != nil {
			hud.paint()
			pBitBlt.Call(hdc, 0, 0, uintptr(hud.w), uintptr(hud.h), hud.surf.DC, 0, 0, SRCCOPY)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_TIMER:
		if hud := hudOf(hwnd); hud != nil {
			hud.blinkOn = !hud.blinkOn
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case WM_LBUTTONUP:
		if hud := hudOf(hwnd); hud != nil {
			hud.app.reopenAlert()
		}
		return 0
	case 0x0020:
		pSetCursor.Call(gCursorHand)
		return 1
	case WM_CLOSE:
		if hud := hudOf(hwnd); hud != nil {
			hud.hide()
		}
		return 0
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var hudWndProcPtr = syscall.NewCallback(hudWndProc)

var _ = time.Now
