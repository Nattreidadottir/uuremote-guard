import Cocoa
import CoreGraphics
import UserNotifications
import IOKit
import IOKit.pwr_mgt
import Darwin
import Carbon

// ============================================================================
//  被控守卫 (UURemoteGuard) macOS v1.4.1
//  - 监测 UU远程 / GameViewer 被控端 helper 进程（UURemoteServer / GameViewerServer）
//  - 启动后 6 秒现场学习本机空闲基线（UDP 端口集合 / 已建立 TCP / 线程数）
//  - 三种提醒样式：全屏提醒 / 屏幕边缘提醒（中间透明）/ 屏幕角落红点
//  - 全屏/边缘独立自动收起时长；被控期间常驻角落红点 + 顶部胶囊
//  - 关闭提醒后同一次被控期间不再自动弹窗（HUD 点击或 ⌃⌥G 重新打开）
//  - 全局热键 ⌃⌥G；暂停守护；历史记录（JSONL/CSV）；纯视觉静音
// ============================================================================

let GUARD_APP_NAME = "被控守卫"
let GUARD_VERSION = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "1.4.1"
let UU_GUI_BUNDLE_ID = "com.netease.uuremote"
let DEMO_NOTIFICATION = Notification.Name("com.local.uuremoteguard.demo")
let HOTKEY_SIGNATURE: OSType = 0x55554744 // 'UUGD'

// MARK: - Helpers

func runCmd(_ path: String, _ args: [String]) -> String {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: path)
    p.arguments = args
    let pipe = Pipe()
    p.standardOutput = pipe
    p.standardError = FileHandle.nullDevice
    p.standardInput = FileHandle.nullDevice
    do { try p.run() } catch { return "" }
    let data = pipe.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    return String(data: data, encoding: .utf8) ?? ""
}

func appSupportDir() -> URL {
    let dir = FileManager.default.homeDirectoryForCurrentUser
        .appendingPathComponent("Library/Application Support/UURemoteGuard", isDirectory: true)
    try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
    return dir
}

extension NSColor {
    convenience init(hex: String, alpha: CGFloat = 1.0) {
        var s = hex.trimmingCharacters(in: .whitespacesAndNewlines)
        if s.hasPrefix("#") { s.removeFirst() }
        var v: UInt64 = 0
        Scanner(string: s).scanHexInt64(&v)
        let r = CGFloat((v >> 16) & 0xff) / 255.0
        let g = CGFloat((v >> 8) & 0xff) / 255.0
        let b = CGFloat(v & 0xff) / 255.0
        self.init(calibratedRed: r, green: g, blue: b, alpha: alpha)
    }
}

func clampInt(_ v: Int, _ lo: Int, _ hi: Int) -> Int { return min(hi, max(lo, v)) }

// MARK: - Config (UserDefaults)

enum GuardConfig {
    static let d = UserDefaults.standard
    static let edgeWidthPresets = [24, 40, 56, 80, 120, 160, 220]
    static let cornerSizePresets = [8, 12, 16, 24, 32, 48, 64]
    static let durationPresets = [0, 5, 10, 15, 30, 60, 120, 300]

    static func registerDefaults() {
        d.register(defaults: [
            "alertMode": "full",          // full | edge | corner
            "edgeWidth": 56,              // 12..220 pt
            "fullDurationSec": 0,         // 0 = until dismissed
            "edgeDurationSec": 0,
            "cornerDots": true,
            "cornerSize": 16,             // 8..64 pt
            "cornerMask": 15,             // 1 左上 | 2 右上 | 4 左下 | 8 右下
            "takeFocus": true,
            "allMonitors": true,
            "trace": false
        ])
    }

    static var alertMode: String {
        get {
            let m = d.string(forKey: "alertMode") ?? "full"
            return (m == "full" || m == "edge" || m == "corner") ? m : "full"
        }
        set { d.set(newValue, forKey: "alertMode") }
    }
    static var edgeWidth: Int {
        get { return clampInt(d.integer(forKey: "edgeWidth"), 12, 220) }
        set { d.set(clampInt(newValue, 12, 220), forKey: "edgeWidth") }
    }
    static var fullDurationSec: Int {
        get { return clampInt(d.integer(forKey: "fullDurationSec"), 0, 3600) }
        set { d.set(clampInt(newValue, 0, 3600), forKey: "fullDurationSec") }
    }
    static var edgeDurationSec: Int {
        get { return clampInt(d.integer(forKey: "edgeDurationSec"), 0, 3600) }
        set { d.set(clampInt(newValue, 0, 3600), forKey: "edgeDurationSec") }
    }
    static var cornerDots: Bool {
        get { return d.bool(forKey: "cornerDots") }
        set { d.set(newValue, forKey: "cornerDots") }
    }
    static var cornerSize: Int {
        get { return clampInt(d.integer(forKey: "cornerSize"), 8, 64) }
        set { d.set(clampInt(newValue, 8, 64), forKey: "cornerSize") }
    }
    static var cornerMask: Int {
        get {
            let m = d.integer(forKey: "cornerMask") & 15
            return m == 0 ? 15 : m
        }
        set {
            var m = newValue & 15
            if m == 0 { m = 15 }
            d.set(m, forKey: "cornerMask")
        }
    }
    static var takeFocus: Bool {
        get { return d.bool(forKey: "takeFocus") }
        set { d.set(newValue, forKey: "takeFocus") }
    }
    static var allMonitors: Bool {
        get { return d.bool(forKey: "allMonitors") }
        set { d.set(newValue, forKey: "allMonitors") }
    }
    static var trace: Bool {
        get { return d.bool(forKey: "trace") }
        set { d.set(newValue, forKey: "trace") }
    }
}

// MARK: - Logging

final class GuardLog {
    static let shared = GuardLog()
    let dir: URL
    let fileURL: URL
    private let queue = DispatchQueue(label: "com.local.uuremoteguard.log")
    private let formatter: DateFormatter

    private init() {
        let base = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Logs/UURemoteGuard", isDirectory: true)
        try? FileManager.default.createDirectory(at: base, withIntermediateDirectories: true)
        dir = base
        fileURL = base.appendingPathComponent("guard.log")
        formatter = DateFormatter()
        formatter.dateFormat = "yyyy-MM-dd HH:mm:ss.SSS"
        if let attrs = try? FileManager.default.attributesOfItem(atPath: fileURL.path),
           let size = attrs[.size] as? UInt64, size > 1_000_000 {
            try? FileManager.default.removeItem(at: fileURL)
        }
    }

    func log(_ message: String) {
        let ts = formatter.string(from: Date())
        let line = "[\(ts)] \(message)\n"
        queue.async {
            guard let data = line.data(using: .utf8) else { return }
            if let h = try? FileHandle(forWritingTo: self.fileURL) {
                defer { try? h.close() }
                _ = try? h.seekToEnd()
                try? h.write(contentsOf: data)
            } else {
                try? data.write(to: self.fileURL)
            }
        }
    }
}

// MARK: - Monitor (v1.4: baseline learning + ports/threads/window signals)

struct SignalSnapshot {
    var serverPid: pid_t = 0
    var serverName: String = ""
    var serverAlive: Bool = false
    var guiPid: pid_t = 0
    var learning: Bool = false
    var cpu: Double = 0
    var udpTotal: Int = 0
    var udpPorts: [Int32] = []
    var udpNew: Int = 0
    var estab: Int = 0
    var tcpExtra: Int = 0
    var threads: Int = 0
    var threadExtra: Int = 0
    var assertion: Bool = false
    var suspiciousWindow: Bool = false
    var windowDesc: String = ""
    var udpPts: Double = 0
    var tcpPts: Double = 0
    var cpuPts: Double = 0
    var thrPts: Double = 0
    var winPts: Double = 0
    var assertPts: Double = 0
    var score: Double = 0
    var baselineDesc: String = ""

    var evidence: [String] {
        var items: [String] = []
        if learning { return items }
        if udpNew > 0 { items.append("UDP 媒体流（新端口 ×\(udpNew)）") }
        if tcpExtra >= 2 { items.append("额外网络连接 \(tcpExtra) 条") }
        else if tcpExtra == 1 { items.append("新增网络连接 1 条") }
        if cpu > 0.02 { items.append(String(format: "CPU %.1f%%", cpu * 100)) }
        if threadExtra >= 6 { items.append("线程 +\(threadExtra)") }
        if suspiciousWindow { items.append("被控状态窗口") }
        if assertion { items.append("休眠断言") }
        return items
    }

    var summary: String {
        return String(format: "score=%.1f cpu=%.2f%% udp=%d(new=%d) estab=%d(extra=%d) thr=%d(+%d) win=%@ as=%d [udp=%.1f tcp=%.1f cpu=%.1f thr=%.1f win=%.1f as=%.1f] base=%@",
                       score, cpu * 100, udpTotal, udpNew, estab, tcpExtra, threads, threadExtra,
                       suspiciousWindow ? "1" : "0", assertion ? 1 : 0,
                       udpPts, tcpPts, cpuPts, thrPts, winPts, assertPts, baselineDesc)
    }
}

final class GuardMonitor {
    // ---- 可调阈值（与 Windows 版 monitor.go 对齐） ----
    static let learnTicks = 6          // 基线学习窗口（秒）
    static let enterScoreImmed = 5.0   // 单 tick 达到立即判被控
    static let enterScoreSust = 4.0    // 连续 2 个 tick 达到判被控
    static let enterSustainTicks = 2
    static let exitScore = 1.5         // 连续 4 个 tick <= 此值解除
    static let exitTicks = 4
    static let udpStableTicks = 8      // 连续安静 tick 后采纳新的 UDP 端口基线

    static let weightUDPNew = 3.0
    static let weightTCP1 = 2.0
    static let weightTCP2 = 3.0
    static let weightWin = 1.5
    static let weightAssert = 2.0      // macOS 独有辅助信号（不会单独触发）
    static let cpuHigh = 0.15
    static let cpuMid = 0.05
    static let cpuLow = 0.02
    static let thrHighExtra = 12
    static let thrLowExtra = 6

    var onSnapshot: ((SignalSnapshot) -> Void)?
    var onEnterControlled: ((SignalSnapshot) -> Void)?
    var onExitControlled: ((SignalSnapshot) -> Void)?

    private let queue = DispatchQueue(label: "com.local.uuremoteguard.monitor", qos: .utility)
    private var timer: DispatchSourceTimer?
    private var tickCount = 0
    private var serverPid: pid_t = 0
    private var serverName: String = ""
    private var guiPid: pid_t = 0
    private var lastCPUTime: Double = 0
    private var lastCPUSample: TimeInterval = 0
    private var lastPidForCPU: pid_t = 0

    // cached samples (socket/threads/assertion sampled every 2 ticks)
    private var cachedUdpPorts: [Int32] = []
    private var cachedUdpTotal = 0
    private var cachedEstab = 0
    private var cachedThreads = 0
    private var cachedAssertion = false

    // baseline
    private var baseHas = false
    private var baseUdpPorts = Set<Int32>()
    private var baseEstab = 0
    private var baseThreads = 0

    // learning
    private var learning = false
    private var learnCount = 0
    private var learnBestPorts: [Int32] = []
    private var learnBestUdpTotal = 0
    private var learnBestEstab = 0
    private var learnBestThreads = 0

    private var udpShiftStreak = 0
    private var highStreak = 0
    private var lowStreak = 0
    var paused = false
    private(set) var isControlled = false
    private(set) var peakScore = 0.0
    private(set) var peakCPU = 0.0
    var lastSnapshot = SignalSnapshot()

    var currentServerPid: pid_t { queue.sync { serverPid } }

    func start() {
        queue.async { [weak self] in
            guard let self = self else { return }
            let t = DispatchSource.makeTimerSource(queue: self.queue)
            t.schedule(deadline: .now() + 0.3, repeating: 1.0, leeway: .milliseconds(120))
            t.setEventHandler { [weak self] in self?.tick() }
            self.timer = t
            t.resume()
        }
    }

    func stop() {
        queue.async { [weak self] in
            self?.timer?.cancel()
            self?.timer = nil
        }
    }

    // 结束被控端 helper（UU 守护进程随后会自动重启它）
    func killServer() -> Bool {
        var ok = false
        var pid: pid_t = 0
        queue.sync { pid = serverPid }
        if pid > 0 && kill(pid, SIGKILL) == 0 { ok = true }
        for n in ["UURemoteServer", "GameViewerServer"] {
            _ = runCmd("/usr/bin/pkill", ["-9", "-x", n])
        }
        return ok
    }

    // MARK: process discovery

    private func classifyHelper(_ path: String) -> Int {
        let core = (path as NSString).lastPathComponent.lowercased()
        if core.contains("guard") || core.contains("probe") || core.contains("setup") || core.contains("uninstall") { return 0 }
        if core == "uuremoteserver" || core == "gameviewerserver" { return 3 }
        let compact = core.replacingOccurrences(of: "_", with: "").replacingOccurrences(of: "-", with: "")
            .replacingOccurrences(of: " ", with: "").replacingOccurrences(of: ".", with: "")
        let looksUU = compact.contains("uuremote") || compact.contains("gameviewer") || compact.contains("uu远程")
        if looksUU && (compact.contains("server") || compact.contains("stream") || compact.contains("helper")) { return 2 }
        return 0
    }

    private func classifyGui(_ path: String) -> Int {
        let core = (path as NSString).lastPathComponent.lowercased()
        if core.contains("guard") || core.contains("server") || core.contains("setup") || core.contains("uninstall")
            || core.contains("crash") || core.contains("update") || core.contains("service") || core.contains("helper") { return 0 }
        if core == "uuremote" || core == "gameviewer" { return 3 }
        let compact = core.replacingOccurrences(of: "_", with: "").replacingOccurrences(of: "-", with: "")
        if compact.contains("uuremote") || compact.contains("gameviewer") { return 1 }
        return 0
    }

    private func scanProcesses() {
        let n = proc_listallpids(nil, 0)
        var bestHelperPid: pid_t = 0; var bestHelperRank = 0; var bestHelperName = ""
        var bestGuiPid: pid_t = 0; var bestGuiRank = 0
        if n > 0 {
            var pids = [pid_t](repeating: 0, count: Int(n) + 32)
            let c = proc_listallpids(&pids, Int32(pids.count * MemoryLayout<pid_t>.size))
            if c > 0 {
                for i in 0..<Int(c) {
                    let p = pids[i]
                    if p <= 0 { continue }
                    var buf = [CChar](repeating: 0, count: 4096)
                    let len = proc_pidpath(p, &buf, 4096)
                    if len <= 0 { continue }
                    let path = String(cString: buf)
                    let hr = classifyHelper(path)
                    if hr > 0 && (hr > bestHelperRank || (hr == bestHelperRank && (bestHelperPid == 0 || p < bestHelperPid))) {
                        bestHelperRank = hr; bestHelperPid = p; bestHelperName = (path as NSString).lastPathComponent
                    }
                    let gr = classifyGui(path)
                    if gr > 0 && (gr > bestGuiRank || (gr == bestGuiRank && (bestGuiPid == 0 || p < bestGuiPid))) {
                        bestGuiRank = gr; bestGuiPid = p
                    }
                }
            }
        }
        if bestHelperPid != serverPid {
            lastCPUSample = 0; lastCPUTime = 0; lastPidForCPU = 0
        }
        serverPid = bestHelperPid
        serverName = bestHelperName
        if bestGuiPid > 0 {
            guiPid = bestGuiPid
        } else if let app = NSRunningApplication.runningApplications(withBundleIdentifier: UU_GUI_BUNDLE_ID).first {
            guiPid = app.processIdentifier
        } else {
            guiPid = 0
        }
    }

    // MARK: sampling

    private func sampleCPU(pid: pid_t, now: TimeInterval) -> Double {
        var info = rusage_info_v6()
        let r = withUnsafeMutablePointer(to: &info) { ptr in
            ptr.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) { p in
                proc_pid_rusage(pid, RUSAGE_INFO_V6, p)
            }
        }
        guard r == 0 else { return 0 }
        let t = Double(info.ri_user_time + info.ri_system_time) / 1e9
        defer { lastCPUTime = t; lastCPUSample = now; lastPidForCPU = pid }
        guard lastPidForCPU == pid, lastCPUSample > 0 else { return 0 }
        let dt = now - lastCPUSample
        guard dt > 0.05 else { return 0 }
        return max(0, (t - lastCPUTime) / dt)
    }

    private struct ProcFdInfo {
        var proc_fd: Int32
        var proc_fdtype: UInt32
    }

    // 进程内 API 扫描 helper 的 inet 套接字：
    // 返回 (UDP 本地端口原值列表, UDP 总数, 处于 ESTABLISHED 的 TCP 数)
    private func sampleSockets(_ pid: pid_t) -> (ports: [Int32], udpTotal: Int, estab: Int) {
        let stride = MemoryLayout<ProcFdInfo>.stride
        let need = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, nil, 0)
        if need > 0 {
            let cap = Int(need) / stride + 64
            var fds = [ProcFdInfo](repeating: ProcFdInfo(proc_fd: 0, proc_fdtype: 0), count: cap)
            let got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, &fds, Int32(cap * stride))
            let n = max(0, Int(got) / stride)
            var ports: [Int32] = []
            var udpTotal = 0
            var estab = 0
            var buf = [UInt8](repeating: 0, count: 792)
            for i in 0..<n {
                let fd = fds[i]
                if fd.proc_fdtype != UInt32(PROX_FDTYPE_SOCKET) { continue }
                let r = proc_pidfdinfo(pid, fd.proc_fd, PROC_PIDFDSOCKETINFO, &buf, Int32(buf.count))
                if r <= 0 { continue }
                // 偏移来自 sys/proc_info.h（结构体布局固定 792 字节）：
                // soi_protocol=180, soi_family=184, insi_lport=268, tcpsi_state=344
                let (proto, family): (Int32, Int32) = buf.withUnsafeBytes { raw in
                    (raw.load(fromByteOffset: 180, as: Int32.self), raw.load(fromByteOffset: 184, as: Int32.self))
                }
                if family != Int32(AF_INET) && family != Int32(AF_INET6) { continue }
                if proto == Int32(IPPROTO_UDP) {
                    let port = buf.withUnsafeBytes { $0.load(fromByteOffset: 268, as: Int32.self) }
                    ports.append(port)
                    udpTotal += 1
                } else if proto == Int32(IPPROTO_TCP) {
                    let state = buf.withUnsafeBytes { $0.load(fromByteOffset: 344, as: Int32.self) }
                    if state == 4 { estab += 1 } // TCPS_ESTABLISHED
                }
            }
            return (ports, udpTotal, estab)
        }
        // 兜底：极端情况下退回 lsof（拿不到端口集合，端口基线为空 → 有 UDP 即视为新）
        let out = runCmd("/usr/sbin/lsof", ["-nP", "-a", "-p", "\(pid)", "-i"])
        var udpTotal = 0, estab = 0
        for line in out.split(separator: "\n").dropFirst() {
            let s = String(line)
            guard s.contains("IPv4") || s.contains("IPv6") else { continue }
            if s.contains("UDP") { udpTotal += 1 }
            if s.contains("(ESTABLISHED)") && s.contains("TCP") { estab += 1 }
        }
        return ([], udpTotal, estab)
    }

    private func sampleThreads(_ pid: pid_t) -> Int {
        var buf = [UInt8](repeating: 0, count: 96)
        let r = proc_pidinfo(pid, PROC_PIDTASKINFO, 0, &buf, 96)
        guard r == 96 else { return 0 }
        return Int(buf.withUnsafeBytes { $0.load(fromByteOffset: 84, as: Int32.self) })
    }

    private func sampleAssertion(_ pid: pid_t) -> Bool {
        var dictRef: Unmanaged<CFDictionary>?
        let kr = IOPMCopyAssertionsByProcess(&dictRef)
        if kr == kIOReturnSuccess, let dict = dictRef?.takeRetainedValue() as? [Int: [[String: Any]]] {
            guard let list = dict[Int(pid)] else { return false }
            for a in list {
                let type = a["AssertType"] as? String ?? ""
                let name = a["AssertName"] as? String ?? ""
                if type.contains("PreventUserIdleDisplaySleep") || type.contains("PreventUserIdleSystemSleep")
                    || type.contains("NoDisplaySleep") || name.contains("Display Sleep") {
                    return true
                }
            }
            return false
        }
        return false
    }

    private func sampleWindows(gui: pid_t, helper: pid_t) -> (suspicious: Bool, desc: String) {
        guard gui > 0 || helper > 0 else { return (false, "UU 未运行") }
        guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
            return (false, "")
        }
        var parts: [String] = []
        var suspicious = false
        for w in list {
            guard let ownerPid = w[kCGWindowOwnerPID as String] as? Int else { continue }
            let isGui = (ownerPid == Int(gui) && gui > 0)
            let isHelper = (ownerPid == Int(helper) && helper > 0)
            if !isGui && !isHelper { continue }
            let layer = w[kCGWindowLayer as String] as? Int ?? 0
            let alpha = w[kCGWindowAlpha as String] as? Double ?? 1.0
            if alpha < 0.05 { continue }
            let b = w[kCGWindowBounds as String] as? [String: Any] ?? [:]
            let ww = b["Width"] as? Double ?? 0
            let hh = b["Height"] as? Double ?? 0
            let name = w[kCGWindowName as String] as? String ?? ""
            let isMain = isGui && ww >= 700 && hh >= 480
            let isSmall = ww > 10 && hh > 10 && ww < 480 && hh < 180
            let isHelperSmall = isHelper && ww > 4 && hh > 4 && ww < 700 && hh < 420
            let titleFlag = name.contains("被控") || name.lowercased().contains("controlled")
            parts.append("\(isHelper ? "H" : "G")L\(layer) \(Int(ww))x\(Int(hh))\(name.isEmpty ? "" : " " + name)")
            if isGui && ((layer > 0 && !isMain) || isSmall || titleFlag) { suspicious = true }
            if isHelperSmall || (isHelper && titleFlag) { suspicious = true }
        }
        return (suspicious, parts.isEmpty ? "无窗口" : parts.joined(separator: ","))
    }

    // MARK: tick

    private func tick() {
        let now = Date().timeIntervalSince1970
        tickCount += 1

        if tickCount == 1 || tickCount % 5 == 1 || serverPid <= 0 || kill(serverPid, 0) != 0 {
            scanProcesses()
        }

        var snap = SignalSnapshot()
        snap.serverPid = serverPid
        snap.serverName = serverName
        snap.serverAlive = serverPid > 0
        snap.guiPid = guiPid

        if serverPid > 0 {
            snap.cpu = sampleCPU(pid: serverPid, now: now)
            if tickCount % 2 == 1 {
                let s = sampleSockets(serverPid)
                cachedUdpPorts = s.ports
                cachedUdpTotal = s.udpTotal
                cachedEstab = s.estab
                cachedThreads = sampleThreads(serverPid)
                cachedAssertion = sampleAssertion(serverPid)
            }
            snap.udpPorts = cachedUdpPorts
            snap.udpTotal = cachedUdpTotal
            snap.estab = cachedEstab
            snap.threads = cachedThreads
            snap.assertion = cachedAssertion
        } else {
            cachedUdpPorts = []; cachedUdpTotal = 0; cachedEstab = 0; cachedThreads = 0; cachedAssertion = false
        }

        let w = sampleWindows(gui: guiPid, helper: serverPid)
        snap.suspiciousWindow = w.suspicious
        snap.windowDesc = w.desc

        // ---- 开始基线学习：找到 helper 且尚未学习 ----
        if serverPid > 0 && !baseHas && !learning {
            learning = true
            learnCount = 0
            learnBestEstab = -1
            log("baseline-learning start (6s) pid=\(serverPid) name=\(serverName)")
        }

        // ---- 学习阶段 ----
        if learning {
            if serverPid > 0 {
                learnCount += 1
                let better: Bool
                if learnBestEstab < 0 { better = true }
                else if snap.estab < learnBestEstab { better = true }
                else if snap.estab == learnBestEstab && snap.udpTotal < learnBestUdpTotal { better = true }
                else if snap.estab == learnBestEstab && snap.udpTotal == learnBestUdpTotal && snap.threads < learnBestThreads { better = true }
                else { better = false }
                if better {
                    learnBestEstab = snap.estab
                    learnBestUdpTotal = snap.udpTotal
                    learnBestThreads = snap.threads
                    learnBestPorts = snap.udpPorts
                }
                if learnCount >= GuardMonitor.learnTicks {
                    baseHas = true
                    baseUdpPorts = Set(learnBestPorts)
                    baseEstab = learnBestEstab
                    baseThreads = learnBestThreads
                    learning = false
                    snap.baselineDesc = baselineDescription()
                    log("baseline-learned udp=\(learnBestUdpTotal) ports=\(learnBestPorts.sorted()) estab=\(learnBestEstab) threads=\(learnBestThreads)")
                }
            }
            snap.learning = learning || !baseHas
            snap.baselineDesc = baselineDescription()
            snap.score = 0
            lastSnapshot = snap
            if GuardConfig.trace { log("tick LEARNING \(snap.summary)") }
            DispatchQueue.main.async { [weak self] in self?.onSnapshot?(snap) }
            return
        }

        if !baseHas {
            // helper 还没出现
            snap.baselineDesc = "未开始"
            snap.score = 0
            lastSnapshot = snap
            DispatchQueue.main.async { [weak self] in self?.onSnapshot?(snap) }
            return
        }

        // ---- 评分 ----
        snap.baselineDesc = baselineDescription()

        let newPorts = snap.udpPorts.filter { !baseUdpPorts.contains($0) }
        snap.udpNew = (baseUdpPorts.isEmpty && snap.udpTotal > 0) ? snap.udpTotal : newPorts.count
        if snap.udpNew > 0 { snap.udpPts = GuardMonitor.weightUDPNew }

        snap.tcpExtra = max(0, snap.estab - baseEstab)
        if snap.tcpExtra >= 2 { snap.tcpPts = GuardMonitor.weightTCP2 }
        else if snap.tcpExtra == 1 { snap.tcpPts = GuardMonitor.weightTCP1 }

        if snap.cpu > GuardMonitor.cpuHigh { snap.cpuPts = 3 }
        else if snap.cpu > GuardMonitor.cpuMid { snap.cpuPts = 2 }
        else if snap.cpu > GuardMonitor.cpuLow { snap.cpuPts = 1 }

        snap.threadExtra = snap.threads - baseThreads
        if snap.threadExtra >= GuardMonitor.thrHighExtra { snap.thrPts = 2 }
        else if snap.threadExtra >= GuardMonitor.thrLowExtra { snap.thrPts = 1 }

        if snap.suspiciousWindow { snap.winPts = GuardMonitor.weightWin }
        if snap.assertion { snap.assertPts = GuardMonitor.weightAssert }

        snap.score = snap.udpPts + snap.tcpPts + snap.cpuPts + snap.thrPts + snap.winPts + snap.assertPts
        lastSnapshot = snap

        if GuardConfig.trace {
            log("tick \(snap.summary) controlled=\(isControlled)")
        }

        if !paused {
            if !isControlled {
                if snap.score >= GuardMonitor.enterScoreSust { highStreak += 1 } else { highStreak = 0 }
                if highStreak >= GuardMonitor.enterSustainTicks || snap.score >= GuardMonitor.enterScoreImmed {
                    isControlled = true
                    peakScore = snap.score
                    peakCPU = snap.cpu
                    lowStreak = 0
                    highStreak = 0
                    log("ENTER-CONTROLLED \(snap.summary) evidence=[\(snap.evidence.joined(separator: " · "))]")
                    DispatchQueue.main.async { [weak self] in self?.onEnterControlled?(snap) }
                } else {
                    adaptBaselineQuiet(snap)
                }
            } else {
                if snap.score > peakScore { peakScore = snap.score }
                if snap.cpu > peakCPU { peakCPU = snap.cpu }
                if snap.score <= GuardMonitor.exitScore { lowStreak += 1 } else { lowStreak = 0 }
                if lowStreak >= GuardMonitor.exitTicks {
                    isControlled = false
                    highStreak = 0
                    lowStreak = 0
                    udpShiftStreak = 0
                    log("EXIT-CONTROLLED \(snap.summary)")
                    DispatchQueue.main.async { [weak self] in self?.onExitControlled?(snap) }
                }
            }
        }

        if tickCount % 120 == 0 && !isControlled && !learning {
            log("heartbeat \(snap.summary)")
        }
        DispatchQueue.main.async { [weak self] in self?.onSnapshot?(snap) }
    }

    private func baselineDescription() -> String {
        if learning { return "学习中(\(learnCount)/\(GuardMonitor.learnTicks))" }
        if !baseHas { return "无" }
        let ports = baseUdpPorts.sorted().map { String($0) }.joined(separator: ",")
        return "udp=[\(ports)] estab=\(baseEstab) thr=\(baseThreads)"
    }

    // 空闲时缓慢收紧基线；连续 8 个安静 tick 的 UDP 端口漂移视为无害并采纳
    private func adaptBaselineQuiet(_ snap: SignalSnapshot) {
        if !baseHas || !snap.serverAlive || isControlled { return }
        if snap.estab < baseEstab { baseEstab = snap.estab }
        if snap.threads > 0 && snap.threads < baseThreads { baseThreads = snap.threads }
        if snap.udpNew > 0 && snap.tcpPts == 0 && snap.cpu < GuardMonitor.cpuLow {
            udpShiftStreak += 1
            if udpShiftStreak >= GuardMonitor.udpStableTicks {
                baseUdpPorts = Set(snap.udpPorts)
                udpShiftStreak = 0
                log("baseline-udp-adopted ports=\(snap.udpPorts.sorted())")
            }
        } else {
            udpShiftStreak = 0
        }
    }

    private func log(_ s: String) { GuardLog.shared.log(s) }
}

// MARK: - Views: full-screen overlay

final class HazardStripesView: NSView {
    var phase: CGFloat = 0 {
        didSet { needsDisplay = true }
    }
    override var isOpaque: Bool { true }
    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        ctx.setFillColor(NSColor(hex: "#FFD60A").cgColor)
        ctx.fill(bounds)
        ctx.setFillColor(NSColor(hex: "#141414").cgColor)
        let stripe: CGFloat = max(18, bounds.height)
        let gap: CGFloat = stripe
        let period = stripe + gap
        var x = -bounds.height - period + phase.truncatingRemainder(dividingBy: period)
        while x < bounds.width + period {
            let p = CGMutablePath()
            p.move(to: CGPoint(x: x, y: 0))
            p.addLine(to: CGPoint(x: x + stripe, y: 0))
            p.addLine(to: CGPoint(x: x + stripe + bounds.height, y: bounds.height))
            p.addLine(to: CGPoint(x: x + bounds.height, y: bounds.height))
            p.closeSubpath()
            ctx.addPath(p)
            ctx.fillPath()
            x += period
        }
    }
}

final class ActionButton: NSButton {
    private let bgColor: NSColor
    private let pressedColor: NSColor

    init(title: String, font: NSFont, bg: NSColor, fg: NSColor, border: NSColor? = nil, borderWidth: CGFloat = 0, radius: CGFloat = 18) {
        self.bgColor = bg
        self.pressedColor = bg.blended(withFraction: 0.22, of: .white) ?? bg
        super.init(frame: .zero)
        isBordered = false
        wantsLayer = true
        layer?.backgroundColor = bg.cgColor
        layer?.cornerRadius = radius
        if let b = border {
            layer?.borderColor = b.cgColor
            layer?.borderWidth = borderWidth
        }
        attributedTitle = NSAttributedString(string: title, attributes: [
            .font: font,
            .foregroundColor: fg,
            .kern: 1.5
        ])
        translatesAutoresizingMaskIntoConstraints = false
        setButtonType(.momentaryChange)
        focusRingType = .none
    }

    required init?(coder: NSCoder) { fatalError() }

    override var acceptsFirstResponder: Bool { false }
    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }

    override func highlight(_ flag: Bool) {
        super.highlight(flag)
        layer?.backgroundColor = (flag ? pressedColor : bgColor).cgColor
    }
}

final class OverlayWindow: NSWindow {
    override var canBecomeKey: Bool { true }
    override var canBecomeMain: Bool { true }
}

final class OverlayContentView: NSView {
    let isPrimary: Bool
    var onDisconnect: (() -> Void)?
    var onDismiss: (() -> Void)?

    private let gradientLayer = CAGradientLayer()
    private let glowLayer = CAGradientLayer()
    private let borderLayer = CALayer()
    private var topStripes: HazardStripesView?
    private var bottomStripes: HazardStripesView?
    private let iconView = NSImageView()
    private let titleLabel = NSTextField(labelWithString: "")
    private let subtitleLabel = NSTextField(labelWithString: "")
    private let timerLabel = NSTextField(labelWithString: "已持续 00:00:00")
    private let evidenceLabel = NSTextField(labelWithString: "检测信号：分析中…")
    private let footerLabel = NSTextField(labelWithString: "")
    private var disconnectButton: ActionButton?
    private var dismissButton: ActionButton?

    var elapsedText: String = "00:00:00" {
        didSet { timerLabel.stringValue = "已持续 " + elapsedText }
    }

    init(frame: NSRect, primary: Bool) {
        self.isPrimary = primary
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = NSColor.black.cgColor
        layer?.masksToBounds = true
        setupLayers()
        setupContent()
    }

    required init?(coder: NSCoder) { fatalError() }

    override var acceptsFirstResponder: Bool { true }

    override func keyDown(with event: NSEvent) {
        if event.keyCode == 53 { // Esc
            GuardLog.shared.log("dismiss: ESC key pressed")
            onDismiss?()
        } else {
            super.keyDown(with: event)
        }
    }

    private func setupLayers() {
        gradientLayer.colors = [
            NSColor(hex: "#120103").cgColor,
            NSColor(hex: "#3d050d").cgColor,
            NSColor(hex: "#160206").cgColor
        ]
        gradientLayer.locations = [0.0, 0.55, 1.0]
        gradientLayer.startPoint = CGPoint(x: 0.0, y: 1.0)
        gradientLayer.endPoint = CGPoint(x: 1.0, y: 0.0)
        layer?.addSublayer(gradientLayer)

        glowLayer.type = .radial
        glowLayer.colors = [
            NSColor(hex: "#D4132F", alpha: 0.42).cgColor,
            NSColor(hex: "#D4132F", alpha: 0.12).cgColor,
            NSColor(hex: "#D4132F", alpha: 0.0).cgColor
        ]
        glowLayer.locations = [0.0, 0.45, 1.0]
        glowLayer.startPoint = CGPoint(x: 0.5, y: 0.5)
        glowLayer.endPoint = CGPoint(x: 1.0, y: 1.0)
        layer?.addSublayer(glowLayer)

        borderLayer.borderWidth = isPrimary ? 10 : 6
        borderLayer.borderColor = NSColor(hex: "#FF2E3E").cgColor
        layer?.addSublayer(borderLayer)
    }

    override func layout() {
        super.layout()
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        gradientLayer.frame = bounds
        glowLayer.frame = bounds
        borderLayer.frame = bounds
        CATransaction.commit()
    }

    private func setupContent() {
        let stripeH: CGFloat = isPrimary ? 28 : 18
        let top = HazardStripesView()
        top.translatesAutoresizingMaskIntoConstraints = false
        addSubview(top)
        topStripes = top
        let bottom = HazardStripesView()
        bottom.translatesAutoresizingMaskIntoConstraints = false
        addSubview(bottom)
        bottomStripes = bottom
        NSLayoutConstraint.activate([
            top.topAnchor.constraint(equalTo: topAnchor),
            top.leadingAnchor.constraint(equalTo: leadingAnchor),
            top.trailingAnchor.constraint(equalTo: trailingAnchor),
            top.heightAnchor.constraint(equalToConstant: stripeH),
            bottom.bottomAnchor.constraint(equalTo: bottomAnchor),
            bottom.leadingAnchor.constraint(equalTo: leadingAnchor),
            bottom.trailingAnchor.constraint(equalTo: trailingAnchor),
            bottom.heightAnchor.constraint(equalToConstant: stripeH)
        ])

        let symCfg = NSImage.SymbolConfiguration(pointSize: isPrimary ? 112 : 84, weight: .bold)
        iconView.image = NSImage(systemSymbolName: "exclamationmark.triangle.fill", accessibilityDescription: "警告")?.withSymbolConfiguration(symCfg)
        iconView.contentTintColor = NSColor(hex: "#FFD60A")
        iconView.imageScaling = .scaleProportionallyUpOrDown
        iconView.translatesAutoresizingMaskIntoConstraints = false

        let titleFont = NSFont.systemFont(ofSize: isPrimary ? 88 : 58, weight: .heavy)
        let titleShadow = NSShadow()
        titleShadow.shadowColor = NSColor.black.withAlphaComponent(0.7)
        titleShadow.shadowBlurRadius = 20
        titleShadow.shadowOffset = NSSize(width: 0, height: -6)
        titleLabel.attributedStringValue = NSAttributedString(string: "本机正在被远程控制", attributes: [
            .font: titleFont,
            .foregroundColor: NSColor.white,
            .kern: 3.0,
            .shadow: titleShadow
        ])
        titleLabel.alignment = .center

        subtitleLabel.stringValue = "检测到 UU远程 / GameViewer 正在由外部设备操控这台 Mac"
        subtitleLabel.font = NSFont.systemFont(ofSize: isPrimary ? 30 : 22, weight: .medium)
        subtitleLabel.textColor = NSColor(hex: "#FFE9A8")
        subtitleLabel.alignment = .center

        timerLabel.font = NSFont.monospacedDigitSystemFont(ofSize: isPrimary ? 46 : 34, weight: .bold)
        timerLabel.textColor = NSColor(hex: "#FFD60A")
        timerLabel.alignment = .center

        evidenceLabel.font = NSFont.systemFont(ofSize: isPrimary ? 17 : 15, weight: .regular)
        evidenceLabel.textColor = NSColor.white.withAlphaComponent(0.55)
        evidenceLabel.alignment = .center

        footerLabel.font = NSFont.systemFont(ofSize: 16, weight: .regular)
        footerLabel.textColor = NSColor.white.withAlphaComponent(0.5)
        footerLabel.alignment = .center
        footerLabel.stringValue = isPrimary
            ? "按 Esc 或点下方按钮收起 · 关闭后本次被控不再自动弹窗 · 角落红点保留"
            : "请查看主屏幕上的提醒"

        var views: [NSView] = [iconView, titleLabel, subtitleLabel, timerLabel, evidenceLabel]

        if isPrimary {
            let db = ActionButton(title: "立即断开远控", font: NSFont.systemFont(ofSize: 30, weight: .heavy), bg: NSColor(hex: "#D51F2B"), fg: .white, radius: 20)
            db.target = self
            db.action = #selector(disconnectTapped)
            db.widthAnchor.constraint(equalToConstant: 440).isActive = true
            db.heightAnchor.constraint(equalToConstant: 86).isActive = true
            let sb = ActionButton(title: "我知道了，继续", font: NSFont.systemFont(ofSize: 24, weight: .semibold), bg: NSColor(white: 1, alpha: 0.14), fg: .white, border: NSColor(white: 1, alpha: 0.45), borderWidth: 2, radius: 18)
            sb.target = self
            sb.action = #selector(dismissTapped)
            sb.widthAnchor.constraint(equalToConstant: 440).isActive = true
            sb.heightAnchor.constraint(equalToConstant: 70).isActive = true
            let bs = NSStackView(views: [db, sb])
            bs.orientation = .vertical
            bs.alignment = .centerX
            bs.spacing = 16
            views.append(bs)
            disconnectButton = db
            dismissButton = sb
        }

        views.append(footerLabel)

        let stack = NSStackView(views: views)
        stack.orientation = .vertical
        stack.alignment = .centerX
        stack.spacing = isPrimary ? 20 : 16
        stack.setCustomSpacing(isPrimary ? 4 : 2, after: iconView)
        stack.setCustomSpacing(isPrimary ? 10 : 4, after: titleLabel)
        stack.setCustomSpacing(isPrimary ? 22 : 14, after: subtitleLabel)
        stack.translatesAutoresizingMaskIntoConstraints = false
        addSubview(stack)

        NSLayoutConstraint.activate([
            stack.centerXAnchor.constraint(equalTo: centerXAnchor),
            stack.centerYAnchor.constraint(equalTo: centerYAnchor, constant: isPrimary ? 8 : 0),
            stack.leadingAnchor.constraint(greaterThanOrEqualTo: leadingAnchor, constant: 60),
            stack.trailingAnchor.constraint(lessThanOrEqualTo: trailingAnchor, constant: -60),
            iconView.widthAnchor.constraint(equalToConstant: isPrimary ? 136 : 100),
            iconView.heightAnchor.constraint(equalToConstant: isPrimary ? 120 : 90)
        ])
    }

    func startAnimations() {
        let glowPulse = CABasicAnimation(keyPath: "opacity")
        glowPulse.fromValue = 0.55
        glowPulse.toValue = 1.0
        glowPulse.duration = 0.7
        glowPulse.autoreverses = true
        glowPulse.repeatCount = .infinity
        glowPulse.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        glowLayer.add(glowPulse, forKey: "glowPulse")

        let borderPulse = CABasicAnimation(keyPath: "borderColor")
        borderPulse.fromValue = NSColor(hex: "#FF2E3E").cgColor
        borderPulse.toValue = NSColor(hex: "#FFD60A").cgColor
        borderPulse.duration = 0.6
        borderPulse.autoreverses = true
        borderPulse.repeatCount = .infinity
        borderPulse.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        borderLayer.add(borderPulse, forKey: "borderPulse")
    }

    func animateStep() {
        topStripes?.phase += 1.6
        bottomStripes?.phase -= 1.6
    }

    func updateEvidence(text: String) {
        evidenceLabel.stringValue = "检测信号：" + text
    }

    func setFooter(_ text: String) {
        footerLabel.stringValue = text
    }

    @objc private func disconnectTapped() {
        GuardLog.shared.log("disconnect button tapped")
        onDisconnect?()
    }
    @objc private func dismissTapped() {
        GuardLog.shared.log("dismiss: button tapped")
        onDismiss?()
    }
}

// MARK: - Views: edge alert (border frame, transparent center)

final class EdgeWindow: NSWindow {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

final class EdgeContentView: NSView {
    enum Edge { case top, bottom, left, right }
    let isPrimary: Bool
    let barWidth: CGFloat
    var demo = false
    var elapsedText: String = "00:00:00"
    private var phase: CGFloat = 0
    private var animTimer: Timer?
    private var t0 = Date()

    init(frame: NSRect, primary: Bool, barWidth: CGFloat, demo: Bool) {
        self.isPrimary = primary
        self.barWidth = barWidth
        self.demo = demo
        super.init(frame: frame)
    }
    required init?(coder: NSCoder) { fatalError() }

    override var isOpaque: Bool { false }
    override func hitTest(_ point: NSPoint) -> NSView? { return nil }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        if window != nil && animTimer == nil {
            t0 = Date()
            let t = Timer(timeInterval: 0.05, repeats: true) { [weak self] _ in
                guard let self = self else { return }
                self.phase += 0.105
                self.needsDisplay = true
            }
            RunLoop.main.add(t, forMode: .common)
            animTimer = t
        } else if window == nil {
            animTimer?.invalidate()
            animTimer = nil
        }
    }
    deinit { animTimer?.invalidate() }

    private func drawBand(_ ctx: CGContext, _ edge: Edge, w: CGFloat, h: CGFloat, bar: CGFloat, edgeN: CGFloat, hzEnd: CGFloat, fadeN: CGFloat, lineCol: (CGFloat, CGFloat, CGFloat), scroll: CGFloat) {
        ctx.saveGState()
        var length: CGFloat
        switch edge {
        case .top:
            length = w
            ctx.translateBy(x: 0, y: h)
            ctx.scaleBy(x: 1, y: -1)
        case .bottom:
            length = w
        case .left:
            length = h
            ctx.translateBy(x: 0, y: h)
            ctx.rotate(by: -.pi / 2)
        case .right:
            length = h
            ctx.translateBy(x: w, y: 0)
            ctx.rotate(by: .pi / 2)
        }
        // 外沿亮线
        ctx.setFillColor(red: lineCol.0, green: lineCol.1, blue: lineCol.2, alpha: 0.97)
        ctx.fill(CGRect(x: 0, y: 0, width: length, height: edgeN))
        // 黄黑滚动警示条
        let hzH = hzEnd - edgeN
        if hzH > 0 {
            ctx.setFillColor(red: 0.09, green: 0.067, blue: 0.039, alpha: 0.92)
            ctx.fill(CGRect(x: 0, y: edgeN, width: length, height: hzH))
            let sw = max(4.0, hzH * 0.96)
            let period = sw * 2
            ctx.setFillColor(red: 1.0, green: 0.839, blue: 0.039, alpha: 0.92)
            let offset = scroll.truncatingRemainder(dividingBy: period)
            var base = -period * 2 - offset
            while base < length + period * 2 {
                let p = CGMutablePath()
                p.move(to: CGPoint(x: base - edgeN, y: edgeN))
                p.addLine(to: CGPoint(x: base - edgeN + sw, y: edgeN))
                p.addLine(to: CGPoint(x: base - hzEnd + sw, y: hzEnd))
                p.addLine(to: CGPoint(x: base - hzEnd, y: hzEnd))
                p.closeSubpath()
                ctx.addPath(p)
                ctx.fillPath()
                base += period
            }
        }
        // 向内渐隐的红光
        let colors = [CGColor(red: 0.88, green: 0.13, blue: 0.20, alpha: 0.58), CGColor(red: 0.45, green: 0.05, blue: 0.09, alpha: 0.0)] as CFArray
        if let grad = CGGradient(colorsSpace: CGColorSpaceCreateDeviceRGB(), colors: colors, locations: [0.0, 1.0]) {
            ctx.saveGState()
            ctx.clip(to: CGRect(x: 0, y: hzEnd, width: length, height: fadeN))
            ctx.drawLinearGradient(grad, start: CGPoint(x: 0, y: hzEnd), end: CGPoint(x: 0, y: bar), options: [])
            ctx.restoreGState()
        }
        ctx.restoreGState()
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        let w = bounds.width, h = bounds.height
        guard w > 4, h > 4 else { return }
        let bar = max(10, min(barWidth, min(w, h) / 3))
        let pulse = 0.5 + 0.5 * sin(phase)
        let t = CGFloat(Date().timeIntervalSince(t0))
        let scroll = t * 85.0
        let edgeN = max(2.0, min(2.5, bar / 4))
        var hzEnd = edgeN + bar * 0.34
        if hzEnd > bar - 6 { hzEnd = bar - (bar - edgeN) / 2 }
        if hzEnd < edgeN + 2 { hzEnd = edgeN + 2 }
        let fadeN = max(2.0, bar - hzEnd)

        let lineCol: (CGFloat, CGFloat, CGFloat) = (1.0, 0.247 + (0.839 - 0.247) * pulse, 0.208 + (0.039 - 0.208) * pulse)

        drawBand(ctx, .top, w: w, h: h, bar: bar, edgeN: edgeN, hzEnd: hzEnd, fadeN: fadeN, lineCol: lineCol, scroll: scroll)
        drawBand(ctx, .bottom, w: w, h: h, bar: bar, edgeN: edgeN, hzEnd: hzEnd, fadeN: fadeN, lineCol: lineCol, scroll: scroll)
        drawBand(ctx, .left, w: w, h: h, bar: bar, edgeN: edgeN, hzEnd: hzEnd, fadeN: fadeN, lineCol: lineCol, scroll: scroll)
        drawBand(ctx, .right, w: w, h: h, bar: bar, edgeN: edgeN, hzEnd: hzEnd, fadeN: fadeN, lineCol: lineCol, scroll: scroll)

        // 顶部条带内文字
        let fontPx = min(17.0, fadeN * 0.72)
        if fontPx >= 10.0 {
            var text: String
            if demo {
                text = "演示模式 · 本机正在被远程控制 · 已持续 " + elapsedText
            } else {
                text = "本机正在被远程控制 · 已持续 " + elapsedText
            }
            if isPrimary {
                let more = "按 ⌃⌥G 隐藏"
                let probe = NSAttributedString(string: text + " · " + more, attributes: [.font: NSFont.systemFont(ofSize: fontPx, weight: .bold)])
                if probe.size().width <= w - 40 { text += " · " + more }
            }
            let shadow = NSShadow()
            shadow.shadowColor = NSColor.black.withAlphaComponent(0.55)
            shadow.shadowBlurRadius = 3
            shadow.shadowOffset = NSSize(width: 0, height: -1)
            let attr = NSAttributedString(string: text, attributes: [
                .font: NSFont.systemFont(ofSize: fontPx, weight: .bold),
                .foregroundColor: NSColor.white.withAlphaComponent(0.95),
                .shadow: shadow
            ])
            let sz = attr.size()
            if sz.width <= w - 20 {
                let x = (w - sz.width) / 2
                // AppKit 未翻转坐标：顶部 fade 区中心 y = h - (hzEnd + fadeN/2)
                let centerY = h - (hzEnd + fadeN / 2)
                attr.draw(at: NSPoint(x: x, y: centerY - sz.height / 2))
            }
        }
    }
}

// MARK: - Views: corner dots

final class DotWindow: NSWindow {
    override var canBecomeKey: Bool { false }
    override var canBecomeMain: Bool { false }
}

final class DotContentView: NSView {
    let dotSize: CGFloat
    init(frame: NSRect, dotSize: CGFloat) {
        self.dotSize = dotSize
        super.init(frame: frame)
    }
    required init?(coder: NSCoder) { fatalError() }

    override func viewDidMoveToWindow() {
        super.viewDidMoveToWindow()
        guard window != nil else { return }
        wantsLayer = true
        layer?.backgroundColor = NSColor.clear.cgColor
        let a = CABasicAnimation(keyPath: "opacity")
        a.fromValue = 0.26
        a.toValue = 1.0
        a.duration = 0.55
        a.autoreverses = true
        a.repeatCount = .infinity
        a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        layer?.add(a, forKey: "blink")
    }

    override func draw(_ dirtyRect: NSRect) {
        guard let ctx = NSGraphicsContext.current?.cgContext else { return }
        let c = CGPoint(x: bounds.midX, y: bounds.midY)
        let R = dotSize / 2.0
        let glowR = bounds.width / 2.0 - 0.6
        let cs = CGColorSpaceCreateDeviceRGB()
        let colors = [
            CGColor(colorSpace: cs, components: [1.0, 0.235, 0.212, 0.40])!,
            CGColor(colorSpace: cs, components: [1.0, 0.16, 0.14, 0.0])!
        ] as CFArray
        if let grad = CGGradient(colorsSpace: cs, colors: colors, locations: [0.0, 1.0]) {
            ctx.drawRadialGradient(grad, startCenter: c, startRadius: R * 0.55, endCenter: c, endRadius: glowR, options: [])
        }
        ctx.setFillColor(CGColor(colorSpace: cs, components: [1.0, 0.235, 0.212, 1.0])!)
        ctx.fillEllipse(in: CGRect(x: c.x - R, y: c.y - R, width: R * 2, height: R * 2))
    }
}

// MARK: - HUD

final class HUDView: NSView {
    var onClick: (() -> Void)?
    private let dot = NSView()
    private let label = NSTextField(labelWithString: "本机被控中 00:00:00 · 点击查看")
    private var blinkOn = true

    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
        layer?.backgroundColor = NSColor(hex: "#15151a", alpha: 0.95).cgColor
        layer?.cornerRadius = 23
        layer?.borderWidth = 2
        layer?.borderColor = NSColor(hex: "#FF3B30", alpha: 0.9).cgColor
        dot.wantsLayer = true
        dot.layer?.backgroundColor = NSColor(hex: "#FF3B30").cgColor
        dot.layer?.cornerRadius = 6
        dot.translatesAutoresizingMaskIntoConstraints = false
        label.translatesAutoresizingMaskIntoConstraints = false
        label.font = NSFont.systemFont(ofSize: 17, weight: .bold)
        label.textColor = .white
        label.alignment = .center
        addSubview(dot)
        addSubview(label)
        NSLayoutConstraint.activate([
            dot.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 20),
            dot.centerYAnchor.constraint(equalTo: centerYAnchor),
            dot.widthAnchor.constraint(equalToConstant: 12),
            dot.heightAnchor.constraint(equalToConstant: 12),
            label.leadingAnchor.constraint(equalTo: dot.trailingAnchor, constant: 12),
            label.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -20),
            label.centerYAnchor.constraint(equalTo: centerYAnchor)
        ])
    }

    required init?(coder: NSCoder) { fatalError() }

    override func acceptsFirstMouse(for event: NSEvent?) -> Bool { true }
    override func mouseDown(with event: NSEvent) { onClick?() }

    func update(text: String) { label.stringValue = text }
    func setBlink(_ on: Bool) {
        if on != blinkOn {
            blinkOn = on
            dot.alphaValue = on ? 1.0 : 0.25
        }
    }
}

// MARK: - AppDelegate

final class AppDelegate: NSObject, NSApplicationDelegate, NSMenuDelegate, UNUserNotificationCenterDelegate {
    let monitor = GuardMonitor()
    let log = GuardLog.shared
    var statusItem: NSStatusItem!

    // full-screen overlay
    var overlayWindows: [OverlayWindow] = []
    var overlayContents: [OverlayContentView] = []
    // edge overlay
    var edgeWindows: [EdgeWindow] = []
    var edgeContents: [EdgeContentView] = []
    // corner dots
    var dotWindows: [DotWindow] = []
    var dotSignature = ""
    // hud
    var hudWindow: NSPanel?
    var hudView: HUDView?

    var mainTimer: Timer?
    var demoObserver: NSObjectProtocol?
    var hotKeyRef: EventHotKeyRef?
    var hotKeyHandler: EventHandlerRef?

    // state
    var controlled = false
    var alertActive = false
    var alertDemo = false
    var alertMode = "full"
    var alertStart: Date?
    var alertDeadline: Date?
    var alertStatusOverride: String?
    var sessionStart: Date?
    var sessionPeakScore = 0.0
    var sessionPeakCPU = 0.0
    var sessionPeakDetail = ""
    var manualKillByMe = false
    var manualKillAt: Date?
    var awaitingExit = false
    var disconnectAt: Date?
    var monitorPaused = false
    var lastSnapshot = SignalSnapshot()
    var pendingDemoMode: String? // 启动后自动演示一次（--demo）
    var simulatingControlled = false // 开发用 --test-controlled 模拟被控
    var testControlledTimer: Timer?

    var defaults: UserDefaults { UserDefaults.standard }
    var launchPlistURL: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents/com.local.uuremoteguard.plist")
    }
    var overlayVisible: Bool { !overlayWindows.isEmpty || !edgeWindows.isEmpty }
    var historyURL: URL { appSupportDir().appendingPathComponent("history.jsonl") }
    var historyCSVURL: URL { appSupportDir().appendingPathComponent("history.csv") }

    // MARK: lifecycle

    func applicationDidFinishLaunching(_ notification: Notification) {
        GuardConfig.registerDefaults()
        log.log("=== \(GUARD_APP_NAME) macOS v\(GUARD_VERSION) launched (pid \(getpid())) ===")
        setupStatusItem()
        setupNotifications()
        setupMonitor()
        setupDemoObserver()
        setupHotkey()

        let t = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in self?.onTimer() }
        RunLoop.main.add(t, forMode: .common)
        mainTimer = t
        updateStatusItem()
    }

    func applicationWillTerminate(_ notification: Notification) {
        if let hk = hotKeyRef { UnregisterEventHotKey(hk) }
        log.log("=== app terminating ===")
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    // MARK: demo signal observer

    func setupDemoObserver() {
        demoObserver = DistributedNotificationCenter.default().addObserver(
            forName: DEMO_NOTIFICATION, object: nil, queue: .main
        ) { [weak self] note in
            guard let self = self else { return }
            let token = (note.object as? String) ?? ""
            self.log.log("demo notification received token=\(token)")
            var mode = "full"
            var autoHud = false
            for part in token.split(separator: "|").map(String.init) {
                if part == "hud" { autoHud = true }
                if part.hasPrefix("mode=") {
                    let m = String(part.dropFirst(5))
                    if m == "full" || m == "edge" || m == "corner" { mode = m }
                }
            }
            if token.split(separator: "|").map(String.init).contains("test") {
                self.startTestControlled(mode: mode)
                if autoHud {
                    DispatchQueue.main.asyncAfter(deadline: .now() + 2.6) { [weak self] in
                        guard let self = self else { return }
                        if self.alertActive { self.userDismissedAlert() }
                    }
                }
                return
            }
            self.startDemo(mode: mode)
            if autoHud {
                DispatchQueue.main.asyncAfter(deadline: .now() + 2.6) { [weak self] in
                    guard let self = self else { return }
                    if self.alertDemo { self.userDismissedAlert() }
                }
            }
        }
    }

    // MARK: global hotkey Ctrl+Option+G

    func setupHotkey() {
        var eventType = EventTypeSpec(eventClass: OSType(kEventClassKeyboard), eventKind: UInt32(kEventHotKeyPressed))
        let selfPtr = Unmanaged.passUnretained(self).toOpaque()
        let status = InstallEventHandler(GetApplicationEventTarget(), { (_, event, userData) -> OSStatus in
            guard let event = event, let userData = userData else { return noErr }
            var hkID = EventHotKeyID()
            let err = withUnsafeMutablePointer(to: &hkID) { ptr in
                GetEventParameter(event, EventParamName(kEventParamDirectObject), EventParamType(typeEventHotKeyID), nil, MemoryLayout<EventHotKeyID>.size, nil, ptr)
            }
            if err == noErr && hkID.id == 1 {
                let delegate = Unmanaged<AppDelegate>.fromOpaque(userData).takeUnretainedValue()
                DispatchQueue.main.async { delegate.hotkeyToggleAlert() }
            }
            return noErr
        }, 1, &eventType, selfPtr, &hotKeyHandler)
        if status != noErr {
            log.log("hotkey handler install failed status=\(status)")
            return
        }
        let hotKeyID = EventHotKeyID(signature: HOTKEY_SIGNATURE, id: 1)
        let reg = RegisterEventHotKey(UInt32(kVK_ANSI_G), UInt32(controlKey | optionKey), hotKeyID, GetApplicationEventTarget(), 0, &hotKeyRef)
        if reg == noErr {
            log.log("hotkey registered: ctrl+option+G")
        } else {
            log.log("hotkey register failed status=\(reg)")
        }
    }

    func hotkeyToggleAlert() {
        if alertDemo {
            log.log("hotkey: dismiss demo")
            endDemo()
            return
        }
        if alertActive {
            log.log("hotkey: dismiss alert")
            dismissAlert(auto: false)
            return
        }
        if controlled {
            log.log("hotkey: reopen alert")
            reopenAlert()
            return
        }
    }

    // MARK: status item / menu

    func setupStatusItem() {
        statusItem = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
        statusItem.button?.imagePosition = .imageLeading
        let menu = NSMenu()
        menu.delegate = self
        menu.autoenablesItems = false
        statusItem.menu = menu
        updateStatusItem()
    }

    func updateStatusItem() {
        guard let button = statusItem.button else { return }
        let blinkPhase = Int(Date().timeIntervalSince1970 * 2) % 2
        if alertDemo {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .bold)
            let img = NSImage(systemSymbolName: "exclamationmark.triangle.fill", accessibilityDescription: "演示中")?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = .systemOrange
            button.attributedTitle = NSAttributedString(string: " 演示中", attributes: [
                .font: NSFont.systemFont(ofSize: 13, weight: .bold),
                .foregroundColor: NSColor.systemOrange
            ])
            button.alphaValue = 1.0
        } else if controlled {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .bold)
            let img = NSImage(systemSymbolName: "exclamationmark.triangle.fill", accessibilityDescription: "被控中")?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = .systemRed
            button.attributedTitle = NSAttributedString(string: " 被控中", attributes: [
                .font: NSFont.systemFont(ofSize: 13, weight: .bold),
                .foregroundColor: NSColor.systemRed
            ])
            button.alphaValue = blinkPhase == 0 ? 1.0 : 0.45
        } else if monitorPaused {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
            let img = NSImage(systemSymbolName: "pause.circle", accessibilityDescription: "已暂停")?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = .secondaryLabelColor
            button.attributedTitle = NSAttributedString(string: " 已暂停", attributes: [
                .font: NSFont.systemFont(ofSize: 13, weight: .medium),
                .foregroundColor: NSColor.secondaryLabelColor
            ])
            button.alphaValue = 1.0
        } else {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
            let img = NSImage(systemSymbolName: "shield.lefthalf.filled", accessibilityDescription: GUARD_APP_NAME)?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = nil
            button.attributedTitle = NSAttributedString(string: "")
            button.alphaValue = 1.0
        }
    }

    func disabledItem(_ title: String) -> NSMenuItem {
        let it = NSMenuItem(title: title, action: nil, keyEquivalent: "")
        it.isEnabled = false
        return it
    }

    func smallDisabledItem(_ title: String) -> NSMenuItem {
        let it = NSMenuItem(title: title, action: nil, keyEquivalent: "")
        it.isEnabled = false
        it.attributedTitle = NSAttributedString(string: title, attributes: [
            .font: NSFont.systemFont(ofSize: 11),
            .foregroundColor: NSColor.secondaryLabelColor
        ])
        return it
    }

    func actionItem(_ title: String, _ action: Selector, tag: Int = 0, state: Bool = false) -> NSMenuItem {
        let it = NSMenuItem(title: title, action: action, keyEquivalent: "")
        it.target = self
        it.tag = tag
        it.state = state ? .on : .off
        return it
    }

    func durationLabel(_ sec: Int) -> String {
        return sec == 0 ? "0 秒（直到手动关闭）" : "\(sec) 秒"
    }

    func modeLabel(_ m: String) -> String {
        switch m {
        case "edge": return "屏幕边缘提醒"
        case "corner": return "屏幕角落红点"
        default: return "全屏提醒"
        }
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()

        // ---- 状态 ----
        let statusText: String
        if alertDemo {
            statusText = "状态：演示中（\(modeLabel(alertMode))）"
        } else if monitorPaused && !controlled {
            statusText = "状态：守护已暂停"
        } else if controlled {
            statusText = "状态：⚠️ 本机正在被远程控制（已持续 \(elapsedString())）"
        } else {
            statusText = "状态：守护中 · 未被控制"
        }
        menu.addItem(disabledItem(statusText))

        let snap = lastSnapshot
        let sigText: String
        if snap.learning {
            let who = snap.serverAlive ? "已找到 \(snap.serverName)" : "等待 UURemoteServer / GameViewerServer 启动"
            sigText = "信号：基线学习中…（\(who)）"
        } else if !snap.serverAlive {
            sigText = "信号：未检测到 UU远程 helper 进程"
        } else {
            sigText = String(format: "信号：CPU %.1f%% · UDP新 %d · TCP超 %d · 线程+%d · 评分 %.1f", snap.cpu * 100, snap.udpNew, snap.tcpExtra, snap.threadExtra, snap.score)
        }
        menu.addItem(smallDisabledItem(sigText))
        menu.addItem(.separator())

        // ---- 测试提醒 ----
        let demoItem = NSMenuItem(title: "测试提醒（8 秒演示，静音）", action: nil, keyEquivalent: "")
        let demoMenu = NSMenu(title: "测试提醒")
        demoMenu.autoenablesItems = false
        demoMenu.addItem(actionItem("全屏提醒", #selector(demoFullAction)))
        demoMenu.addItem(actionItem("屏幕边缘提醒", #selector(demoEdgeAction)))
        demoMenu.addItem(actionItem("屏幕角落红点", #selector(demoCornerAction)))
        demoItem.submenu = demoMenu
        menu.addItem(demoItem)

        if alertActive || alertDemo {
            menu.addItem(actionItem("停止当前提醒（⌃⌥G）", #selector(stopAlertAction)))
        }
        if controlled {
            menu.addItem(actionItem("立即断开远控", #selector(disconnectAction)))
        }
        menu.addItem(.separator())

        // ---- 提醒样式 ----
        let styleItem = NSMenuItem(title: "提醒样式（当前：\(modeLabel(GuardConfig.alertMode))）", action: nil, keyEquivalent: "")
        let styleMenu = NSMenu(title: "提醒样式")
        styleMenu.autoenablesItems = false
        styleMenu.addItem(actionItem("全屏提醒", #selector(setModeAction(_:)), tag: 0, state: GuardConfig.alertMode == "full"))
        styleMenu.addItem(actionItem("屏幕边缘提醒（中间透明不遮挡）", #selector(setModeAction(_:)), tag: 1, state: GuardConfig.alertMode == "edge"))
        styleMenu.addItem(actionItem("屏幕角落红点（仅角落闪烁）", #selector(setModeAction(_:)), tag: 2, state: GuardConfig.alertMode == "corner"))
        styleItem.submenu = styleMenu
        menu.addItem(styleItem)

        // ---- 边缘宽度 ----
        let ewItem = NSMenuItem(title: "屏幕边缘宽度（\(GuardConfig.edgeWidth) pt）", action: nil, keyEquivalent: "")
        let ewMenu = NSMenu(title: "屏幕边缘宽度")
        ewMenu.autoenablesItems = false
        for (i, v) in GuardConfig.edgeWidthPresets.enumerated() {
            ewMenu.addItem(actionItem("\(v) pt", #selector(setEdgeWidthAction(_:)), tag: i, state: GuardConfig.edgeWidth == v))
        }
        ewItem.submenu = ewMenu
        menu.addItem(ewItem)

        // ---- 时长 ----
        let fdItem = NSMenuItem(title: "全屏提醒时长（\(durationLabel(GuardConfig.fullDurationSec))）", action: nil, keyEquivalent: "")
        let fdMenu = NSMenu(title: "全屏提醒时长")
        fdMenu.autoenablesItems = false
        for (i, v) in GuardConfig.durationPresets.enumerated() {
            fdMenu.addItem(actionItem(durationLabel(v), #selector(setFullDurationAction(_:)), tag: i, state: GuardConfig.fullDurationSec == v))
        }
        fdItem.submenu = fdMenu
        menu.addItem(fdItem)

        let edItem = NSMenuItem(title: "边缘提醒时长（\(durationLabel(GuardConfig.edgeDurationSec))）", action: nil, keyEquivalent: "")
        let edMenu = NSMenu(title: "边缘提醒时长")
        edMenu.autoenablesItems = false
        for (i, v) in GuardConfig.durationPresets.enumerated() {
            edMenu.addItem(actionItem(durationLabel(v), #selector(setEdgeDurationAction(_:)), tag: i, state: GuardConfig.edgeDurationSec == v))
        }
        edItem.submenu = edMenu
        menu.addItem(edItem)

        // ---- 角落红点 ----
        let dotItem = NSMenuItem(title: "角落红点", action: nil, keyEquivalent: "")
        let dotMenu = NSMenu(title: "角落红点")
        dotMenu.autoenablesItems = false
        dotMenu.addItem(actionItem("被控时常驻角落红点", #selector(toggleCornerDotsAction), state: GuardConfig.cornerDots))
        let sizeSub = NSMenuItem(title: "红点大小（\(GuardConfig.cornerSize) pt）", action: nil, keyEquivalent: "")
        let sizeMenu = NSMenu(title: "红点大小")
        sizeMenu.autoenablesItems = false
        for (i, v) in GuardConfig.cornerSizePresets.enumerated() {
            sizeMenu.addItem(actionItem("\(v) pt", #selector(setCornerSizeAction(_:)), tag: i, state: GuardConfig.cornerSize == v))
        }
        sizeSub.submenu = sizeMenu
        dotMenu.addItem(sizeSub)
        let maskSub = NSMenuItem(title: "显示角落（可多选）", action: nil, keyEquivalent: "")
        let maskMenu = NSMenu(title: "显示角落")
        maskMenu.autoenablesItems = false
        let mask = GuardConfig.cornerMask
        maskMenu.addItem(actionItem("左上", #selector(toggleCornerMaskAction(_:)), tag: 1, state: (mask & 1) != 0))
        maskMenu.addItem(actionItem("右上", #selector(toggleCornerMaskAction(_:)), tag: 2, state: (mask & 2) != 0))
        maskMenu.addItem(actionItem("左下", #selector(toggleCornerMaskAction(_:)), tag: 4, state: (mask & 4) != 0))
        maskMenu.addItem(actionItem("右下", #selector(toggleCornerMaskAction(_:)), tag: 8, state: (mask & 8) != 0))
        maskSub.submenu = maskMenu
        dotMenu.addItem(maskSub)
        dotItem.submenu = dotMenu
        menu.addItem(dotItem)

        menu.addItem(actionItem("提醒时接管鼠标键盘焦点（关闭=鼠标穿透）", #selector(toggleTakeFocusAction), state: GuardConfig.takeFocus))
        menu.addItem(actionItem("在所有显示器上提醒", #selector(toggleAllMonitorsAction), state: GuardConfig.allMonitors))
        menu.addItem(.separator())

        menu.addItem(actionItem("暂停守护", #selector(togglePauseAction), state: monitorPaused))
        menu.addItem(actionItem("记录每 tick 信号日志（调试）", #selector(toggleTraceAction), state: GuardConfig.trace))
        menu.addItem(actionItem("登录时自动启动", #selector(toggleLaunchAtLogin), state: FileManager.default.fileExists(atPath: launchPlistURL.path)))
        menu.addItem(actionItem("打开运行日志", #selector(openLog)))
        menu.addItem(actionItem("导出历史 CSV…", #selector(exportHistoryAction)))
        menu.addItem(actionItem("清空历史记录", #selector(clearHistoryAction)))
        menu.addItem(actionItem("重新加载监控进程", #selector(reloadMonitor)))
        menu.addItem(.separator())
        menu.addItem(actionItem("退出\(GUARD_APP_NAME)（停止守护）", #selector(quitAction)))
    }

    // MARK: menu actions

    @objc func demoFullAction() { startDemo(mode: "full") }
    @objc func demoEdgeAction() { startDemo(mode: "edge") }
    @objc func demoCornerAction() { startDemo(mode: "corner") }

    @objc func stopAlertAction() {
        if alertDemo { endDemo() } else if alertActive { userDismissedAlert() }
    }

    @objc func disconnectAction() {
        if alertDemo { endDemo() } else { userRequestedDisconnect() }
    }

    @objc func setModeAction(_ sender: NSMenuItem) {
        let modes = ["full", "edge", "corner"]
        let m = modes[min(2, max(0, sender.tag))]
        GuardConfig.alertMode = m
        log.log("setting: alertMode=\(m)")
    }

    @objc func setEdgeWidthAction(_ sender: NSMenuItem) {
        let presets = GuardConfig.edgeWidthPresets
        guard sender.tag >= 0 && sender.tag < presets.count else { return }
        GuardConfig.edgeWidth = presets[sender.tag]
        log.log("setting: edgeWidth=\(GuardConfig.edgeWidth)")
        if alertActive && alertMode == "edge" {
            destroyAlertWindows()
            showEdgeOverlay(demo: alertDemo)
        }
    }

    @objc func setFullDurationAction(_ sender: NSMenuItem) {
        let presets = GuardConfig.durationPresets
        guard sender.tag >= 0 && sender.tag < presets.count else { return }
        GuardConfig.fullDurationSec = presets[sender.tag]
        log.log("setting: fullDurationSec=\(GuardConfig.fullDurationSec)")
        if alertActive && alertMode == "full" && !alertDemo {
            applyDeadline(seconds: GuardConfig.fullDurationSec)
        }
    }

    @objc func setEdgeDurationAction(_ sender: NSMenuItem) {
        let presets = GuardConfig.durationPresets
        guard sender.tag >= 0 && sender.tag < presets.count else { return }
        GuardConfig.edgeDurationSec = presets[sender.tag]
        log.log("setting: edgeDurationSec=\(GuardConfig.edgeDurationSec)")
        if alertActive && alertMode == "edge" && !alertDemo {
            applyDeadline(seconds: GuardConfig.edgeDurationSec)
        }
    }

    func applyDeadline(seconds: Int) {
        if seconds > 0 {
            alertDeadline = (alertStart ?? Date()).addingTimeInterval(TimeInterval(seconds))
        } else {
            alertDeadline = nil
        }
    }

    @objc func toggleCornerDotsAction() {
        GuardConfig.cornerDots = !GuardConfig.cornerDots
        log.log("setting: cornerDots=\(GuardConfig.cornerDots)")
        syncCornerDots()
    }

    @objc func setCornerSizeAction(_ sender: NSMenuItem) {
        let presets = GuardConfig.cornerSizePresets
        guard sender.tag >= 0 && sender.tag < presets.count else { return }
        GuardConfig.cornerSize = presets[sender.tag]
        log.log("setting: cornerSize=\(GuardConfig.cornerSize)")
        syncCornerDots()
    }

    @objc func toggleCornerMaskAction(_ sender: NSMenuItem) {
        let bit = sender.tag
        var m = GuardConfig.cornerMask
        if (m & bit) != 0 { m &= ~bit } else { m |= bit }
        GuardConfig.cornerMask = m // setter: 0 -> 15
        log.log("setting: cornerMask=\(GuardConfig.cornerMask)")
        syncCornerDots()
    }

    @objc func toggleTakeFocusAction() {
        GuardConfig.takeFocus = !GuardConfig.takeFocus
        log.log("setting: takeFocus=\(GuardConfig.takeFocus)")
        if alertActive && alertMode == "full" {
            destroyAlertWindows()
            showFullOverlay(demo: alertDemo)
        }
    }

    @objc func toggleAllMonitorsAction() {
        GuardConfig.allMonitors = !GuardConfig.allMonitors
        log.log("setting: allMonitors=\(GuardConfig.allMonitors)")
        if alertActive {
            if alertMode == "full" {
                destroyAlertWindows()
                showFullOverlay(demo: alertDemo)
            } else if alertMode == "edge" {
                destroyAlertWindows()
                showEdgeOverlay(demo: alertDemo)
            }
        }
        syncCornerDots()
    }

    @objc func togglePauseAction() {
        monitorPaused = !monitorPaused
        monitor.paused = monitorPaused
        log.log("setting: paused=\(monitorPaused)")
        updateStatusItem()
        syncCornerDots()
    }

    @objc func toggleTraceAction() {
        GuardConfig.trace = !GuardConfig.trace
        log.log("setting: trace=\(GuardConfig.trace)")
    }

    @objc func toggleLaunchAtLogin() {
        if FileManager.default.fileExists(atPath: launchPlistURL.path) {
            _ = runCmd("/bin/launchctl", ["bootout", "gui/\(getuid())", launchPlistURL.path])
            try? FileManager.default.removeItem(at: launchPlistURL)
            log.log("launch-at-login disabled")
        } else {
            writeLaunchPlist()
            _ = runCmd("/bin/launchctl", ["bootstrap", "gui/\(getuid())", launchPlistURL.path])
            log.log("launch-at-login enabled")
        }
    }

    func writeLaunchPlist() {
        let exe = Bundle.main.executablePath ?? CommandLine.arguments[0]
        let plist = """
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key><string>com.local.uuremoteguard</string>
    <key>ProgramArguments</key>
    <array>
        <string>\(exe)</string>
        <string>--daemon</string>
    </array>
    <key>RunAtLoad</key><true/>
    <key>KeepAlive</key><true/>
    <key>ThrottleInterval</key><integer>5</integer>
    <key>LimitLoadToSessionType</key><string>Aqua</string>
    <key>StandardOutPath</key><string>\(log.dir.path)/stdout.log</string>
    <key>StandardErrorPath</key><string>\(log.dir.path)/stderr.log</string>
</dict>
</plist>
"""
        try? FileManager.default.createDirectory(at: launchPlistURL.deletingLastPathComponent(), withIntermediateDirectories: true)
        try? plist.write(to: launchPlistURL, atomically: true, encoding: .utf8)
    }

    @objc func openLog() {
        NSWorkspace.shared.activateFileViewerSelecting([log.fileURL])
    }

    @objc func reloadMonitor() {
        monitor.stop()
        let fresh = Timer(timeInterval: 0.3, repeats: false) { [weak self] _ in
            self?.monitor.start()
            self?.log.log("monitor reloaded by user")
        }
        RunLoop.main.add(fresh, forMode: .common)
    }

    @objc func quitAction() {
        log.log("user requested quit")
        NSApp.terminate(nil)
    }

    // MARK: notifications

    func setupNotifications() {
        let center = UNUserNotificationCenter.current()
        center.delegate = self
        center.requestAuthorization(options: [.alert, .sound]) { granted, error in
            GuardLog.shared.log("notification auth granted=\(granted) err=\(String(describing: error))")
        }
    }

    func postSystemNotification() {
        let center = UNUserNotificationCenter.current()
        center.getNotificationSettings { settings in
            if settings.authorizationStatus == .authorized || settings.authorizationStatus == .provisional {
                let content = UNMutableNotificationContent()
                content.title = "⚠️ 本机正在被远程控制"
                content.body = "UU远程 控制会话进行中，请立即确认。"
                content.sound = nil
                let req = UNNotificationRequest(identifier: "controlled-\(UUID().uuidString)", content: content, trigger: nil)
                center.add(req)
            } else {
                DispatchQueue.global(qos: .utility).async {
                    _ = runCmd("/usr/bin/osascript", ["-e", "display notification \"UU远程 控制会话进行中，请立即确认。\" with title \"⚠️ 本机正在被远程控制\" subtitle \"被控守卫\""])
                }
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification, withCompletionHandler completionHandler: @escaping (UNNotificationPresentationOptions) -> Void) {
        completionHandler([.banner, .list])
    }

    // MARK: monitor

    func setupMonitor() {
        monitor.onSnapshot = { [weak self] snap in
            guard let self = self else { return }
            self.lastSnapshot = snap
            guard !self.alertDemo, !self.simulatingControlled, self.alertStatusOverride == nil else { return }
            let ev = snap.evidence
            let text = ev.isEmpty ? String(format: "综合信号评分 %.1f", snap.score) : ev.joined(separator: " · ")
            for c in self.overlayContents { c.updateEvidence(text: text) }
        }
        monitor.onEnterControlled = { [weak self] snap in self?.handleEnterControlled(snap) }
        monitor.onExitControlled = { [weak self] snap in self?.handleExitControlled(snap) }
        monitor.start()
    }

    func handleEnterControlled(_ snap: SignalSnapshot) {
        guard !alertDemo else { return }
        controlled = true
        sessionStart = Date()
        sessionPeakScore = snap.score
        sessionPeakCPU = snap.cpu
        sessionPeakDetail = snap.evidence.joined(separator: " · ")
        awaitingExit = false
        manualKillByMe = false
        manualKillAt = nil
        alertStatusOverride = nil
        log.log("ALERT: entering controlled state; \(snap.summary)")
        startAlert(demo: false, mode: GuardConfig.alertMode)
        postSystemNotification()
        updateStatusItem()
    }

    func handleExitControlled(_ snap: SignalSnapshot) {
        let st = sessionStart ?? Date()
        let dur = max(1, Int(Date().timeIntervalSince(st) + 0.5))
        var reason = "remote_end"
        if manualKillByMe, let t = manualKillAt, Date().timeIntervalSince(t) < 10.0 { reason = "manual_disconnect" }
        log.log(String(format: "ALERT: controlled session ended after %ds reason=%@; %@", dur, reason, snap.summary))
        addHistory(kind: "controlled", start: st, end: Date(), durSec: dur, peakScore: sessionPeakScore, peakCPU: sessionPeakCPU, detail: sessionPeakDetail, endReason: reason)
        closeAlertState()
        hideHUD()
        controlled = false
        sessionStart = nil
        awaitingExit = false
        manualKillByMe = false
        manualKillAt = nil
        updateStatusItem()
        syncCornerDots()
    }

    // MARK: history

    func addHistory(kind: String, start: Date, end: Date, durSec: Int, peakScore: Double, peakCPU: Double, detail: String, endReason: String) {
        let dict: [String: Any] = [
            "kind": kind,
            "start_ms": Int64(start.timeIntervalSince1970 * 1000),
            "end_ms": Int64(end.timeIntervalSince1970 * 1000),
            "dur_sec": durSec,
            "peak_score": peakScore,
            "peak_cpu": peakCPU,
            "detail": detail,
            "end_reason": endReason
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: dict, options: []),
              let line = String(data: data, encoding: .utf8) else { return }
        let url = historyURL
        if let h = try? FileHandle(forWritingTo: url) {
            defer { try? h.close() }
            _ = try? h.seekToEnd()
            try? h.write(contentsOf: (line + "\n").data(using: .utf8)!)
        } else {
            try? (line + "\n").write(to: url, atomically: true, encoding: .utf8)
        }
        log.log("history added: dur=\(durSec)s reason=\(endReason) peak=\(String(format: "%.1f", peakScore))")
    }

    @objc func exportHistoryAction() {
        let url = historyURL
        guard let text = try? String(contentsOf: url, encoding: .utf8) else {
            log.log("history export: no history yet")
            return
        }
        var rows: [String] = ["类型,开始时间,结束时间,持续秒数,峰值评分,峰值CPU(%),检测信号,结束方式"]
        let df = DateFormatter()
        df.dateFormat = "yyyy-MM-dd HH:mm:ss"
        func esc(_ s: String) -> String { return "\"" + s.replacingOccurrences(of: "\"", with: "\"\"") + "\"" }
        for line in text.split(separator: "\n") {
            guard let d = line.data(using: .utf8),
                  let obj = try? JSONSerialization.jsonObject(with: d) as? [String: Any] else { continue }
            let kind = (obj["kind"] as? String) ?? ""
            let startMs = (obj["start_ms"] as? Double) ?? Double((obj["start_ms"] as? Int64) ?? 0)
            let endMs = (obj["end_ms"] as? Double) ?? Double((obj["end_ms"] as? Int64) ?? 0)
            let dur = (obj["dur_sec"] as? Int) ?? 0
            let ps = (obj["peak_score"] as? Double) ?? 0
            let pc = (obj["peak_cpu"] as? Double) ?? 0
            let detail = (obj["detail"] as? String) ?? ""
            let reason = (obj["end_reason"] as? String) ?? ""
            let s1 = df.string(from: Date(timeIntervalSince1970: startMs / 1000.0))
            let s2 = df.string(from: Date(timeIntervalSince1970: endMs / 1000.0))
            rows.append([esc(kind == "controlled" ? "本机被控" : kind), esc(s1), esc(s2), "\(dur)", String(format: "%.1f", ps), String(format: "%.1f", pc * 100), esc(detail), esc(reason)].joined(separator: ","))
        }
        let csv = "\u{FEFF}" + rows.joined(separator: "\r\n") + "\r\n"
        do {
            try csv.write(to: historyCSVURL, atomically: true, encoding: .utf8)
            log.log("history exported to \(historyCSVURL.path)")
            NSWorkspace.shared.activateFileViewerSelecting([historyCSVURL])
        } catch {
            log.log("history export failed: \(error.localizedDescription)")
        }
    }

    @objc func clearHistoryAction() {
        NSApp.activate(ignoringOtherApps: true)
        let alert = NSAlert()
        alert.messageText = "清空历史记录？"
        alert.informativeText = "将删除 \(historyURL.path) 中的全部记录，且不可恢复。"
        alert.addButton(withTitle: "清空")
        alert.addButton(withTitle: "取消")
        if alert.runModal() == .alertFirstButtonReturn {
            try? FileManager.default.removeItem(at: historyURL)
            log.log("history cleared by user")
        }
    }

    // MARK: alert presentation

    func elapsedString() -> String {
        var base: Date?
        if alertDemo { base = alertStart } else { base = sessionStart ?? alertStart }
        guard let st = base else { return "00:00:00" }
        let e = max(0, Int(Date().timeIntervalSince(st)))
        return String(format: "%02d:%02d:%02d", e / 3600, (e % 3600) / 60, e % 60)
    }

    func targetScreens() -> [NSScreen] {
        let all = NSScreen.screens
        if GuardConfig.allMonitors { return all }
        if let first = all.first { return [first] }
        return []
    }

    func destroyAlertWindows() {
        for w in overlayWindows {
            w.orderOut(nil)
            w.close()
        }
        overlayWindows.removeAll()
        overlayContents.removeAll()
        for w in edgeWindows {
            w.orderOut(nil)
            w.close()
        }
        edgeWindows.removeAll()
        edgeContents.removeAll()
    }

    func closeAlertState() {
        destroyAlertWindows()
        alertActive = false
        alertDemo = false
        alertStart = nil
        alertDeadline = nil
        alertStatusOverride = nil
    }

    func startAlert(demo: Bool, mode: String) {
        let m = (mode == "edge" || mode == "corner") ? mode : "full"
        destroyAlertWindows()
        alertActive = true
        alertDemo = demo
        alertMode = m
        alertStart = Date()
        alertStatusOverride = nil
        if demo {
            alertDeadline = Date().addingTimeInterval(8)
        } else if m == "full" {
            alertDeadline = GuardConfig.fullDurationSec > 0 ? Date().addingTimeInterval(TimeInterval(GuardConfig.fullDurationSec)) : nil
        } else if m == "edge" {
            alertDeadline = GuardConfig.edgeDurationSec > 0 ? Date().addingTimeInterval(TimeInterval(GuardConfig.edgeDurationSec)) : nil
        } else {
            alertDeadline = nil
        }
        hideHUD()
        if m == "full" { showFullOverlay(demo: demo) }
        else if m == "edge" { showEdgeOverlay(demo: demo) }
        if m == "corner" && !demo {
            // 纯角落红点 + 托盘红闪：不显示全屏/边缘窗口与 HUD
            alertActive = false
            alertStart = nil
            alertDeadline = nil
        }
        let dur = alertDeadline.map { Int(max(0, $0.timeIntervalSince(Date()))) } ?? 0
        log.log("alert-shown mode=\(m) screens=\(targetScreens().count) demo=\(demo) focus=\(GuardConfig.takeFocus) duration=\(dur)s")
        updateStatusItem()
        syncCornerDots()
    }

    // 关闭当前提醒（手动/自动统一入口；同一次被控期间不再自动复弹）
    func dismissAlert(auto: Bool) {
        guard alertActive || alertDemo else { return }
        let wasDemo = alertDemo
        let wasMode = alertMode
        destroyAlertWindows()
        alertActive = false
        alertDemo = false
        alertStart = nil
        alertDeadline = nil
        alertStatusOverride = nil
        log.log("alert-dismissed mode=\(wasMode) demo=\(wasDemo) auto=\(auto)")
        if wasDemo {
            updateStatusItem()
            syncCornerDots()
            return
        }
        if controlled && wasMode != "corner" {
            showHUD()
        } else {
            hideHUD()
        }
        updateStatusItem()
        syncCornerDots()
    }

    func endDemo() {
        guard alertDemo else { return }
        let wasMode = alertMode
        destroyAlertWindows()
        alertActive = false
        alertDemo = false
        alertStart = nil
        alertDeadline = nil
        alertStatusOverride = nil
        hideHUD()
        log.log("DEMO stopped mode=\(wasMode)")
        updateStatusItem()
        syncCornerDots()
    }

    func reopenAlert() {
        guard controlled && !alertActive && !alertDemo else { return }
        hideHUD()
        log.log("alert reopened (HUD/hotkey)")
        startAlert(demo: false, mode: GuardConfig.alertMode)
    }

    func showFullOverlay(demo: Bool) {
        let screens = targetScreens()
        guard !screens.isEmpty else { return }
        let level = NSWindow.Level(rawValue: Int(CGShieldingWindowLevel()))
        let takeFocus = GuardConfig.takeFocus
        var primaryWin: OverlayWindow?

        for (idx, screen) in screens.enumerated() {
            let isPrimary = idx == 0
            let win = OverlayWindow(contentRect: screen.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            win.level = level
            win.isOpaque = true
            win.backgroundColor = .black
            win.hasShadow = false
            win.isReleasedWhenClosed = false
            win.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
            win.setFrame(screen.frame, display: true)

            let content = OverlayContentView(frame: NSRect(origin: .zero, size: screen.frame.size), primary: isPrimary)
            content.onDisconnect = { [weak self] in self?.userRequestedDisconnect() }
            content.onDismiss = { [weak self] in self?.userDismissedAlert() }

            var evText: String
            if demo {
                evText = "演示模式 · 真实被控时这里会显示检测到的信号"
            } else if let ov = alertStatusOverride {
                evText = ov
            } else {
                let ev = lastSnapshot.evidence
                evText = ev.isEmpty ? String(format: "综合信号评分 %.1f", lastSnapshot.score) : ev.joined(separator: " · ")
            }
            content.updateEvidence(text: evText)
            if isPrimary {
                if takeFocus {
                    content.setFooter("按 Esc 或点下方按钮收起 · 关闭后本次被控不再自动弹窗 · 角落红点保留")
                } else {
                    content.setFooter("未接管鼠标键盘（点击穿透）· 按 ⌃⌥G 隐藏提醒 · 关闭后本次被控不再自动弹窗")
                }
            }
            content.elapsedText = elapsedString()
            win.contentView = content
            win.ignoresMouseEvents = !(isPrimary && takeFocus)

            overlayWindows.append(win)
            overlayContents.append(content)
            if isPrimary { primaryWin = win }
        }

        hideHUD()
        if takeFocus {
            NSApp.activate(ignoringOtherApps: true)
            if let pw = primaryWin {
                pw.makeKeyAndOrderFront(nil)
                if let cv = pw.contentView { pw.makeFirstResponder(cv) }
            }
            for w in overlayWindows where w !== primaryWin { w.orderFrontRegardless() }
        } else {
            for w in overlayWindows { w.orderFrontRegardless() }
        }
        for c in overlayContents { c.startAnimations() }
    }

    func showEdgeOverlay(demo: Bool) {
        let screens = targetScreens()
        guard !screens.isEmpty else { return }
        let level = NSWindow.Level(rawValue: Int(CGShieldingWindowLevel()))
        let bar = CGFloat(GuardConfig.edgeWidth)
        for (idx, screen) in screens.enumerated() {
            let win = EdgeWindow(contentRect: screen.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            win.level = level
            win.isOpaque = false
            win.backgroundColor = .clear
            win.hasShadow = false
            win.isReleasedWhenClosed = false
            win.ignoresMouseEvents = true
            win.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
            win.setFrame(screen.frame, display: true)
            let v = EdgeContentView(frame: NSRect(origin: .zero, size: screen.frame.size), primary: idx == 0, barWidth: bar, demo: demo)
            v.elapsedText = elapsedString()
            win.contentView = v
            edgeWindows.append(win)
            edgeContents.append(v)
            win.orderFrontRegardless()
        }
    }

    func hideHUD() {
        hudWindow?.orderOut(nil)
        hudWindow = nil
        hudView = nil
    }

    func showHUD() {
        if let h = hudWindow {
            h.orderFrontRegardless()
            updateHUD()
            return
        }
        guard let screen = NSScreen.screens.first else { return }
        let size = NSSize(width: 440, height: 46)
        let x = screen.frame.midX - size.width / 2
        let y = screen.frame.maxY - 40 - size.height
        let panel = NSPanel(contentRect: NSRect(origin: CGPoint(x: x, y: y), size: size),
                            styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
        panel.level = NSWindow.Level(rawValue: Int(CGShieldingWindowLevel()) - 2)
        panel.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
        panel.isOpaque = false
        panel.backgroundColor = .clear
        panel.hasShadow = true
        panel.hidesOnDeactivate = false
        panel.isFloatingPanel = true
        let v = HUDView(frame: NSRect(origin: .zero, size: size))
        v.onClick = { [weak self] in self?.userReopenedAlert() }
        panel.contentView = v
        hudView = v
        hudWindow = panel
        panel.orderFrontRegardless()
        updateHUD()
    }

    func updateHUD() {
        guard let v = hudView else { return }
        var prefix = "本机被控中"
        if alertDemo { prefix = "演示中" }
        else if monitorPaused { prefix = "守护已暂停" }
        else if awaitingExit && !alertActive { prefix = "正在断开远控…" }
        v.update(text: "\(prefix) \(elapsedString()) · 点击查看")
    }

    // MARK: corner dots

    func cornerShouldShow() -> Bool {
        if !GuardConfig.cornerDots { return false }
        if monitorPaused { return false }
        if alertActive || alertDemo {
            if alertMode == "full" || alertMode == "edge" { return false }
            if alertDemo && alertMode == "corner" { return true }
            return false
        }
        return controlled
    }

    func destroyCornerDots() {
        for w in dotWindows {
            w.orderOut(nil)
            w.close()
        }
        dotWindows.removeAll()
        dotSignature = ""
    }

    func syncCornerDots() {
        guard cornerShouldShow() else {
            if !dotWindows.isEmpty { destroyCornerDots() }
            return
        }
        let screens = targetScreens()
        guard !screens.isEmpty else { return }
        let sig = "\(GuardConfig.cornerSize)|\(GuardConfig.cornerMask)|" + screens.map { "\(Int($0.frame.minX)),\(Int($0.frame.minY)),\(Int($0.frame.width)),\(Int($0.frame.height))" }.joined(separator: ";")
        if sig != dotSignature || dotWindows.isEmpty {
            destroyCornerDots()
            buildCornerDots(screens: screens)
            dotSignature = sig
        }
        for w in dotWindows { w.orderFrontRegardless() }
    }

    func buildCornerDots(screens: [NSScreen]) {
        let margin: CGFloat = 10
        let size = CGFloat(GuardConfig.cornerSize)
        let box = ceil(size * 2.2) + 2
        let mask = GuardConfig.cornerMask
        let level = NSWindow.Level(rawValue: Int(CGShieldingWindowLevel()) - 3)
        for screen in screens {
            let f = screen.frame
            let positions: [(Int, CGRect)] = [
                (1, CGRect(x: f.minX + margin, y: f.maxY - margin - box, width: box, height: box)),          // 左上
                (2, CGRect(x: f.maxX - margin - box, y: f.maxY - margin - box, width: box, height: box)),   // 右上
                (4, CGRect(x: f.minX + margin, y: f.minY + margin, width: box, height: box)),               // 左下
                (8, CGRect(x: f.maxX - margin - box, y: f.minY + margin, width: box, height: box))          // 右下
            ]
            for (bit, rect) in positions where (mask & bit) != 0 {
                let w = DotWindow(contentRect: rect, styleMask: [.borderless], backing: .buffered, defer: false)
                w.level = level
                w.isOpaque = false
                w.backgroundColor = .clear
                w.hasShadow = false
                w.isReleasedWhenClosed = false
                w.ignoresMouseEvents = true
                w.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
                let v = DotContentView(frame: NSRect(origin: .zero, size: rect.size), dotSize: size)
                w.contentView = v
                w.orderFrontRegardless()
                dotWindows.append(w)
            }
        }
        log.log("corner-dots built screens=\(screens.count) windows=\(dotWindows.count) size=\(GuardConfig.cornerSize) mask=\(mask)")
    }

    // MARK: user interactions

    func userDismissedAlert() {
        if alertDemo { endDemo(); return }
        guard alertActive else { return }
        log.log("alert dismissed by user")
        dismissAlert(auto: false)
    }

    func userReopenedAlert() {
        guard controlled, !alertActive, !alertDemo else { return }
        reopenAlert()
    }

    func userRequestedDisconnect() {
        if alertDemo { endDemo(); return }
        guard controlled else { return }
        log.log("USER REQUESTED DISCONNECT")
        let ok = monitor.killServer()
        log.log("killServer issued ok=\(ok)")
        manualKillByMe = true
        manualKillAt = Date()
        awaitingExit = true
        disconnectAt = Date()
        alertStatusOverride = "已发送断开指令，正在等待远控结束…"
        for c in overlayContents { c.updateEvidence(text: alertStatusOverride!) }
        updateHUD()
    }

    // MARK: demo

    func startDemo(mode: String) {
        if alertDemo || alertActive { return }
        if controlled {
            log.log("demo skipped: real controlled state active")
            return
        }
        log.log("DEMO started mode=\(mode) (visual only, silent)")
        startAlert(demo: true, mode: mode)
        updateStatusItem()
    }

    // 开发自测：模拟一次 20 秒的“本机被控”（不依赖真实远控会话），可配合 --hud 验证 HUD/角落红点
    func startTestControlled(mode: String) {
        if controlled || alertActive || alertDemo { return }
        simulatingControlled = true
        var snap = lastSnapshot
        snap.learning = false
        snap.serverAlive = true
        snap.cpu = 0.06
        snap.udpNew = 1
        snap.tcpExtra = 1
        snap.threadExtra = 8
        snap.udpPts = 3.0
        snap.tcpPts = 2.0
        snap.cpuPts = 2.0
        snap.thrPts = 1.0
        snap.score = 8.0
        log.log("TEST-CONTROLLED start mode=\(mode) (simulated 20s)")
        controlled = true
        sessionStart = Date()
        sessionPeakScore = snap.score
        sessionPeakCPU = snap.cpu
        sessionPeakDetail = snap.evidence.joined(separator: " · ")
        awaitingExit = false
        manualKillByMe = false
        manualKillAt = nil
        alertStatusOverride = nil
        startAlert(demo: false, mode: mode)
        updateStatusItem()
        testControlledTimer?.invalidate()
        testControlledTimer = Timer(timeInterval: 20.0, repeats: false) { [weak self] _ in
            guard let self = self else { return }
            self.log.log("TEST-CONTROLLED end")
            var endSnap = self.lastSnapshot
            endSnap.score = 0
            self.simulatingControlled = false
            self.handleExitControlled(endSnap)
        }
        RunLoop.main.add(testControlledTimer!, forMode: .common)
    }

    func startPendingDemoIfNeeded() {
        if let m = pendingDemoMode {
            pendingDemoMode = nil
            startDemo(mode: m)
        }
    }

    // MARK: main timer (0.5s)

    func onTimer() {
        updateStatusItem()
        startPendingDemoIfNeeded()

        // 演示/提醒的截止时间
        if (alertDemo || alertActive), let dl = alertDeadline, Date() >= dl {
            if alertDemo { endDemo() } else { dismissAlert(auto: true) }
        }

        // 全屏/边缘提醒的计时文本
        if alertActive || alertDemo {
            let txt = elapsedString()
            for c in overlayContents { c.elapsedText = txt }
            for c in edgeContents { c.elapsedText = txt }
        }

        // HUD
        if hudView != nil {
            updateHUD()
            let blinkOn = Int(Date().timeIntervalSince1970 * 2) % 2 == 0
            hudView?.setBlink(blinkOn)
        }

        // 断开指令等待超时
        if awaitingExit, controlled, let t = disconnectAt, Date().timeIntervalSince(t) > 6.0 {
            awaitingExit = false
            log.log("disconnect waiting timed out (still controlled)")
            updateHUD()
        }

        syncCornerDots()
    }
}

// MARK: - Entry point

let cliArgs = CommandLine.arguments

var cliDemo = false
var cliDemoMode = "full"
var cliTestControlled = false

do {
    var i = 1
    while i < cliArgs.count {
        let a = cliArgs[i]
        if a == "--demo" { cliDemo = true }
        if a == "--test-controlled" { cliTestControlled = true }
        if a == "--mode=full" { cliDemoMode = "full" }
        if a == "--mode=edge" || a == "--edge" { cliDemoMode = "edge" }
        if a == "--mode=corner" || a == "--corner" { cliDemoMode = "corner" }
        if a == "--mode", i + 1 < cliArgs.count {
            let m = cliArgs[i + 1]
            if m == "full" || m == "edge" || m == "corner" { cliDemoMode = m }
        }
        i += 1
    }
}

if cliDemo || cliTestControlled {
    var parts: [String] = [cliTestControlled ? "test" : "demo", "mode=\(cliDemoMode)"]
    if cliArgs.contains("--silent") { parts.append("silent") }
    if cliArgs.contains("--hud") { parts.append("hud") }
    let token = parts.joined(separator: "|")
    DistributedNotificationCenter.default().postNotificationName(DEMO_NOTIFICATION, object: token, userInfo: nil, deliverImmediately: true)
    Thread.sleep(forTimeInterval: 0.2)
    exit(0)
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
