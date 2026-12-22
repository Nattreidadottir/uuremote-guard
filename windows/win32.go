package main

import (
	"syscall"
	"unsafe"
)

// ---------------------------------------------------------------------------
// DLLs & procs
// ---------------------------------------------------------------------------

var (
	user32     = syscall.NewLazyDLL("user32.dll")
	gdi32      = syscall.NewLazyDLL("gdi32.dll")
	kernel32   = syscall.NewLazyDLL("kernel32.dll")
	shell32    = syscall.NewLazyDLL("shell32.dll")
	msimg32    = syscall.NewLazyDLL("msimg32.dll")
	winmm      = syscall.NewLazyDLL("winmm.dll")
	iphlpapi   = syscall.NewLazyDLL("iphlpapi.dll")
	ntdll      = syscall.NewLazyDLL("ntdll.dll")
	dwmapi     = syscall.NewLazyDLL("dwmapi.dll")
	advapi32   = syscall.NewLazyDLL("advapi32.dll")
	ole32      = syscall.NewLazyDLL("ole32.dll")
	shcore     = syscall.NewLazyDLL("shcore.dll")
)

// user32
var (
	pRegisterClassExW        = user32.NewProc("RegisterClassExW")
	pUnregisterClassW        = user32.NewProc("UnregisterClassW")
	pCreateWindowExW         = user32.NewProc("CreateWindowExW")
	pDestroyWindow           = user32.NewProc("DestroyWindow")
	pDefWindowProcW          = user32.NewProc("DefWindowProcW")
	pShowWindow              = user32.NewProc("ShowWindow")
	pUpdateWindow            = user32.NewProc("UpdateWindow")
	pGetMessageW             = user32.NewProc("GetMessageW")
	pTranslateMessage        = user32.NewProc("TranslateMessage")
	pDispatchMessageW        = user32.NewProc("DispatchMessageW")
	pPostQuitMessage         = user32.NewProc("PostQuitMessage")
	pPostMessageW            = user32.NewProc("PostMessageW")
	pSendMessageW            = user32.NewProc("SendMessageW")
	pSetTimer                = user32.NewProc("SetTimer")
	pKillTimer               = user32.NewProc("KillTimer")
	pInvalidateRect          = user32.NewProc("InvalidateRect")
	pBeginPaint              = user32.NewProc("BeginPaint")
	pEndPaint                = user32.NewProc("EndPaint")
	pGetClientRect           = user32.NewProc("GetClientRect")
	pGetWindowRect           = user32.NewProc("GetWindowRect")
	pGetDC                   = user32.NewProc("GetDC")
	pReleaseDC               = user32.NewProc("ReleaseDC")
	pLoadCursorW             = user32.NewProc("LoadCursorW")
	pLoadIconW               = user32.NewProc("LoadIconW")
	pSetCursor               = user32.NewProc("SetCursor")
	pSetCursorPos            = user32.NewProc("SetCursorPos")
	pGetCursorPos            = user32.NewProc("GetCursorPos")
	pTrackMouseEvent         = user32.NewProc("TrackMouseEvent")
	pSetForegroundWindow     = user32.NewProc("SetForegroundWindow")
	pGetForegroundWindow     = user32.NewProc("GetForegroundWindow")
	pSetFocus                = user32.NewProc("SetFocus")
	pSetActiveWindow         = user32.NewProc("SetActiveWindow")
	pSetWindowPos            = user32.NewProc("SetWindowPos")
	pSetWindowLongPtrW       = user32.NewProc("SetWindowLongPtrW")
	pGetWindowLongPtrW       = user32.NewProc("GetWindowLongPtrW")
	pGetWindowTextW          = user32.NewProc("GetWindowTextW")
	pGetClassNameW           = user32.NewProc("GetClassNameW")
	pGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	pIsWindowVisible         = user32.NewProc("IsWindowVisible")
	pIsWindow               = user32.NewProc("IsWindow")
	pIsIconic                = user32.NewProc("IsIconic")
	pEnumWindows             = user32.NewProc("EnumWindows")
	pEnumDisplayMonitors     = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW         = user32.NewProc("GetMonitorInfoW")
	pMonitorFromWindow       = user32.NewProc("MonitorFromWindow")
	pMonitorFromPoint        = user32.NewProc("MonitorFromPoint")
	pGetSystemMetrics        = user32.NewProc("GetSystemMetrics")
	pGetDpiForWindow         = user32.NewProc("GetDpiForWindow")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware      = user32.NewProc("SetProcessDPIAware")
	pRegisterHotKey          = user32.NewProc("RegisterHotKey")
	pUnregisterHotKey        = user32.NewProc("UnregisterHotKey")
	pSetCapture              = user32.NewProc("SetCapture")
	pReleaseCapture          = user32.NewProc("ReleaseCapture")
	pMessageBoxW             = user32.NewProc("MessageBoxW")
	pUpdateLayeredWindow     = user32.NewProc("UpdateLayeredWindow")
	pSetWindowRgn            = user32.NewProc("SetWindowRgn")
	pFindWindowW             = user32.NewProc("FindWindowW")
	pCreateIconIndirect      = user32.NewProc("CreateIconIndirect")
	pDestroyIcon             = user32.NewProc("DestroyIcon")
	pDrawIconEx              = user32.NewProc("DrawIconEx")
	pFillRect                = user32.NewProc("FillRect")
	pClientToScreen          = user32.NewProc("ClientToScreen")
	pScreenToClient          = user32.NewProc("ScreenToClient")
	pGetKeyState             = user32.NewProc("GetKeyState")
	pGetCursorInfo           = user32.NewProc("GetCursorInfo")
	pWindowFromPoint         = user32.NewProc("WindowFromPoint")
	pGetWindow                = user32.NewProc("GetWindow")
	pRedrawWindow             = user32.NewProc("RedrawWindow")
	pOpenClipboard           = user32.NewProc("OpenClipboard")
	pEmptyClipboard          = user32.NewProc("EmptyClipboard")
	pSetClipboardData        = user32.NewProc("SetClipboardData")
	pCloseClipboard          = user32.NewProc("CloseClipboard")
	pCreatePopupMenu         = user32.NewProc("CreatePopupMenu")
	pAppendMenuW             = user32.NewProc("AppendMenuW")
	pDestroyMenu             = user32.NewProc("DestroyMenu")
	pTrackPopupMenu          = user32.NewProc("TrackPopupMenu")
	pSetMenuDefaultItem      = user32.NewProc("SetMenuDefaultItem")
	pGetWindowLongW          = user32.NewProc("GetWindowLongW")
	pShowOwnedPopups         = user32.NewProc("ShowOwnedPopups")
	pDrawTextW               = user32.NewProc("DrawTextW")
)

// gdi32
var (
	pCreateCompatibleDC      = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC                = gdi32.NewProc("DeleteDC")
	pCreateDIBSection        = gdi32.NewProc("CreateDIBSection")
	pSelectObject            = gdi32.NewProc("SelectObject")
	pDeleteObject            = gdi32.NewProc("DeleteObject")
	pCreateFontW             = gdi32.NewProc("CreateFontW")
	pCreateSolidBrush        = gdi32.NewProc("CreateSolidBrush")
	pCreatePen               = gdi32.NewProc("CreatePen")
	pExtCreatePen            = gdi32.NewProc("ExtCreatePen")
	pSetBkMode               = gdi32.NewProc("SetBkMode")
	pSetTextColor            = gdi32.NewProc("SetTextColor")
	pSetBkColor              = gdi32.NewProc("SetBkColor")
	pTextOutW                = gdi32.NewProc("TextOutW")
	pGetTextExtentPoint32W   = gdi32.NewProc("GetTextExtentPoint32W")
	pGetTextFaceW            = gdi32.NewProc("GetTextFaceW")
	pRoundRect               = gdi32.NewProc("RoundRect")
	pRectangle               = gdi32.NewProc("Rectangle")
	pPolygon                 = gdi32.NewProc("Polygon")
	pEllipse                 = gdi32.NewProc("Ellipse")
	pMoveToEx                = gdi32.NewProc("MoveToEx")
	pLineTo                  = gdi32.NewProc("LineTo")
	pBitBlt                  = gdi32.NewProc("BitBlt")
	pStretchBlt              = gdi32.NewProc("StretchBlt")
	pSetStretchBltMode       = gdi32.NewProc("SetStretchBltMode")
	pSetBrushOrgEx           = gdi32.NewProc("SetBrushOrgEx")
	pCreateBitmap            = gdi32.NewProc("CreateBitmap")
	pGdiFlush                = gdi32.NewProc("GdiFlush")
	pGetDeviceCaps           = gdi32.NewProc("GetDeviceCaps")
	pCreateRoundRectRgn      = gdi32.NewProc("CreateRoundRectRgn")
	pSetWindowRgnGdi         = gdi32.NewProc("SetWindowRgn")
	pFrameRgn                = gdi32.NewProc("FrameRgn")
	pFillRgn                 = gdi32.NewProc("FillRgn")
	pSaveDC                  = gdi32.NewProc("SaveDC")
	pRestoreDC               = gdi32.NewProc("RestoreDC")
	pCreatePatternBrush      = gdi32.NewProc("CreatePatternBrush")
	pSetPixel                = gdi32.NewProc("SetPixel")
	pGetPixel                = gdi32.NewProc("GetPixel")
	pAlphaBlendGdi           = msimg32.NewProc("AlphaBlend")
	pGradientFill            = msimg32.NewProc("GradientFill")
	pTransparentBlt          = msimg32.NewProc("TransparentBlt")
)

// kernel32
var (
	pGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	pCreateMutexW            = kernel32.NewProc("CreateMutexW")
	pCreateEventW            = kernel32.NewProc("CreateEventW")
	pOpenEventW              = kernel32.NewProc("OpenEventW")
	pSetEvent                = kernel32.NewProc("SetEvent")
	pWaitForSingleObject     = kernel32.NewProc("WaitForSingleObject")
	pGetLastError            = kernel32.NewProc("GetLastError")
	pOpenProcess             = kernel32.NewProc("OpenProcess")
	pTerminateProcess        = kernel32.NewProc("TerminateProcess")
	pCloseHandle             = kernel32.NewProc("CloseHandle")
	pQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	pGetTickCount64          = kernel32.NewProc("GetTickCount64")
	pGetCurrentProcessId     = kernel32.NewProc("GetCurrentProcessId")
	pGetCurrentThreadId      = kernel32.NewProc("GetCurrentThreadId")
	pCreateToolhelp32Snapshot = kernel32.NewProc("CreateToolhelp32Snapshot")
	pProcess32FirstW         = kernel32.NewProc("Process32FirstW")
	pProcess32NextW          = kernel32.NewProc("Process32NextW")
	pAttachConsole           = kernel32.NewProc("AttachConsole")
	pAllocConsole            = kernel32.NewProc("AllocConsole")
	pSetConsoleOutputCP      = kernel32.NewProc("SetConsoleOutputCP")
	pGetStdHandle            = kernel32.NewProc("GetStdHandle")
	pGetConsoleMode          = kernel32.NewProc("GetConsoleMode")
	pLocalFree               = kernel32.NewProc("LocalFree")
	pProcessIdToSessionId    = kernel32.NewProc("ProcessIdToSessionId")
	pGetCurrentProcess       = kernel32.NewProc("GetCurrentProcess")
	pIsWow64Process          = kernel32.NewProc("IsWow64Process")
)

// shell32 / advapi32 / dwmapi / ntdll / ole32
var (
	pShell_NotifyIconW       = shell32.NewProc("Shell_NotifyIconW")
	pShellExecuteW           = shell32.NewProc("ShellExecuteW")
	pSHGetFolderPathW        = shell32.NewProc("SHGetFolderPathW")
	pRegCreateKeyExW         = advapi32.NewProc("RegCreateKeyExW")
	pRegOpenKeyExW           = advapi32.NewProc("RegOpenKeyExW")
	pRegSetValueExW          = advapi32.NewProc("RegSetValueExW")
	pRegQueryValueExW        = advapi32.NewProc("RegQueryValueExW")
	pRegDeleteValueW         = advapi32.NewProc("RegDeleteValueW")
	pRegCloseKey             = advapi32.NewProc("RegCloseKey")
	pDwmSetWindowAttribute   = dwmapi.NewProc("DwmSetWindowAttribute")
	pNtQuerySystemInformation = ntdll.NewProc("NtQuerySystemInformation")
	pCoInitializeEx          = ole32.NewProc("CoInitializeEx")
	pCoUninitialize          = ole32.NewProc("CoUninitialize")
	pGetDpiForMonitor        = shcore.NewProc("GetDpiForMonitor")
)

// ---------------------------------------------------------------------------
// Win32 types
// ---------------------------------------------------------------------------

type point struct{ X, Y int32 }
type size struct{ CX, CY int32 }
type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) w() int32 { return r.Right - r.Left }
func (r rect) h() int32 { return r.Bottom - r.Top }
func (r rect) contains(x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

type msgStruct struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]uint32
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

type notifyIconDataW struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

type monitorInfoEx struct {
	cbSize    uint32
	rcMonitor rect
	rcWork    rect
	dwFlags   uint32
	szDevice  [32]uint16
}

type trivertex struct {
	X, Y                   int32
	Red, Green, Blue, Alpha uint16
}

type gradientRect struct {
	UpperLeft, LowerRight uint32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type waveFormatEx struct {
	FormatTag      uint16
	Channels       uint16
	SamplesPerSec  uint32
	AvgBytesPerSec uint32
	BlockAlign     uint16
	BitsPerSample  uint16
	CbSize         uint16
}

type waveHdr struct {
	Data          uintptr
	BufferLength  uint32
	BytesRecorded uint32
	User          uintptr
	Flags         uint32
	Loops         uint32
	Next          uintptr
	Reserved      uintptr
}

type processEntry32W struct {
	Size            uint32
	CntUsage        uint32
	ProcessID       uint32
	DefaultHeapID   uintptr
	ModuleID        uint32
	CntThreads      uint32
	ParentProcessID uint32
	PriClassBase    int32
	Flags           uint32
	ExeFile         [260]uint16
}

// ---------------------------------------------------------------------------
// Constants
// ---------------------------------------------------------------------------

const (
	WM_NULL          = 0x0000
	WM_CREATE        = 0x0001
	WM_DESTROY       = 0x0002
	WM_SIZE          = 0x0005
	WM_ACTIVATE      = 0x0006
	WM_SETFOCUS      = 0x0007
	WM_KILLFOCUS     = 0x0008
	WM_SETTEXT       = 0x000C
	WM_PAINT         = 0x000F
	WM_CLOSE         = 0x0010
	WM_QUIT          = 0x0012
	WM_ERASEBKGND    = 0x0014
	WM_SHOWWINDOW    = 0x0018
	WM_DISPLAYCHANGE = 0x007E
	WM_KEYDOWN       = 0x0100
	WM_KEYUP         = 0x0101
	WM_CHAR          = 0x0102
	WM_TIMER         = 0x0113
	WM_MOUSEMOVE     = 0x0200
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_MOUSEWHEEL    = 0x020A
	WM_CAPTURECHANGED = 0x0215
	WM_MOUSELEAVE    = 0x02A3
	WM_DPICHANGED    = 0x02E0
	WM_HOTKEY        = 0x0312
	WM_APP           = 0x8000
	WM_TRAYICON      = WM_APP + 1
)

const (
	WS_POPUP         = 0x80000000
	WS_CHILD         = 0x40000000
	WS_MINIMIZEBOX   = 0x00020000
	WS_SYSMENU       = 0x00080000
	WS_CAPTION       = 0x00C00000
	WS_VISIBLE       = 0x10000000
	WS_CLIPCHILDREN  = 0x02000000
	WS_CLIPSIBLINGS  = 0x04000000
	WS_EX_TOPMOST    = 0x00000008
	WS_EX_TRANSPARENT = 0x00000020
	WS_EX_TOOLWINDOW = 0x00000080
	WS_EX_APPWINDOW  = 0x00040000
	WS_EX_LAYERED    = 0x00080000
	WS_EX_NOACTIVATE = 0x08000000
)

const (
	SW_HIDE          = 0
	SW_SHOWNORMAL    = 1
	SW_SHOWNOACTIVATE = 4
	SW_SHOW          = 5
	SW_SHOWNA        = 8
	SW_RESTORE       = 9
)

const (
	SWP_NOSIZE        = 0x0001
	SWP_NOMOVE        = 0x0002
	SWP_NOZORDER      = 0x0004
	SWP_NOACTIVATE    = 0x0010
	SWP_SHOWWINDOW    = 0x0040
	SWP_HIDEWINDOW    = 0x0080
	HWND_TOPMOST      = ^uintptr(0)
	HWND_NOTOPMOST    = ^uintptr(1)
	HWND_TOP          = 0
	HWND_MESSAGE      = ^uintptr(2)
	GWLP_USERDATA     = ^uintptr(20)
	GWL_STYLE         = ^uintptr(15)
	GWL_EXSTYLE       = ^uintptr(19)
)

const (
	SRCCOPY        = 0x00CC0020
	CAPTUREBLT     = 0x40000000
	BLACKNESS      = 0x00000042
	DIB_RGB_COLORS = 0
	TRANSPARENT    = 1

	PS_SOLID      = 0
	PS_GEOMETRIC  = 0x00010000
	PS_ENDCAP_FLAT = 0x00000200
	PS_JOIN_ROUND = 0x00002000
	PS_JOIN_MITER = 0x00004000
	PS_ENDCAP_ROUND = 0x00000000

	DT_LEFT       = 0x00000000
	DT_CENTER     = 0x00000001
	DT_RIGHT      = 0x00000002
	DT_VCENTER    = 0x00000004
	DT_WORDBREAK  = 0x00000010
	DT_SINGLELINE = 0x00000020
	DT_EXPANDTABS = 0x00000040
	DT_NOPREFIX   = 0x00000800
	DT_END_ELLIPSIS = 0x00008000
	DT_PATH_ELLIPSIS = 0x00004000
	DT_CALCRECT   = 0x00000400
	DT_EDITCONTROL = 0x00002000

	HALFTONE      = 4
	COLORONCOLOR  = 3

	AC_SRC_OVER  = 0
	AC_SRC_ALPHA = 1
	ULW_ALPHA    = 2

	GRADIENT_FILL_RECT_H = 0
	GRADIENT_FILL_RECT_V = 1

	MB_OK              = 0x00000000
	MB_ICONWARNING     = 0x00000030
	MB_ICONINFORMATION = 0x00000040
	MB_ICONERROR       = 0x00000010
	MB_TOPMOST         = 0x00040000
	MB_SETFOREGROUND   = 0x00010000

	NIM_ADD    = 0
	NIM_MODIFY = 1
	NIM_DELETE = 2
	NIF_MESSAGE = 0x01
	NIF_ICON    = 0x02
	NIF_TIP     = 0x04
	NIF_INFO    = 0x10

	MF_STRING   = 0x0
	MF_GRAYED   = 0x1
	MF_CHECKED  = 0x8
	MF_SEPARATOR = 0x800
	MF_POPUP    = 0x10
	TPM_RETURNCMD = 0x0100
	TPM_RIGHTBUTTON = 0x0002
	TPM_NONOTIFY = 0x0080
	TPM_LEFTALIGN = 0

	MOD_ALT       = 0x0001
	MOD_CONTROL   = 0x0002
	MOD_NOREPEAT  = 0x4000
	VK_ESCAPE     = 0x1B
	VK_RETURN     = 0x0D
	VK_TAB        = 0x09
	VK_SPACE      = 0x20
	VK_END        = 0x23
	VK_HOME       = 0x24
	VK_LEFT       = 0x25
	VK_UP         = 0x26
	VK_RIGHT      = 0x27
	VK_DOWN       = 0x28
	VK_PRIOR      = 0x21
	VK_NEXT       = 0x22
	VK_BACK       = 0x08
	VK_DELETE     = 0x2E
	VK_F5         = 0x74

	SM_XVIRTUALSCREEN  = 76
	SM_YVIRTUALSCREEN  = 77
	SM_CXVIRTUALSCREEN = 78
	SM_CYVIRTUALSCREEN = 79
	SM_CXSCREEN        = 0
	SM_CYSCREEN        = 1
	SM_CMONITORS       = 80
	SM_REMOTESESSION   = 0x1000

	IDC_ARROW = 32512
	IDC_HAND  = 32649
	IDC_IBEAM = 32513

	MONITORINFOF_PRIMARY = 1

	PROCESS_TERMINATE = 0x0001
	PROCESS_QUERY_LIMITED_INFORMATION = 0x1000

	STATUS_INFO_LENGTH_MISMATCH = 0xC0000004

	ERROR_ALREADY_EXISTS = 183
	ERROR_BUFFER_OVERFLOW = 122
	ERROR_MORE_DATA = 234
	ERROR_INSUFFICIENT_BUFFER = 122
	ERROR_FILE_NOT_FOUND = 2
	ERROR_ACCESS_DENIED = 5

	DWMWA_USE_IMMERSIVE_DARK_MODE        = 20
	DWMWA_USE_IMMERSIVE_DARK_MODE_OLD    = 19
	DWMWA_WINDOW_CORNER_PREFERENCE       = 33
	DWMWCP_ROUND                         = 2

	WM_CTLCOLORSTATIC = 0x0138
)

// ---------------------------------------------------------------------------
// Small helpers
// ---------------------------------------------------------------------------

func u16p(s string) *uint16 {
	p, err := syscall.UTF16PtrFromString(s)
	if err != nil {
		// strip NULs
		b := []rune(s)
		out := make([]uint16, 0, len(b))
		for _, r := range b {
			if r != 0 {
				out = append(out, uint16(r))
			}
		}
		out = append(out, 0)
		return &out[0]
	}
	return p
}

func goStr(p *uint16) string {
	if p == nil {
		return ""
	}
	return syscall.UTF16ToString((*[1 << 20]uint16)(unsafe.Pointer(p))[:])
}

func loWord(v uintptr) int32   { return int32(uint16(v & 0xffff)) }
func hiWord(v uintptr) int32   { return int32(uint16((v >> 16) & 0xffff)) }
func signedLo(v uintptr) int32 { return int32(int16(v & 0xffff)) }
func signedHi(v uintptr) int32 { return int32(int16((v >> 16) & 0xffff)) }

// colorref builds a COLORREF (0x00BBGGRR).
func colorref(r, g, b byte) uintptr {
	return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16
}

func hexColor(v uint32) uintptr {
	return colorref(byte(v>>16), byte(v>>8), byte(v))
}

func mkHinstance() uintptr {
	h, _, _ := pGetModuleHandleW.Call(0)
	return h
}

func registerClassEx(className string, wndProc uintptr, hCursor uintptr, hIcon uintptr, style uint32) bool {
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		style:         style,
		lpfnWndProc:   wndProc,
		hInstance:     mkHinstance(),
		hCursor:       hCursor,
		lpszClassName: u16p(className),
		hIcon:         hIcon,
		hIconSm:       hIcon,
	}
	r, _, _ := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	return r != 0
}

func createWindowEx(exStyle uint32, className string, title string, style uint32, x, y, w, h int32, parent, hmenu, param uintptr) uintptr {
	r, _, _ := pCreateWindowExW.Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(u16p(className))), uintptr(unsafe.Pointer(u16p(title))),
		uintptr(style), uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent, hmenu, mkHinstance(), param,
	)
	return r
}

func winLong(hwnd uintptr, idx uintptr) uintptr {
	r, _, _ := pGetWindowLongPtrW.Call(hwnd, idx)
	return r
}

func setWinLong(hwnd uintptr, idx uintptr, v uintptr) {
	pSetWindowLongPtrW.Call(hwnd, idx, v)
}

func messageBox(hwnd uintptr, text, caption string, flags uint32) int32 {
	r, _, _ := pMessageBoxW.Call(hwnd, uintptr(unsafe.Pointer(u16p(text))), uintptr(unsafe.Pointer(u16p(caption))), uintptr(flags))
	return int32(r)
}

func shellExecute(hwnd uintptr, verb, file, params string, show int32) bool {
	var verbP, paramP *uint16
	if verb != "" {
		verbP = u16p(verb)
	}
	if params != "" {
		paramP = u16p(params)
	}
	r, _, _ := pShellExecuteW.Call(hwnd, uintptr(unsafe.Pointer(verbP)), uintptr(unsafe.Pointer(u16p(file))), uintptr(unsafe.Pointer(paramP)), 0, uintptr(show))
	return r > 32
}

func copyUTF16(dst []uint16, s string) {
	u := syscall.StringToUTF16(s)
	if len(u) > len(dst) {
		u = u[:len(dst)]
	}
	copy(dst, u)
}

func gdiFlush() { pGdiFlush.Call() }
