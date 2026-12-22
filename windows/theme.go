package main

// Visual identity shared by the settings window, tray menu and overlays.
const (
	colBg         = 0xFF17191E
	colSide       = 0xFF101216
	colCard       = 0xFF1E2128
	colCardHover  = 0xFF252932
	colCardPress  = 0xFF1A1D24
	colBorder     = 0xFF2A2E38
	colBorderSoft = 0xFF232730
	colText       = 0xFFF2F3F5
	colTextDim    = 0xFF9BA1AC
	colTextFaint  = 0xFF6E7683
	colRed        = 0xFFE5484D
	colRedBright  = 0xFFFF5A5F
	colRedDark    = 0xFFB3202B
	colGreen      = 0xFF3DDC97
	colYellow     = 0xFFFFD60A
	colBlue       = 0xFF4C9AFF
	colBlueDark   = 0xFF1F3A5F
	colAmberBg    = 0xFF3A2E12
	colGreenBg    = 0xFF14322A

	faceUI   = "Microsoft YaHei UI"
	faceMono = "Consolas"

	classNameFull = "UURemoteGuardFullWnd"
	classNameEdge = "UURemoteGuardEdgeWnd"
	classNameHud  = "UURemoteGuardHudWnd"
	classNameCorner = "UURemoteGuardCornerWnd"
	classNameMain = "UURemoteGuardMainWnd"
	classNameTray = "UURemoteGuardTrayWnd"
)

var (
	gCursorArrow uintptr
	gCursorHand  uintptr
)

func loadCursors() {
	gCursorArrow, _, _ = pLoadCursorW.Call(0, uintptr(IDC_ARROW))
	gCursorHand, _, _ = pLoadCursorW.Call(0, uintptr(IDC_HAND))
}

func lerpColor(c1, c2 uint32, t float64) uint32 {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	ch := func(a, b uint32) uint32 {
		f := float64(a&0xff)*(1-t) + float64(b&0xff)*t
		return uint32(f + 0.5)
	}
	return 0xFF000000 | ch(c1>>16, c2>>16)<<16 | ch(c1>>8, c2>>8)<<8 | ch(c1, c2)
}

// dimColor multiplies the alpha channel by f (0..1).
func alphaColor(c uint32, f float64) uint32 {
	if f < 0 {
		f = 0
	} else if f > 1 {
		f = 1
	}
	a := uint32(float64((c>>24)&0xff)*f + 0.5)
	return a<<24 | c&0x00FFFFFF
}

func withAlpha(c uint32, a byte) uint32 { return uint32(a)<<24 | c&0x00FFFFFF }
