package main

// winmm waveOut API (used by sound.go)
var (
	pwaveOutOpen            = winmm.NewProc("waveOutOpen")
	pwaveOutClose           = winmm.NewProc("waveOutClose")
	pwaveOutPrepareHeader   = winmm.NewProc("waveOutPrepareHeader")
	pwaveOutUnprepareHeader = winmm.NewProc("waveOutUnprepareHeader")
	pwaveOutWrite           = winmm.NewProc("waveOutWrite")
	pwaveOutReset           = winmm.NewProc("waveOutReset")
	pwaveOutGetNumDevs      = winmm.NewProc("waveOutGetNumDevs")
)

// extra user32 / iphlpapi procs used across the app
var (
	pRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	pAttachThreadInput      = user32.NewProc("AttachThreadInput")
	pBringWindowToTop       = user32.NewProc("BringWindowToTop")
	pkeybd_event            = user32.NewProc("keybd_event")
	pAdjustWindowRectEx     = user32.NewProc("AdjustWindowRectEx")

	pGetExtendedUdpTable = iphlpapi.NewProc("GetExtendedUdpTable")
	pGetExtendedTcpTable = iphlpapi.NewProc("GetExtendedTcpTable")

	pCoCreateInstance = ole32.NewProc("CoCreateInstance")
)

func defWindowProc(hwnd, msg, wp, lp uintptr) uintptr {
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}
