package main

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

// ---------------------------------------------------------------------------
// Tunables (all detection thresholds live here)
// ---------------------------------------------------------------------------

const (
	learnTicks      = 6     // baseline learning window (ticks = seconds)
	enterScoreImmed = 5.0   // single-tick score that triggers immediately
	enterScoreSust  = 4.0   // score that must hold for enterSustainTicks
	enterSustainTick = 2
	exitScore       = 1.5   // score below which we count toward exit
	exitTicks       = 4     // consecutive low ticks before exiting controlled state
	udpStableTicks  = 8     // consecutive quiet ticks with UDP shift before adopting new UDP baseline

	weightUDPNew   = 3.0 // new UDP socket (media stream)
	weightTCP1     = 2.0 // one extra established TCP connection
	weightTCP2     = 3.0 // two or more extra established TCP connections
	cpuHigh        = 0.15
	cpuMid         = 0.05
	cpuLow         = 0.02
	thrHighExtra   = 12
	thrLowExtra    = 6
	weightWin      = 1.5

	// controlling others (this PC controls a remote device, main GUI process busy)
	ctrlEnterImmed = 5.0
	ctrlEnterSust  = 4.0
	ctrlExitScore  = 1.5
	ctrlExitTicks  = 4
)

// ---------------------------------------------------------------------------
// Signal / score types
// ---------------------------------------------------------------------------

type Signal struct {
	Now time.Time

	ServerFound       bool
	ServerPID         uint32
	ServerName        string
	ServerCPU         float64
	ServerUDP         int
	ServerUDPPorts    []int
	ServerEstab       int
	ServerEstabRemotes []string
	ServerTCPOther    int
	ServerThreads     int
	ServerHandles     int

	SuspWin bool
	WinDesc string

	GuiFound        bool
	GuiPID          uint32
	GuiName         string
	GuiCPU          float64
	GuiUDP          int
	GuiUDPPorts     []int
	GuiEstab        int
	GuiEstabNonWeb  int
	GuiEstabRemotes []string
	GuiThreads      int
	GuiHandles      int
}

type ScoreDetail struct {
	UDPExtra    int
	TCPExtra    int
	ThreadExtra int
	UDPPts      float64
	TCPPts      float64
	CPUPts      float64
	ThrPts      float64
	WinPts      float64
	Total       float64
}

func (d ScoreDetail) evidence(sig Signal) string {
	var items []string
	if d.UDPPts > 0 {
		items = append(items, "UDP 媒体流")
	}
	if d.TCPExtra >= 2 {
		items = append(items, fmt.Sprintf("额外网络连接 %d 条", d.TCPExtra))
	} else if d.TCPExtra == 1 {
		items = append(items, "新增网络连接 1 条")
	}
	if sig.ServerCPU > cpuLow {
		items = append(items, fmt.Sprintf("CPU %.1f%%", sig.ServerCPU*100))
	}
	if d.ThrPts > 0 {
		items = append(items, fmt.Sprintf("线程 +%d", d.ThreadExtra))
	}
	if sig.SuspWin {
		items = append(items, "被控状态窗口")
	}
	if len(items) == 0 {
		return "暂无明显被控信号"
	}
	return strings.Join(items, " · ")
}

// ---------------------------------------------------------------------------
// Baseline & monitor state
// ---------------------------------------------------------------------------

type BaseState struct {
	Has            bool
	UDPCount       int
	UDPPorts       map[int]bool
	EstabCount     int
	EstabRemotes   map[string]bool
	Threads        int

	GuiEstab     int
	GuiThreads   int
	GuiEstabRemotes map[string]bool
}

type MonState struct {
	TickCount  int
	LastTick   time.Time
	Learning   bool
	LearnTicks int
	LearnBest  *Signal

	Sig    Signal
	HasSig bool

	Base   BaseState
	Detail ScoreDetail
	Score  float64

	HighStreak int
	LowStreak  int

	Controlled bool
	Since      time.Time
	PeakScore  float64
	PeakCPU    float64

	// controlling others
	Controlling  bool
	CtrlSince    time.Time
	CtrlHigh     int
	CtrlLow      int
	CtrlScore    float64
	CtrlPeak     float64
	CtrlDetailRaw string

	udpShiftStreak int

	Paused bool // temporarily pause guarding (no new alerts / transitions)
}

// ---------------------------------------------------------------------------
// Win32 process / socket sampling
// ---------------------------------------------------------------------------

type procEntry struct {
	pid, ppid, threads uint32
	name               string
}

type sysProcInfo struct {
	cpuSec  float64
	handles uint32
	threads uint32
	session uint32
	ppid    uint32
}

type PROCESSENTRY32W struct {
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

func listProcesses() []procEntry {
	var out []procEntry
	snap, _, _ := pCreateToolhelp32Snapshot.Call(0x2, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return out
	}
	defer pCloseHandle.Call(snap)
	var pe PROCESSENTRY32W
	pe.Size = uint32(unsafe.Sizeof(pe))
	r, _, _ := pProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	for r != 0 {
		out = append(out, procEntry{pid: pe.ProcessID, ppid: pe.ParentProcessID, threads: pe.CntThreads, name: syscall.UTF16ToString(pe.ExeFile[:])})
		r, _, _ = pProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&pe)))
	}
	return out
}

func querySystemProcs() map[uint32]sysProcInfo {
	out := map[uint32]sysProcInfo{}
	size := uint32(1 << 20)
	var buf []byte
	for tries := 0; tries < 8; tries++ {
		buf = make([]byte, size)
		var retLen uint32
		st, _, _ := pNtQuerySystemInformation.Call(5, uintptr(unsafe.Pointer(&buf[0])), uintptr(size), uintptr(unsafe.Pointer(&retLen)))
		if uint32(st) == 0xC0000004 {
			size = retLen + (256 << 10)
			continue
		}
		if st != 0 {
			return out
		}
		break
	}
	off := 0
	for {
		if off+0x70 > len(buf) {
			break
		}
		b := buf[off:]
		next := int(binary.LittleEndian.Uint32(b[0:4]))
		threads := binary.LittleEndian.Uint32(b[4:8])
		user := int64(binary.LittleEndian.Uint64(b[0x28:0x30]))
		kern := int64(binary.LittleEndian.Uint64(b[0x30:0x38]))
		pid := uint64(binary.LittleEndian.Uint64(b[0x50:0x58]))
		ppid := uint64(binary.LittleEndian.Uint64(b[0x58:0x60]))
		hnd := binary.LittleEndian.Uint32(b[0x60:0x64])
		sess := binary.LittleEndian.Uint32(b[0x64:0x68])
		out[uint32(pid)] = sysProcInfo{cpuSec: float64(user+kern) * 1e-7, handles: hnd, threads: threads, session: sess, ppid: uint32(ppid)}
		if next == 0 {
			break
		}
		off += next
	}
	return out
}

type sockRow struct {
	proto      string
	localAddr  string
	localPort  int
	remoteAddr string
	remotePort int
	state      uint32
	pid        uint32
}

func portOf(v uint32) int { return int(((v & 0xff) << 8) | ((v >> 8) & 0xff)) }

func ipv4str(v uint32) string {
	return fmt.Sprintf("%d.%d.%d.%d", byte(v), byte(v>>8), byte(v>>16), byte(v>>24))
}

func v6str(b []byte) string {
	var parts []string
	for i := 0; i < 16; i += 2 {
		parts = append(parts, fmt.Sprintf("%x", binary.BigEndian.Uint16(b[i:i+2])))
	}
	return strings.Join(parts, ":")
}

func getNetTable(fn *syscall.LazyProc, af int, tableClass uintptr) []byte {
	var size uint32
	fn.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(af), tableClass, 0)
	if size == 0 {
		size = 64 << 10
	}
	for tries := 0; tries < 5; tries++ {
		buf := make([]byte, size+8192)
		sz := uint32(len(buf))
		ret, _, _ := fn.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&sz)), 0, uintptr(af), tableClass, 0)
		if ret == 0 {
			return buf[:sz]
		}
		if ret == 122 { // ERROR_INSUFFICIENT_BUFFER
			size = sz
			continue
		}
		return nil
	}
	return nil
}

func udpRows() []sockRow {
	var out []sockRow
	// IPv4 MIB_UDPROW_OWNER_PID = 12 bytes
	if buf := getNetTable(pGetExtendedUdpTable, 2, 1); len(buf) >= 4 {
		n := int(binary.LittleEndian.Uint32(buf[:4]))
		for i := 0; i < n; i++ {
			off := 4 + i*12
			if off+12 > len(buf) {
				break
			}
			out = append(out, sockRow{
				proto: "udp4", localAddr: ipv4str(binary.LittleEndian.Uint32(buf[off:])),
				localPort: portOf(binary.LittleEndian.Uint32(buf[off+4:])),
				pid:       binary.LittleEndian.Uint32(buf[off+8:]),
			})
		}
	}
	// IPv6 MIB_UDP6ROW_OWNER_PID = 28 bytes
	if buf := getNetTable(pGetExtendedUdpTable, 23, 1); len(buf) >= 4 {
		n := int(binary.LittleEndian.Uint32(buf[:4]))
		for i := 0; i < n; i++ {
			off := 4 + i*28
			if off+28 > len(buf) {
				break
			}
			out = append(out, sockRow{
				proto: "udp6", localAddr: v6str(buf[off : off+16]),
				localPort: portOf(binary.LittleEndian.Uint32(buf[off+20:])),
				pid:       binary.LittleEndian.Uint32(buf[off+24:]),
			})
		}
	}
	return out
}

func tcpRows() []sockRow {
	var out []sockRow
	// IPv4 MIB_TCPROW_OWNER_PID = 24 bytes
	if buf := getNetTable(pGetExtendedTcpTable, 2, 5); len(buf) >= 4 {
		n := int(binary.LittleEndian.Uint32(buf[:4]))
		for i := 0; i < n; i++ {
			off := 4 + i*24
			if off+24 > len(buf) {
				break
			}
			out = append(out, sockRow{
				proto: "tcp4", state: binary.LittleEndian.Uint32(buf[off:]),
				localAddr: ipv4str(binary.LittleEndian.Uint32(buf[off+4:])),
				localPort: portOf(binary.LittleEndian.Uint32(buf[off+8:])),
				remoteAddr: ipv4str(binary.LittleEndian.Uint32(buf[off+12:])),
				remotePort: portOf(binary.LittleEndian.Uint32(buf[off+16:])),
				pid:        binary.LittleEndian.Uint32(buf[off+20:]),
			})
		}
	}
	// IPv6 MIB_TCP6ROW_OWNER_PID = 56 bytes
	if buf := getNetTable(pGetExtendedTcpTable, 23, 5); len(buf) >= 4 {
		n := int(binary.LittleEndian.Uint32(buf[:4]))
		for i := 0; i < n; i++ {
			off := 4 + i*56
			if off+56 > len(buf) {
				break
			}
			out = append(out, sockRow{
				proto: "tcp6",
				localAddr: v6str(buf[off : off+16]),
				localPort: portOf(binary.LittleEndian.Uint32(buf[off+20:])),
				remoteAddr: v6str(buf[off+24 : off+40]),
				remotePort: portOf(binary.LittleEndian.Uint32(buf[off+44:])),
				state:      binary.LittleEndian.Uint32(buf[off+48:]),
				pid:        binary.LittleEndian.Uint32(buf[off+52:]),
			})
		}
	}
	return out
}

func tcpStateName(s uint32) string {
	switch s {
	case 1:
		return "CLOSED"
	case 2:
		return "LISTEN"
	case 3:
		return "SYN_SENT"
	case 4:
		return "SYN_RCVD"
	case 5:
		return "ESTAB"
	case 6:
		return "FIN_WAIT1"
	case 7:
		return "FIN_WAIT2"
	case 8:
		return "CLOSE_WAIT"
	case 9:
		return "CLOSING"
	case 10:
		return "LAST_ACK"
	case 11:
		return "TIME_WAIT"
	case 12:
		return "DELETE_TCB"
	}
	return fmt.Sprintf("S%d", s)
}

// ---------------------------------------------------------------------------
// Monitors
// ---------------------------------------------------------------------------

type MonitorInfo struct {
	Rc      rect
	Work    rect
	Primary bool
	DPI     int
	Device  string
}

var (
	monEnumOut   []MonitorInfo
	monEnumCount int
	monEnumCb    = syscall.NewCallback(monEnumProc)
)

func monEnumProc(hmon uintptr, hdc uintptr, lprc uintptr, data uintptr) uintptr {
	var mi monitorInfoEx
	mi.cbSize = uint32(unsafe.Sizeof(mi))
	r, _, _ := pGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi)))
	if r == 0 {
		return 1
	}
	dpi := 96
	var dx, dy uint32
	hr, _, _ := pGetDpiForMonitor.Call(hmon, 0, uintptr(unsafe.Pointer(&dx)), uintptr(unsafe.Pointer(&dy)))
	if hr == 0 && dx > 0 {
		dpi = int(dx)
	} else {
		screenDC, _, _ := pGetDC.Call(0)
		if screenDC != 0 {
			v, _, _ := pGetDeviceCaps.Call(screenDC, 88) // LOGPIXELSX
			pReleaseDC.Call(0, screenDC)
			if v > 0 {
				dpi = int(v)
			}
		}
	}
	monEnumOut = append(monEnumOut, MonitorInfo{
		Rc:      mi.rcMonitor,
		Work:    mi.rcWork,
		Primary: mi.dwFlags&1 != 0,
		DPI:     dpi,
		Device:  syscall.UTF16ToString(mi.szDevice[:]),
	})
	return 1
}

func getMonitors() []MonitorInfo {
	monEnumOut = nil
	pEnumDisplayMonitors.Call(0, 0, monEnumCb, 0)
	if len(monEnumOut) == 0 {
		// fallback: virtual screen as a single monitor
		monEnumOut = []MonitorInfo{{
			Rc:      rect{0, 0, int32(getSM(SM_CXSCREEN)), int32(getSM(SM_CYSCREEN))},
			Work:    rect{0, 0, int32(getSM(SM_CXSCREEN)), int32(getSM(SM_CYSCREEN))},
			Primary: true, DPI: 96, Device: "DISPLAY",
		}}
	}
	sort.SliceStable(monEnumOut, func(i, j int) bool {
		if monEnumOut[i].Primary != monEnumOut[j].Primary {
			return monEnumOut[i].Primary
		}
		return monEnumOut[i].Rc.Left < monEnumOut[j].Rc.Left
	})
	return monEnumOut
}

func getSM(idx int) int {
	r, _, _ := pGetSystemMetrics.Call(uintptr(idx))
	return int(int32(r))
}

func primaryMonitor() MonitorInfo {
	ms := getMonitors()
	for _, m := range ms {
		if m.Primary {
			return m
		}
	}
	return ms[0]
}

// ---------------------------------------------------------------------------
// Window scanning (detect suspicious "being controlled" windows for UU processes)
// ---------------------------------------------------------------------------

var (
	winScanPids   map[uint32]bool
	winScanHelper uint32
	winScanOut    []string
	winScanSusp   bool
	winScanCb     = syscall.NewCallback(winScanProc)
)

func winScanProc(h uintptr, l uintptr) uintptr {
	var pid uint32
	pGetWindowThreadProcessId.Call(h, uintptr(unsafe.Pointer(&pid)))
	if !winScanPids[pid] {
		return 1
	}
	vis, _, _ := pIsWindowVisible.Call(h)
	if vis == 0 {
		return 1
	}
	var rc rect
	pGetWindowRect.Call(h, uintptr(unsafe.Pointer(&rc)))
	w, hgt := rc.w(), rc.h()
	if w < 24 || hgt < 16 || w > 4000 || hgt > 2400 {
		return 1
	}
	var tb [256]uint16
	pGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&tb[0])), 256)
	title := syscall.UTF16ToString(tb[:])
	var cb [128]uint16
	pGetClassNameW.Call(h, uintptr(unsafe.Pointer(&cb[0])), 128)
	cls := syscall.UTF16ToString(cb[:])
	// ignore off-screen (e.g. Qt tray helper parked at -21333)
	onScreen := false
	for _, m := range monEnumOut {
		if rc.Left < m.Rc.Right && rc.Right > m.Rc.Left && rc.Top < m.Rc.Bottom && rc.Bottom > m.Rc.Top {
			onScreen = true
			break
		}
	}
	if !onScreen {
		return 1
	}
	// ignore IME / GDI+ internal windows
	if strings.HasPrefix(cls, "IME") || strings.Contains(cls, "GDI+") || strings.HasPrefix(cls, "MSCTFIME") {
		return 1
	}
	lw := strings.ToLower(title)
	susp := false
	for _, kw := range []string{"被控", "控制中", "正在被", "远程协助中", "controlled"} {
		if strings.Contains(lw, kw) {
			susp = true
		}
	}
	// A small visible window is only treated as a controlled-state hint when
	// it belongs to the helper process itself. The main GUI process (login
	// prompts, update dialogs, ...) differs across UU versions, so ignoring
	// its small windows avoids version-dependent false positives.
	if pid == winScanHelper && w <= 760 && hgt <= 240 {
		susp = true
	}
	winScanOut = append(winScanOut, fmt.Sprintf("%s %dx%d", title, w, hgt))
	if susp {
		winScanSusp = true
	}
	return 1
}

func scanUUWindows(pids []uint32, helperPID uint32) (bool, string) {
	winScanPids = map[uint32]bool{}
	for _, p := range pids {
		if p > 0 {
			winScanPids[p] = true
		}
	}
	winScanHelper = helperPID
	winScanOut = nil
	winScanSusp = false
	if len(winScanPids) == 0 {
		return false, ""
	}
	pEnumWindows.Call(winScanCb, 0)
	return winScanSusp, strings.Join(winScanOut, ", ")
}

// ---------------------------------------------------------------------------
// Process-name matching
// ---------------------------------------------------------------------------
//
// Detection never depends on where UU远程 is installed, where it keeps its
// per-user config, or on a hard-coded version string: we only look at the
// process names visible in the OS process table and at OS socket/CPU data,
// then learn this machine's own idle baseline. The helpers below classify
// both executable-name generations (UURemote* and GameViewer*) and tolerate
// version-specific casing / separators / prefixes.

func normProcName(n string) string {
	n = strings.ToLower(strings.TrimSpace(n))
	if i := strings.LastIndexAny(n, `/\`); i >= 0 {
		n = n[i+1:]
	}
	return n
}

func procCoreName(n string) string {
	return strings.TrimSuffix(normProcName(n), ".exe")
}

func compactProcName(n string) string {
	return strings.NewReplacer("_", "", "-", "", " ", "", ".", "").Replace(n)
}

func looksLikeUU(core string) bool {
	return strings.Contains(core, "uuremote") || strings.Contains(core, "gameviewer") || strings.Contains(core, "uu远程")
}

// helperRank returns 0 for unrelated processes, 3 for exact known helper
// names (UURemoteServer / GameViewerServer), 2 for close name variants.
func helperRank(name string) int {
	core := procCoreName(name)
	if core == "" || strings.Contains(core, "guard") || strings.Contains(core, "probe") ||
		strings.Contains(core, "setup") || strings.Contains(core, "uninstall") {
		return 0
	}
	switch core {
	case "gameviewerserver", "uuremoteserver":
		return 3
	}
	compact := compactProcName(core)
	if looksLikeUU(compact) && (strings.Contains(compact, "server") || strings.Contains(compact, "stream") || strings.Contains(compact, "helper")) {
		return 2
	}
	return 0
}

// guiRank classifies the main UU remote window process (used to detect when
// this PC is controlling someone else). Exact names win over variants.
func guiRank(name string) int {
	core := procCoreName(name)
	if core == "" || strings.Contains(core, "guard") {
		return 0
	}
	switch core {
	case "gameviewer", "uuremote":
		return 3
	}
	if strings.Contains(core, "server") || strings.Contains(core, "setup") || strings.Contains(core, "uninstall") ||
		strings.Contains(core, "crash") || strings.Contains(core, "update") || strings.Contains(core, "service") {
		return 0
	}
	if looksLikeUU(compactProcName(core)) {
		return 1
	}
	return 0
}

func isHelperProcessName(n string) bool { return helperRank(n) > 0 }

// pickBetterProc prefers higher rank, then the lower PID for stability.
func pickBetterProc(best *procEntry, bestRank int, p *procEntry, rank int) bool {
	if rank <= 0 {
		return false
	}
	if best == nil || rank > bestRank || (rank == bestRank && p.pid < best.pid) {
		return true
	}
	return false
}

// ---------------------------------------------------------------------------
// Sampler
// ---------------------------------------------------------------------------

type Sampler struct {
	prevCPU  map[uint32]float64
	prevWall map[uint32]time.Time
}

func newSampler() *Sampler {
	return &Sampler{prevCPU: map[uint32]float64{}, prevWall: map[uint32]time.Time{}}
}

func (sm *Sampler) cpu(pid uint32, sys map[uint32]sysProcInfo, now time.Time) float64 {
	sp, ok := sys[pid]
	if !ok {
		return 0
	}
	prev, had := sm.prevCPU[pid]
	prevT := sm.prevWall[pid]
	sm.prevCPU[pid] = sp.cpuSec
	sm.prevWall[pid] = now
	if !had {
		return 0
	}
	dt := now.Sub(prevT).Seconds()
	if dt < 0.05 {
		return 0
	}
	c := (sp.cpuSec - prev) / dt
	if c < 0 {
		c = 0
	}
	if c > 4 {
		c = 4
	}
	return c
}

// Sample collects one snapshot of all UU-related process metadata.
func (sm *Sampler) Sample(now time.Time) Signal {
	sig := Signal{Now: now}
	procs := listProcesses()
	sys := querySystemProcs()

	var srv, gui *procEntry
	srvRank, guiRankBest := 0, 0
	for i := range procs {
		if r := helperRank(procs[i].name); r > 0 {
			if pickBetterProc(srv, srvRank, &procs[i], r) {
				srv, srvRank = &procs[i], r
			}
		}
		if r := guiRank(procs[i].name); r > 0 {
			if pickBetterProc(gui, guiRankBest, &procs[i], r) {
				gui, guiRankBest = &procs[i], r
			}
		}
	}

	udps := udpRows()
	tcps := tcpRows()

	if srv != nil {
		sig.ServerFound = true
		sig.ServerPID = srv.pid
		sig.ServerName = srv.name
		sig.ServerCPU = sm.cpu(srv.pid, sys, now)
		if sp, ok := sys[srv.pid]; ok {
			sig.ServerThreads = int(sp.threads)
			sig.ServerHandles = int(sp.handles)
		} else {
			sig.ServerThreads = int(srv.threads)
		}
		for _, r := range udps {
			if r.pid == srv.pid {
				sig.ServerUDP++
				sig.ServerUDPPorts = append(sig.ServerUDPPorts, r.localPort)
			}
		}
		for _, r := range tcps {
			if r.pid != srv.pid {
				continue
			}
			if r.state == 2 { // LISTEN
				continue
			}
			if r.state == 5 { // ESTABLISHED
				sig.ServerEstab++
				sig.ServerEstabRemotes = append(sig.ServerEstabRemotes, fmt.Sprintf("%s:%d", r.remoteAddr, r.remotePort))
			} else {
				sig.ServerTCPOther++
			}
		}
	}
	if gui != nil {
		sig.GuiFound = true
		sig.GuiPID = gui.pid
		sig.GuiName = gui.name
		sig.GuiCPU = sm.cpu(gui.pid, sys, now)
		if sp, ok := sys[gui.pid]; ok {
			sig.GuiThreads = int(sp.threads)
			sig.GuiHandles = int(sp.handles)
		} else {
			sig.GuiThreads = int(gui.threads)
		}
		for _, r := range udps {
			if r.pid == gui.pid {
				sig.GuiUDP++
				sig.GuiUDPPorts = append(sig.GuiUDPPorts, r.localPort)
			}
		}
		for _, r := range tcps {
			if r.pid != gui.pid || r.state != 5 {
				continue
			}
			sig.GuiEstab++
			rem := fmt.Sprintf("%s:%d", r.remoteAddr, r.remotePort)
			sig.GuiEstabRemotes = append(sig.GuiEstabRemotes, rem)
			if r.remotePort != 443 {
				sig.GuiEstabNonWeb++
			}
		}
	}

	var pids []uint32
	if sig.ServerFound {
		pids = append(pids, sig.ServerPID)
	}
	if sig.GuiFound {
		pids = append(pids, sig.GuiPID)
	}
	sig.SuspWin, sig.WinDesc = scanUUWindows(pids, sig.ServerPID)
	return sig
}

// ---------------------------------------------------------------------------
// Scoring
// ---------------------------------------------------------------------------

func computeScore(sig Signal, base *BaseState) ScoreDetail {
	var d ScoreDetail
	if !sig.ServerFound {
		return d
	}
	// UDP: sockets on ports not present in the idle baseline
	if base.Has {
		for _, p := range sig.ServerUDPPorts {
			if !base.UDPPorts[p] {
				d.UDPExtra++
			}
		}
		// If baseline had more sockets than currently exist, no extra
	} else if sig.ServerUDP > 0 {
		d.UDPExtra = sig.ServerUDP
	}
	if d.UDPExtra > 0 {
		d.UDPPts = weightUDPNew
	}

	// TCP: established connections beyond baseline (count or new remotes)
	if base.Has {
		extraCnt := sig.ServerEstab - base.EstabCount
		newRemote := 0
		for _, r := range sig.ServerEstabRemotes {
			if !base.EstabRemotes[r] {
				newRemote++
			}
		}
		d.TCPExtra = extraCnt
		if newRemote > d.TCPExtra {
			d.TCPExtra = newRemote
		}
	} else {
		d.TCPExtra = sig.ServerEstab
	}
	if d.TCPExtra >= 2 {
		d.TCPPts = weightTCP2
	} else if d.TCPExtra == 1 {
		d.TCPPts = weightTCP1
	}

	// CPU
	switch {
	case sig.ServerCPU > cpuHigh:
		d.CPUPts = 3
	case sig.ServerCPU > cpuMid:
		d.CPUPts = 2
	case sig.ServerCPU > cpuLow:
		d.CPUPts = 1
	}

	// Threads
	thrBase := 0
	if base.Has {
		thrBase = base.Threads
	}
	d.ThreadExtra = sig.ServerThreads - thrBase
	if base.Has {
		if d.ThreadExtra >= thrHighExtra {
			d.ThrPts = 2
		} else if d.ThreadExtra >= thrLowExtra {
			d.ThrPts = 1
		}
	}

	if sig.SuspWin {
		d.WinPts = weightWin
	}
	d.Total = d.UDPPts + d.TCPPts + d.CPUPts + d.ThrPts + d.WinPts
	return d
}

func computeCtrlScore(sig Signal, base *BaseState) (float64, string) {
	score := 0.0
	var parts []string
	if sig.GuiUDP > 0 {
		score += 3
		parts = append(parts, "UDP 媒体流")
	}
	estBase := 0
	thrBase := 0
	if base.Has {
		estBase = base.GuiEstab
		thrBase = base.GuiThreads
	}
	extra := sig.GuiEstab - estBase
	if sig.GuiEstabNonWeb > 0 {
		extra++
	}
	if extra >= 2 {
		score += 3
		parts = append(parts, fmt.Sprintf("新增连接 %d 条", extra))
	} else if extra == 1 {
		score += 2
		parts = append(parts, "新增连接 1 条")
	}
	if sig.GuiCPU > 0.20 {
		score += 3
		parts = append(parts, fmt.Sprintf("CPU %.0f%%", sig.GuiCPU*100))
	} else if sig.GuiCPU > 0.08 {
		score += 2
		parts = append(parts, fmt.Sprintf("CPU %.0f%%", sig.GuiCPU*100))
	}
	if base.Has && sig.GuiThreads-thrBase >= 8 {
		score += 1
	}
	if len(parts) == 0 {
		parts = append(parts, "无活跃会话信号")
	}
	return score, strings.Join(parts, " · ")
}

// ---------------------------------------------------------------------------
// Baseline learning helpers
// ---------------------------------------------------------------------------

func signalBaselineSnapshot(sig Signal) *Signal {
	c := sig
	return &c
}

func (a *App) learnTick(sig Signal, now time.Time) {
	if !sig.ServerFound {
		return // helper process not running yet: keep waiting
	}
	if a.mon.LearnBest == nil || !a.mon.LearnBest.ServerFound {
		a.mon.LearnBest = signalBaselineSnapshot(sig)
		a.mon.LearnTicks = 1
		return
	}
	a.mon.LearnTicks++
	b := a.mon.LearnBest
	// prefer the quietest tick: fewest established connections, then fewest UDP sockets, then fewest threads
	if sig.ServerEstab < b.ServerEstab ||
		(sig.ServerEstab == b.ServerEstab && sig.ServerUDP < b.ServerUDP) ||
		(sig.ServerEstab == b.ServerEstab && sig.ServerUDP == b.ServerUDP && sig.ServerThreads < b.ServerThreads) {
		a.mon.LearnBest = signalBaselineSnapshot(sig)
	}
	if a.mon.LearnTicks >= learnTicks {
		b = a.mon.LearnBest
		base := baseFromSignal(b)
		a.mon.Base = base
		a.mon.Learning = false
		logf("baseline-learned udp=%d udpPorts=%v estab=%d remotes=%v threads=%d guiEstab=%d guiThreads=%d",
			base.UDPCount, keysInt(base.UDPPorts), base.EstabCount, keysStr(base.EstabRemotes), base.Threads, base.GuiEstab, base.GuiThreads)
	}
}

func keysInt(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func keysStr(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// adaptBaselineQuiet slowly tightens baselines when clearly idle.
func (a *App) adaptBaselineQuiet(sig Signal, d ScoreDetail) {
	if !a.mon.Base.Has || !sig.ServerFound || a.mon.Controlled {
		return
	}
	b := &a.mon.Base
	if sig.ServerEstab < b.EstabCount {
		b.EstabCount = sig.ServerEstab
	}
	if sig.ServerThreads > 0 && sig.ServerThreads < b.Threads {
		b.Threads = sig.ServerThreads
	}
	// UDP port shift: if a "new" UDP socket appears while everything else is quiet for a while,
	// adopt it so a harmless port re-roll doesn't cause noise.
	if d.UDPExtra > 0 && d.TCPPts == 0 && sig.ServerCPU < cpuLow {
		a.mon.udpShiftStreak++
		if a.mon.udpShiftStreak >= udpStableTicks {
			b.UDPCount = sig.ServerUDP
			b.UDPPorts = map[int]bool{}
			for _, p := range sig.ServerUDPPorts {
				b.UDPPorts[p] = true
			}
			a.mon.udpShiftStreak = 0
		}
	} else {
		a.mon.udpShiftStreak = 0
	}
	if sig.GuiFound {
		if sig.GuiEstab < b.GuiEstab {
			b.GuiEstab = sig.GuiEstab
		}
		if sig.GuiThreads > 0 && sig.GuiThreads < b.GuiThreads {
			b.GuiThreads = sig.GuiThreads
		}
	}
}

// ---------------------------------------------------------------------------
// State machine
// ---------------------------------------------------------------------------

func (a *App) monitorTick(now time.Time) {
	a.mon.TickCount++
	sig := a.samp.Sample(now)
	a.mon.Sig = sig
	a.mon.HasSig = true
	a.mon.LastTick = now

	if a.mon.Learning || !a.mon.Base.Has {
		if a.mon.Learning {
			a.mon.Detail = ScoreDetail{}
			a.mon.Score = 0
			a.learnTick(sig, now)
			if a.trace {
				a.logTick(sig, "learning")
			}
			return
		}
		// no server seen yet -> (re)enter learning when the helper finally appears
		if sig.ServerFound {
			a.mon.Learning = true
			a.mon.LearnTicks = 0
			a.mon.LearnBest = nil
		}
		a.mon.Sig = sig
		return
	}

	d := computeScore(sig, &a.mon.Base)
	a.mon.Detail = d
	a.mon.Score = d.Total

	if a.trace {
		a.logTick(sig, "")
	}

	if !a.mon.Paused && !a.devHoldCtrl {
		if !a.mon.Controlled {
			if d.Total >= enterScoreSust {
				a.mon.HighStreak++
			} else {
				a.mon.HighStreak = 0
			}
			if a.mon.HighStreak >= enterSustainTick || d.Total >= enterScoreImmed {
				a.enterControlled(now, sig, d)
			} else {
				a.adaptBaselineQuiet(sig, d)
			}
		} else {
			if d.Total > a.mon.PeakScore {
				a.mon.PeakScore = d.Total
			}
			if sig.ServerCPU > a.mon.PeakCPU {
				a.mon.PeakCPU = sig.ServerCPU
			}
			if d.Total <= exitScore {
				a.mon.LowStreak++
			} else {
				a.mon.LowStreak = 0
			}
			if a.mon.LowStreak >= exitTicks {
				a.exitControlled(now, "remote_end")
			}
		}
		a.controlOtherTick(now, sig)
	}

	a.afterMonitorTick(now)
}

func (a *App) logTick(sig Signal, extra string) {
	if a.trace {
		logf("tick pid=%d cpu=%.2f%% udp=%d(%v) estab=%d(%v) other=%d thr=%d hnd=%d score=%.1f [udp=%.1f tcp=%.1f cpu=%.1f thr=%.1f win=%.1f] ctrl=%s %s",
			sig.ServerPID, sig.ServerCPU*100, sig.ServerUDP, sig.ServerUDPPorts, sig.ServerEstab, sig.ServerEstabRemotes,
			sig.ServerTCPOther, sig.ServerThreads, sig.ServerHandles, a.mon.Score,
			a.mon.Detail.UDPPts, a.mon.Detail.TCPPts, a.mon.Detail.CPUPts, a.mon.Detail.ThrPts, a.mon.Detail.WinPts, extra, sig.WinDesc)
	}
}

func (a *App) enterControlled(now time.Time, sig Signal, d ScoreDetail) {
	a.mon.Controlled = true
	a.mon.Since = now
	a.mon.PeakScore = d.Total
	a.mon.PeakCPU = sig.ServerCPU
	a.mon.LowStreak = 0
	a.mon.HighStreak = 0
	a.manualKillByMe = false
	logf("ENTER-CONTROLLED pid=%d score=%.1f cpu=%.2f%% udp=%d(%v) estab=%d(%v) thr=%d [%s]",
		sig.ServerPID, d.Total, sig.ServerCPU*100, sig.ServerUDP, sig.ServerUDPPorts, sig.ServerEstab, sig.ServerEstabRemotes, sig.ServerThreads, d.evidence(sig))
	a.startAlert(false, a.cfg.AlertMode)
	a.onStateChanged()
}

func (a *App) exitControlled(now time.Time, reason string) {
	if !a.mon.Controlled {
		return
	}
	a.mon.Controlled = false
	a.mon.HighStreak = 0
	a.mon.LowStreak = 0
	dur := int(now.Sub(a.mon.Since).Seconds() + 0.5)
	if dur < 1 {
		dur = 1
	}
	if a.manualKillByMe && now.Sub(a.manualKillAt) < 10*time.Second {
		reason = "manual_disconnect"
	}
	a.manualKillByMe = false
	logf("EXIT-CONTROLLED dur=%ds reason=%s score=%.1f", dur, reason, a.mon.Score)
	ev := HistEvent{
		Kind:      "controlled",
		StartMs:   a.mon.Since.UnixMilli(),
		EndMs:     now.UnixMilli(),
		DurSec:    dur,
		PeakScore: a.mon.PeakScore,
		PeakCPU:   a.mon.PeakCPU,
		Detail:    a.mon.Detail.evidence(a.mon.Sig),
		EndReason: reason,
	}
	a.addHistory(ev)
	if a.alert.Active {
		a.dismissAlert(true)
	}
	a.hideHud()
	a.snoozeUntil = time.Time{}
	a.onStateChanged()
}

func (a *App) controlOtherTick(now time.Time, sig Signal) {
	cs, desc := 0.0, ""
	if sig.GuiFound {
		cs, desc = computeCtrlScore(sig, &a.mon.Base)
	}
	if !a.mon.Controlling {
		if cs >= ctrlEnterSust {
			a.mon.CtrlHigh++
		} else {
			a.mon.CtrlHigh = 0
		}
		if a.mon.CtrlHigh >= 2 || cs >= ctrlEnterImmed {
			a.mon.Controlling = true
			a.mon.CtrlSince = now
			a.mon.CtrlPeak = cs
			a.mon.CtrlLow = 0
			a.mon.CtrlHigh = 0
			a.mon.CtrlScore = cs
			a.mon.CtrlDetailRaw = desc
			logf("ENTER-CONTROLLING score=%.1f [%s]", cs, desc)
			a.onStateChanged()
		}
	} else {
		a.mon.CtrlScore = cs
		a.mon.CtrlDetailRaw = desc
		if cs > a.mon.CtrlPeak {
			a.mon.CtrlPeak = cs
		}
		if cs <= ctrlExitScore {
			a.mon.CtrlLow++
		} else {
			a.mon.CtrlLow = 0
		}
		if !sig.GuiFound || a.mon.CtrlLow >= ctrlExitTicks {
			a.mon.Controlling = false
			dur := int(now.Sub(a.mon.CtrlSince).Seconds() + 0.5)
			if dur < 1 {
				dur = 1
			}
			logf("EXIT-CONTROLLING dur=%ds", dur)
			a.addHistory(HistEvent{
				Kind:      "controlling",
				StartMs:   a.mon.CtrlSince.UnixMilli(),
				EndMs:     now.UnixMilli(),
				DurSec:    dur,
				PeakScore: a.mon.CtrlPeak,
				Detail:    a.mon.CtrlDetailRaw,
				EndReason: "ended",
			})
			a.onStateChanged()
		}
	}
}

func (a *App) addHistory(ev HistEvent) {
	appendHistory(ev)
	a.hist = append([]HistEvent{ev}, a.hist...)
}

// closePendingEvents is called on app exit to finalize ongoing sessions.
func (a *App) closePendingEvents(now time.Time) {
	if a.mon.Controlled {
		a.exitControlledForExit(now)
	}
	if a.mon.Controlling {
		dur := int(now.Sub(a.mon.CtrlSince).Seconds() + 0.5)
		if dur < 1 {
			dur = 1
		}
		a.addHistory(HistEvent{Kind: "controlling", StartMs: a.mon.CtrlSince.UnixMilli(), EndMs: now.UnixMilli(), DurSec: dur, PeakScore: a.mon.CtrlPeak, Detail: a.mon.CtrlDetailRaw, EndReason: "app_exit"})
		a.mon.Controlling = false
	}
}

func (a *App) exitControlledForExit(now time.Time) {
	dur := int(now.Sub(a.mon.Since).Seconds() + 0.5)
	if dur < 1 {
		dur = 1
	}
	a.addHistory(HistEvent{Kind: "controlled", StartMs: a.mon.Since.UnixMilli(), EndMs: now.UnixMilli(), DurSec: dur, PeakScore: a.mon.PeakScore, PeakCPU: a.mon.PeakCPU, Detail: a.mon.Detail.evidence(a.mon.Sig), EndReason: "app_exit"})
	a.mon.Controlled = false
}
