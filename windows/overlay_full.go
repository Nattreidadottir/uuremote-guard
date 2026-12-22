package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type createStructW struct {
	lpCreateParams uintptr
	hInstance      uintptr
	hMenu          uintptr
	hwndParent     uintptr
	cy, cx         int32
	y, x           int32
	style          int32
	lpszName       *uint16
	lpszClass      *uint16
	dwExStyle      uint32
}

type trackMouseEvent struct {
	cbSize      uint32
	dwFlags     uint32
	hwndTrack   uintptr
	dwHoverTime uint32
}

const (
	glowW = 120
	glowH = 68
)

// FullOverlay is a full-screen red warning window for one monitor.
type FullOverlay struct {
	app      *App
	hwnd     uintptr
	surf     *Surface
	bg       *Surface
	glow     *Surface
	mon      MonitorInfo
	primary  bool
	demo     bool
	focus    bool
	w, h     int
	k        float64
	phase    float64
	t0       time.Time
	btnDisc  rect
	btnDismiss rect
	hoverBtn   int
	downBtn    int
	mouseTracking bool
}

func fullOf(hwnd uintptr) *FullOverlay {
	p := winLong(hwnd, GWLP_USERDATA)
	if p == 0 {
		return nil
	}
	return (*FullOverlay)(unsafe.Pointer(p))
}

func createFullOverlay(app *App, mon MonitorInfo, primary, demo bool) *FullOverlay {
	w, h := int(mon.Rc.w()), int(mon.Rc.h())
	ov := &FullOverlay{app: app, mon: mon, primary: primary, demo: demo, w: w, h: h, t0: time.Now()}
	focus := app.cfg.TakeFocus
	ov.focus = focus
	s := float64(mon.DPI) / 96.0
	fit := math.Min(1.0, math.Min(float64(w)/(1080*s), float64(h)/(720*s)))
	ov.k = s * fit
	ov.surf = NewSurface(w, h)
	ov.bg = NewSurface(w, h)
	ov.glow = NewSurface(glowW, glowH)
	if ov.surf == nil || ov.bg == nil || ov.glow == nil {
		ov.destroy()
		return nil
	}
	ov.buildBackground()

	ex := uint32(WS_EX_TOPMOST | WS_EX_TOOLWINDOW)
	if !focus || !primary {
		ex |= WS_EX_NOACTIVATE
	}
	if !focus {
		ex |= WS_EX_TRANSPARENT
	}
	hwnd := createWindowEx(ex, classNameFull, "UURemoteGuardAlert", WS_POPUP, mon.Rc.Left, mon.Rc.Top, int32(w), int32(h), 0, 0, uintptr(unsafe.Pointer(ov)))
	if hwnd == 0 {
		ov.destroy()
		return nil
	}
	ov.hwnd = hwnd
	if focus && primary {
		forceForeground(hwnd)
	} else {
		pShowWindow.Call(hwnd, SW_SHOWNOACTIVATE)
	}
	pSetTimer.Call(hwnd, 1, 33, 0)
	pInvalidateRect.Call(hwnd, 0, 0)
	return ov
}

func forceForeground(hwnd uintptr) {
	pShowWindow.Call(hwnd, SW_SHOW)
	fg, _, _ := pGetForegroundWindow.Call()
	curTid, _, _ := pGetCurrentThreadId.Call()
	var fgTid uintptr
	if fg != 0 && fg != hwnd {
		fgTid, _, _ = pGetWindowThreadProcessId.Call(fg, 0)
	}
	if fgTid != 0 && fgTid != curTid {
		pAttachThreadInput.Call(curTid, fgTid, 1)
	}
	pBringWindowToTop.Call(hwnd)
	pSetForegroundWindow.Call(hwnd)
	pSetFocus.Call(hwnd)
	if fgTid != 0 && fgTid != curTid {
		pAttachThreadInput.Call(curTid, fgTid, 0)
	}
	// if still not foreground, use the alt-key unlock trick
	fg2, _, _ := pGetForegroundWindow.Call()
	if fg2 != hwnd {
		pkeybd_event.Call(0x12, 0, 0, 0)
		pkeybd_event.Call(0x12, 0, 2, 0)
		pSetForegroundWindow.Call(hwnd)
		pSetFocus.Call(hwnd)
	}
}

func (ov *FullOverlay) destroy() {
	if ov.hwnd != 0 {
		pKillTimer.Call(ov.hwnd, 1)
		pDestroyWindow.Call(ov.hwnd)
		ov.hwnd = 0
	}
	if ov.surf != nil {
		ov.surf.Free()
		ov.surf = nil
	}
	if ov.bg != nil {
		ov.bg.Free()
		ov.bg = nil
	}
	if ov.glow != nil {
		ov.glow.Free()
		ov.glow = nil
	}
}

func (ov *FullOverlay) buildBackground() {
	ov.bg.VGradient(0, 0, ov.w, ov.h, []gradStop{
		{0.0, 0x1A0407},
		{0.28, 0x360711},
		{0.52, 0x560A15},
		{0.76, 0x2E060C},
		{1.0, 0x120204},
	})
}

func (ov *FullOverlay) fillGlow(peak float64) {
	gw, gh := glowW, glowH
	b := ov.glow.Bits
	i := 0
	for y := 0; y < gh; y++ {
		ny := (float64(y) + 0.5 - float64(gh)/2) / (float64(gh) / 2)
		for x := 0; x < gw; x++ {
			nx := (float64(x) + 0.5 - float64(gw)/2) / (float64(gw) / 2)
			d2 := nx*nx + ny*ny
			var a float64
			if d2 < 1 {
				f := 1 - d2
				a = f * f * peak
			}
			b[i] = byte(0x4E * a)
			b[i+1] = byte(0x3B * a)
			b[i+2] = byte(0xFF * a)
			b[i+3] = byte(255 * a)
			i += 4
		}
	}
}

func (ov *FullOverlay) hitTest(x, y int32) int {
	if !ov.primary {
		return 0
	}
	if ov.btnDisc.contains(x, y) {
		return 1
	}
	if ov.btnDismiss.contains(x, y) {
		return 2
	}
	return 0
}

// capsule fills a rounded thick line segment.
func capsule(s *Surface, x0, y0, x1, y1, r float64, c uint32) {
	dx, dy := x1-x0, y1-y0
	l := math.Hypot(dx, dy)
	if l < 1e-6 {
		s.Circle(x0, y0, r, c)
		return
	}
	nx, ny := -dy/l*r, dx/l*r
	pts := [][2]float64{{x0 + nx, y0 + ny}, {x1 + nx, y1 + ny}, {x1 - nx, y1 - ny}, {x0 - nx, y0 - ny}}
	s.PolyAA(pts, c)
	s.Circle(x0, y0, r, c)
	s.Circle(x1, y1, r, c)
}

// drawWarnTriangle draws the yellow warning triangle with an exclamation mark.
func drawWarnTriangle(s *Surface, cx, top, size float64, fill, mark uint32, shadow bool) {
	hw := size * 0.545
	hh := size * 0.88
	if shadow {
		pts := [][2]float64{{cx, top + size*0.045}, {cx - hw, top + hh + size*0.045}, {cx + hw, top + hh + size*0.045}}
		s.PolyAA(pts, 0x55000000)
	}
	tip := top
	bl := [2]float64{cx - hw, top + hh}
	br := [2]float64{cx + hw, top + hh}
	// body
	s.PolyAA([][2]float64{{cx, tip}, bl, br}, fill)
	// rounded corners
	rr := size * 0.052
	capsule(s, cx, tip+rr*1.2, bl[0], bl[1]-rr*0.6, rr, fill)
	capsule(s, cx, tip+rr*1.2, br[0], br[1]-rr*0.6, rr, fill)
	capsule(s, bl[0], bl[1]-rr*0.6, br[0], br[1]-rr*0.6, rr, fill)
	// exclamation mark
	barW := size * 0.105
	barTop := top + hh*0.355
	barBot := top + hh*0.655
	s.RoundRect(cx-barW/2, barTop, barW, barBot-barTop, barW/2, mark)
	dotR := size * 0.060
	s.Circle(cx, top+hh*0.805, dotR, mark)
}

func (ov *FullOverlay) render(now time.Time) {
	if ov.surf == nil || ov.bg == nil || ov.glow == nil {
		return
	}
	s := ov.surf
	w, h := ov.w, ov.h
	k := ov.k
	a := ov.app

	// 1. cached background
	pBitBlt.Call(s.DC, 0, 0, uintptr(w), uintptr(h), ov.bg.DC, 0, 0, SRCCOPY)

	// 2. breathing radial glow
	pSetStretchBltMode.Call(s.DC, HALFTONE)
	pulse := 0.5 + 0.5*math.Sin(ov.phase)
	ov.fillGlow(0.24 + 0.22*pulse)
	gdiFlush()
	gw := int(float64(w) * 0.98)
	gh := int(float64(h) * 0.88)
	gx := (w - gw) / 2
	gy := int(float64(h)*0.42) - gh/2
	bf := uint32(0) | 0<<8 | 255<<16 | 1<<24
	pAlphaBlendGdi.Call(s.DC, uintptr(gx), uintptr(gy), uintptr(gw), uintptr(gh), ov.glow.DC, 0, 0, glowW, glowH, uintptr(bf))

	// 3. scrolling hazard stripes top & bottom
	sh := int(math.Round(42 * k))
	if sh < 20 {
		sh = 20
	}
	if sh > h/6 {
		sh = h / 6
	}
	t := now.Sub(ov.t0).Seconds()
	ph := -t * 90.0
	sw := 26.0 * k
	if sw < 10 {
		sw = 10
	}
	s.HStripes(0, 0, w, sh, sw, ph, 0xFFFFD60A, 0xFF17110A)
	s.HStripes(0, h-sh, w, sh, sw, ph, 0xFFFFD60A, 0xFF17110A)
	line := int(math.Max(1, math.Round(2*k)))
	s.Fill(0, sh, w, line, 0x88000000)
	s.Fill(0, h-sh-line, w, line, 0x88000000)

	// 4. breathing border
	bt := 0.5 + 0.5*math.Sin(ov.phase+0.9)
	bc := lerpColor(0xFFFF3B30, 0xFFFFD60A, bt)
	bw := int(math.Max(3, math.Round(4*k)))
	s.Fill(0, 0, w, bw, bc)
	s.Fill(0, h-bw, w, bw, bc)
	s.Fill(0, 0, bw, h, bc)
	s.Fill(w-bw, 0, bw, h, bc)

	// 5. content
	s.EnsureOpaque(0, 0, w, h)
	g := NewGC(s)
	defer g.Close()
	cx := w / 2
	fTitle := int(math.Round(52 * k))
	if !ov.primary {
		fTitle = int(math.Round(38 * k))
	}
	fSub := int(math.Round(16.5 * k))
	if !ov.primary {
		fSub = int(math.Round(13 * k))
	}
	fTimer := int(math.Round(26 * k))
	if !ov.primary {
		fTimer = int(math.Round(19 * k))
	}
	fEvid := int(math.Round(12.5 * k))
	if !ov.primary {
		fEvid = int(math.Round(10 * k))
	}
	fFoot := int(math.Max(9, math.Round(11.5*k)))
	fBtn1 := int(math.Round(20 * k))
	fBtn2 := int(math.Round(15.5 * k))

	titleTxt := "本机正在被远程控制"
	subTxt := "检测到 UU远程 正在由外部设备操控这台电脑"
	if !ov.primary {
		subTxt = "请查看主屏幕上的提醒"
	}
	timerTxt := "已持续 " + fmtDuration(int(a.alertElapsed(now).Seconds()))
	evidTxt := ""
	if ov.demo {
		evidTxt = "演示模式 · 真实被控时这里会显示检测到的信号"
	} else if st := a.alert.status; st != "" {
		evidTxt = st
	} else {
		evidTxt = fmt.Sprintf("检测信号：%s · 评分 %.1f", a.mon.Detail.evidence(a.mon.Sig), a.mon.Score)
	}
	footTxt := ""
	if ov.primary {
		var parts []string
		if ov.focus {
			parts = append(parts, "点击「我知道了」或按 Esc 收起")
		} else {
			parts = append(parts, "按 Ctrl+Alt+G 收起（未接管鼠标键盘，可继续当前操作）")
		}
		if !ov.demo && a.cfg.ReAlert {
			parts = append(parts, fmt.Sprintf("若仍被控每 %d 秒再次提醒", a.cfg.ReAlertIntervalSec))
		}
		if !a.alert.Deadline.IsZero() {
			rem := int(a.alert.Deadline.Sub(now).Seconds() + 0.999)
			if rem < 0 {
				rem = 0
			}
			parts = append(parts, fmt.Sprintf("将在 %d 秒后自动收起", rem))
		}
		footTxt = strings.Join(parts, " · ")
	} else {
		footTxt = "提醒覆盖所有屏幕 · 远程端同样可见此画面"
	}

	_, hTitle := g.Measure(titleTxt, fTitle, 700, faceUI)
	_, hSub := g.Measure(subTxt, fSub, 500, faceUI)
	_, hTimer := g.Measure(timerTxt, fTimer, 700, faceMono)
	_, hEvid := g.Measure(evidTxt, fEvid, 400, faceUI)
	_, hFoot := g.Measure(footTxt, fFoot, 400, faceUI)

	iconS := 104.0 * k
	if !ov.primary {
		iconS = 86.0 * k
	}
	btnH := int(math.Round(62 * k))
	btnW1 := int(math.Round(292 * k))
	btnW2 := int(math.Round(248 * k))
	btnGap := int(math.Round(18 * k))
	gapA := int(math.Round(20 * k))
	gapB := int(math.Round(10 * k))
	gapC := int(math.Round(20 * k))
	gapD := int(math.Round(14 * k))
	gapE := int(math.Round(34 * k))
	gapF := int(math.Round(26 * k))

	total := int(iconS) + gapA + hTitle + gapB + hSub + gapC + hTimer + gapD + hEvid + gapF + hFoot
	if ov.primary {
		total += gapE + btnH
	}
	y := (h - total) / 2
	minY := sh + int(math.Round(24*k))
	if y < minY {
		y = minY
	}

	drawWarnTriangle(s, float64(cx), float64(y), iconS, 0xFFFFD60A, 0xFF2A080B, true)
	y += int(iconS) + gapA

	g.TextC(cx, y+hTitle/2+int(math.Round(3*k)), titleTxt, 0x90000000, fTitle, 700, faceUI)
	g.TextC(cx, y+hTitle/2, titleTxt, 0xFFFFFFFF, fTitle, 700, faceUI)
	y += hTitle + gapB

	g.TextC(cx, y+hSub/2, subTxt, 0xFFFFE7A3, fSub, 500, faceUI)
	y += hSub + gapC

	g.TextC(cx, y+hTimer/2+int(math.Round(2*k)), timerTxt, 0x80000000, fTimer, 700, faceMono)
	g.TextC(cx, y+hTimer/2, timerTxt, 0xFFFFD60A, fTimer, 700, faceMono)
	y += hTimer + gapD

	g.TextC(cx, y+hEvid/2, evidTxt, 0xFFE8D3D3, fEvid, 400, faceUI)
	y += hEvid

	ov.btnDisc = rect{}
	ov.btnDismiss = rect{}
	if ov.primary {
		y += gapE
		totalW := btnW1 + btnGap + btnW2
		bx := cx - totalW/2
		ov.btnDisc = rect{int32(bx), int32(y), int32(bx + btnW1), int32(y + btnH)}
		ov.btnDismiss = rect{int32(bx + btnW1 + btnGap), int32(y), int32(bx + btnW1 + btnGap + btnW2), int32(y + btnH)}
		r := 14.0 * k

		c1 := uint32(0xFFD51F2B)
		if ov.hoverBtn == 1 {
			c1 = 0xFFEE3844
		}
		if ov.downBtn == 1 {
			c1 = 0xFFB01822
		}
		s.RoundRect(float64(ov.btnDisc.Left), float64(ov.btnDisc.Top), float64(btnW1), float64(btnH), r, c1)
		s.StrokeRoundRect(float64(ov.btnDisc.Left), float64(ov.btnDisc.Top), float64(btnW1), float64(btnH), r, math.Max(1.5, 1.5*k), 0x55FFFFFF)
		g.TextC((int(ov.btnDisc.Left)+int(ov.btnDisc.Right))/2, (int(ov.btnDisc.Top)+int(ov.btnDisc.Bottom))/2, "立即断开远控", 0xFFFFFFFF, fBtn1, 700, faceUI)

		c2 := uint32(0x38FFFFFF)
		if ov.hoverBtn == 2 {
			c2 = 0x55FFFFFF
		}
		if ov.downBtn == 2 {
			c2 = 0x22FFFFFF
		}
		s.RoundRect(float64(ov.btnDismiss.Left), float64(ov.btnDismiss.Top), float64(btnW2), float64(btnH), r, c2)
		s.StrokeRoundRect(float64(ov.btnDismiss.Left), float64(ov.btnDismiss.Top), float64(btnW2), float64(btnH), r, math.Max(1.5, 2*k), 0x88FFFFFF)
		g.TextC((int(ov.btnDismiss.Left)+int(ov.btnDismiss.Right))/2, (int(ov.btnDismiss.Top)+int(ov.btnDismiss.Bottom))/2, "我知道了，继续", 0xFFFFFFFF, fBtn2, 600, faceUI)
		y += btnH
	}
	y += gapF
	g.TextC(cx, y+hFoot/2, footTxt, 0xCCFFFFFF, fFoot, 400, faceUI)
}

func fullWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		cs := (*createStructW)(unsafe.Pointer(lp))
		ov := (*FullOverlay)(unsafe.Pointer(cs.lpCreateParams))
		if ov != nil {
			setWinLong(hwnd, GWLP_USERDATA, uintptr(unsafe.Pointer(ov)))
			ov.hwnd = hwnd
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		ov := fullOf(hwnd)
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if ov != nil {
			ov.render(time.Now())
			pBitBlt.Call(hdc, 0, 0, uintptr(ov.w), uintptr(ov.h), ov.surf.DC, 0, 0, SRCCOPY)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_TIMER:
		ov := fullOf(hwnd)
		if ov != nil {
			ov.phase += 0.0864
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case WM_MOUSEMOVE:
		ov := fullOf(hwnd)
		if ov != nil {
			x, y := signedLo(lp), signedHi(lp)
			hb := ov.hitTest(x, y)
			if hb != ov.hoverBtn {
				ov.hoverBtn = hb
				pInvalidateRect.Call(hwnd, 0, 0)
			}
			if !ov.mouseTracking {
				ov.mouseTracking = true
				tme := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: 2, hwndTrack: hwnd}
				pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
			}
		}
		return 0
	case WM_MOUSELEAVE:
		ov := fullOf(hwnd)
		if ov != nil {
			ov.mouseTracking = false
			if ov.hoverBtn != 0 {
				ov.hoverBtn = 0
				pInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case WM_LBUTTONDOWN:
		ov := fullOf(hwnd)
		if ov != nil {
			x, y := signedLo(lp), signedHi(lp)
			ov.downBtn = ov.hitTest(x, y)
			if ov.downBtn != 0 {
				pInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case WM_LBUTTONUP:
		ov := fullOf(hwnd)
		if ov != nil {
			x, y := signedLo(lp), signedHi(lp)
			d := ov.downBtn
			ov.downBtn = 0
			if d != 0 && ov.hitTest(x, y) == d {
				app := ov.app
				if d == 1 {
					app.disconnectRemote()
				} else if d == 2 {
					app.dismissAlert(false)
				}
				return 0
			}
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		ov := fullOf(hwnd)
		if ov != nil && ov.hoverBtn != 0 {
			pSetCursor.Call(gCursorHand)
			return 1
		}
		return defWindowProc(hwnd, msg, wp, lp)
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			if ov := fullOf(hwnd); ov != nil {
				ov.app.dismissAlert(false)
			}
			return 0
		}
		return 0
	case WM_CLOSE:
		if ov := fullOf(hwnd); ov != nil {
			ov.app.dismissAlert(false)
		}
		return 0
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var fullWndProcPtr = syscall.NewCallback(fullWndProc)
