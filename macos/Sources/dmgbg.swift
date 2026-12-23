// 生成 DMG 安装窗口背景图（1x + @2x）
// 用法: makedmgbg <输出目录>
import AppKit

let outDir = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "."
let W: CGFloat = 660
let H: CGFloat = 440

func color(_ hex: String, _ alpha: CGFloat = 1.0) -> NSColor {
    var v: UInt64 = 0
    Scanner(string: hex.replacingOccurrences(of: "#", with: "")).scanHexInt64(&v)
    let r = CGFloat((v >> 16) & 0xff) / 255.0
    let g = CGFloat((v >> 8) & 0xff) / 255.0
    let b = CGFloat(v & 0xff) / 255.0
    return NSColor(calibratedRed: r, green: g, blue: b, alpha: alpha)
}

func render(scale: CGFloat, to path: String) {
    let pw = Int(W * scale), ph = Int(H * scale)
    guard let rep = NSBitmapImageRep(
        bitmapDataPlanes: nil, pixelsWide: pw, pixelsHigh: ph,
        bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
        colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0
    ) else { return }
    rep.size = NSSize(width: W, height: H)
    NSGraphicsContext.saveGraphicsState()
    guard let ctx = NSGraphicsContext(bitmapImageRep: rep) else { return }
    NSGraphicsContext.current = ctx
    // 注：rep.size 已设为 W×H（点），像素为 W*scale×H*scale，AppKit 会自动按 scale 映射，无需再手动缩放

    // 背景：深色渐变
    let bg = NSGradient(colors: [color("#1b1e26"), color("#0f1115")])!
    bg.draw(in: NSRect(x: 0, y: 0, width: W, height: H), angle: -90)

    // 左上角红色柔光
    let glow = NSGradient(colors: [color("#FF3B30", 0.30), color("#FF3B30", 0.0)])!
    glow.draw(fromCenter: NSPoint(x: 110, y: H - 30), radius: 0, toCenter: NSPoint(x: 110, y: H - 30), radius: 300, options: [])

    // 顶部细红线
    color("#FF3B30", 0.85).setFill()
    NSRect(x: 0, y: H - 4, width: W, height: 4).fill()

    // 标题
    let titleStyle = NSMutableParagraphStyle()
    titleStyle.alignment = .center
    let titleFont = NSFont(name: "PingFang SC Semibold", size: 34) ?? NSFont.systemFont(ofSize: 34, weight: .bold)
    let title = NSAttributedString(string: "被控守卫", attributes: [
        .font: titleFont,
        .foregroundColor: color("#FFFFFF"),
        .paragraphStyle: titleStyle
    ])
    title.draw(in: NSRect(x: 0, y: H - 92, width: W, height: 48))

    // 副标题
    let subFont = NSFont(name: "PingFang SC Regular", size: 14) ?? NSFont.systemFont(ofSize: 14)
    let sub = NSAttributedString(string: "UU远程 / GameViewer 被控强提醒 · macOS 版", attributes: [
        .font: subFont,
        .foregroundColor: color("#9aa3b2"),
        .paragraphStyle: titleStyle
    ])
    sub.draw(in: NSRect(x: 0, y: H - 120, width: W, height: 22))

    // 拖拽箭头（位于两个图标之间，中心距顶部 230 → AppKit y = 210）
    let arrowY: CGFloat = 210
    let startX: CGFloat = 258, endX: CGFloat = 400
    let shaft = NSBezierPath()
    shaft.move(to: NSPoint(x: startX, y: arrowY))
    shaft.line(to: NSPoint(x: endX - 16, y: arrowY))
    shaft.lineWidth = 3.0
    shaft.lineCapStyle = .round
    color("#FF453A", 0.9).setStroke()
    shaft.stroke()

    let head = NSBezierPath()
    head.move(to: NSPoint(x: endX, y: arrowY))
    head.line(to: NSPoint(x: endX - 18, y: arrowY + 10))
    head.line(to: NSPoint(x: endX - 18, y: arrowY - 10))
    head.close()
    color("#FF453A", 0.9).setFill()
    head.fill()

    // 顶部提示（距顶部约 132~154）
    let hintFont = NSFont(name: "PingFang SC Regular", size: 13) ?? NSFont.systemFont(ofSize: 13)
    let hint = NSAttributedString(string: "将左侧「被控守卫」拖入右侧 Applications 文件夹即可安装", attributes: [
        .font: hintFont,
        .foregroundColor: color("#c7cedb"),
        .paragraphStyle: titleStyle
    ])
    hint.draw(in: NSRect(x: 0, y: H - 154, width: W, height: 22))

    NSGraphicsContext.restoreGraphicsState()
    guard let png = rep.representation(using: .png, properties: [:]) else { return }
    try? png.write(to: URL(fileURLWithPath: path))
}

let dir = URL(fileURLWithPath: outDir)
try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
render(scale: 1, to: dir.appendingPathComponent("background.png").path)
render(scale: 2, to: dir.appendingPathComponent("background@2x.png").path)
