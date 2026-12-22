package main

import (
	"fmt"
	"math"
	"syscall"
	"time"
	"unsafe"
)

// CornerDots shows tiny blinking red dots in the four corners of each screen
// while the PC is being controlled, so the user always knows the remote
// session is still active after a full / edge alert is dismissed or times out.
// Every dot is its own small per-pixel-alpha layered window that is
// click-through, never takes focus and sits above normal windows.

type CornerDot struct {
	app    *App
	hwnd   uintptr
	surf   *Surface
	box    int
	dx, dy int32
	d      float64 // physical dot diameter in px
	dbgCount int
}

type CornerDots struct {
	app     *App
	wins    []*CornerDot
	visible bool
	sig     string
	phase   float64
}

func (w *CornerDot) render(phase float64) {
	s := w.surf
	if s == nil {
		return
	}
	clear(s.Bits)
	box := w.box
	c := float64(box) / 2
	R := w.d / 2
	pulse := 0.5 + 0.5*math.Sin(phase)
	bright := 0.26 + 0.74*math.Pow(pulse, 0.65) // blinking 0.26 .. 1.0
	glowR := c - 0.6
	inner := R * 0.55
	b := s.Bits
	for py := 0; py < box; py++ {
		dy := float64(py) + 0.5 - c
		for px := 0; px < box; px++ {
			dx := float64(px) + 0.5 - c
			r := math.Hypot(dx, dy)
			if r > glowR {
				continue
			}
			covDot := clampF(R-r+0.5, 0, 1)
			aDot := covDot * bright
			var aGlow float64
			if r <= inner {
				aGlow = 0.40 * bright
			} else {
				t := (r - inner) / (glowR - inner)
				if t > 1 {
					t = 1
				}
				aGlow = 0.40 * bright * math.Pow(1-t, 2.3)
			}
			aOut := aDot + aGlow*(1-aDot)
			if aOut <= 0 {
				continue
			}
			// premultiplied: dot #FF3C36 over glow #FF2824
			rC := 255*aDot + 255*aGlow*(1-aDot)
			gC := 60*aDot + 42*aGlow*(1-aDot)
			bC := 54*aDot + 36*aGlow*(1-aDot)
			i := (py*s.W + px) * 4
			if bC > 255 {
				bC = 255
			}
			if gC > 255 {
				gC = 255
			}
			if rC > 255 {
				rC = 255
			}
			b[i] = byte(bC + 0.5)
			b[i+1] = byte(gC + 0.5)
			b[i+2] = byte(rC + 0.5)
			b[i+3] = byte(math.Min(255, aOut*255+0.5))
		}
	}
}

func (w *CornerDot) updateLayered() {
	if w.hwnd == 0 || w.surf == nil {
		return
	}
	screenDC, _, _ := pGetDC.Call(0)
	ptSrc := point{0, 0}
	sz := size{int32(w.box), int32(w.box)}
	ptDst := point{w.dx, w.dy}
	bf := blendFunction{BlendOp: AC_SRC_OVER, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: AC_SRC_ALPHA}
	r, _, e := pUpdateLayeredWindow.Call(w.hwnd, screenDC, uintptr(unsafe.Pointer(&ptDst)), uintptr(unsafe.Pointer(&sz)), w.surf.DC, uintptr(unsafe.Pointer(&ptSrc)), 0, uintptr(unsafe.Pointer(&bf)), ULW_ALPHA)
	if r == 0 {
		if w.dbgCount < 3 {
			w.dbgCount++
			logf("corner-ulw-failed hwnd=%v err=%v pos=%d,%d box=%d", w.hwnd, e, w.dx, w.dy, w.box)
		}
	}
	pReleaseDC.Call(0, screenDC)
}

func (m *CornerDots) destroyWins() {
	for _, w := range m.wins {
		if w.hwnd != 0 {
			pDestroyWindow.Call(w.hwnd)
			w.hwnd = 0
		}
		if w.surf != nil {
			w.surf.Free()
			w.surf = nil
		}
	}
	m.wins = nil
	m.visible = false
}

func (m *CornerDots) rebuild(mons []MonitorInfo) {
	m.destroyWins()
	m.sig = m.app.cornerSig(mons)
	sizeCfg := m.app.cfg.CornerSize
	box := 0
	for _, mon := range mons {
		k := float64(mon.DPI) / 96.0
		if mon.DPI <= 0 {
			k = 1
		}
		d := float64(sizeCfg) * k
		if d < 8 {
			d = 8
		}
		box = int(math.Ceil(d*2.2)) + 2
		margin := int(math.Round(10 * k))
		pos := [4][2]int32{
			{mon.Rc.Left + int32(margin), mon.Rc.Top + int32(margin)},
			{mon.Rc.Right - int32(margin) - int32(box), mon.Rc.Top + int32(margin)},
			{mon.Rc.Left + int32(margin), mon.Rc.Bottom - int32(margin) - int32(box)},
			{mon.Rc.Right - int32(margin) - int32(box), mon.Rc.Bottom - int32(margin) - int32(box)},
		}
		for c := 0; c < 4; c++ {
			if m.app.cfg.CornerMask&(1<<uint(c)) == 0 {
				continue
			}
			w := &CornerDot{app: m.app, box: box, dx: pos[c][0], dy: pos[c][1], d: d}
			w.surf = NewSurface(box, box)
			if w.surf == nil {
				continue
			}
			clear(w.surf.Bits)
			ex := uint32(WS_EX_LAYERED | WS_EX_TOPMOST | WS_EX_TOOLWINDOW | WS_EX_NOACTIVATE | WS_EX_TRANSPARENT)
			hwnd := createWindowEx(ex, classNameCorner, "UURemoteGuardCorner", WS_POPUP, w.dx, w.dy, int32(box), int32(box), 0, 0, uintptr(unsafe.Pointer(w)))
			if hwnd == 0 {
				le, _, _ := pGetLastError.Call()
				logf("corner-create-failed corner=%d at %d,%d box=%d err=%d", c, w.dx, w.dy, box, le)
				w.surf.Free()
				continue
			}
			w.hwnd = hwnd
			m.wins = append(m.wins, w)
		}
	}
	m.phase = 0
	m.tick()
	for _, w := range m.wins {
		// layered windows created without WS_VISIBLE need an explicit (non-activating) show
		pShowWindow.Call(w.hwnd, SW_SHOWNOACTIVATE)
	}
	if len(m.wins) > 0 {
		m.visible = true
	}
	logf("corner-rebuild mons=%d wins=%d box=%d mask=%d sig=%s", len(mons), len(m.wins), box, m.app.cfg.CornerMask, m.sig)
}

func (m *CornerDots) tick() {
	if len(m.wins) == 0 {
		return
	}
	m.phase += 0.255 // ~1.1 s blink period at 45 ms tick
	if m.phase > 2*math.Pi*1024 {
		m.phase = math.Mod(m.phase, 2*math.Pi)
	}
	for _, w := range m.wins {
		w.render(m.phase)
		w.updateLayered()
	}
}

func (m *CornerDots) setVisible(v bool) {
	if m == nil || m.visible == v {
		return
	}
	for _, w := range m.wins {
		if w.hwnd == 0 {
			continue
		}
		if v {
			pShowWindow.Call(w.hwnd, SW_SHOWNOACTIVATE)
		} else {
			pShowWindow.Call(w.hwnd, SW_HIDE)
		}
	}
	m.visible = v
}

func (a *App) cornerMonitors() []MonitorInfo {
	mons := getMonitors()
	if a.cfg.AllMonitors {
		return mons
	}
	for _, m := range mons {
		if m.Primary {
			return []MonitorInfo{m}
		}
	}
	return mons[:1]
}

func (a *App) cornerSig(mons []MonitorInfo) string {
	sig := fmt.Sprintf("%d|%d|%v|%d", a.cfg.CornerSize, a.cfg.CornerMask, a.cfg.AllMonitors, len(mons))
	for _, m := range mons {
		sig += fmt.Sprintf("|%d,%d,%d,%d,%d", m.Rc.Left, m.Rc.Top, m.Rc.Right, m.Rc.Bottom, m.DPI)
	}
	return sig
}

// cornerVisible decides whether the persistent corner dots should be on screen.
func (a *App) cornerVisible(now time.Time) bool {
	ar := &a.alert
	if ar.Active {
		if ar.Demo && ar.Mode == "corner" {
			return true
		}
		if ar.Mode == "full" || ar.Mode == "edge" {
			return false // the big alert covers the screen; dots appear after it is dismissed
		}
	}
	if a.mon.Paused {
		return false
	}
	return a.mon.Controlled && a.cfg.CornerDots
}

// syncCornerDots keeps the corner-dot windows in sync with state & settings.
func (a *App) syncCornerDots(now time.Time) {
	vis := a.cornerVisible(now)
	if !vis {
		if a.dots != nil {
			a.dots.setVisible(false)
		}
		return
	}
	if a.dots == nil {
		a.dots = &CornerDots{app: a}
	}
	mons := a.cornerMonitors()
	if len(a.dots.wins) == 0 || a.dots.sig != a.cornerSig(mons) {
		a.dots.rebuild(mons)
		return
	}
	a.dots.setVisible(true)
}

func cornerWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		cs := (*createStructW)(unsafe.Pointer(lp))
		w := (*CornerDot)(unsafe.Pointer(cs.lpCreateParams))
		if w != nil {
			setWinLong(hwnd, GWLP_USERDATA, uintptr(unsafe.Pointer(w)))
			w.hwnd = hwnd
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps paintStruct
		pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0020: // WM_SETCURSOR
		return 1
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var cornerWndProcPtr = syscall.NewCallback(cornerWndProc)
