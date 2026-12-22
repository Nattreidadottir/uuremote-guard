package main

import (
	"fmt"
	"math"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/art"
	"uurguard/internal/version"
)

const (
	uiW   = 960.0
	uiH   = 664.0
	page1MaxScroll = 210.0
	sideW = 200.0
	contX = 226.0
	contW = 708.0
)

// Hit is a clickable region registered while rendering the main window.
type Hit struct {
	ID string
	Rc rect
}

// UI wraps a surface with logical-coordinate drawing helpers (logical px @96dpi).
type UI struct {
	a         *App
	s         *Surface
	g         *GC
	S         float64
	scroll    float64 // drawing offset in layer-local logical px
	hitScroll float64 // viewport scroll applied when registering hit regions (client coords)
	noHit     bool    // drawing into a pure-preview layer: do not register hit areas
}

func (u *UI) px(v float64) int { return int(math.Round(v * u.S)) }
func (u *UI) py(v float64) int { return int(math.Round((v - u.scroll) * u.S)) }
func (u *UI) fontPx(sz float64) int {
	p := int(math.Round(sz * u.S))
	if p < 1 {
		p = 1
	}
	return p
}

func (u *UI) fill(x, y, w, h float64, c uint32) {
	x0, y0 := u.px(x), u.py(y)
	x1, y1 := u.px(x+w), u.py(y+h)
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	u.s.Fill(x0, y0, x1-x0, y1-y0, c)
}

func (u *UI) rr(x, y, w, h, r float64, c uint32) {
	u.s.RoundRect(x*u.S, (y-u.scroll)*u.S, w*u.S, h*u.S, r*u.S, c)
}

func (u *UI) rrStroke(x, y, w, h, r, lw float64, c uint32) {
	u.s.StrokeRoundRect(x*u.S, (y-u.scroll)*u.S, w*u.S, h*u.S, r*u.S, lw*u.S, c)
}

func (u *UI) circle(cx, cy, r float64, c uint32) {
	u.s.Circle(cx*u.S, (cy-u.scroll)*u.S, r*u.S, c)
}

func (u *UI) measure(str string, sz float64, weight int, face string) (int, int) {
	return u.g.Measure(str, u.fontPx(sz), weight, face)
}

func (u *UI) textL(x, cy float64, str string, c uint32, sz float64, weight int, face string) int {
	w, h := u.measure(str, sz, weight, face)
	u.g.TextA(u.px(x), u.py(cy)-h/2, str, c, u.fontPx(sz), weight, face)
	return w
}

func (u *UI) textC(cx, cy float64, str string, c uint32, sz float64, weight int, face string) {
	w, h := u.measure(str, sz, weight, face)
	u.g.TextA(u.px(cx)-w/2, u.py(cy)-h/2, str, c, u.fontPx(sz), weight, face)
}

func (u *UI) textR(xr, cy float64, str string, c uint32, sz float64, weight int, face string) int {
	w, h := u.measure(str, sz, weight, face)
	u.g.TextA(u.px(xr)-w, u.py(cy)-h/2, str, c, u.fontPx(sz), weight, face)
	return w
}

func (u *UI) ellipsis(x, cy, w float64, str string, c uint32, sz float64, weight int, face string) {
	if str == "" {
		return
	}
	_, h := u.measure(str, sz, weight, face)
	u.g.TextEllipsis(u.px(x), u.py(cy)-h/2, u.px(w), str, c, u.fontPx(sz), weight, face)
}

// addHit registers a clickable area given in content logical coordinates.
// hitScroll converts content visuals into on-screen client coordinates.
func (u *UI) addHit(id string, x, y, w, h float64) {
	if u.noHit {
		return
	}
	u.a.addHit(id, x, y-u.hitScroll, w, h, u.S)
}

func (a *App) addHit(id string, x, y, w, h float64, S float64) {
	r := rect{int32(math.Round(x * S)), int32(math.Round(y * S)), int32(math.Round((x + w) * S)), int32(math.Round((y + h) * S))}
	a.hits = append(a.hits, Hit{ID: id, Rc: r})
}

func (a *App) hitAt(x, y int32) (string, bool) {
	for i := len(a.hits) - 1; i >= 0; i-- {
		if a.hits[i].Rc.contains(x, y) {
			return a.hits[i].ID, true
		}
	}
	return "", false
}

func (u *UI) card(x, y, w, h float64) {
	u.rr(x, y, w, h, 14, colCard)
	u.rrStroke(x, y, w, h, 14, 1, colBorder)
}

// button styles: 0 secondary, 1 primary red, 3 soft danger
func (u *UI) button(id string, x, y, w, h float64, label string, style int, enabled bool) {
	hover := u.a.hoverID == id && enabled
	down := u.a.downID == id && enabled
	var bg, fg, border uint32
	switch style {
	case 1:
		bg = 0xFFD51F2B
		if hover {
			bg = 0xFFE83844
		}
		if down {
			bg = 0xFFB01822
		}
		fg = 0xFFFFFFFF
	case 3:
		bg = 0xFF3A1D22
		if hover {
			bg = 0xFF4A2429
		}
		if down {
			bg = 0xFF2C1519
		}
		fg = 0xFFFF7478
		border = 0xFF6B2B31
	default:
		bg = 0xFF262A33
		if hover {
			bg = 0xFF30353F
		}
		if down {
			bg = 0xFF1F232B
		}
		fg = colText
		border = 0xFF343946
	}
	if !enabled {
		bg = 0xFF1F2229
		fg = colTextFaint
		border = 0xFF262A33
	}
	u.rr(x, y, w, h, 9, bg)
	if border != 0 {
		u.rrStroke(x, y, w, h, 9, 1, border)
	}
	u.textC(x+w/2, y+h/2, label, fg, 12.5, 600, faceUI)
	if enabled {
		u.addHit(id, x, y, w, h+2)
	}
}

func (u *UI) toggle(id string, xRight, cy float64, on, enabled bool) {
	const tw, th = 44.0, 24.0
	x := xRight - tw
	y := cy - th/2
	hover := u.a.hoverID == id && enabled
	bg := uint32(0xFF3A3F4B)
	if on {
		bg = colRed
	}
	if hover && enabled {
		if on {
			bg = 0xFFFF5A5F
		} else {
			bg = 0xFF474D5B
		}
	}
	if !enabled {
		bg = 0xFF2A2E38
	}
	u.rr(x, y, tw, th, th/2, bg)
	kx := x + 12
	if on {
		kx = x + tw - 12
	}
	u.circle(kx, cy, 9, 0xFFFFFFFF)
	if enabled {
		u.addHit(id, x-4, y-6, tw+8, th+12)
	}
}

func (u *UI) slider(id string, x, cy, w float64, val, lo, hi float64, enabled bool) {
	trackH := 5.0
	u.rr(x, cy-trackH/2, w, trackH, trackH/2, 0xFF2E333E)
	f := (val - lo) / (hi - lo)
	f = clampF(f, 0, 1)
	uid := uint32(colRed)
	if !enabled {
		uid = 0xFF555B66
	}
	if f > 0.0001 {
		fw := math.Max(trackH, w*f)
		u.rr(x, cy-trackH/2, fw, trackH, trackH/2, uid)
	}
	tx := x + w*f
	u.circle(tx, cy, 8.5, 0xFFFFFFFF)
	if enabled {
		u.circle(tx, cy, 4.5, colRed)
	} else {
		u.circle(tx, cy, 4.5, 0xFF6B7280)
	}
	py := cy - u.scroll
	pr := rect{int32(math.Round(x * u.S)), int32(math.Round((py - 16) * u.S)), int32(math.Round((x + w) * u.S)), int32(math.Round((py + 16) * u.S))}
	switch id {
	case "edgeWidth":
		u.a.trackEdge = pr
	case "volume":
		u.a.trackVol = pr
	case "cornerSize":
		u.a.trackCorner = pr
	}
	if enabled {
		u.addHit(id, x-8, cy-16, w+16, 32)
	}
}

func (u *UI) sqBtn(id string, x, cy float64, label string, enabled bool) {
	const sz = 28.0
	hover := u.a.hoverID == id && enabled
	bg := uint32(0xFF262A33)
	fg := uint32(colText)
	if hover {
		bg = 0xFF323743
	}
	if !enabled {
		bg = 0xFF1F2229
		fg = colTextFaint
	}
	u.rr(x, cy-sz/2, sz, sz, 8, bg)
	u.textC(x+sz/2, cy, label, fg, 15, 600, faceUI)
	if enabled {
		u.addHit(id, x, cy-sz/2, sz, sz+2)
	}
}

func drawNavIcon(u *UI, idx int, cx, cy float64, col, bg uint32) {
	s := u.s
	sc := u.S
	switch idx {
	case 0: // grid
		for gy := -7.0; gy <= 1.0; gy += 8 {
			for gx := -7.0; gx <= 1.0; gx += 8 {
				s.RoundRect((cx+gx)*sc, (cy+gy)*sc, 6*sc, 6*sc, 1.8*sc, col)
			}
		}
	case 1: // monitor
		s.RoundRect((cx-7)*sc, (cy-6)*sc, 14*sc, 9.5*sc, 2*sc, col)
		s.Fill(u.px(cx-3), u.px(cy+3.5), u.px(6)-u.px(0), u.px(1.2)-u.px(0), col)
		s.Fill(u.px(cx-4.5), u.px(cy+5), u.px(9)-u.px(0), u.px(1.6)-u.px(0), col)
	case 2: // volume bars
		s.RoundRect((cx-7)*sc, (cy-3)*sc, 3*sc, 6*sc, 1.2*sc, col)
		s.RoundRect((cx-1.5)*sc, (cy-8)*sc, 3*sc, 16*sc, 1.2*sc, col)
		s.RoundRect((cx+4)*sc, (cy-1)*sc, 3*sc, 7*sc, 1.2*sc, col)
	case 3: // gear-ish donut
		s.Circle((cx)*sc, (cy)*sc, 7*sc, col)
		s.Circle((cx)*sc, (cy)*sc, 3.2*sc, bg)
	case 4: // list lines
		for i, wl := range []float64{14, 14, 9} {
			s.RoundRect((cx-7)*sc, (cy-6+float64(i)*5)*sc, wl*sc, 2*sc, 1*sc, col)
		}
	case 5: // info ring
		s.Circle((cx)*sc, (cy)*sc, 7*sc, col)
		s.Circle((cx)*sc, (cy)*sc, 5.2*sc, bg)
		s.Circle((cx)*sc, (cy-3)*sc, 1.1*sc, col)
		s.RoundRect((cx-1.1)*sc, (cy-1)*sc, 2.2*sc, 5.5*sc, 1*sc, col)
	}
}

func (a *App) pageHeader(u *UI, title, sub string) {
	u.textL(contX, 42, title, colText, 22, 700, faceUI)
	u.textL(contX, 67, sub, colTextDim, 11.5, 400, faceUI)
}

func (a *App) ellipsisAt(u *UI, x, cy, w float64, s string) {
	u.ellipsis(x, cy, w, s, colTextDim, 10.5, 400, faceUI)
}

// trimExe strips the .exe suffix for display.
func trimExe(s string) string {
	return strings.TrimSuffix(s, ".exe")
}

func (a *App) renderMain() {
	s := a.mainSurf
	if s == nil {
		return
	}
	S := float64(a.dpi) / 96.0
	a.hits = a.hits[:0]
	u := &UI{a: a, s: s, g: NewGC(s), S: S}
	defer u.g.Close()
	s.Clear(colBg)

	// ---- sidebar ----
	u.fill(0, 0, sideW, uiH, colSide)
	u.fill(sideW, 0, 1/S, uiH, 0xFF1D2027)
	blendSurface(s, a.imgLogo, u.px(20), u.px(22), u.px(34), u.px(34))
	u.textL(62, 36, "被控守卫", colText, 17, 700, faceUI)
	u.textL(62, 55, version.AppNameEn+" "+version.Version, colTextFaint, 9.5, 500, faceUI)

	u.textL(24, 96, "控制台", colTextFaint, 10, 500, faceUI)
	navNames := []string{"总览", "提醒", "声音", "常规", "历史记录", "关于"}
	for i, name := range navNames {
		iy := 116 + float64(i)*38
		id := fmt.Sprintf("nav:%d", i)
		sel := a.page == i
		hover := a.hoverID == id
		nbg := uint32(colSide)
		if sel {
			nbg = 0xFF232732
			u.rr(10, iy, sideW-20, 34, 9, nbg)
			u.rr(0, iy+8, 3, 18, 1.5, colRed)
		} else if hover {
			nbg = 0xFF1A1D24
			u.rr(10, iy, sideW-20, 34, 9, nbg)
		}
		col := uint32(colTextDim)
		if sel || hover {
			col = colText
		}
		icCol := uint32(colTextFaint)
		if sel {
			icCol = colRedBright
		}
		drawNavIcon(u, i, 30, iy+17, icCol, nbg)
		wt := 500
		if sel {
			wt = 700
		}
		u.textL(48, iy+17, name, col, 12.5, wt, faceUI)
		a.addHit(id, 10, iy, sideW-20, 34, S)
	}

	// sidebar bottom status
	stTxt := "守护中"
	stCol := uint32(colGreen)
	switch {
	case a.mon.Paused:
		stTxt = "守护已暂停"
		stCol = colYellow
	case a.mon.Controlled:
		stTxt = "本机被控中"
		stCol = colRedBright
	case a.mon.Controlling:
		stTxt = "正在控制其他设备"
		stCol = colBlue
	}
	u.circle(28, uiH-46, 4.5, stCol)
	u.textL(40, uiH-46, stTxt, colTextDim, 11, 500, faceUI)
	u.textL(24, uiH-22, "全局热键 Ctrl+Alt+G", colTextFaint, 9.5, 400, faceUI)

	switch a.page {
	case 0:
		a.pageOverview(u)
	case 1:
		a.renderScrollPage(u, S)
	case 2:
		a.pageSound(u)
	case 3:
		a.pageGeneral(u)
	case 4:
		a.pageHistory(u)
	case 5:
		a.pageAbout(u)
	}

	// toast note
	if a.note != "" && time.Now().Before(a.noteUntil) {
		tw, _ := u.measure(a.note, 11.5, 500, faceUI)
		nw := float64(tw)/S + 44
		if nw > 620 {
			nw = 620
		}
		nx := sideW + (uiW-sideW-nw)/2
		ny := uiH - 48
		u.rr(nx, ny, nw, 32, 10, 0xF22B303B)
		u.rrStroke(nx, ny, nw, 32, 10, 1, 0xFF3E4554)
		if float64(tw)/S > nw-36 {
			u.ellipsis(nx+18, ny+16, nw-36, a.note, colText, 11.5, 500, faceUI)
		} else {
			u.textC(nx+nw/2, ny+16, a.note, colText, 11.5, 500, faceUI)
		}
	}
}

// ---------------------------------------------------------------------------
// Pages
// ---------------------------------------------------------------------------

// renderScrollPage draws the tall "提醒" settings page into an offscreen layer
// (content y coordinates), then blits the visible window according to scrollMain.
func (a *App) renderScrollPage(u *UI, S float64) {
	a.pageHeader(u, "提醒", "提醒样式、各自时长、角落红点与鼠标焦点")
	s := u.s
	lh := int(math.Round((uiH + page1MaxScroll) * S))
	if a.layerSurf == nil || a.layerSurf.W != s.W || a.layerSurf.H != lh {
		if a.layerSurf != nil {
			a.layerSurf.Free()
		}
		a.layerSurf = NewSurface(s.W, lh)
	}
	if a.layerSurf == nil {
		return
	}
	a.layerSurf.Clear(colBg)
	// draw the layer at content coordinates (scroll 0); the viewport crop below
	// applies scrollMain once, and hit regions use the same viewport offset.
	lu := &UI{a: a, s: a.layerSurf, g: NewGC(a.layerSurf), S: S, hitScroll: float64(a.scrollMain)}
	a.pageAlertContent(lu)
	lu.g.Close()
	top := int(math.Round(80 * S))
	sp := int(math.Round(float64(a.scrollMain) * S))
	x0 := int(math.Round(contX * S))
	if top < 0 {
		top = 0
	}
	if x0 < 0 {
		x0 = 0
	}
	if top < s.H && x0 < s.W {
		// only blit the content column so sidebar and its navigation stay intact
		pBitBlt.Call(s.DC, uintptr(x0), uintptr(top), uintptr(s.W-x0), uintptr(s.H-top), a.layerSurf.DC, uintptr(x0), uintptr(top+sp), SRCCOPY)
	}
	// slim scroll indicator
	tx := contX + contW + 12.0
	ty := 92.0
	th := 540.0
	u.rr(tx, ty, 4, th, 2, 0xFF20242C)
	thumbH := math.Max(36, th*th/(th+float64(page1MaxScroll)))
	thumbY := ty + (th-thumbH)*float64(a.scrollMain)/float64(page1MaxScroll)
	u.rr(tx, thumbY, 4, thumbH, 2, 0xFF4A5160)
}

func (a *App) pageOverview(u *UI) {
	a.pageHeader(u, "总览", "实时守护状态与检测信号")
	x, w := contX, contW
	S := u.S

	// --- status card
	y := 92.0
	h := 168.0
	u.card(x, y, w, h)
	badge := a.imgBadgeIdle
	if a.mon.Paused {
		badge = a.imgBadgeIdle
	} else if a.mon.Controlled {
		badge = a.imgBadgeAlert
	} else if a.mon.Controlling {
		badge = a.imgBadgeWatch
	}
	blendSurface(u.s, badge, u.px(x+26), u.px(y+22), u.px(54), u.px(54))

	tx := x + 94
	title := "守护中 · 未被远程控制"
	tcol := uint32(colText)
	if a.mon.Paused {
		title = "守护已暂停"
		tcol = colYellow
	} else if a.mon.Controlled {
		title = "本机正在被远程控制"
		tcol = colRedBright
	} else if a.mon.Controlling {
		title = "正在控制其他设备"
		tcol = colBlue
	} else if a.alert.Active && a.alert.Demo {
		title = "正在演示提醒效果"
	}
	u.textL(tx, y+40, title, tcol, 21, 700, faceUI)

	sig := a.mon.Sig
	procTxt := "未检测到 UU远程 被控进程（GameViewerServer.exe / UURemoteServer.exe）"
	if sig.ServerFound {
		procTxt = fmt.Sprintf("正在监测 %s#%d · 已守护 %s", trimExe(sig.ServerName), sig.ServerPID, fmtDuration(int(time.Since(a.startedAt).Seconds())))
	}
	sub := ""
	switch {
	case a.mon.Paused:
		sub = "暂停期间不弹提醒、不记历史 · " + procTxt
	case a.mon.Controlled:
		el := int(time.Since(a.mon.Since).Seconds())
		if el < 0 {
			el = 0
		}
		sub = fmt.Sprintf("已持续 %s · 实时评分 %.1f · 峰值 %.1f", fmtDuration(el), a.mon.Score, a.mon.PeakScore)
	case a.mon.Learning && sig.ServerFound:
		lt := a.mon.LearnTicks + 1
		if lt > learnTicks {
			lt = learnTicks
		}
		sub = fmt.Sprintf("正在学习空闲基线（%d/%d）… 请保持当前空闲状态几秒", lt, learnTicks)
	default:
		sub = procTxt
	}
	u.textL(tx, y+68, sub, colTextDim, 11.5, 400, faceUI)

	ev := ""
	if a.mon.Controlled {
		ev = "检测信号：" + a.mon.Detail.evidence(a.mon.Sig)
	} else if a.mon.Controlling {
		ev = "控制信号：" + a.mon.CtrlDetailRaw
	} else if a.mon.Base.Has {
		ev = fmt.Sprintf("空闲基线：UDP %d · 已建立连接 %d · 线程 %d", len(a.mon.Base.UDPPorts), a.mon.Base.EstabCount, a.mon.Base.Threads)
	} else if a.mon.HasSig && !sig.ServerFound {
		ev = "提示：请确认已安装并登录网易 UU远程，且本机已开启「允许被控」"
	}
	u.textL(tx, y+90, ev, colTextFaint, 10.5, 400, faceUI)

	by := y + 126.0
	bx := tx
	u.button("demoFull", bx, by, 92, 30, "测试全屏", 0, true)
	bx += 100
	u.button("demoEdge", bx, by, 92, 30, "测试边缘", 0, true)
	bx += 100
	u.button("demoCorner", bx, by, 92, 30, "测试角落", 0, true)
	bx += 100
	if a.mon.Paused {
		u.button("pause", bx, by, 84, 30, "继续守护", 0, true)
	} else {
		u.button("pause", bx, by, 84, 30, "暂停守护", 0, true)
	}
	if a.mon.Controlled {
		u.button("disconnect", x+w-150, by, 124, 30, "立即断开远控", 1, true)
	}

	// --- live signals card
	y = 272.0
	h2 := 190.0
	u.card(x, y, w, h2)
	u.textL(x+24, y+26, "实时信号", colText, 13.5, 700, faceUI)
	u.textR(x+w-24, y+26, fmt.Sprintf("综合评分 %.1f / 5.0 触发", a.mon.Score), colTextDim, 10.5, 500, faceUI)

	tw := (w - 48 - 4*12) / 5.0
	ty := y + 48.0
	th := 92.0
	udpBase := 0
	estBase := 0
	thrBase := 0
	if a.mon.Base.Has {
		udpBase = len(a.mon.Base.UDPPorts)
		estBase = a.mon.Base.EstabCount
		thrBase = a.mon.Base.Threads
	}
	type tile struct {
		label, val, sub string
		accent          uint32
	}
	tiles := []tile{
		{"UDP 套接字", fmt.Sprintf("%d", sig.ServerUDP), fmt.Sprintf("基线 %d", udpBase), colText},
		{"TCP 已建立", fmt.Sprintf("%d", sig.ServerEstab), fmt.Sprintf("基线 %d", estBase), colText},
		{"CPU 占用", fmt.Sprintf("%.1f%%", sig.ServerCPU*100), "被控端 helper", colText},
		{"线程数", fmt.Sprintf("%d", sig.ServerThreads), fmt.Sprintf("基线 %d", thrBase), colText},
	}
	scCol := uint32(colText)
	if a.mon.Score >= enterScoreImmed {
		scCol = colRedBright
	} else if a.mon.Score >= enterScoreSust {
		scCol = colYellow
	}
	tiles = append(tiles, tile{"综合评分", fmt.Sprintf("%.1f", a.mon.Score), "≥4 连续 / ≥5 立即", scCol})
	for i, t := range tiles {
		tx0 := x + 24 + float64(i)*(tw+12)
		u.rr(tx0, ty, tw, th, 10, 0xFF171A20)
		u.rrStroke(tx0, ty, tw, th, 10, 1, 0xFF252932)
		u.textL(tx0+12, ty+18, t.label, colTextDim, 10, 500, faceUI)
		u.textL(tx0+12, ty+46, t.val, t.accent, 21, 700, faceMono)
		u.ellipsis(tx0+12, ty+74, tw-20, t.sub, colTextFaint, 9.5, 400, faceUI)
	}
	// score bar
	barY := ty + th + 16.0
	barX := x + 24
	barW := w - 48
	u.rr(barX, barY, barW, 6, 3, 0xFF262A33)
	frac := clampF(a.mon.Score/8.0, 0, 1)
	barCol := uint32(0xFF3E7D68)
	if a.mon.Score >= enterScoreSust {
		barCol = colYellow
	}
	if a.mon.Score >= enterScoreImmed {
		barCol = colRedBright
	}
	if frac > 0.005 {
		u.rr(barX, barY, math.Max(6, barW*frac), 6, 3, barCol)
	}
	// threshold ticks at 4 and 5 (of 8)
	for _, tv := range []float64{4, 5} {
		txx := barX + barW*(tv/8.0)
		u.fill(txx-0.5, barY-3, 1.0, 12, 0x99FFFFFF)
	}

	// --- today card
	y = 474.0
	h3 := 84.0
	u.card(x, y, w, h3)
	u.textL(x+24, y+24, "今日", colText, 13.5, 700, faceUI)
	cn, csec, on := historyStats(a.hist, time.Now())
	u.textL(x+24, y+56, fmt.Sprintf("被控 %d 次 · 被控时长 %s · 控制他人 %d 次", cn, fmtDurationCN(csec), on), colTextDim, 11.5, 400, faceUI)
	u.button("gotoHist", x+w-138, y+30, 114, 30, "查看历史 →", 0, true)

	// footer hints
	hy := 586.0
	u.textL(x+2, hy, "全局热键 Ctrl+Alt+G：立即收起当前提醒；已收起时再次按下可重新弹出", colTextFaint, 10.5, 400, faceUI)
	u.textL(x+2, hy+20, "所有设置即时生效并自动保存 · 提醒动画仅在显示期间运行，空闲时几乎不占用 CPU", colTextFaint, 10.5, 400, faceUI)
	_ = S
}

func (a *App) pageAlertContent(u *UI) {
	x, w := contX, contW

	// ---- A: 提醒样式（三选一）
	y := 92.0
	h := 116.0
	u.card(x, y, w, h)
	u.textL(x+24, y+24, "提醒样式", colText, 13.5, 700, faceUI)
	u.textL(x+108, y+24, "每 8 秒演示一次；真实被控时按此样式提醒", colTextFaint, 10.5, 400, faceUI)
	cw := (w - 48 - 20) / 3.0
	ch := 60.0
	cy := y + 42.0
	modes := []struct{ mode, title, desc string }{
		{"full", "全屏提醒", "红屏覆盖全部屏幕，最醒目"},
		{"edge", "屏幕边缘提醒", "四周亮起警示边框，不遮挡画面"},
		{"corner", "屏幕角落提醒", "四角闪烁小红点，安静不打扰"},
	}
	for i, md := range modes {
		cx := x + 24 + float64(i)*(cw+10)
		id := "mode:" + md.mode
		sel := a.cfg.AlertMode == md.mode
		hover := a.hoverID == id
		bg := uint32(0xFF1B1E25)
		if sel {
			bg = 0xFF262B36
		}
		u.rr(cx, cy, cw, ch, 11, bg)
		if sel {
			u.rrStroke(cx, cy, cw, ch, 11, 2, colRed)
		} else if hover {
			u.rrStroke(cx, cy, cw, ch, 11, 1, 0xFF454B59)
		} else {
			u.rrStroke(cx, cy, cw, ch, 11, 1, colBorder)
		}
		u.textL(cx+16, cy+19, md.title, colText, 12.5, 600, faceUI)
		u.textL(cx+16, cy+42, md.desc, colTextDim, 10, 400, faceUI)
		rx := cx + cw - 22
		ry := cy + 19
		if sel {
			u.circle(rx, ry, 7, colRed)
			u.circle(rx, ry, 2.8, 0xFFFFFFFF)
		} else {
			u.circle(rx, ry, 6.5, 0xFF3A3F4B)
			u.circle(rx, ry, 4.6, bg)
		}
		u.addHit(id, cx, cy, cw, ch)
	}

	// ---- B: 屏幕边缘提醒（提醒栏宽度）
	y = 218.0
	h = 92.0
	u.card(x, y, w, h)
	edgeSel := a.cfg.AlertMode == "edge"
	u.textL(x+24, y+24, "屏幕边缘提醒", colText, 13.5, 700, faceUI)
	u.textL(x+132, y+24, "仅当样式选择「屏幕边缘提醒」时生效", colTextFaint, 10.5, 400, faceUI)
	rowY := y + 58.0
	u.textL(x+24, rowY, "提醒栏宽度", colTextDim, 12, 500, faceUI)
	u.slider("edgeWidth", x+140, rowY, 390, float64(a.cfg.EdgeWidth), 12, 220, edgeSel)
	vc := uint32(colText)
	if !edgeSel {
		vc = colTextFaint
	}
	u.textR(x+w-24, rowY, fmt.Sprintf("%d px", a.cfg.EdgeWidth), vc, 12.5, 600, faceMono)

	// ---- C: 提醒时长（全屏 / 边缘 / 警报音 各自独立）
	y = 320.0
	h = 170.0
	u.card(x, y, w, h)
	u.textL(x+24, y+24, "提醒时长", colText, 13.5, 700, faceUI)
	u.textL(x+110, y+24, "各自独立设置 · 0 = 不自动结束（画面：直到手动关闭；警报音：随提醒持续）", colTextFaint, 10.5, 400, faceUI)
	type durRow struct {
		label, hint, minusID, plusID, zeroTxt string
		val                                   int
	}
	rows := []durRow{
		{"全屏提醒持续时长", "到时间自动收起，保留顶部胶囊与四角红点", "fdur-", "fdur+", "一直显示", a.cfg.FullDurationSec},
		{"屏幕边缘提醒持续时长", "到时间自动收起，保留顶部胶囊与四角红点", "edur-", "edur+", "一直显示", a.cfg.EdgeDurationSec},
		{"警报音持续时长", "到时间自动静音（提醒画面不受影响）", "sdur-", "sdur+", "随提醒持续", a.cfg.SoundDurationSec},
	}
	for i, r := range rows {
		ry := y + 58 + float64(i)*34
		u.textL(x+24, ry, r.label, colText, 12.5, 600, faceUI)
		u.textL(x+184, ry, r.hint, colTextFaint, 10.5, 400, faceUI)
		spX := x + w - 24 - 168
		u.sqBtn(r.minusID, spX, ry, "−", r.val > 0)
		txt := r.zeroTxt
		if r.val > 0 {
			txt = fmt.Sprintf("%d 秒", r.val)
		}
		u.textC(spX+28+56, ry, txt, colText, 12.5, 600, faceUI)
		u.sqBtn(r.plusID, spX+140, ry, "+", r.val < 600)
	}

	// ---- D: 屏幕角落常驻红点
	y = 500.0
	h = 168.0
	u.card(x, y, w, h)
	u.textL(x+24, y+24, "屏幕角落常驻红点", colText, 13.5, 700, faceUI)
	u.textL(x+164, y+24, "被控时在屏幕角落闪烁的小红点；全屏/边缘提醒收起或超时后仍会保留，直到被控结束", colTextFaint, 10.5, 400, faceUI)
	u.toggle("cornerOn", x+w-24, y+24, a.cfg.CornerDots, true)
	rowY = y + 62.0
	u.textL(x+24, rowY, "红点大小", colTextDim, 12, 500, faceUI)
	u.slider("cornerSize", x+140, rowY, 390, float64(a.cfg.CornerSize), 8, 64, a.cfg.CornerDots)
	vc = colText
	if !a.cfg.CornerDots {
		vc = colTextFaint
	}
	u.textR(x+w-24, rowY, fmt.Sprintf("%d px", a.cfg.CornerSize), vc, 12.5, 600, faceMono)

	rowY2 := y + 100.0
	dcol := uint32(colTextDim)
	if !a.cfg.CornerDots {
		dcol = colTextFaint
	}
	u.textL(x+24, rowY2, "显示角落", dcol, 12, 500, faceUI)
	chips := []struct {
		id, label string
		bit       int
	}{
		{"corner:all", "四角全部", 15},
		{"corner:0", "左上", 1},
		{"corner:1", "右上", 2},
		{"corner:2", "左下", 4},
		{"corner:3", "右下", 8},
	}
	const chipW, chipH, chipGap = 76.0, 28.0, 8.0
	cx := x + 140.0
	for _, ch := range chips {
		sel := a.cfg.CornerMask&ch.bit == ch.bit
		if ch.bit == 15 {
			sel = a.cfg.CornerMask == 15
		}
		hover := a.hoverID == ch.id && a.cfg.CornerDots
		bg := uint32(0xFF1B1E25)
		bd := uint32(colBorder)
		fg := uint32(colText)
		if sel {
			bg = 0xFF3A1D22
			bd = colRed
			fg = 0xFFFFD7D8
		} else if hover {
			bg = 0xFF272B34
			bd = 0xFF4A5160
		}
		if !a.cfg.CornerDots {
			bg = 0xFF1A1D23
			bd = colBorderSoft
			fg = colTextFaint
		}
		u.rr(cx, rowY2-chipH/2, chipW, chipH, 8, bg)
		u.rrStroke(cx, rowY2-chipH/2, chipW, chipH, 8, 1, bd)
		u.textC(cx+chipW/2, rowY2, ch.label, fg, 11.5, 600, faceUI)
		if a.cfg.CornerDots {
			u.addHit(ch.id, cx, rowY2-chipH/2-2, chipW, chipH+4)
		}
		if ch.bit == 15 {
			cx += 4 // small separator after the "all corners" chip
		}
		cx += chipW + chipGap
	}
	u.textL(x+24, y+140, "可多选要显示的角（至少保留一个）· 红点窗口完全鼠标穿透、不抢焦点 · 大小按屏幕缩放换算物理像素", colTextFaint, 10, 400, faceUI)

	// ---- E: 鼠标焦点与多屏（需向下滚动）
	y = 678.0
	h = 160.0
	u.card(x, y, w, h)
	cy1 := y + 42.0
	u.textL(x+24, cy1, "提醒时接管鼠标键盘焦点", colText, 12.5, 600, faceUI)
	u.toggle("takeFocus", x+w-24, cy1, a.cfg.TakeFocus, true)
	u.textL(x+24, cy1+22, "开启：窗口激活、按钮可点、按 Esc 可收起（会打断正在进行的游戏或操作），适用于全屏 / 边缘样式；角落红点始终不抢焦点。", colTextDim, 10.5, 400, faceUI)
	u.textL(x+24, cy1+40, "关闭：不抢焦点、鼠标点击穿透，键鼠输入留在原窗口，可按 Ctrl+Alt+G 或等待「提醒时长」到点自动收起。", colTextDim, 10.5, 400, faceUI)
	u.fill(x+24, y+100, w-48, 1/u.S, 0xFF262A33)
	cy2 := y + 128.0
	u.textL(x+24, cy2, "在所有显示器上提醒", colText, 12.5, 600, faceUI)
	u.textL(x+206, cy2, "关闭后仅主显示器显示提醒与角落红点", colTextDim, 10.5, 400, faceUI)
	u.toggle("allMon", x+w-24, cy2, a.cfg.AllMonitors, true)
}

func (a *App) pageSound(u *UI) {
	a.pageHeader(u, "声音", "警报音开关与独立音量（不修改系统音量）")
	x, w := contX, contW
	S := u.S
	on := a.cfg.SoundEnabled

	y := 92.0
	h := 214.0
	u.card(x, y, w, h)
	cy := y + 38.0
	u.textL(x+24, cy, "提醒声音", colText, 13, 600, faceUI)
	u.textL(x+24, cy+20, "提醒出现时循环播放警报音，确认或收起后立即停止；关闭后完全静音", colTextDim, 10.5, 400, faceUI)
	u.toggle("sound", x+w-24, cy, a.cfg.SoundEnabled, true)
	u.fill(x+24, y+74, w-48, 1/S, 0xFF262A33)

	cy2 := y + 108.0
	u.textL(x+24, cy2, "警报音量", colText, 13, 600, faceUI)
	u.slider("volume", x+140, cy2, 410, float64(a.cfg.Volume), 0, 100, on)
	vc := uint32(colText)
	if !on {
		vc = colTextFaint
	}
	u.textR(x+w-24, cy2, fmt.Sprintf("%d%%", a.cfg.Volume), vc, 13, 600, faceMono)

	cy3 := y + 168.0
	u.button("preview", x+24, cy3-15, 118, 30, "试听警报音", 0, on && a.cfg.Volume > 0)
	u.textL(x+156, cy3, "播放约 1.2 秒（三连 880 Hz + 三连 1175 Hz，提示音风格）", colTextFaint, 10.5, 400, faceUI)

	// notes card
	y = 318.0
	h = 128.0
	u.card(x, y, w, h)
	u.textL(x+24, y+26, "说明", colText, 13.5, 700, faceUI)
	notes := []string{
		"· 音量仅作用于「被控守卫」自己的警报音（软件增益），不会修改系统音量或其他程序的声音。",
		"· 警报音由程序实时合成，不依赖外部音频文件，也不产生磁盘写入。",
		"· 提醒期间想立刻静音：在托盘右键菜单选择「停止当前提醒」，或按全局热键 Ctrl+Alt+G。",
	}
	for i, ln := range notes {
		u.textL(x+24, y+56+float64(i)*24, ln, colTextDim, 10.5, 400, faceUI)
	}
}

func (a *App) pageGeneral(u *UI) {
	a.pageHeader(u, "常规", "开机启动、后台驻留与关闭行为")
	x, w := contX, contW
	S := u.S

	y := 92.0
	h := 160.0
	u.card(x, y, w, h)
	cy := y + 36.0
	u.textL(x+24, cy, "开机自动启动", colText, 13, 600, faceUI)
	u.textL(x+24, cy+20, "登录 Windows 后自动启动并在后台守护（写入当前用户启动项，无需管理员权限）", colTextDim, 10.5, 400, faceUI)
	u.toggle("autostart", x+w-24, cy, a.cfg.LaunchAtLogin, true)
	u.fill(x+24, y+78, w-48, 1/S, 0xFF262A33)
	cy2 := y + 112.0
	u.textL(x+24, cy2, "启动时静默驻留托盘", colText, 13, 600, faceUI)
	u.textL(x+24, cy2+20, "启动后不弹出主界面，仅在系统托盘显示盾牌图标（后台无感驻留）", colTextDim, 10.5, 400, faceUI)
	u.toggle("startMin", x+w-24, cy2, a.cfg.StartMinimized, true)

	// close behavior
	y = 264.0
	h = 140.0
	u.card(x, y, w, h)
	u.textL(x+24, y+24, "关闭主窗口时", colText, 13.5, 700, faceUI)
	u.textL(x+24+108, y+24, "点击窗口关闭按钮或按 Esc 时的行为", colTextFaint, 10.5, 400, faceUI)
	cyc := y + 46.0
	cw := (w - 48 - 12) / 2.0
	ch := 72.0
	opts := []struct{ id, title, desc string }{
		{"close:tray", "最小化到系统托盘", "继续在后台守护，被控时照常提醒（推荐）"},
		{"close:exit", "直接退出程序", "停止守护，不再提醒，也不再记录历史"},
	}
	for i, opt := range opts {
		cx := x + 24 + float64(i)*(cw+12)
		sel := (a.cfg.CloseBehavior == "tray") == (i == 0)
		hover := a.hoverID == opt.id
		bg := uint32(0xFF1B1E25)
		if sel {
			bg = 0xFF262B36
		}
		u.rr(cx, cyc, cw, ch, 11, bg)
		if sel {
			u.rrStroke(cx, cyc, cw, ch, 11, 2, colRed)
		} else if hover {
			u.rrStroke(cx, cyc, cw, ch, 11, 1, 0xFF454B59)
		} else {
			u.rrStroke(cx, cyc, cw, ch, 11, 1, colBorder)
		}
		u.textL(cx+18, cyc+24, opt.title, colText, 13, 600, faceUI)
		u.textL(cx+18, cyc+49, opt.desc, colTextDim, 10.5, 400, faceUI)
		rx := cx + cw - 26
		ry := cyc + 24
		if sel {
			u.circle(rx, ry, 7.5, colRed)
			u.circle(rx, ry, 3.0, 0xFFFFFFFF)
		} else {
			u.circle(rx, ry, 7, 0xFF3A3F4B)
			u.circle(rx, ry, 5.2, bg)
		}
		a.addHit(opt.id, cx, cyc, cw, ch, S)
	}

	// diagnostics
	y = 416.0
	h = 116.0
	u.card(x, y, w, h)
	u.textL(x+24, y+26, "运行与诊断", colText, 13.5, 700, faceUI)
	u.button("openLog", x+24, y+48, 112, 32, "打开运行日志", 0, true)
	u.button("openData", x+146, y+48, 112, 32, "打开数据目录", 0, true)
	u.button("relearn", x+268, y+48, 136, 32, "重新学习空闲基线", 0, true)
	u.ellipsis(x+24, y+98, w-48, "数据目录："+appDataDir()+"　（settings.json · history.jsonl · guard.log）", colTextFaint, 10, 400, faceUI)

	// software update
	y = 544.0
	h = 108.0
	u.card(x, y, w, h)
	u.textL(x+24, y+24, "软件更新", colText, 13.5, 700, faceUI)
	u.textL(x+108, y+24, "通过 GitHub Releases 自动检查并下载新版本", colTextFaint, 10.5, 400, faceUI)
	updSnap := a.updateSnapshot()
	updToggleOn := updSnap.Status != "applying"
	u.toggle("autoUpdate", x+w-24, y+24, a.cfg.AutoUpdate, updToggleOn)
	updTxt, updCol, updBtnLabel, updBtnOn := a.updateStatusForUI()
	u.ellipsis(x+24, y+64, w-176, updTxt, updCol, 11, 500, faceUI)
	updStyle := 0
	if updSnap.Status == "ready" {
		updStyle = 1
	}
	u.button("checkUpdate", x+w-24-108, y+64-15, 108, 30, updBtnLabel, updStyle, updBtnOn)
	u.textL(x+24, y+92, "自动更新开启时：启动后检查，发现新版本自动下载并校验，远控或提醒结束后自动重启生效", colTextFaint, 10, 400, faceUI)
}

func (a *App) pageHistory(u *UI) {
	a.pageHeader(u, "历史记录", "本机被控与控制他人的会话记录（仅保存在本机）")
	x, w := contX, contW
	S := u.S

	cy := 100.0
	totalCtrl, ctrlSec, totalOther := 0, 0, 0
	for _, e := range a.hist {
		if e.Kind == "controlled" {
			totalCtrl++
			ctrlSec += e.DurSec
		} else {
			totalOther++
		}
	}
	sum := fmt.Sprintf("共 %d 条 · 被控 %d 次（累计 %s）· 控制他人 %d 次", len(a.hist), totalCtrl, fmtDurationCN(ctrlSec), totalOther)
	u.textL(x+2, cy, sum, colTextDim, 11.5, 400, faceUI)
	u.button("exportCSV", x+w-204, cy-16, 94, 32, "导出 CSV", 0, len(a.hist) > 0)
	u.button("clearHist", x+w-102, cy-16, 102, 32, "清空记录", 0, len(a.hist) > 0)

	ty := 124.0
	thh := 618.0 - ty
	u.rr(x, ty, w, thh, 14, 0xFF1B1E24)
	u.rrStroke(x, ty, w, thh, 14, 1, colBorder)

	cols := []struct {
		title string
		x     float64
	}{
		{"开始时间", x + 18},
		{"类型", x + 144},
		{"持续", x + 240},
		{"信号摘要", x + 330},
		{"结束方式", x + 640},
	}
	for _, c := range cols {
		u.textL(c.x, ty+22, c.title, colTextFaint, 10.5, 500, faceUI)
	}
	u.fill(x+14, ty+38, w-28, 1/S, 0xFF262A33)

	listTop := ty + 44.0
	rowH := 46.0
	a.histRowsVisible = int((thh - 50) / rowH)
	if a.histRowsVisible < 1 {
		a.histRowsVisible = 1
	}
	if len(a.hist) == 0 {
		u.textC(x+w/2, ty+thh/2-14, "暂无历史记录", colTextDim, 14, 600, faceUI)
		u.textC(x+w/2, ty+thh/2+13, "当本机被远程控制，或你正在控制其他设备时，会话会自动记录在这里", colTextFaint, 10.5, 400, faceUI)
	} else {
		maxScroll := len(a.hist) - a.histRowsVisible
		if maxScroll < 0 {
			maxScroll = 0
		}
		if a.scrollHist > maxScroll {
			a.scrollHist = maxScroll
		}
		if a.scrollHist < 0 {
			a.scrollHist = 0
		}
		for i := 0; i < a.histRowsVisible; i++ {
			idx := a.scrollHist + i
			if idx >= len(a.hist) {
				break
			}
			e := a.hist[idx]
			ry := listTop + float64(i)*rowH
			rowCy := ry + rowH/2
			if i > 0 {
				u.fill(x+14, ry, w-28, 1/S, 0xFF23262F)
			}
			t := time.UnixMilli(e.StartMs)
			u.textL(x+18, rowCy, t.Format("01-02 15:04:05"), colText, 11.5, 500, faceMono)
			bw := 62.0
			bx := x + 144
			if e.Kind == "controlled" {
				u.rr(bx, rowCy-11, bw, 22, 6, 0xFF3D1D23)
				u.textC(bx+bw/2, rowCy, "本机被控", 0xFFFF7478, 10.5, 600, faceUI)
			} else {
				u.rr(bx, rowCy-11, bw, 22, 6, 0xFF1C2F4A)
				u.textC(bx+bw/2, rowCy, "控制他人", colBlue, 10.5, 600, faceUI)
			}
			u.textL(x+240, rowCy, fmtDurationCN(e.DurSec), colText, 11.5, 400, faceUI)
			u.ellipsis(x+330, rowCy, 296, e.Detail, colTextDim, 10.5, 400, faceUI)
			u.textL(x+640, rowCy, endReasonLabel(e.EndReason), colTextDim, 10.5, 400, faceUI)
		}
		if len(a.hist) > a.histRowsVisible {
			// simple scrollbar
			trackX := x + w - 12
			trackY := listTop + 4
			trackH := thh - 58.0
			u.rr(trackX, trackY, 4, trackH, 2, 0xFF262A33)
			thumbH := math.Max(24, trackH*float64(a.histRowsVisible)/float64(len(a.hist)))
			thumbY := trackY + (trackH-thumbH)*float64(a.scrollHist)/float64(maxScroll)
			u.rr(trackX, thumbY, 4, thumbH, 2, 0xFF4A5160)
		}
	}
	u.textL(x+2, 636, "鼠标滚轮滚动列表 · 记录保存在本机 history.jsonl，可用「导出 CSV」备份或分析", colTextFaint, 10, 400, faceUI)
}

func (a *App) pageAbout(u *UI) {
	a.pageHeader(u, "关于", "被控守卫 · "+version.AppNameEn)
	x, w := contX, contW

	y := 92.0
	h := 330.0
	u.card(x, y, w, h)
	blendSurface(u.s, a.imgLogo, u.px(x+26), u.px(y+22), u.px(60), u.px(60))
	u.textL(x+102, y+40, "被控守卫 "+version.AppNameEn, colText, 20, 700, faceUI)
	u.textL(x+102, y+66, "版本 "+version.Version+" · "+version.Tagline, colTextDim, 11, 400, faceUI)

	lines := []string{
		"原生 Windows 桌面工具：当本机正在被他人通过网易 UU远程 控制时，立即以全屏红屏或屏幕边缘警示提醒你，并可选播放警报音。",
		"",
		"· 检测对象：UURemoteServer.exe / GameViewerServer.exe（UU远程 被控端 helper 进程）",
		"· 检测信号：UDP 媒体流 · 已建立连接增量 · CPU 占用 · 线程数 · 被控状态窗口",
		"· 纯本地运行：不联网、不读屏幕内容、不上传任何数据、不修改任何系统设置",
		"· 自适应空闲基线 + 多点信号评分状态机，避免把正常信令连接误判为被控",
		"",
		"本软件为个人开源项目，与网易 / UU远程 官方无关，未使用任何私有协议，仅读取操作系统公开的进程与网络元数据。",
	}
	ly := y + 106.0
	for _, ln := range lines {
		if ln != "" {
			u.ellipsis(x+26, ly, w-52, ln, colTextDim, 11, 400, faceUI)
		}
		ly += 21
	}
	u.button("openRepo", x+26, y+h-50, 122, 32, "打开项目主页", 0, true)
	u.button("openLogDir", x+156, y+h-50, 122, 32, "打开日志目录", 0, true)

	y2 := 434.0
	h2 := 150.0
	u.card(x, y2, w, h2)
	u.textL(x+24, y2+26, "快捷键与文件位置", colText, 13.5, 700, faceUI)
	rows := [][2]string{
		{"Ctrl + Alt + G", "收起当前提醒；已收起时再次按下重新弹出"},
		{"数据目录", appDataDir()},
		{"日志文件", logPath()},
		{"项目主页", version.RepoURL},
	}
	for i, row := range rows {
		ry := y2 + 56 + float64(i)*24
		u.textL(x+24, ry, row[0], colTextDim, 11, 500, faceUI)
		u.ellipsis(x+150, ry, w-176, row[1], colText, 10.5, 400, faceUI)
	}
	u.textC(x+w/2, 614, version.Copyright+" · MIT License", colTextFaint, 10, 400, faceUI)
}

// ---------------------------------------------------------------------------
// Window creation & message handling
// ---------------------------------------------------------------------------

func (a *App) createMainWindow() {
	// fixed-size window: WS_CAPTION | WS_SYSMENU | WS_MINIMIZEBOX
	style := uint32(0x00C00000 | 0x00080000 | 0x00020000)

	mon := primaryMonitor()
	S := float64(mon.DPI) / 96.0
	if S < 1 {
		S = 1
	}
	rc := rect{0, 0, int32(math.Round(uiW * S)), int32(math.Round(uiH * S))}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)
	ww, wh := rc.w(), rc.h()
	px := mon.Work.Left + (mon.Work.w()-ww)/2
	py := mon.Work.Top + (mon.Work.h()-wh)/2
	if py < mon.Work.Top {
		py = mon.Work.Top
	}
	hwnd := createWindowEx(0, classNameMain, "被控守卫", style, px, py, ww, wh, 0, 0, 0)
	logf("createMainWindow hwnd=%v px=%d py=%d ww=%d wh=%d style=%x", hwnd, px, py, ww, wh, style)
	if hwnd == 0 {
		return
	}
	a.hwndMain = hwnd
	d, _, _ := pGetDpiForWindow.Call(hwnd)
	if d == 0 {
		d = uintptr(mon.DPI)
	}
	a.dpi = int(d)

	// dark title bar + rounded corners (Win10 1809+/Win11)
	one := int32(1)
	r, _, _ := pDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, uintptr(unsafe.Pointer(&one)), 4)
	if r != 0 {
		pDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE_OLD, uintptr(unsafe.Pointer(&one)), 4)
	}
	rcAttr := int32(DWMWCP_ROUND)
	pDwmSetWindowAttribute.Call(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, uintptr(unsafe.Pointer(&rcAttr)), 4)
	// window icon
	const WM_SETICON = 0x0080
	if a.titleIcon == 0 {
		a.titleIcon = hiconFromRGBA(art.Icon(64, art.Alert))
	}
	pSendMessageW.Call(hwnd, WM_SETICON, 1, a.titleIcon)
	pSendMessageW.Call(hwnd, WM_SETICON, 0, a.titleIcon)
}

func (a *App) showMainWindow() {
	if a.hwndMain == 0 {
		a.createMainWindow()
	}
	if a.hwndMain == 0 {
		return
	}
	r, _, _ := pShowWindow.Call(a.hwndMain, SW_SHOWNORMAL)
	pSetForegroundWindow.Call(a.hwndMain)
	a.mainVisible = true
	pInvalidateRect.Call(a.hwndMain, 0, 0)
	vis, _, _ := pIsWindowVisible.Call(a.hwndMain)
	logf("showMainWindow hwnd=%v showRet=%d visible=%d", a.hwndMain, r, vis)
}

func (a *App) onMainClose() {
	if a.cfg.CloseBehavior == "exit" {
		a.quitApp()
		return
	}
	if a.hwndMain != 0 {
		pShowWindow.Call(a.hwndMain, SW_HIDE)
	}
	a.mainVisible = false
}

func (a *App) renderMainTo(hdc uintptr) {
	var rc rect
	pGetClientRect.Call(a.hwndMain, uintptr(unsafe.Pointer(&rc)))
	w, h := int(rc.w()), int(rc.h())
	if a.mainSurf == nil || a.mainSurf.W != w || a.mainSurf.H != h {
		if a.mainSurf != nil {
			a.mainSurf.Free()
		}
		a.mainSurf = NewSurface(w, h)
	}
	if a.mainSurf == nil {
		return
	}
	a.renderMain()
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), a.mainSurf.DC, 0, 0, SRCCOPY)
}

func (a *App) setNote(msg string) {
	a.note = msg
	a.noteUntil = time.Now().Add(3500 * time.Millisecond)
	if a.hwndMain != 0 && a.mainVisible {
		pInvalidateRect.Call(a.hwndMain, 0, 0)
	}
}

func (a *App) dragSlider(x int32) {
	if a.dragID == "edgeWidth" {
		tw := a.trackEdge.w()
		if tw <= 0 {
			return
		}
		f := clampF(float64(x-a.trackEdge.Left)/float64(tw), 0, 1)
		v := 12 + int(math.Round(f*float64(220-12)))
		if v != a.cfg.EdgeWidth {
			a.cfg.EdgeWidth = v
			pInvalidateRect.Call(a.hwndMain, 0, 0)
		}
	} else if a.dragID == "volume" {
		tw := a.trackVol.w()
		if tw <= 0 {
			return
		}
		f := clampF(float64(x-a.trackVol.Left)/float64(tw), 0, 1)
		v := int(math.Round(f * 100))
		if v != a.cfg.Volume {
			a.cfg.Volume = v
			if a.sound.IsPlaying() {
				a.sound.Start(v)
			}
			pInvalidateRect.Call(a.hwndMain, 0, 0)
		}
	} else if a.dragID == "cornerSize" {
		tw := a.trackCorner.w()
		if tw <= 0 {
			return
		}
		f := clampF(float64(x-a.trackCorner.Left)/float64(tw), 0, 1)
		v := 8 + int(math.Round(f*float64(64-8)))
		if v != a.cfg.CornerSize {
			a.cfg.CornerSize = v
			pInvalidateRect.Call(a.hwndMain, 0, 0)
		}
	}
}

func stepDur(v, d int) int {
	v += d
	if v < 0 {
		v = 0
	}
	if v > 600 {
		v = 600
	}
	return v
}

func (a *App) onMainClick(id string) {
	if strings.HasPrefix(id, "nav:") {
		var n int
		fmt.Sscanf(id[4:], "%d", &n)
		if n >= 0 && n <= 5 {
			a.page = n
			a.scrollHist = 0
			a.scrollMain = 0
		}
		pInvalidateRect.Call(a.hwndMain, 0, 0)
		return
	}
	needSave := false
	needRedraw := true
	switch id {
	case "mode:full":
		a.cfg.AlertMode = "full"
		needSave = true
	case "mode:edge":
		a.cfg.AlertMode = "edge"
		needSave = true
	case "mode:corner":
		a.cfg.AlertMode = "corner"
		a.cfg.CornerDots = true
		needSave = true
	case "takeFocus":
		a.cfg.TakeFocus = !a.cfg.TakeFocus
		needSave = true
	case "allMon":
		a.cfg.AllMonitors = !a.cfg.AllMonitors
		needSave = true
	case "sound":
		a.cfg.SoundEnabled = !a.cfg.SoundEnabled
		if !a.cfg.SoundEnabled && a.sound.IsPlaying() {
			a.sound.Stop()
		}
		needSave = true
	case "cornerOn":
		a.cfg.CornerDots = !a.cfg.CornerDots
		needSave = true
	case "corner:all":
		a.cfg.CornerMask = 15
		needSave = true
	case "corner:0", "corner:1", "corner:2", "corner:3":
		bit := 1 << uint(id[len(id)-1]-'0')
		nm := a.cfg.CornerMask ^ bit
		if nm == 0 {
			nm = bit // keep at least one corner visible
		}
		a.cfg.CornerMask = nm & 15
		needSave = true
	case "autostart":
		a.cfg.LaunchAtLogin = !a.cfg.LaunchAtLogin
		needSave = true
	case "startMin":
		a.cfg.StartMinimized = !a.cfg.StartMinimized
		needSave = true
	case "close:tray":
		a.cfg.CloseBehavior = "tray"
		needSave = true
	case "close:exit":
		a.cfg.CloseBehavior = "exit"
		needSave = true
	case "fdur-":
		a.cfg.FullDurationSec = stepDur(a.cfg.FullDurationSec, -5)
		needSave = true
	case "fdur+":
		a.cfg.FullDurationSec = stepDur(a.cfg.FullDurationSec, 5)
		needSave = true
	case "edur-":
		a.cfg.EdgeDurationSec = stepDur(a.cfg.EdgeDurationSec, -5)
		needSave = true
	case "edur+":
		a.cfg.EdgeDurationSec = stepDur(a.cfg.EdgeDurationSec, 5)
		needSave = true
	case "sdur-":
		a.cfg.SoundDurationSec = stepDur(a.cfg.SoundDurationSec, -5)
		needSave = true
	case "sdur+":
		a.cfg.SoundDurationSec = stepDur(a.cfg.SoundDurationSec, 5)
		needSave = true
	case "demoFull":
		a.startDemo("full")
	case "demoEdge":
		a.startDemo("edge")
	case "demoCorner":
		a.startDemo("corner")
	case "pause":
		a.togglePause()
	case "disconnect":
		a.disconnectRemote()
	case "preview":
		if a.cfg.SoundEnabled && a.cfg.Volume > 0 {
			a.sound.Preview(a.cfg.Volume)
			a.setNote("正在试听警报音（约 1.2 秒）")
		} else {
			a.setNote("请先开启提醒声音并调高音量")
		}
	case "gotoHist":
		a.page = 4
	case "exportCSV":
		if len(a.hist) > 0 {
			path, err := exportHistoryCSV(a.hist)
			if err != nil {
				a.setNote("导出失败：" + err.Error())
			} else {
				a.setNote("已导出 CSV：" + path)
				shellExecute(a.hwndMain, "open", "explorer.exe", `/select,"`+path+`"`, SW_SHOWNORMAL)
			}
		}
	case "clearHist":
		if len(a.hist) > 0 {
			r := messageBox(a.hwndMain, "确定清空全部历史记录吗？\n此操作不可恢复。", "被控守卫 · 清空历史记录", MB_OKCANCEL|MB_ICONWARNING)
			if r == 1 { // IDOK
				a.hist = nil
				clearHistoryFile()
				a.scrollHist = 0
				a.setNote("历史记录已清空")
			}
		}
	case "openLog":
		shellExecute(a.hwndMain, "open", logPath(), "", SW_SHOWNORMAL)
	case "openData":
		shellExecute(a.hwndMain, "open", appDataDir(), "", SW_SHOWNORMAL)
	case "openLogDir":
		shellExecute(a.hwndMain, "open", appDataDir(), "", SW_SHOWNORMAL)
	case "openRepo":
		shellExecute(a.hwndMain, "open", version.RepoURL, "", SW_SHOWNORMAL)
	case "autoUpdate":
		a.cfg.AutoUpdate = !a.cfg.AutoUpdate
		if a.cfg.AutoUpdate {
			a.updNextAutoCheck = time.Now().Add(2500 * time.Millisecond)
			a.setNote("已开启自动更新：将自动检查并下载新版本")
		} else {
			a.setNote("已关闭自动检查更新（仍可手动检查）")
		}
		needSave = true
	case "checkUpdate":
		snap := a.updateSnapshot()
		switch snap.Status {
		case "ready":
			a.requestApplyUpdate()
		case "checking", "downloading", "applying":
			// already busy: status line shows progress
		default:
			a.startUpdateCheck(true)
		}
	case "relearn":
		a.mon.Learning = true
		a.mon.LearnTicks = 0
		a.mon.LearnBest = nil
		a.mon.Base = BaseState{}
		a.setNote("正在重新学习空闲基线（约 6 秒）…")
		logf("baseline-relearn requested")
	}
	if needSave {
		a.saveAndApply()
	}
	if needRedraw && a.hwndMain != 0 && a.mainVisible {
		pInvalidateRect.Call(a.hwndMain, 0, 0)
	}
}

const IDOK = 1
const MB_OKCANCEL = 0x00000001

func mainWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	a := theApp
	switch msg {
	case WM_CREATE:
		if a != nil {
			a.hwndMain = hwnd
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if a != nil && a.hwndMain == hwnd {
			a.renderMainTo(hdc)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_MOUSEMOVE:
		if a == nil {
			return 0
		}
		x, y := signedLo(lp), signedHi(lp)
		if a.mouseDown && a.dragID != "" {
			a.dragSlider(x)
			return 0
		}
		id := ""
		if hid, ok := a.hitAt(x, y); ok {
			id = hid
		}
		if id != a.hoverID {
			a.hoverID = id
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		if !a.mouseTrack {
			a.mouseTrack = true
			tme := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: 2, hwndTrack: hwnd}
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
		return 0
	case WM_MOUSELEAVE:
		if a != nil {
			a.mouseTrack = false
			if a.hoverID != "" {
				a.hoverID = ""
				pInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case WM_LBUTTONDOWN:
		if a == nil {
			return 0
		}
		a.mouseDown = true
		x, y := signedLo(lp), signedHi(lp)
		if a.trace {
			hid0, ok0 := a.hitAt(x, y)
			logf("main-lbdown x=%d y=%d hit=%v ok=%v hits=%d surf=%v dpi=%d", x, y, hid0, ok0, len(a.hits), a.mainSurf != nil, a.dpi)
		}
		if hid, ok := a.hitAt(x, y); ok {
			a.downID = hid
			pSetCapture.Call(hwnd)
			if hid == "edgeWidth" || hid == "volume" || hid == "cornerSize" {
				a.dragID = hid
				a.dragSlider(x)
			}
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case WM_LBUTTONUP:
		if a == nil {
			return 0
		}
		a.mouseDown = false
		pReleaseCapture.Call()
		x, y := signedLo(lp), signedHi(lp)
		id := a.downID
		a.downID = ""
		if a.dragID != "" {
			a.dragID = ""
			a.saveAndApply()
		}
		if id != "" {
			if hid, ok := a.hitAt(x, y); ok && hid == id {
				a.onMainClick(id)
			}
		}
		if a.hwndMain != 0 {
			pInvalidateRect.Call(a.hwndMain, 0, 0)
		}
		return 0
	case WM_MOUSEWHEEL:
		if a == nil {
			return 0
		}
		delta := int(int16(hiWord(wp)))
		if a.page == 4 && len(a.hist) > a.histRowsVisible {
			if delta < 0 {
				a.scrollHist++
			} else if delta > 0 {
				a.scrollHist--
			}
			if a.scrollHist > len(a.hist)-a.histRowsVisible {
				a.scrollHist = len(a.hist) - a.histRowsVisible
			}
			if a.scrollHist < 0 {
				a.scrollHist = 0
			}
			pInvalidateRect.Call(hwnd, 0, 0)
		} else if a.page == 1 {
			if delta < 0 {
				a.scrollMain += 24
			} else if delta > 0 {
				a.scrollMain -= 24
			}
			if float64(a.scrollMain) > page1MaxScroll {
				a.scrollMain = int(page1MaxScroll)
			}
			if a.scrollMain < 0 {
				a.scrollMain = 0
			}
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		if a != nil && a.hoverID != "" {
			pSetCursor.Call(gCursorHand)
			return 1
		}
		pSetCursor.Call(gCursorArrow)
		return 1
	case WM_KEYDOWN:
		if wp == VK_ESCAPE {
			if a != nil {
				a.onMainClose()
			}
			return 0
		}
		return 0
	case WM_CLOSE:
		if a != nil {
			a.onMainClose()
		}
		return 0
	case WM_DESTROY:
		if a != nil {
			a.hwndMain = 0
			a.mainVisible = false
		}
		return 0
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var mainWndProcPtr = syscall.NewCallback(mainWndProc)
