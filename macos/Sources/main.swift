import Cocoa
import CoreGraphics
import AVFoundation
import UserNotifications
import Darwin
import IOKit
import IOKit.pwr_mgt

// ============================================================================
//  被控守卫 (UURemoteGuard)
//  监测 UU远程 被控状态 -> 全屏红色警告 + 警报音 + 语音播报 + 系统通知 + 菜单栏指示
// ============================================================================

let GUARD_APP_NAME = "被控守卫"
let UU_GUI_BUNDLE_ID = "com.netease.uuremote"
let DEMO_NOTIFICATION = Notification.Name("com.local.uuremoteguard.demo")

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
        // 启动时截断过大的日志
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

// MARK: - Monitor

struct SignalSnapshot {
    var serverPid: pid_t = 0
    var guiPid: pid_t = 0
    var serverAlive: Bool = false
    var cpu: Double = 0
    var inetSockets: Int = 0
    var udpSockets: Int = 0
    var assertion: Bool = false
    var suspiciousWindow: Bool = false
    var windowDesc: String = ""
    var score: Double = 0

    var evidence: [String] {
        var items: [String] = []
        if assertion { items.append("休眠断言") }
        if udpSockets > 0 { items.append("UDP 媒体流") }
        if inetSockets >= 2 { items.append("额外网络连接 \(inetSockets) 条") }
        if cpu > 0.02 { items.append(String(format: "CPU %.0f%%", cpu * 100)) }
        if suspiciousWindow { items.append("被控状态窗口") }
        return items
    }

    var summary: String {
        String(format: "score=%.1f cpu=%.2f%% inet=%d udp=%d assertion=%d window=%@ [%@]",
               score, cpu * 100, inetSockets, udpSockets, assertion ? 1 : 0,
               suspiciousWindow ? "YES" : "no", windowDesc)
    }
}

final class GuardMonitor {
    var onSnapshot: ((SignalSnapshot) -> Void)?
    var onEnterControlled: ((SignalSnapshot) -> Void)?
    var onExitControlled: ((SignalSnapshot) -> Void)?

    private let queue = DispatchQueue(label: "com.local.uuremoteguard.monitor", qos: .utility)
    private var timer: DispatchSourceTimer?
    private var tickCount = 0
    private var serverPid: pid_t = 0
    private var guiPid: pid_t = 0
    private var lastCPUTime: Double = 0
    private var lastCPUSample: TimeInterval = 0
    private var cachedInet = 0
    private var cachedUDP = 0
    private var cachedAssertion = false
    private var highStreak = 0
    private var lowStreak = 0
    var paused = false
    private(set) var isControlled = false
    var lastSnapshot = SignalSnapshot()

    var currentServerPid: pid_t {
        queue.sync { serverPid }
    }

    func start() {
        queue.async { [weak self] in
            guard let self = self else { return }
            let t = DispatchSource.makeTimerSource(queue: self.queue)
            t.schedule(deadline: .now() + 0.4, repeating: 1.0, leeway: .milliseconds(150))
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

    // 强制断开被控端流媒体进程（UU 守护进程会在需要时自动重启它）
    func killServer() -> Bool {
        var ok = false
        queue.sync {
            if serverPid > 0 && kill(serverPid, SIGKILL) == 0 { ok = true }
        }
        _ = runCmd("/usr/bin/pkill", ["-9", "-x", "UURemoteServer"])
        return ok
    }

    // MARK: sampling

    private func findServerPid() -> pid_t {
        let n = proc_listallpids(nil, 0)
        guard n > 0 else { return 0 }
        var pids = [pid_t](repeating: 0, count: Int(n) + 32)
        let c = proc_listallpids(&pids, Int32(pids.count * MemoryLayout<pid_t>.size))
        guard c > 0 else { return 0 }
        for i in 0..<Int(c) {
            let p = pids[i]
            if p <= 0 { continue }
            var buf = [CChar](repeating: 0, count: 4096)
            let len = proc_pidpath(p, &buf, 4096)
            if len > 0 {
                let path = String(cString: buf)
                if path.hasSuffix("/UURemoteServer") { return p }
            }
        }
        return 0
    }

    private func findGuiPid() -> pid_t {
        if let app = NSRunningApplication.runningApplications(withBundleIdentifier: UU_GUI_BUNDLE_ID).first {
            return app.processIdentifier
        }
        return 0
    }

    private func sampleCPU(pid: pid_t, now: TimeInterval) -> Double {
        var info = rusage_info_v6()
        let r = withUnsafeMutablePointer(to: &info) { ptr in
            ptr.withMemoryRebound(to: rusage_info_t?.self, capacity: 1) { p in
                proc_pid_rusage(pid, RUSAGE_INFO_V6, p)
            }
        }
        guard r == 0 else { return 0 }
        let t = Double(info.ri_user_time + info.ri_system_time) / 1e9
        defer { lastCPUTime = t; lastCPUSample = now }
        guard lastCPUSample > 0 else { return 0 }
        let dt = now - lastCPUSample
        guard dt > 0.05 else { return 0 }
        return max(0, (t - lastCPUTime) / dt)
    }

    private struct ProcFdInfo {
        var proc_fd: Int32
        var proc_fdtype: UInt32
    }

    // 进程内 API 统计被控端 helper 的 inet 套接字（TCP/UDP），不拉起 lsof 子进程
    private func sampleSockets(_ pid: pid_t) -> (inet: Int, udp: Int) {
        let stride = MemoryLayout<ProcFdInfo>.stride
        let need = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, nil, 0)
        if need > 0 {
            let cap = Int(need) / stride + 64
            var fds = [ProcFdInfo](repeating: ProcFdInfo(proc_fd: 0, proc_fdtype: 0), count: cap)
            let got = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, &fds, Int32(cap * stride))
            let n = max(0, Int(got) / stride)
            var inet = 0, udp = 0
            var buf = [UInt8](repeating: 0, count: 792)
            for i in 0..<n {
                let fd = fds[i]
                if fd.proc_fdtype != UInt32(PROX_FDTYPE_SOCKET) { continue }
                let r = proc_pidfdinfo(pid, fd.proc_fd, PROC_PIDFDSOCKETINFO, &buf, Int32(buf.count))
                if r <= 0 { continue }
                // socket_fdinfo 偏移（见 sys/proc_info.h）：soi_protocol=180, soi_family=184
                let (proto, family): (Int32, Int32) = buf.withUnsafeBytes { raw in
                    (raw.load(fromByteOffset: 180, as: Int32.self), raw.load(fromByteOffset: 184, as: Int32.self))
                }
                if family == Int32(AF_INET) || family == Int32(AF_INET6) {
                    inet += 1
                    if proto == Int32(IPPROTO_UDP) { udp += 1 }
                }
            }
            return (inet, udp)
        }
        // 兜底：极端情况下退回 lsof
        let out = runCmd("/usr/sbin/lsof", ["-nP", "-a", "-p", "\(pid)", "-i"])
        var inet = 0, udp = 0
        for line in out.split(separator: "\n").dropFirst() {
            guard line.contains("IPv4") || line.contains("IPv6") else { continue }
            inet += 1
            if line.contains("UDP") { udp += 1 }
        }
        return (inet, udp)
    }

    // 进程内 API 读取该进程持有的电源断言（IOPMCopyAssertionsByProcess），不拉起 pmset 子进程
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
        // 兜底：退回 pmset
        let out = runCmd("/usr/bin/pmset", ["-g", "assertions"])
        for raw in out.split(separator: "\n") {
            let line = String(raw)
            if line.contains("(UURemoteServer)") && (line.contains("PreventUserIdleDisplaySleep") || line.contains("PreventUserIdleSystemSleep") || line.contains("NoDisplaySleep")) {
                return true
            }
        }
        return false
    }

    private func sampleWindows(_ guiPid: pid_t) -> (suspicious: Bool, desc: String) {
        guard guiPid > 0 else { return (false, "UU GUI 未运行") }
        guard let list = CGWindowListCopyWindowInfo([.optionOnScreenOnly, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
            return (false, "")
        }
        var parts: [String] = []
        var suspicious = false
        for w in list {
            guard let ownerPid = w[kCGWindowOwnerPID as String] as? Int, ownerPid == Int(guiPid) else { continue }
            let layer = w[kCGWindowLayer as String] as? Int ?? 0
            let alpha = w[kCGWindowAlpha as String] as? Double ?? 1.0
            if alpha < 0.05 { continue }
            let b = w[kCGWindowBounds as String] as? [String: Any] ?? [:]
            let ww = b["Width"] as? Double ?? 0
            let hh = b["Height"] as? Double ?? 0
            let name = w[kCGWindowName as String] as? String ?? ""
            let isMain = ww >= 700 && hh >= 480
            let isSmall = ww > 10 && hh > 10 && ww < 480 && hh < 180
            parts.append("L\(layer) \(Int(ww))x\(Int(hh))\(name.isEmpty ? "" : " " + name)")
            if layer > 0 && !isMain { suspicious = true }
            if isSmall { suspicious = true }
        }
        return (suspicious, parts.isEmpty ? "无窗口" : parts.joined(separator: ","))
    }

    // MARK: tick

    private func tick() {
        let now = Date().timeIntervalSince1970
        tickCount += 1

        // 进程探测
        if tickCount == 1 || tickCount % 5 == 0 || serverPid <= 0 || kill(serverPid, 0) != 0 {
            let old = serverPid
            serverPid = findServerPid()
            if old != serverPid { lastCPUSample = 0; lastCPUTime = 0 }
            guiPid = findGuiPid()
        }

        var snap = SignalSnapshot()
        snap.serverPid = serverPid
        snap.guiPid = guiPid
        snap.serverAlive = serverPid > 0

        if serverPid > 0 {
            snap.cpu = sampleCPU(pid: serverPid, now: now)
            if tickCount % 2 == 1 {
                let s = sampleSockets(serverPid)
                cachedInet = s.inet
                cachedUDP = s.udp
                cachedAssertion = sampleAssertion(serverPid)
            }
            snap.inetSockets = cachedInet
            snap.udpSockets = cachedUDP
            snap.assertion = cachedAssertion
        } else {
            cachedInet = 0; cachedUDP = 0; cachedAssertion = false
            snap.inetSockets = 0; snap.udpSockets = 0; snap.assertion = false
        }

        let w = sampleWindows(guiPid)
        snap.suspiciousWindow = w.suspicious
        snap.windowDesc = w.desc

        // 评分
        var score = 0.0
        if snap.assertion { score += 4.0 }
        if snap.udpSockets > 0 { score += 3.0 }
        if snap.inetSockets >= 2 { score += 2.0 }
        if snap.cpu > 0.15 { score += 3.0 } else if snap.cpu > 0.05 { score += 2.0 } else if snap.cpu > 0.02 { score += 1.0 }
        if snap.suspiciousWindow { score += 1.5 }
        snap.score = score
        lastSnapshot = snap

        if !paused {
            if !isControlled {
                if score >= 4.0 { highStreak += 1 } else { highStreak = 0 }
                if highStreak >= 2 || score >= 5.0 {
                    isControlled = true
                    lowStreak = 0
                    GuardLog.shared.log("ENTER-CONTROLLED \(snap.summary)")
                    DispatchQueue.main.async { [weak self] in self?.onEnterControlled?(snap) }
                } else if score > 0 {
                    GuardLog.shared.log("tick \(snap.summary)")
                }
            } else {
                if score <= 1.5 { lowStreak += 1 } else { lowStreak = 0 }
                if lowStreak >= 4 {
                    isControlled = false
                    highStreak = 0
                    GuardLog.shared.log("EXIT-CONTROLLED \(snap.summary)")
                    DispatchQueue.main.async { [weak self] in self?.onExitControlled?(snap) }
                }
            }
            if tickCount % 120 == 0 && !isControlled {
                GuardLog.shared.log("heartbeat \(snap.summary)")
            }
        }

        DispatchQueue.main.async { [weak self] in self?.onSnapshot?(snap) }
    }
}

// MARK: - Alarm sound

final class AlarmPlayer {
    private var player: AVAudioPlayer?
    private(set) var isRinging = false
    let wavURL: URL

    init() {
        let dir = FileManager.default.homeDirectoryForCurrentUser
            .appendingPathComponent("Library/Application Support/UURemoteGuard", isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        wavURL = dir.appendingPathComponent("alarm.wav")
    }

    func prepare() {
        let sampleRate = 44100
        let seg = 0.25
        let total = 1.5
        let n = Int(Double(sampleRate) * total)
        var samples = [Int16](repeating: 0, count: n)
        for i in 0..<n {
            let t = Double(i) / Double(sampleRate)
            let idx = Int(t / seg)
            let f: Double = (idx % 2 == 0) ? 1040.0 : 760.0
            let x = sin(2.0 * Double.pi * f * t)
            let shaped = tanh(2.2 * x) / tanh(2.2)
            // 段内首尾包络，避免爆音
            let local = t - Double(idx) * seg
            var env = 1.0
            if local < 0.012 { env = local / 0.012 }
            if seg - local < 0.012 { env = max(0.0, (seg - local) / 0.012) }
            samples[i] = Int16(max(-1.0, min(1.0, shaped * 0.82 * env)) * 32767.0)
        }
        var data = Data()
        let byteRate = sampleRate * 2
        let dataSize = n * 2
        func appendStr(_ s: String) { data.append(contentsOf: Array(s.utf8)) }
        func appendLE32(_ v: UInt32) { var x = v.littleEndian; withUnsafeBytes(of: &x) { data.append(contentsOf: $0) } }
        func appendLE16(_ v: UInt16) { var x = v.littleEndian; withUnsafeBytes(of: &x) { data.append(contentsOf: $0) } }
        appendStr("RIFF"); appendLE32(UInt32(36 + dataSize)); appendStr("WAVE")
        appendStr("fmt "); appendLE32(16); appendLE16(1); appendLE16(1)
        appendLE32(UInt32(sampleRate)); appendLE32(UInt32(byteRate)); appendLE16(2); appendLE16(16)
        appendStr("data"); appendLE32(UInt32(dataSize))
        samples.withUnsafeBufferPointer { buf in
            data.append(UnsafeBufferPointer(start: UnsafeRawPointer(buf.baseAddress!).assumingMemoryBound(to: UInt8.self), count: dataSize))
        }
        try? data.write(to: wavURL)
    }

    func start() {
        if player == nil {
            if !FileManager.default.fileExists(atPath: wavURL.path) { prepare() }
            player = try? AVAudioPlayer(contentsOf: wavURL)
        }
        guard let p = player else { return }
        p.numberOfLoops = -1
        p.volume = 1.0
        p.currentTime = 0
        p.prepareToPlay()
        p.play()
        isRinging = true
    }

    func stop() {
        player?.stop()
        isRinging = false
    }
}

// MARK: - Views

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

        subtitleLabel.stringValue = "检测到 UU远程 正在由外部设备操控这台 Mac"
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
            ? "关闭后若仍被控制，将每 60 秒再次提醒 · 提醒覆盖所有屏幕 · 远程端同样可见此画面"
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

    @objc private func disconnectTapped() {
        GuardLog.shared.log("disconnect button tapped")
        onDisconnect?()
    }
    @objc private func dismissTapped() {
        GuardLog.shared.log("dismiss: button tapped")
        onDismiss?()
    }
}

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

    var overlayWindows: [OverlayWindow] = []
    var overlayContents: [OverlayContentView] = []
    var hudWindow: NSPanel?
    var hudView: HUDView?
    var mainTimer: Timer?
    var demoObserver: NSObjectProtocol?

    var controlled = false
    var demoMode = false
    var demoEnd: Date?
    var sessionStart: Date?
    var snoozedUntil: Date?
    var awaitingExit = false
    var disconnectAt: Date?
    var lastSnapshot = SignalSnapshot()
    var wasReAlertBlank = true

    var defaults: UserDefaults { UserDefaults.standard }

    var launchPlistURL: URL {
        FileManager.default.homeDirectoryForCurrentUser.appendingPathComponent("Library/LaunchAgents/com.local.uuremoteguard.plist")
    }

    var overlayVisible: Bool { !overlayWindows.isEmpty }

    // MARK: lifecycle

    func applicationDidFinishLaunching(_ notification: Notification) {
        UserDefaults.standard.register(defaults: [
            "reAlert": true
        ])
        log.log("=== \(GUARD_APP_NAME) launched (pid \(getpid())) ===")
        setupStatusItem()
        setupNotifications()
        setupMonitor()
        setupDemoObserver()

        let t = Timer(timeInterval: 0.5, repeats: true) { [weak self] _ in self?.onTimer() }
        RunLoop.main.add(t, forMode: .common)
        mainTimer = t
        updateStatusItem()
    }

    func applicationWillTerminate(_ notification: Notification) {
        log.log("=== app terminating ===")
    }

    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { false }

    func setupDemoObserver() {
        demoObserver = DistributedNotificationCenter.default().addObserver(
            forName: DEMO_NOTIFICATION, object: nil, queue: .main
        ) { [weak self] note in
            let token = (note.object as? String) ?? "loud"
            let silent = token.contains("silent")
            self?.log.log("demo notification received token=\(token)")
            self?.startDemo(silent: silent)
            if token.contains("hud") {
                DispatchQueue.main.asyncAfter(deadline: .now() + 2.6) { [weak self] in
                    if self?.demoMode == true && self?.overlayVisible == true {
                        self?.userDismissedAlert()
                    }
                }
            }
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
        let active = controlled || demoMode
        if active {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .bold)
            let img = NSImage(systemSymbolName: "exclamationmark.triangle.fill", accessibilityDescription: "被控中")?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = .systemRed
            button.attributedTitle = NSAttributedString(string: " 被控中", attributes: [
                .font: NSFont.systemFont(ofSize: 13, weight: .bold),
                .foregroundColor: NSColor.systemRed
            ])
            let phase = Int(Date().timeIntervalSince1970 * 2) % 2
            button.alphaValue = phase == 0 ? 1.0 : 0.45
        } else {
            let cfg = NSImage.SymbolConfiguration(pointSize: 14, weight: .semibold)
            let img = NSImage(systemSymbolName: "shield.lefthalf.filled", accessibilityDescription: GUARD_APP_NAME)?.withSymbolConfiguration(cfg)
            img?.isTemplate = true
            button.image = img
            button.contentTintColor = nil
            button.attributedTitle = NSAttributedString(string: "")
            button.alphaValue = 1.0
            button.toolTip = "\(GUARD_APP_NAME)：守护中（未被控制）"
        }
    }

    func menuNeedsUpdate(_ menu: NSMenu) {
        menu.removeAllItems()

        // 状态
        let statusText: String
        if demoMode {
            statusText = "状态：演示中"
        } else if controlled {
            statusText = "状态：⚠️ 本机正在被远程控制（已持续 \(elapsedString())）"
        } else {
            statusText = "状态：守护中 · 未被控制"
        }
        let statusItem = NSMenuItem(title: statusText, action: nil, keyEquivalent: "")
        statusItem.isEnabled = false
        menu.addItem(statusItem)

        let sig = lastSnapshot
        let sigText = "信号：CPU \(String(format: "%.1f%%", sig.cpu * 100)) · 连接 \(sig.inetSockets) · 断言 \(sig.assertion ? "有" : "无") · 窗口 \(sig.suspiciousWindow ? "异常" : "正常")"
        let sigItem = NSMenuItem(title: sigText, action: nil, keyEquivalent: "")
        sigItem.isEnabled = false
        let sigAttr = NSMutableAttributedString(string: sigText, attributes: [
            .font: NSFont.systemFont(ofSize: 11),
            .foregroundColor: NSColor.secondaryLabelColor
        ])
        sigItem.attributedTitle = sigAttr
        menu.addItem(sigItem)

        menu.addItem(.separator())

        let demoItem = NSMenuItem(title: "测试提醒（8 秒演示，静音）", action: #selector(demoAction), keyEquivalent: "")
        demoItem.target = self
        menu.addItem(demoItem)

        if controlled || demoMode {
            let stopItem = NSMenuItem(title: "停止当前提醒", action: #selector(stopAlertAction), keyEquivalent: "")
            stopItem.target = self
            menu.addItem(stopItem)

            let dcItem = NSMenuItem(title: "立即断开远控", action: #selector(disconnectAction), keyEquivalent: "")
            dcItem.target = self
            menu.addItem(dcItem)
        }

        menu.addItem(.separator())

        let reItem = NSMenuItem(title: "忽略后每分钟重复提醒", action: #selector(toggleReAlert), keyEquivalent: "")
        reItem.target = self
        reItem.state = defaults.bool(forKey: "reAlert") ? .on : .off
        menu.addItem(reItem)

        menu.addItem(.separator())

        let loginItem = NSMenuItem(title: "登录时自动启动", action: #selector(toggleLaunchAtLogin), keyEquivalent: "")
        loginItem.target = self
        loginItem.state = FileManager.default.fileExists(atPath: launchPlistURL.path) ? .on : .off
        menu.addItem(loginItem)

        let logItem = NSMenuItem(title: "打开运行日志", action: #selector(openLog), keyEquivalent: "")
        logItem.target = self
        menu.addItem(logItem)

        let reloadItem = NSMenuItem(title: "重新加载监控进程", action: #selector(reloadMonitor), keyEquivalent: "")
        reloadItem.target = self
        menu.addItem(reloadItem)

        menu.addItem(.separator())

        let quitItem = NSMenuItem(title: "退出\(GUARD_APP_NAME)（停止守护）", action: #selector(quitAction), keyEquivalent: "")
        quitItem.target = self
        menu.addItem(quitItem)
    }

    // MARK: menu actions

    @objc func demoAction() { startDemo(silent: false) }

    @objc func stopAlertAction() {
        if demoMode { stopDemo() } else if controlled { userDismissedAlert() }
    }

    @objc func disconnectAction() {
        if demoMode { stopDemo() } else { userRequestedDisconnect() }
    }

    @objc func toggleReAlert() {
        defaults.set(!defaults.bool(forKey: "reAlert"), forKey: "reAlert")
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
                // 回退：通过 osascript 发系统通知（通知中心仍可见）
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
            guard !self.demoMode else { return }
            let text = snap.evidence.isEmpty ? "综合评分 \(String(format: "%.1f", snap.score))" : snap.evidence.joined(separator: " · ")
            for c in self.overlayContents { c.updateEvidence(text: text) }
        }
        monitor.onEnterControlled = { [weak self] snap in self?.handleEnterControlled(snap) }
        monitor.onExitControlled = { [weak self] snap in self?.handleExitControlled(snap) }
        monitor.start()
    }

    func handleEnterControlled(_ snap: SignalSnapshot) {
        guard !demoMode else { return }
        controlled = true
        awaitingExit = false
        sessionStart = Date()
        snoozedUntil = nil
        wasReAlertBlank = false
        log.log("ALERT: entering controlled state; \(snap.summary)")
        showOverlay()
        postSystemNotification()
        updateStatusItem()
    }

    func handleExitControlled(_ snap: SignalSnapshot) {
        let dur = sessionStart.map { Date().timeIntervalSince($0) } ?? 0
        log.log(String(format: "ALERT: controlled session ended after %.1fs; %@", dur, snap.summary))
        controlled = false
        awaitingExit = false
        sessionStart = nil
        snoozedUntil = nil
        hideOverlay()
        hideHUD()
        updateStatusItem()
    }

    // MARK: alert presentation

    func elapsedString() -> String {
        guard let start = sessionStart else { return "00:00:00" }
        let e = max(0, Int(Date().timeIntervalSince(start)))
        return String(format: "%02d:%02d:%02d", e / 3600, (e % 3600) / 60, e % 60)
    }

    func showOverlay() {
        hideOverlayWindows()
        guard let firstScreen = NSScreen.screens.first else { return }
        let level = NSWindow.Level(rawValue: Int(CGShieldingWindowLevel()))
        var primaryWin: OverlayWindow?

        for (idx, screen) in NSScreen.screens.enumerated() {
            let win = OverlayWindow(contentRect: screen.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            win.level = level
            win.isOpaque = true
            win.backgroundColor = .black
            win.hasShadow = false
            win.isReleasedWhenClosed = false
            win.collectionBehavior = [.canJoinAllSpaces, .fullScreenAuxiliary, .stationary, .ignoresCycle]
            win.setFrame(screen.frame, display: true)

            let content = OverlayContentView(frame: NSRect(origin: .zero, size: screen.frame.size), primary: idx == 0)
            content.onDisconnect = { [weak self] in self?.userRequestedDisconnect() }
            content.onDismiss = { [weak self] in self?.userDismissedAlert() }
            let ev = lastSnapshot.evidence
            if demoMode {
                content.updateEvidence(text: "演示模式 · 真实被控时这里会显示检测到的信号")
            } else {
                content.updateEvidence(text: ev.isEmpty ? "综合信号评分 \(String(format: "%.1f", lastSnapshot.score))" : ev.joined(separator: " · "))
            }
            content.elapsedText = elapsedString()
            win.contentView = content

            overlayWindows.append(win)
            overlayContents.append(content)
            if idx == 0 { primaryWin = win }
        }

        hideHUD()
        NSApp.activate(ignoringOtherApps: true)
        if let pw = primaryWin {
            pw.makeKeyAndOrderFront(nil)
            if let cv = pw.contentView {
                pw.makeFirstResponder(cv)
            }
        }
        for w in overlayWindows { w.orderFrontRegardless() }
        for c in overlayContents { c.startAnimations() }
        _ = firstScreen
        log.log("overlay shown on \(overlayWindows.count) screen(s)")
    }

    func hideOverlayWindows() {
        for w in overlayWindows {
            w.orderOut(nil)
            w.close()
        }
        overlayWindows.removeAll()
        overlayContents.removeAll()
    }

    func hideOverlay() {
        hideOverlayWindows()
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
        hudWindow = panel
        hudView = v
        panel.orderFrontRegardless()
        updateHUD()
    }

    func hideHUD() {
        hudWindow?.orderOut(nil)
        hudWindow = nil
        hudView = nil
    }

    func updateHUD() {
        guard let v = hudView else { return }
        let prefix = demoMode ? "演示中" : (awaitingExit ? "正在断开远控…" : "本机被控中")
        v.update(text: "\(prefix) \(elapsedString()) · 点击查看")
    }

    // MARK: user interactions

    func userDismissedAlert() {
        if demoMode {
            log.log("demo: alert dismissed (simulated) -> HUD shown")
            hideOverlayWindows()
            showHUD()
            demoEnd = Date().addingTimeInterval(5)
            return
        }
        guard controlled else { hideOverlay(); return }
        log.log("alert dismissed by user")
        hideOverlayWindows()
        snoozedUntil = defaults.bool(forKey: "reAlert") ? Date().addingTimeInterval(60) : nil
        showHUD()
    }

    func userReopenedAlert() {
        guard controlled, !demoMode else { return }
        log.log("alert reopened from HUD")
        snoozedUntil = nil
        showOverlay()
    }

    func userRequestedDisconnect() {
        if demoMode { stopDemo(); return }
        log.log("USER REQUESTED DISCONNECT")
        let ok = monitor.killServer()
        log.log("killServer result=\(ok)")
        disconnectAt = Date()
        awaitingExit = true
        snoozedUntil = nil
        hideOverlayWindows()
        showHUD()
    }

    // MARK: demo

    func startDemo(silent: Bool) {
        if demoMode { return }
        guard !controlled else { log.log("demo skipped: real controlled state active"); return }
        demoMode = true
        demoEnd = Date().addingTimeInterval(8)
        sessionStart = Date()
        snoozedUntil = nil
        log.log("DEMO started silent=\(silent)")
        showOverlay()
        updateStatusItem()
    }

    func stopDemo() {
        guard demoMode else { return }
        demoMode = false
        demoEnd = nil
        demoModeCleanup()
    }

    func demoModeCleanup() {
        hideOverlayWindows()
        hideHUD()
        sessionStart = nil
        updateStatusItem()
        log.log("DEMO stopped")
    }

    // MARK: main timer

    func onTimer() {
        updateStatusItem()
        if let start = sessionStart, (controlled || demoMode) {
            let e = max(0, Int(Date().timeIntervalSince(start)))
            let txt = String(format: "%02d:%02d:%02d", e / 3600, (e % 3600) / 60, e % 60)
            for c in overlayContents {
                c.elapsedText = txt
                c.animateStep()
            }
            updateHUD()
            let blinkOn = Int(Date().timeIntervalSince1970 * 2) % 2 == 0
            hudView?.setBlink(blinkOn)

            if controlled, !demoMode, let due = snoozedUntil, Date() >= due {
                snoozedUntil = Date().addingTimeInterval(60)
                log.log("RE-ALERT: still controlled, showing overlay again")
                showOverlay()
                postSystemNotification()
            }
        }

        if demoMode, let end = demoEnd, Date() >= end {
            stopDemo()
        }

        if awaitingExit, controlled, let t = disconnectAt, Date().timeIntervalSince(t) > 4.0, !overlayVisible {
            awaitingExit = false
            snoozedUntil = nil
            log.log("disconnect had no effect, re-alerting")
            showOverlay()
        }

        if !controlled && !demoMode && snoozedUntil != nil {
            snoozedUntil = nil
            hideHUD()
        }
    }
}

// MARK: - Entry point

let cliArgs = CommandLine.arguments
if cliArgs.contains("--demo") {
    let silent = cliArgs.contains("--silent")
    let hud = cliArgs.contains("--hud")
    var tokens: [String] = [silent ? "silent" : "loud"]
    if hud { tokens.append("hud") }
    DistributedNotificationCenter.default().postNotificationName(
        DEMO_NOTIFICATION,
        object: tokens.joined(separator: "-"),
        userInfo: nil,
        deliverImmediately: true
    )
    Thread.sleep(forTimeInterval: 0.2)
    exit(0)
}

let app = NSApplication.shared
let delegate = AppDelegate()
app.delegate = delegate
app.setActivationPolicy(.accessory)
app.run()
