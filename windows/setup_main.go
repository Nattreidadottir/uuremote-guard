//go:build setup

package main

import (
	_ "embed"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"uurguard/internal/art"
	"uurguard/internal/version"
)

//go:embed payload/app.exe
var appPayload []byte

//go:embed packaging/使用说明.txt
var setupReadmeText string

const (
	setupClassName = "UURemoteGuardSetupWnd"
	setupW         = 620.0
	setupH         = 470.0
)

type setupState struct {
	a            *App
	hwnd         uintptr
	surf         *Surface
	dpi          int
	page         int // 0 options, 1 installing, 2 done
	optDesktop   bool
	optAutostart bool
	optLaunch    bool
	dir          string
	progress     float64
	status       string
}

var setupGlobals *setupState
var setupShotPath string

var (
	pSHBrowseForFolderW    = shell32.NewProc("SHBrowseForFolderW")
	pSHGetPathFromIDListW  = shell32.NewProc("SHGetPathFromIDListW")
	pCoTaskMemFree         = ole32.NewProc("CoTaskMemFree")
)

type browseInfoW struct {
	hwndOwner      uintptr
	pidlRoot       uintptr
	pszDisplayName *uint16
	lpszTitle      *uint16
	ulFlags        uint32
	lpfn           uintptr
	lParam         uintptr
	iImage         int32
}


func defaultInstallDir() string {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	return filepath.Join(base, "Programs", "UURemoteGuard")
}

func writeFileRetry(path string, data []byte, mode os.FileMode) error {
	var err error
	for i := 0; i < 15; i++ {
		err = os.WriteFile(path, data, mode)
		if err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}

// install performs the actual installation (shared by GUI and --silent mode).
func (st *setupState) install(prog func(float64, string)) error {
	if hw := findTrayWindow(); hw != 0 {
		prog(0.04, "正在关闭正在运行的旧版本…")
		pPostMessageW.Call(hw, WM_APP+3, 0, 0)
		for i := 0; i < 25 && findTrayWindow() != 0; i++ {
			time.Sleep(100 * time.Millisecond)
		}
	}
	prog(0.10, "正在创建安装目录…")
	if err := os.MkdirAll(st.dir, 0o755); err != nil {
		return fmt.Errorf("无法创建安装目录：%v", err)
	}
	exePath := filepath.Join(st.dir, "被控守卫.exe")
	prog(0.24, "正在写入 被控守卫.exe…")
	if err := writeFileRetry(exePath, appPayload, 0o755); err != nil {
		return fmt.Errorf("写入程序文件失败（请确认旧版本已完全退出）：%v", err)
	}
	prog(0.44, "正在写入卸载程序…")
	if err := writeFileRetry(filepath.Join(st.dir, "uninstall.exe"), appPayload, 0o755); err != nil {
		return fmt.Errorf("写入卸载程序失败：%v", err)
	}
	prog(0.54, "正在写入使用说明…")
	_ = os.WriteFile(filepath.Join(st.dir, "使用说明.txt"), []byte(setupReadmeText), 0o644)

	prog(0.62, "正在保存设置…")
	cfg := loadConfig()
	cfg.LaunchAtLogin = st.optAutostart
	cfg.FirstRunDone = true
	_ = saveConfigToDisk(cfg)
	if cfg.LaunchAtLogin {
		_ = regSetString(runKeyPath, version.RunKeyName, `"`+exePath+`" --autostart`)
	} else {
		regDeleteValue(runKeyPath, version.RunKeyName)
	}

	prog(0.74, "正在创建快捷方式…")
	writeShortcuts(st.dir, st.optDesktop)

	prog(0.86, "正在注册卸载信息…")
	registerUninstallEntry(st.dir)

	prog(1.0, "安装完成")
	appendLog(fmt.Sprintf("setup-installed dir=%s desktop=%v autostart=%v", st.dir, st.optDesktop, st.optAutostart))
	return nil
}

func chooseFolder(owner uintptr, title string, initial string) string {
	buf := make([]uint16, 260)
	u := syscall.StringToUTF16(initial)
	copy(buf, u)
	bi := browseInfoW{
		hwndOwner:      owner,
		pszDisplayName: &buf[0],
		lpszTitle:      u16p(title),
		ulFlags:        0x0001 | 0x0040 | 0x0010, // RETURNONLYFSDIRS | NEWDIALOGSTYLE | EDITBOX
	}
	pidl, _, _ := pSHBrowseForFolderW.Call(uintptr(unsafe.Pointer(&bi)))
	if pidl == 0 {
		return ""
	}
	defer pCoTaskMemFree.Call(pidl)
	out := make([]uint16, 260)
	ok, _, _ := pSHGetPathFromIDListW.Call(pidl, uintptr(unsafe.Pointer(&out[0])))
	if ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(out)
}

// ---------------------------------------------------------------------------
// Painting
// ---------------------------------------------------------------------------

func (st *setupState) renderNow() {
	if st.hwnd != 0 {
		pInvalidateRect.Call(st.hwnd, 0, 0)
		pUpdateWindow.Call(st.hwnd)
	}
}

func (st *setupState) paint(hdc uintptr) {
	S := float64(st.dpi) / 96.0
	w := int(math.Round(setupW * S))
	h := int(math.Round(setupH * S))
	if st.surf == nil || st.surf.W != w || st.surf.H != h {
		if st.surf != nil {
			st.surf.Free()
		}
		st.surf = NewSurface(w, h)
	}
	if st.surf == nil {
		return
	}
	st.a.hits = st.a.hits[:0]
	u := &UI{a: st.a, s: st.surf, g: NewGC(st.surf), S: S}
	defer u.g.Close()
	st.surf.Clear(colBg)
	switch st.page {
	case 0:
		st.paintOptions(u)
	case 1:
		st.paintProgress(u)
	case 2:
		st.paintDone(u)
	}
	pBitBlt.Call(hdc, 0, 0, uintptr(w), uintptr(h), st.surf.DC, 0, 0, SRCCOPY)
}

func (st *setupState) paintOptions(u *UI) {
	S := u.S
	// top accent line
	u.fill(0, 0, setupW, 3, colRed)
	blendSurface(u.s, st.a.imgLogo, u.px(28), u.px(24), u.px(52), u.px(52))
	u.textL(94, 40, "被控守卫 UURemoteGuard", colText, 22, 700, faceUI)
	u.textL(94, 67, "安装程序 · 版本 "+version.Version, colTextDim, 11.5, 400, faceUI)
	u.textL(28, 103, "给网易 UU远程 补一个被控强提醒：被控时全屏红屏或屏幕边缘警示，可选警报音，纯本地运行。", colTextDim, 11, 400, faceUI)

	// install location card
	x, w := 28.0, 564.0
	u.card(x, 124, w, 90)
	u.textL(x+20, 146, "安装位置", colText, 12.5, 600, faceUI)
	u.rr(x+20, 160, 444, 30, 8, 0xFF14161B)
	u.rrStroke(x+20, 160, 444, 30, 8, 1, colBorder)
	u.ellipsis(x+32, 175, 424, st.dir, colText, 11, 400, faceUI)
	u.button("browse", x+472, 160, 72, 30, "更改…", 0, true)
	u.textL(x+20, 203, "当前用户安装，无需管理员权限 · 约 3 MB · 已安装旧版本将直接覆盖升级", colTextFaint, 10, 400, faceUI)

	// options card
	u.card(x, 224, w, 134)
	u.textL(x+20, 248, "安装选项", colText, 12.5, 600, faceUI)
	rows := []struct {
		id, label string
		on        bool
	}{
		{"tDesktop", "创建桌面快捷方式", st.optDesktop},
		{"tAuto", "登录 Windows 时自动启动（后台静默守护，推荐）", st.optAutostart},
		{"tLaunch", "安装完成后立即启动被控守卫", st.optLaunch},
	}
	for i, r := range rows {
		cy := 278.0 + float64(i)*28
		u.textL(x+20, cy, r.label, colText, 12.5, 500, faceUI)
		u.toggle(r.id, x+w-20, cy, r.on, true)
	}

	u.textL(28, 374, "安装过程不会修改系统设置或音量；开机启动可随时在设置或托盘右键菜单中关闭。", colTextFaint, 10, 400, faceUI)
	u.textL(28, 393, "开源项目 · MIT License · github.com/Nattreidadottir/uuremote-guard", colTextFaint, 10, 400, faceUI)

	u.fill(28, 416, 564, 1/S, 0xFF262A33)
	u.button("cancel", 398, 428, 90, 32, "取消", 0, true)
	u.button("install", 498, 428, 94, 32, "立即安装", 1, true)
}

func (st *setupState) paintProgress(u *UI) {
	u.fill(0, 0, setupW, 3, colRed)
	u.textL(28, 120, "正在安装 被控守卫…", colText, 21, 700, faceUI)
	u.textL(28, 158, "正在将程序安装到本机，请稍候。", colTextDim, 11.5, 400, faceUI)

	u.rr(28, 210, 564, 12, 6, 0xFF262A33)
	fw := math.Max(12, 564*clampF(st.progress, 0, 1))
	u.rr(28, 210, fw, 12, 6, colRed)

	u.textL(28, 246, st.status, colText, 12.5, 500, faceUI)
	u.textR(592, 246, fmt.Sprintf("%d%%", int(clampF(st.progress, 0, 1)*100+0.5)), colTextDim, 11.5, 600, faceMono)

	u.textL(28, 290, "安装位置："+st.dir, colTextFaint, 10.5, 400, faceUI)
}

func (st *setupState) paintDone(u *UI) {
	S := u.S
	u.fill(0, 0, setupW, 3, colRed)
	// green check badge
	u.circle(57, 62, 27, 0xFF14322A)
	u.circle(57, 62, 26, 0x00000000) // no-op guard for empty colour
	u.rrStroke(30, 35, 54, 54, 27, 2, 0xFF1E5C48)
	capsule(u.s, 45*S, 62*S, 54*S, 71*S, 4.2*S, 0xFF3DDC97)
	capsule(u.s, 54*S, 71*S, 70*S, 52*S, 4.2*S, 0xFF3DDC97)

	u.textL(100, 50, "安装完成", colText, 24, 700, faceUI)
	u.textL(100, 82, "被控守卫 "+version.Version+" 已安装到：", colTextDim, 11.5, 400, faceUI)
	u.ellipsis(100, 103, 490, st.dir, colText, 11, 500, faceUI)

	u.card(28, 138, 564, 162)
	u.textL(48, 164, "接下来", colText, 13, 600, faceUI)
	items := []string{
		"系统托盘出现绿色盾牌图标，即表示守护中（未被远程控制）。",
		"被控时自动提醒：可在主界面切换全屏 / 屏幕边缘样式、提醒栏宽度与时长。",
		"可设置警报音开关与独立音量；可选择提醒时是否接管鼠标键盘焦点。",
		"全局热键 Ctrl + Alt + G：随时收起当前提醒；再次按下可重新弹出。",
		"历史记录会自动保存本机被控与控制他人的会话，可导出 CSV。",
	}
	for i, it := range items {
		cy := 192.0 + float64(i)*22
		u.circle(52, cy, 2.6, colGreen)
		u.ellipsis(62, cy, 516, it, colTextDim, 10.5, 400, faceUI)
	}
	if st.optLaunch {
		u.textL(28, 324, "已为你启动被控守卫，可在主界面或系统托盘找到它。", colTextFaint, 10.5, 400, faceUI)
	} else {
		u.textL(28, 324, "可随时从桌面或开始菜单启动「被控守卫」。", colTextFaint, 10.5, 400, faceUI)
	}
	u.textL(28, 344, "卸载：设置 → 应用 → 已安装的应用 → 被控守卫，或运行安装目录下的 uninstall.exe。", colTextFaint, 10, 400, faceUI)

	u.fill(28, 416, 564, 1/S, 0xFF262A33)
	u.button("finish", 498, 428, 94, 32, "完成", 1, true)
}

// ---------------------------------------------------------------------------
// Flow
// ---------------------------------------------------------------------------

func (st *setupState) beginInstall() {
	st.page = 1
	st.progress = 0.02
	st.status = "正在准备安装…"
	st.renderNow()
	time.Sleep(120 * time.Millisecond)
	err := st.install(func(p float64, label string) {
		st.progress = p
		st.status = label
		st.renderNow()
		time.Sleep(110 * time.Millisecond)
	})
	if err != nil {
		st.page = 0
		st.renderNow()
		messageBox(st.hwnd, "安装失败：\n"+err.Error(), "被控守卫 安装程序", MB_ICONERROR|MB_OK)
		return
	}
	st.page = 2
	st.renderNow()
}

func (st *setupState) finish() {
	if st.page == 2 && st.optLaunch {
		exe := filepath.Join(st.dir, "被控守卫.exe")
		shellExecute(0, "open", exe, "", SW_SHOWNORMAL)
	}
	if st.hwnd != 0 {
		pDestroyWindow.Call(st.hwnd)
	}
}

func (st *setupState) onCancel() {
	if st.page == 1 {
		return
	}
	if st.page == 2 {
		st.finish()
		return
	}
	if st.hwnd != 0 {
		pDestroyWindow.Call(st.hwnd)
	}
}

func (st *setupState) onClick(id string) {
	a := st.a
	switch id {
	case "browse":
		if d := chooseFolder(st.hwnd, "选择安装位置（将在此目录下安装被控守卫）", st.dir); d != "" {
			st.dir = filepath.Join(d, "UURemoteGuard")
			if strings.EqualFold(filepath.Base(d), "UURemoteGuard") {
				st.dir = d
			}
			st.dir = filepath.Clean(st.dir)
		}
	case "tDesktop":
		st.optDesktop = !st.optDesktop
	case "tAuto":
		st.optAutostart = !st.optAutostart
	case "tLaunch":
		st.optLaunch = !st.optLaunch
	case "install":
		st.beginInstall()
		return
	case "finish":
		st.finish()
		return
	case "cancel":
		st.onCancel()
		return
	}
	a.hoverID = ""
	if st.hwnd != 0 {
		pInvalidateRect.Call(st.hwnd, 0, 0)
	}
}

func setupWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	st := setupGlobals
	switch msg {
	case WM_CREATE:
		cs := (*createStructW)(unsafe.Pointer(lp))
		s := (*setupState)(unsafe.Pointer(cs.lpCreateParams))
		if s != nil {
			setWinLong(hwnd, GWLP_USERDATA, uintptr(unsafe.Pointer(s)))
			s.hwnd = hwnd
			if s.a.titleIcon == 0 {
				s.a.titleIcon = hiconFromRGBA(art.Icon(64, art.Alert))
			}
			const WM_SETICON = 0x0080
			pSendMessageW.Call(hwnd, WM_SETICON, 1, s.a.titleIcon)
			pSendMessageW.Call(hwnd, WM_SETICON, 0, s.a.titleIcon)
		}
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps paintStruct
		hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if st != nil {
			st.paint(hdc)
		}
		pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_MOUSEMOVE:
		if st == nil {
			return 0
		}
		x, y := signedLo(lp), signedHi(lp)
		id := ""
		if hid, ok := st.a.hitAt(x, y); ok {
			id = hid
		}
		if id != st.a.hoverID {
			st.a.hoverID = id
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		if !st.a.mouseTrack {
			st.a.mouseTrack = true
			tme := trackMouseEvent{cbSize: uint32(unsafe.Sizeof(trackMouseEvent{})), dwFlags: 2, hwndTrack: hwnd}
			pTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
		}
		return 0
	case WM_MOUSELEAVE:
		if st != nil {
			st.a.mouseTrack = false
			if st.a.hoverID != "" {
				st.a.hoverID = ""
				pInvalidateRect.Call(hwnd, 0, 0)
			}
		}
		return 0
	case WM_LBUTTONDOWN:
		if st == nil {
			return 0
		}
		x, y := signedLo(lp), signedHi(lp)
		if hid, ok := st.a.hitAt(x, y); ok {
			st.a.downID = hid
			pSetCapture.Call(hwnd)
		}
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case WM_LBUTTONUP:
		if st == nil {
			return 0
		}
		x, y := signedLo(lp), signedHi(lp)
		id := st.a.downID
		st.a.downID = ""
		pReleaseCapture.Call()
		if id != "" {
			if hid, ok := st.a.hitAt(x, y); ok && hid == id {
				st.onClick(id)
			}
		}
		if hwnd != 0 && st.hwnd != 0 {
			pInvalidateRect.Call(hwnd, 0, 0)
		}
		return 0
	case 0x0020: // WM_SETCURSOR
		if st != nil && st.a.hoverID != "" {
			pSetCursor.Call(gCursorHand)
			return 1
		}
		pSetCursor.Call(gCursorArrow)
		return 1
	case WM_KEYDOWN:
		if wp == VK_ESCAPE && st != nil {
			st.onCancel()
		}
		return 0
	case WM_CLOSE:
		if st != nil {
			st.onCancel()
		}
		return 0
	case WM_APP + 9:
		if setupShotPath != "" {
			captureScreenToPNG(setupShotPath)
		}
		return 0
	case WM_APP + 10:
		if st != nil {
			st.finish()
		}
		return 0
	case WM_DESTROY:
		pPostQuitMessage.Call(0)
		return 0
	}
	return defWindowProc(hwnd, msg, wp, lp)
}

var setupWndProcPtr = syscall.NewCallback(setupWndProc)

func main() {
	runtime.LockOSThread()
	args := os.Args[1:]
	silent := hasArg(args, "--silent") || hasArg(args, "/S") || hasArg(args, "-s")
	dir := argValDefault(args, "--dir", "")
	if dir == "" {
		dir = defaultInstallDir()
	}
	dir = filepath.Clean(dir)

	if silent {
		st := &setupState{
			optDesktop:   !hasArg(args, "--no-desktop"),
			optAutostart: !hasArg(args, "--no-autostart"),
			optLaunch:    false,
			dir:          dir,
			page:         1,
		}
		if err := st.install(func(float64, string) {}); err != nil {
			messageBox(0, "安装失败：\n"+err.Error(), "被控守卫 安装程序", MB_ICONERROR|MB_OK)
			os.Exit(1)
		}
		return
	}

	st := &setupState{
		optDesktop:   true,
		optAutostart: true,
		optLaunch:    true,
		dir:          dir,
		dpi:          96,
	}
	st.a = newApp()
	setupGlobals = st
	pSetProcessDpiAwarenessContext.Call(^uintptr(3))
	pCoInitializeEx.Call(0, 2)
	loadCursors()
	st.a.initImages()
	registerClassEx(setupClassName, setupWndProcPtr, gCursorArrow, 0, 3)

	mon := primaryMonitor()
	S := float64(mon.DPI) / 96.0
	if S < 1 {
		S = 1
	}
	st.dpi = int(math.Round(96 * S))
	style := uint32(0x00C00000 | 0x00080000 | 0x00020000) // WS_CAPTION|WS_SYSMENU|WS_MINIMIZEBOX
	rc := rect{0, 0, int32(math.Round(setupW * S)), int32(math.Round(setupH * S))}
	pAdjustWindowRectEx.Call(uintptr(unsafe.Pointer(&rc)), uintptr(style), 0, 0)
	ww, wh := rc.w(), rc.h()
	x := mon.Work.Left + (mon.Work.w()-ww)/2
	y := mon.Work.Top + (mon.Work.h()-wh)/2
	hwnd := createWindowEx(0, setupClassName, "被控守卫 安装程序", style, x, y, ww, wh, 0, 0, uintptr(unsafe.Pointer(st)))
	if hwnd == 0 {
		messageBox(0, "无法创建安装窗口。", "被控守卫 安装程序", MB_ICONERROR|MB_OK)
		return
	}
	st.hwnd = hwnd
	one := int32(1)
	if r, _, _ := pDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE, uintptr(unsafe.Pointer(&one)), 4); r != 0 {
		pDwmSetWindowAttribute.Call(hwnd, DWMWA_USE_IMMERSIVE_DARK_MODE_OLD, uintptr(unsafe.Pointer(&one)), 4)
	}
	rcAttr := int32(DWMWCP_ROUND)
	pDwmSetWindowAttribute.Call(hwnd, DWMWA_WINDOW_CORNER_PREFERENCE, uintptr(unsafe.Pointer(&rcAttr)), 4)
	pShowWindow.Call(hwnd, SW_SHOWNORMAL)
	pSetForegroundWindow.Call(hwnd)
	pUpdateWindow.Call(hwnd)

	if v, ok := argVal(args, "--shot"); ok {
		setupShotPath = v
		dly := argIntDefault(args, "--shot-delay-ms", 900)
		time.AfterFunc(time.Duration(dly)*time.Millisecond, func() {
			pPostMessageW.Call(hwnd, WM_APP+9, 0, 0)
		})
		if rs := argIntDefault(args, "--run-seconds", 0); rs > 0 {
			time.AfterFunc(time.Duration(rs)*time.Second, func() {
				pPostMessageW.Call(hwnd, WM_APP+10, 0, 0)
			})
		}
	}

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
