package main

import (
	"fmt"
	"math"
	"os"
	"sync"
	"syscall"
	"unsafe"
)

// GDI+ flat API for high quality, grayscale-antialiased text rendering.
// (GDI+ text anti-aliasing does not depend on the system ClearType / smoothing settings.)
var (
	gdiplus = syscall.NewLazyDLL("gdiplus.dll")

	pGdiplusStartup               = gdiplus.NewProc("GdiplusStartup")
	pGdipCreateFromHDC            = gdiplus.NewProc("GdipCreateFromHDC")
	pGdipDeleteGraphics           = gdiplus.NewProc("GdipDeleteGraphics")
	pGdipSetTextRenderingHint     = gdiplus.NewProc("GdipSetTextRenderingHint")
	pGdipSetPixelOffsetMode       = gdiplus.NewProc("GdipSetPixelOffsetMode")
	pGdipCreateFontFromLogfontW   = gdiplus.NewProc("GdipCreateFontFromLogfontW")
	pGdipDeleteFont               = gdiplus.NewProc("GdipDeleteFont")
	pGdipCreateSolidFill          = gdiplus.NewProc("GdipCreateSolidFill")
	pGdipDeleteBrush              = gdiplus.NewProc("GdipDeleteBrush")
	pGdipDrawString               = gdiplus.NewProc("GdipDrawString")
	pGdipMeasureString            = gdiplus.NewProc("GdipMeasureString")
	pGdipCreateStringFormat       = gdiplus.NewProc("GdipCreateStringFormat")
	pGdipDeleteStringFormat       = gdiplus.NewProc("GdipDeleteStringFormat")
	pGdipSetStringFormatFlags     = gdiplus.NewProc("GdipSetStringFormatFlags")
)

type gdiplusStartupInput struct {
	Version                  uint32
	DebugEventCallback       uintptr
	SuppressBackgroundThread int32
	SuppressExternalCodecs   int32
}

type rectF struct {
	X, Y, Width, Height float32
}

type logFontW struct {
	Height, Width, Escapement, Orientation, Weight int32
	Italic, Underline, StrikeOut, CharSet          byte
	OutPrecision, ClipPrecision, Quality           byte
	PitchAndFamily                                 byte
	FaceName                                       [32]uint16
}

var (
	gpOnce  sync.Once
	gpToken uintptr
	gpFmt   uintptr
)

func gpInit() {
	gpOnce.Do(func() {
		in := gdiplusStartupInput{Version: 1}
		st0, _, _ := pGdiplusStartup.Call(uintptr(unsafe.Pointer(&gpToken)), uintptr(unsafe.Pointer(&in)), 0)
		st1, _, _ := pGdipCreateStringFormat.Call(0, 0, uintptr(unsafe.Pointer(&gpFmt)))
		if os.Getenv("UUG_GP_DEBUG") != "" {
			fmt.Fprintf(os.Stderr, "[gp] startup=%d token=%x fmtStatus=%d fmt=%x\n", st0, gpToken, st1, gpFmt)
		}
		// StringFormatFlagsNoWrap (0x1000) | StringFormatFlagsNoClip (0x4000)
		pGdipSetStringFormatFlags.Call(gpFmt, 0x5000)
	})
}

// ---------------------------------------------------------------------------
// GC: text drawing context bound to a Surface's memory DC
// ---------------------------------------------------------------------------

type fontKey struct {
	px, weight int
	face       string
}

type GC struct {
	S          *Surface
	DC         uintptr
	gpGraphics uintptr
	gpFonts    map[fontKey]uintptr
}

func NewGC(s *Surface) *GC {
	return &GC{S: s, DC: s.DC, gpFonts: map[fontKey]uintptr{}}
}

func (g *GC) Close() {
	if g.gpGraphics != 0 {
		pGdipDeleteGraphics.Call(g.gpGraphics)
		g.gpGraphics = 0
	}
	for _, f := range g.gpFonts {
		pGdipDeleteFont.Call(f)
	}
	g.gpFonts = map[fontKey]uintptr{}
}

func (g *GC) graphics() uintptr {
	if g.gpGraphics != 0 {
		return g.gpGraphics
	}
	gpInit()
	var gr uintptr
	st, _, _ := pGdipCreateFromHDC.Call(g.DC, uintptr(unsafe.Pointer(&gr)))
	if st != 0 || gr == 0 {
		return 0
	}
	pGdipSetTextRenderingHint.Call(gr, 4) // TextRenderingHintAntiAlias (grayscale)
	pGdipSetPixelOffsetMode.Call(gr, 4)   // PixelOffsetModeHalf
	g.gpGraphics = gr
	return gr
}

func (g *GC) gpFont(px, weight int, face string) uintptr {
	if px < 1 {
		px = 1
	}
	k := fontKey{px, weight, face}
	if f, ok := g.gpFonts[k]; ok {
		return f
	}
	gr := g.graphics()
	if gr == 0 {
		return 0
	}
	faces := []string{face, "Microsoft YaHei UI", "Microsoft YaHei", "Segoe UI"}
	var font uintptr
	for _, fc := range faces {
		var lf logFontW
		lf.Height = -int32(px)
		lf.Weight = int32(weight)
		lf.CharSet = 1 // DEFAULT_CHARSET
		lf.OutPrecision = 4
		lf.Quality = 4
		copyUTF16(lf.FaceName[:], fc)
		var f uintptr
		st, _, _ := pGdipCreateFontFromLogfontW.Call(g.DC, uintptr(unsafe.Pointer(&lf)), uintptr(unsafe.Pointer(&f)))
		if os.Getenv("UUG_GP_DEBUG") != "" {
			fmt.Fprintf(os.Stderr, "[gp] font face=%s px=%d weight=%d status=%d font=%x\n", fc, px, weight, st, f)
		}
		if st == 0 && f != 0 {
			font = f
			break
		}
	}
	g.gpFonts[k] = font
	return font
}

func (g *GC) measureGP(s string, px, weight int, face string) (int, int) {
	if s == "" {
		return 0, 0
	}
	gr := g.graphics()
	font := g.gpFont(px, weight, face)
	if gr == 0 || font == 0 {
		return 0, 0
	}
	u := syscall.StringToUTF16(s)
	layout := rectF{0, 0, 8000, 400}
	var bound rectF
	pGdipMeasureString.Call(gr, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), font, uintptr(unsafe.Pointer(&layout)), gpFmt, uintptr(unsafe.Pointer(&bound)), 0, 0)
	return int(math.Ceil(float64(bound.Width))), int(math.Ceil(float64(bound.Height)))
}

func (g *GC) drawGP(x, y int, s string, c uint32, px, weight int, face string) {
	if s == "" {
		return
	}
	gr := g.graphics()
	font := g.gpFont(px, weight, face)
	if gr == 0 || font == 0 {
		return
	}
	var brush uintptr
	st, _, _ := pGdipCreateSolidFill.Call(uintptr(c), uintptr(unsafe.Pointer(&brush)))
	if st != 0 || brush == 0 {
		return
	}
	u := syscall.StringToUTF16(s)
	layout := rectF{float32(x), float32(y), 8000, 400}
	st2, _, _ := pGdipDrawString.Call(gr, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), font, uintptr(unsafe.Pointer(&layout)), gpFmt, brush)
	if os.Getenv("UUG_GP_DEBUG") != "" && st2 != 0 {
		fmt.Fprintf(os.Stderr, "[gp] drawString status=%d text=%q\n", st2, s)
	}
	pGdipDeleteBrush.Call(brush)
}

// Text draws text at top-left (x,y) and returns its width in pixels.
func (g *GC) Text(x, y int, s string, c uint32, px, weight int, face string) int {
	w, _ := g.measureGP(s, px, weight, face)
	g.drawGP(x, y, s, c, px, weight, face)
	return w
}

// TextA is kept for API compatibility: GDI+ text is always antialiased.
func (g *GC) TextA(x, y int, s string, c uint32, px, weight int, face string) int {
	return g.Text(x, y, s, c, px, weight, face)
}

func (g *GC) Measure(s string, px, weight int, face string) (int, int) {
	return g.measureGP(s, px, weight, face)
}

// TextC draws text centred both horizontally and vertically on (cx, cy).
func (g *GC) TextC(cx, cy int, s string, c uint32, px, weight int, face string) int {
	w, h := g.Measure(s, px, weight, face)
	return g.Text(cx-w/2, cy-h/2, s, c, px, weight, face)
}

// TextR draws text right-aligned at xRight (top at y), returns width.
func (g *GC) TextR(xRight, y int, s string, c uint32, px, weight int, face string) int {
	w, _ := g.Measure(s, px, weight, face)
	return g.Text(xRight-w, y, s, c, px, weight, face)
}

func (g *GC) TextRA(xRight, y int, s string, c uint32, px, weight int, face string) int {
	return g.TextR(xRight, y, s, c, px, weight, face)
}

func (g *GC) TextCA(cx, cy int, s string, c uint32, px, weight int, face string) int {
	return g.TextC(cx, cy, s, c, px, weight, face)
}

func (g *GC) TextLA(x, cy int, s string, c uint32, px, weight int, face string) int {
	_, h := g.Measure(s, px, weight, face)
	return g.Text(x, cy-h/2, s, c, px, weight, face)
}

// TextEllipsis draws single-line text clipped to maxW with an ellipsis when too long.
func (g *GC) TextEllipsis(x, y, maxW int, s string, c uint32, px, weight int, face string) {
	w, _ := g.Measure(s, px, weight, face)
	if w <= maxW {
		g.Text(x, y, s, c, px, weight, face)
		return
	}
	r := []rune(s)
	lo, hi := 0, len(r)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		tw, _ := g.Measure(string(r[:mid])+"…", px, weight, face)
		if tw <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	if lo <= 0 {
		return
	}
	g.Text(x, y, string(r[:lo])+"…", c, px, weight, face)
}
