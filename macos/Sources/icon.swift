import AppKit

let outDir = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "."
let iconset = URL(fileURLWithPath: outDir).appendingPathComponent("AppIcon.iconset")
try? FileManager.default.createDirectory(at: iconset, withIntermediateDirectories: true)

func drawIcon(size: Int) -> NSBitmapImageRep {
    let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: size, pixelsHigh: size, bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false, colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
    rep.size = NSSize(width: size, height: size)
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
    let s = CGFloat(size)
    let inset = s * 0.03
    let rect = NSRect(x: inset, y: inset, width: s - inset * 2, height: s - inset * 2)
    let bgPath = NSBezierPath(roundedRect: rect, xRadius: s * 0.225, yRadius: s * 0.225)
    let grad = NSGradient(starting: NSColor(calibratedRed: 0.46, green: 0.05, blue: 0.09, alpha: 1),
                          ending: NSColor(calibratedRed: 0.10, green: 0.01, blue: 0.025, alpha: 1))!
    grad.draw(in: bgPath, angle: -90)

    NSColor(white: 1, alpha: 0.14).setStroke()
    let border = NSBezierPath(roundedRect: rect.insetBy(dx: s * 0.012, dy: s * 0.012), xRadius: s * 0.21, yRadius: s * 0.21)
    border.lineWidth = s * 0.012
    border.stroke()

    // 警告三角
    let cx = s / 2
    let tri = NSBezierPath()
    tri.move(to: NSPoint(x: cx, y: s * 0.80))
    tri.line(to: NSPoint(x: cx + s * 0.33, y: s * 0.24))
    tri.line(to: NSPoint(x: cx - s * 0.33, y: s * 0.24))
    tri.close()
    tri.lineJoinStyle = .round
    tri.lineWidth = s * 0.085
    NSColor(calibratedRed: 1.0, green: 0.84, blue: 0.04, alpha: 1).setFill()
    NSColor(calibratedRed: 1.0, green: 0.84, blue: 0.04, alpha: 1).setStroke()
    tri.fill()
    tri.stroke()

    // 感叹号
    NSColor(calibratedRed: 0.09, green: 0.02, blue: 0.02, alpha: 1).setFill()
    let barW = s * 0.072
    let barRect = NSRect(x: cx - barW / 2, y: s * 0.43, width: barW, height: s * 0.23)
    NSBezierPath(roundedRect: barRect, xRadius: barW / 2, yRadius: barW / 2).fill()
    let dotD = s * 0.082
    NSBezierPath(ovalIn: NSRect(x: cx - dotD / 2, y: s * 0.295, width: dotD, height: dotD)).fill()

    NSGraphicsContext.restoreGraphicsState()
    return rep
}

let specs: [(String, Int)] = [
    ("icon_16x16.png", 16), ("icon_16x16@2x.png", 32),
    ("icon_32x32.png", 32), ("icon_32x32@2x.png", 64),
    ("icon_128x128.png", 128), ("icon_128x128@2x.png", 256),
    ("icon_256x256.png", 256), ("icon_256x256@2x.png", 512),
    ("icon_512x512.png", 512), ("icon_512x512@2x.png", 1024)
]
for (name, sz) in specs {
    let rep = drawIcon(size: sz)
    let data = rep.representation(using: .png, properties: [:])!
    try! data.write(to: iconset.appendingPathComponent(name))
}
print(iconset.path)
