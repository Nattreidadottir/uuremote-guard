package main

import (
	"math"
	"syscall"
	"time"
	"unsafe"
)

// EdgeOverlay draws a glowing warning frame around the screen edges using a
// per-pixel-alpha layered window. The centre stays fully transparent.
type EdgeOverlay struct {
	app     *App
	hwnd    uintptr
	surf    *Surface
	mon     MonitorInfo
	primary bool
	demo    bool
	focus   bool
	w, h    int
	barW    int
	k       float64
	phase   float64
	t0      time.Time
}

func edgeOf(hwnd uintptr) *EdgeOverlay {
	p := winLong(hwnd, GWLP_USERDATA)
	if p == 0 {
		return nil
	}
	return (*EdgeOverlay)(unsafe.Pointer(p))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func createEdgeOverlay(app *App, mon MonitorInfo, primary, demo bool) *EdgeOverlay {
	w, h := int(mon.Rc.w()), int(mon.Rc.h())
	focus := app.cfg.TakeFocus
	dpi := mon.DPI
	if dpi <= 0 {
		dpi = 96
	}
	k := float64(dpi) / 96.0
	barW := int(math.Round(float64(app.cfg.EdgeWidth) * k))
	maxBar := minInt(w, h) / 3
	if barW > maxBar {
		barW = maxBar
	}
	if barW < 10 {
		barW = 10
	}
	ov := &EdgeOverlay{app: app, mon: mon, primary: primary, demo: demo, focus: focus, w: w, h: h, barW: barW, k: k, t0: time.Now()}
	ov.surf = NewSurface(w, h)
	if ov.surf == nil {
		return nil
	}
	clear(ov.surf.Bits)

	ex := uint32(WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_TOOLWINDOW)
	if !focus || !primary {
		ex |= WS_EX_NOACTIVATE
	}
	if !focus {
		ex |= WS_EX_TRANSPARENT
	}
	hwnd := createWindowEx(ex, classNameEdge, "UURemoteGuardEdge", WS_POPUP, mon.Rc.Left, mon.Rc.Top, int32(w), int32(h), 0, 0, uintptr(unsafe.Pointer(ov)))
	if hwnd == 0 {
		ov.surf.Free()
		return nil
	}
	ov.hwnd = hwnd
	if focus && primary {
		forceForeground(hwnd)
		ov.render(time.Now())
	} else {
		ov.render(time.Now())
		pShowWindow.Call(hwnd, SW_SHOWNOACTIVATE)
	}
	pSetTimer.Call(hwnd, 1, 40, 0)
	return ov
}

func (ov *EdgeOverlay) destroy() {
	if ov.hwnd != 0 {
		pKillTimer.Call(ov.hwnd, 1)
		pDestroyWindow.Call(ov.hwnd)
		ov.hwnd = 0
	}
	if ov.surf != nil {
		ov.surf.Free()
		ov.surf = nil
	}
}

func (ov *EdgeOverlay) updateLayered() {
	if ov.hwnd == 0 {
		return
	}
	screenDC, _, _ := pGetDC.Call(0)
	ptSrc := point{0, 0}
	sz := size{int32(ov.w), int32(ov.h)}
	ptDst := point{ov.mon.Rc.Left, ov.mon.Rc.Top}
	bf := blendFunction{BlendOp: AC_SRC_OVER, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: AC_SRC_ALPHA}
	pUpdateLayeredWindow.Call(ov.hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)), ov.surf.DC, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&bf)), ULW_ALPHA)
	pReleaseDC.Call(0, screenDC)
}

func lerpRGB3(a, b [3]float64, t float64) [3]float64 {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return [3]float64{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

func (ov *EdgeOverlay) render(now time.Time) {
	s := ov.surf
	if s == nil {
		return
	}
	w, h, bar := ov.w, ov.h, ov.barW
	clear(s.Bits)
	k := ov.k
	pulse := 0.5 + 0.5*math.Sin(ov.phase)
	t := now.Sub(ov.t0).Seconds()
	scroll := -t * 85.0 * k

	edgeN := int(math.Max(2, math.Round(2.5*k)))
	if edgeN > bar/4 {
		edgeN = maxInt(2, bar/4)
	}
	hzEnd := edgeN + int(math.Round(float64(bar)*0.34))
	if hzEnd > bar-6 {
		hzEnd = bar - (bar-edgeN)/2
	}
	if hzEnd < edgeN+2 {
		hzEnd = edgeN + 2
	}
	fadeN := bar - hzEnd
	if fadeN < 2 {
		fadeN = 2
	}

	lineCol := lerpRGB3([3]float64{1.0, 0.247, 0.208}, [3]float64{1.0, 0.839, 0.039}, pulse)
	hzA := [3]float64{1.0, 0.839, 0.039}
	hzB := [3]float64{0.09, 0.067, 0.039}
	fdA := [3]float64{0.88, 0.13, 0.20}
	fdB := [3]float64{0.45, 0.05, 0.09}
	sw := float64(hzEnd-edgeN) * 0.96
	if sw < 4 {
		sw = 4
	}
	period := 2 * sw

	db := s.Bits
	put := func(x, y int, r, g, b, a float64) {
		i := (y*w + x) * 4
		db[i] = byte(b*a*255 + 0.5)
		db[i+1] = byte(g*a*255 + 0.5)
		db[i+2] = byte(r*a*255 + 0.5)
		db[i+3] = byte(a*255 + 0.5)
	}
	prof := func(d, along, x, y int) {
		if d < edgeN {
			put(x, y, lineCol[0], lineCol[1], lineCol[2], 0.97)
			return
		}
		if d < hzEnd {
			tt := math.Mod(float64(along)+float64(d)+scroll, period)
			if tt < 0 {
				tt += period
			}
			covA := clampF(tt+0.5, 0, 1) * clampF(sw-tt+0.5, 0, 1)
			if tt > sw+0.5 {
				covA = 0
			}
			r := hzB[0] + (hzA[0]-hzB[0])*covA
			g := hzB[1] + (hzA[1]-hzB[1])*covA
			b := hzB[2] + (hzA[2]-hzB[2])*covA
			put(x, y, r, g, b, 0.92)
			return
		}
		tt := float64(d-hzEnd) / float64(fadeN)
		if tt > 1 {
			tt = 1
		}
		a := 0.58 * math.Pow(1-tt, 1.75)
		r := fdA[0] + (fdB[0]-fdA[0])*tt
		g := fdA[1] + (fdB[1]-fdA[1])*tt
		b := fdA[2] + (fdB[2]-fdA[2])*tt
		put(x, y, r, g, b, a)
	}

	// top band
	for y := 0; y < bar; y++ {
		for x := 0; x < w; x++ {
			prof(y, x, x, y)
		}
	}
	// bottom band (d = distance from bottom edge)
	for y := 0; y < bar; y++ {
		yy := h - 1 - y
		for x := 0; x < w; x++ {
			prof(y, x, x, yy)
		}
	}
	// left & right bands (between top and bottom bands)
	for y := bar; y < h-bar; y++ {
		for x := 0; x < bar; x++ {
			prof(x, y, x, y)
		}
		for x := 0; x < bar; x++ {
			prof(x, y, w-1-x, y)
		}
	}

	// text on top band
	fontPx := int(float64(fadeN) * 0.72)
	if maxPx := int(math.Round(17 * k)); fontPx > maxPx {
		fontPx = maxPx
	}
	if fontPx >= 10 {
		text := ""
		el := int(ov.app.alertElapsed(now).Seconds())
		if ov.demo {
			text = "演示模式 · 本机正在被远程控制 · 已持续 " + fmtDuration(el)
		} else {
			text = "本机正在被远程控制 · 已持续 " + fmtDuration(el)
		}
		if ov.primary {
			more := "按 Ctrl+Alt+G 隐藏"
			if ov.focus {
				more = "按 Esc 收起"
			}
			if tw0, _ := cachedMeasure(text+" · "+more, fontPx, 700, faceUI); tw0 <= w-40 {
				text += " · " + more
			}
		}
		tw, th := cachedMeasure(text, fontPx, 700, faceUI)
		if tw <= w-20 {
			cov, _, _ := textCoverage(text, fontPx, 700, faceUI)
			x0 := (w - tw) / 2
			y0 := hzEnd + (fadeN-th)/2
			compCoverage(s, cov, x0+1, y0+2, 0, 0, 0, 0.55)
			compCoverage(s, cov, x0, y0, 255, 255, 255, 0.95)
			cov.Free()
		}
	}
	ov.updateLayered()
}

func edgeWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		cs := (*createStructW)(unsafe.Pointer(lp))
		ov := (*EdgeOverlay)(unsafe.Pointer(cs.lpCreateParams))
		if ov != nil {
			setWinLong(hwnd, GWLP_USERDATA, uintptr(unsafe.Pointer(ov)))
			ov.hwnd = hwnd
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps paintStruct
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_TIMER:
		ov := edgeOf(hwnd)
		if ov != nil {
			ov.phase += 0.1047
			ov.render(time.Now())
		}
		return 0
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			if ov := edgeOf(hwnd); ov != nil {
				ov.app.dismissAlert(false)
			}
			return 0
		}
		return 0
	case WM_CLOSE:
		if ov := edgeOf(hwnd); ov != nil {
			ov.app.dismissAlert(false)
		}
		return 0
	case 0x0020:
		if ov := edgeOf(hwnd); ov != nil && ov.primary {
			pSetCursor.Call(gCursorHand)
			return 1
		}
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var edgeWndProcPtr = syscall.NewCallback(edgeWndProc)
