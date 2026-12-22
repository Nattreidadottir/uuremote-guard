package main

import (
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"time"
)

// ---------------------------------------------------------------------------
// PNG helpers
// ---------------------------------------------------------------------------

func writePNG(path string, img image.Image) error {
	if d := filepath.Dir(path); d != "" && d != "." {
		_ = os.MkdirAll(d, 0o755)
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func saveOpaquePNG(path string, s *Surface) error {
	img := image.NewRGBA(image.Rect(0, 0, s.W, s.H))
	for i := 0; i < s.W*s.H; i++ {
		img.Pix[i*4] = s.Bits[i*4+2]
		img.Pix[i*4+1] = s.Bits[i*4+1]
		img.Pix[i*4+2] = s.Bits[i*4]
		img.Pix[i*4+3] = 255
	}
	return writePNG(path, img)
}

func savePremulPNG(path string, s *Surface, bgR, bgG, bgB byte) error {
	img := image.NewRGBA(image.Rect(0, 0, s.W, s.H))
	for i := 0; i < s.W*s.H; i++ {
		a := float64(s.Bits[i*4+3]) / 255
		inv := 1 - a
		r := float64(bgR)*inv + float64(s.Bits[i*4+2])
		g := float64(bgG)*inv + float64(s.Bits[i*4+1])
		b := float64(bgB)*inv + float64(s.Bits[i*4])
		img.Pix[i*4] = byte(math.Min(255, r+0.5))
		img.Pix[i*4+1] = byte(math.Min(255, g+0.5))
		img.Pix[i*4+2] = byte(math.Min(255, b+0.5))
		img.Pix[i*4+3] = 255
	}
	return writePNG(path, img)
}

// captureScreenToPNG grabs the whole virtual screen (debug / selftest).
func captureScreenToPNG(path string) {
	vx := int32(getSM(SM_XVIRTUALSCREEN))
	vy := int32(getSM(SM_YVIRTUALSCREEN))
	vw := getSM(SM_CXVIRTUALSCREEN)
	vh := getSM(SM_CYVIRTUALSCREEN)
	if vw <= 0 || vh <= 0 {
		vw, vh = getSM(SM_CXSCREEN), getSM(SM_CYSCREEN)
		vx, vy = 0, 0
	}
	s := NewSurface(vw, vh)
	if s == nil {
		return
	}
	screenDC, _, _ := pGetDC.Call(0)
	pBitBlt.Call(s.DC, 0, 0, uintptr(vw), uintptr(vh), screenDC, uintptr(int(vx)), uintptr(int(vy)), SRCCOPY|CAPTUREBLT)
	pReleaseDC.Call(0, screenDC)
	_ = saveOpaquePNG(path, s)
	s.Free()
}

// ---------------------------------------------------------------------------
// Offscreen UI rendering (design selftest): --render-ui=out.png --page=N --scale=1.25
// ---------------------------------------------------------------------------

func buildDemoApp(args []string) *App {
	scale := 1.0
	if v, ok := argVal(args, "--scale"); ok {
		fmt.Sscanf(v, "%f", &scale)
	}
	page := argIntDefault(args, "--page", 0)
	state := argValDefault(args, "--state", "idle")
	a := newApp()
	a.cfg = defaultConfig()
	a.cfg.AlertMode = argValDefault(args, "--mode", "full")
	a.cfg.EdgeWidth = argIntDefault(args, "--edge-width", 56)
	a.cfg.FullDurationSec = argIntDefault(args, "--fdur", 0)
	a.cfg.EdgeDurationSec = argIntDefault(args, "--edur", 0)
	a.cfg.SoundDurationSec = argIntDefault(args, "--sdur", 0)
	if v := argIntDefault(args, "--duration", 0); v > 0 {
		a.cfg.FullDurationSec = v
		a.cfg.EdgeDurationSec = v
	}
	a.cfg.CornerDots = !hasArg(args, "--nocorner")
	a.cfg.CornerSize = argIntDefault(args, "--corner-size", 16)
	if v := argIntDefault(args, "--corner-mask", 0); v > 0 {
		a.cfg.CornerMask = v & 15
	}
	a.scrollMain = argIntDefault(args, "--scroll", 0)
	a.cfg.LaunchAtLogin = hasArg(args, "--autostart")
	a.cfg.SoundEnabled = !hasArg(args, "--muted")
	a.cfg.Volume = argIntDefault(args, "--volume", 70)
	if hasArg(args, "--nofocus") {
		a.cfg.TakeFocus = false
	}
	a.cfg.StartMinimized = hasArg(args, "--startmin")
	if v, ok := argVal(args, "--upd-status"); ok {
		st := UpdateState{Status: v, Latest: argValDefault(args, "--upd-ver", "1.3.0")}
		switch v {
		case "downloading":
			st.Total = 2852864
			st.Done = st.Total * int64(argIntDefault(args, "--upd-pct", 42)) / 100
		case "error":
			st.Err = argValDefault(args, "--upd-err", "无法连接 GitHub（请求超时）")
		}
		a.upd = st
	}
	a.page = page
	a.dpi = int(math.Round(96 * scale))
	a.startedAt = time.Now().Add(-time.Hour - 2*time.Minute)
	a.initImages()
	a.sound = newAlarm()
	a.mon.Learning = false
	a.mon.Base = BaseState{Has: true, UDPCount: 1, UDPPorts: map[int]bool{62355: true}, EstabCount: 1, EstabRemotes: map[string]bool{"42.186.98.140:443": true}, Threads: 100, GuiEstab: 1, GuiThreads: 76}
	now := time.Now()
	a.mon.LastTick = now
	a.mon.Sig = Signal{ServerFound: true, ServerPID: 9140, ServerName: "GameViewerServer.exe", ServerUDP: 1, ServerUDPPorts: []int{62355}, ServerEstab: 1, ServerEstabRemotes: []string{"42.186.98.140:443"}, ServerThreads: 101, ServerCPU: 0.001, GuiFound: true, GuiPID: 24584, GuiName: "GameViewer.exe"}
	a.mon.PeakScore = 5.0
	a.mon.PeakCPU = 0.032
	switch state {
	case "controlled":
		a.mon.Controlled = true
		a.mon.Since = now.Add(-73 * time.Second)
		a.mon.Score = 6.0
		a.mon.Detail = ScoreDetail{UDPExtra: 1, TCPExtra: 1, ThreadExtra: 3, UDPPts: 3, TCPPts: 2, CPUPts: 1, Total: 6.0}
		a.mon.Sig.ServerUDP = 2
		a.mon.Sig.ServerUDPPorts = append(a.mon.Sig.ServerUDPPorts, 52441)
		a.mon.Sig.ServerEstab = 2
		a.mon.Sig.ServerEstabRemotes = append(a.mon.Sig.ServerEstabRemotes, "112.17.12.9:17888")
		a.mon.Sig.ServerCPU = 0.034
		a.mon.Sig.ServerThreads = 104
	case "controlling":
		a.mon.Controlling = true
		a.mon.CtrlSince = now.Add(-40 * time.Second)
		a.mon.CtrlScore = 5
		a.mon.CtrlDetailRaw = "UDP 媒体流 · 新增连接 1 条"
	case "paused":
		a.mon.Paused = true
	case "learning":
		a.mon.Learning = true
		a.mon.LearnTicks = 2
		a.mon.Base = BaseState{}
	case "noserver":
		a.mon.Sig.ServerFound = false
		a.mon.Base = BaseState{}
	}
	nHist := argIntDefault(args, "--hist", 0)
	if page == 4 && nHist == 0 {
		nHist = 9
	}
	for i := 0; i < nHist; i++ {
		kind := "controlled"
		if i%3 == 1 {
			kind = "controlling"
		}
		st := now.Add(-time.Duration(i+1)*37*time.Minute - 11*time.Second)
		dur := 23 + i*37
		ev := HistEvent{Kind: kind, StartMs: st.UnixMilli(), EndMs: st.Add(time.Duration(dur) * time.Second).UnixMilli(), DurSec: dur, PeakScore: 5 + float64(i%3), PeakCPU: 0.04,
			Detail: "UDP 媒体流 · 新增网络连接 1 条 · CPU 3.4%"}
		if kind == "controlled" {
			ev.EndReason = "remote_end"
			if i%4 == 0 {
				ev.EndReason = "manual_disconnect"
			}
		} else {
			ev.EndReason = "ended"
			ev.Detail = "UDP 媒体流 · 新增连接 2 条"
		}
		a.hist = append(a.hist, ev)
	}
	if hasArg(args, "--note") {
		a.note = "已导出 CSV：" + filepath.Join(appDataDir(), "history.csv")
		a.noteUntil = now.Add(time.Hour)
	}
	return a
}

func renderUIShot(args []string, path string) {
	a := buildDemoApp(args)
	scale := float64(a.dpi) / 96.0
	w := int(math.Round(uiW * scale))
	h := int(math.Round(uiH * scale))
	a.mainSurf = NewSurface(w, h)
	a.renderMain()
	if err := saveOpaquePNG(path, a.mainSurf); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	a.mainSurf.Free()
}

// ---------------------------------------------------------------------------
// Offscreen alert rendering: --render-overlay=out.png --mode=full|edge --w= --h= --dpi=
// ---------------------------------------------------------------------------

func renderOverlayShot(args []string, path string) {
	mode := argValDefault(args, "--mode", "full")
	w := argIntDefault(args, "--w", 1920)
	h := argIntDefault(args, "--h", 1080)
	dpi := argIntDefault(args, "--dpi", 96)
	demo := hasArg(args, "--demo")
	primary := !hasArg(args, "--secondary")
	a := newApp()
	a.cfg = defaultConfig()
	a.cfg.EdgeWidth = argIntDefault(args, "--edge-width", 56)
	if v := argIntDefault(args, "--duration", 0); v > 0 {
		a.cfg.FullDurationSec = v
		a.cfg.EdgeDurationSec = v
	}
	a.cfg.SoundDurationSec = argIntDefault(args, "--sdur", 0)
	a.cfg.CornerSize = argIntDefault(args, "--corner-size", 16)
	if hasArg(args, "--nofocus") {
		a.cfg.TakeFocus = false
	}
	if hasArg(args, "--muted") {
		a.cfg.SoundEnabled = false
	}
	a.mon.Controlled = true
	a.mon.Since = time.Now().Add(-73 * time.Second)
	a.mon.Score = 6.0
	a.mon.PeakScore = 6.0
	a.mon.Detail = ScoreDetail{UDPExtra: 1, TCPExtra: 1, ThreadExtra: 3, UDPPts: 3, TCPPts: 2, CPUPts: 1, Total: 6.0}
	a.mon.Sig = Signal{ServerFound: true, ServerName: "GameViewerServer.exe", ServerUDP: 2, ServerEstab: 2, ServerCPU: 0.034, ServerThreads: 103}
	now := time.Now()
	if mode == "corner" {
		k := float64(dpi) / 96.0
		d := float64(a.cfg.CornerSize) * k
		box := int(math.Ceil(d*2.2)) + 2
		w := &CornerDot{app: a, box: box, d: d}
		w.surf = NewSurface(box, box)
		w.render(0.9)
		bg := uint32(0x1B2430)
		if v, ok := argVal(args, "--bg"); ok {
			fmt.Sscanf(v, "%x", &bg)
		}
		if err := savePremulPNG(path, w.surf, byte(bg>>16), byte(bg>>8), byte(bg)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	a.alert = AlertRuntime{Active: true, Mode: mode, Demo: demo, Start: now.Add(-73 * time.Second), Focus: a.cfg.TakeFocus}
	if dsec := a.displayDuration(mode); dsec > 0 {
		a.alert.Deadline = now.Add(time.Duration(dsec)*time.Second - 73*time.Second)
	}
	mon := MonitorInfo{Rc: rect{0, 0, int32(w), int32(h)}, Work: rect{0, 0, int32(w), int32(h)}, Primary: primary, DPI: dpi}
	if mode == "full" {
		ov := &FullOverlay{app: a, mon: mon, primary: primary, demo: demo, focus: a.cfg.TakeFocus, w: w, h: h, t0: now.Add(-1200 * time.Millisecond)}
		s := float64(dpi) / 96.0
		fit := math.Min(1.0, math.Min(float64(w)/(1080*s), float64(h)/(720*s)))
		ov.k = s * fit
		ov.surf = NewSurface(w, h)
		ov.bg = NewSurface(w, h)
		ov.glow = NewSurface(glowW, glowH)
		ov.buildBackground()
		ov.phase = 1.15
		ov.hoverBtn = argIntDefault(args, "--hover", 0)
		ov.downBtn = argIntDefault(args, "--down", 0)
		ov.render(now)
		if err := saveOpaquePNG(path, ov.surf); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	} else {
		k := float64(dpi) / 96.0
		barW := int(math.Round(float64(a.cfg.EdgeWidth) * k))
		ov := &EdgeOverlay{app: a, mon: mon, primary: primary, demo: demo, focus: a.cfg.TakeFocus, w: w, h: h, barW: barW, k: k, t0: now.Add(-1500 * time.Millisecond)}
		ov.surf = NewSurface(w, h)
		clear(ov.surf.Bits)
		ov.phase = 0.9
		ov.render(now)
		bg := uint32(0x1B2430)
		if v, ok := argVal(args, "--bg"); ok {
			fmt.Sscanf(v, "%x", &bg)
		}
		if err := savePremulPNG(path, ov.surf, byte(bg>>16), byte(bg>>8), byte(bg)); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
}
