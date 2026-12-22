package main

import (
	"math"
	"unsafe"
)

// Surface is a 32bpp top-down DIB section with a memory DC attached.
// Pixels are stored as B,G,R,A bytes (A kept 0xFF for opaque windows).
type Surface struct {
	W, H int
	DC   uintptr
	Bmp  uintptr
	Old  uintptr
	Bits []byte
}

func NewSurface(w, h int) *Surface {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	screenDC, _, _ := pGetDC.Call(0)
	dc, _, _ := pCreateCompatibleDC.Call(screenDC)
	bi := bitmapInfo{Header: bitmapInfoHeader{
		Size:        40,
		Width:       int32(w),
		Height:      -int32(h), // top-down
		Planes:      1,
		BitCount:    32,
		Compression: 0, // BI_RGB
	}}
	var bits uintptr
	bmp, _, _ := pCreateDIBSection.Call(dc, uintptr(unsafe.Pointer(&bi)), DIB_RGB_COLORS, uintptr(unsafe.Pointer(&bits)), 0, 0)
	pReleaseDC.Call(0, screenDC)
	if bmp == 0 || bits == 0 {
		return nil
	}
	old, _, _ := pSelectObject.Call(dc, bmp)
	s := &Surface{W: w, H: h, DC: dc, Bmp: bmp, Old: old}
	s.Bits = unsafe.Slice((*byte)(unsafe.Pointer(bits)), w*h*4)
	s.Clear(0xFF000000)
	return s
}

func (s *Surface) Free() {
	if s == nil {
		return
	}
	if s.DC != 0 {
		if s.Old != 0 {
			pSelectObject.Call(s.DC, s.Old)
		}
		if s.Bmp != 0 {
			pDeleteObject.Call(s.Bmp)
		}
		pDeleteDC.Call(s.DC)
	}
	s.DC, s.Bmp, s.Old = 0, 0, 0
	s.Bits = nil
}

// Clear fills the whole surface with an opaque ARGB colour.
func (s *Surface) Clear(c uint32) {
	b0 := byte(c)
	b1 := byte(c >> 8)
	b2 := byte(c >> 16)
	b := s.Bits
	for i := 0; i+3 < len(b); i += 4 {
		b[i] = b0
		b[i+1] = b1
		b[i+2] = b2
		b[i+3] = 0xff
	}
}

// Fill draws an axis-aligned rectangle (clipped) with alpha blending.
func (s *Surface) Fill(x, y, w, h int, c uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	x0, y0, x1, y1 := x, y, x+w, y+h
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > s.W {
		x1 = s.W
	}
	if y1 > s.H {
		y1 = s.H
	}
	if x0 >= x1 || y0 >= y1 {
		return
	}
	r := byte(c >> 16)
	g := byte(c >> 8)
	bl := byte(c)
	a := byte(c >> 24)
	b := s.Bits
	if a == 0xff {
		for yy := y0; yy < y1; yy++ {
			i := (yy*s.W + x0) * 4
			for xx := x0; xx < x1; xx++ {
				b[i] = bl
				b[i+1] = g
				b[i+2] = r
				b[i+3] = 0xff
				i += 4
			}
		}
		return
	}
	if a == 0 {
		return
	}
	ia := int(a)
	for yy := y0; yy < y1; yy++ {
		i := (yy*s.W + x0) * 4
		for xx := x0; xx < x1; xx++ {
			// dst = src*a + dst*(255-a)
			b[i] = byte((int(bl)*ia + int(b[i])*(255-ia) + 127) / 255)
			b[i+1] = byte((int(g)*ia + int(b[i+1])*(255-ia) + 127) / 255)
			b[i+2] = byte((int(r)*ia + int(b[i+2])*(255-ia) + 127) / 255)
			b[i+3] = 0xff
			i += 4
		}
	}
}

// blendPixelAlpha blends a single pixel with coverage cov (0..1) and colour alpha a (0..1).
func (s *Surface) blendAt(x, y int, r, g, b byte, cov float64) {
	if cov <= 0 || x < 0 || y < 0 || x >= s.W || y >= s.H {
		return
	}
	if cov > 1 {
		cov = 1
	}
	i := (y*s.W + x) * 4
	if cov >= 0.999 {
		s.Bits[i] = b
		s.Bits[i+1] = g
		s.Bits[i+2] = r
		s.Bits[i+3] = 0xff
		return
	}
	ia := int(cov*255 + 0.5)
	ib := s.Bits
	ib[i] = byte((int(b)*ia + int(ib[i])*(255-ia) + 127) / 255)
	ib[i+1] = byte((int(g)*ia + int(ib[i+1])*(255-ia) + 127) / 255)
	ib[i+2] = byte((int(r)*ia + int(ib[i+2])*(255-ia) + 127) / 255)
	ib[i+3] = 0xff
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func smoothCov(d float64) float64 {
	// coverage from signed distance d (negative inside): 1px anti-aliased edge
	c := 0.5 - d
	if c < 0 {
		return 0
	}
	if c > 1 {
		return 1
	}
	return c
}

// RoundRect fills an anti-aliased rounded rectangle with an ARGB colour.
func (s *Surface) RoundRect(x, y, w, h, r float64, c uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	cw := clampF(r, 0, math.Min(w, h)/2)
	r8 := byte(c >> 16)
	g8 := byte(c >> 8)
	b8 := byte(c)
	a8 := float64(byte(c>>24)) / 255
	if a8 == 0 {
		return
	}
	x0, y0 := int(math.Floor(x))-1, int(math.Floor(y))-1
	x1, y1 := int(math.Ceil(x+w))+1, int(math.Ceil(y+h))+1
	for py := y0; py < y1; py++ {
		if py < 0 || py >= s.H {
			continue
		}
		for px := x0; px < x1; px++ {
			if px < 0 || px >= s.W {
				continue
			}
			// signed distance to rounded rect (pixel centre)
			cx := x + w/2
			cy := y + h/2
			qx := math.Abs(float64(px)+0.5-cx) - (w/2 - cw)
			qy := math.Abs(float64(py)+0.5-cy) - (h/2 - cw)
			dx := math.Max(qx, 0)
			dy := math.Max(qy, 0)
			d := math.Sqrt(dx*dx+dy*dy) + math.Min(math.Max(qx, qy), 0) - cw
			cov := smoothCov(d) * a8
			if cov > 0 {
				s.blendAt(px, py, r8, g8, b8, cov)
			}
		}
	}
}

// StrokeRoundRect draws an inner stroke of width lw inside the rounded rect bounds.
func (s *Surface) StrokeRoundRect(x, y, w, h, r, lw float64, c uint32) {
	if w <= 0 || h <= 0 || lw <= 0 {
		return
	}
	cw := clampF(r, 0, math.Min(w, h)/2)
	r8 := byte(c >> 16)
	g8 := byte(c >> 8)
	b8 := byte(c)
	a8 := float64(byte(c>>24)) / 255
	if a8 == 0 {
		return
	}
	x0, y0 := int(math.Floor(x))-1, int(math.Floor(y))-1
	x1, y1 := int(math.Ceil(x+w))+1, int(math.Ceil(y+h))+1
	cx, cy := x+w/2, y+h/2
	for py := y0; py < y1; py++ {
		if py < 0 || py >= s.H {
			continue
		}
		for px := x0; px < x1; px++ {
			if px < 0 || px >= s.W {
				continue
			}
			qx := math.Abs(float64(px)+0.5-cx) - (w/2 - cw)
			qy := math.Abs(float64(py)+0.5-cy) - (h/2 - cw)
			dx := math.Max(qx, 0)
			dy := math.Max(qy, 0)
			d := math.Sqrt(dx*dx+dy*dy) + math.Min(math.Max(qx, qy), 0) - cw
			// inner band: d in [-lw, 0]
			cc := 0.5 - math.Max(d, -lw-0.0)  // not used directly
			_ = cc
			cov := smoothCov(d) // inside
			// subtract area deeper than lw
			inner := smoothCov(d + lw)
			cov = cov - inner
			if cov > 0 {
				s.blendAt(px, py, r8, g8, b8, cov*a8)
			}
		}
	}
}

// Circle fills an anti-aliased circle.
func (s *Surface) Circle(cx, cy, r float64, c uint32) {
	if r <= 0 {
		return
	}
	r8, g8, b8 := byte(c>>16), byte(c>>8), byte(c)
	a8 := float64(byte(c>>24)) / 255
	x0, y0 := int(math.Floor(cx-r))-1, int(math.Floor(cy-r))-1
	x1, y1 := int(math.Ceil(cx+r))+1, int(math.Ceil(cy+r))+1
	for py := y0; py < y1; py++ {
		if py < 0 || py >= s.H {
			continue
		}
		for px := x0; px < x1; px++ {
			if px < 0 || px >= s.W {
				continue
			}
			dx := float64(px) + 0.5 - cx
			dy := float64(py) + 0.5 - cy
			d := math.Sqrt(dx*dx+dy*dy) - r
			cov := smoothCov(d) * a8
			if cov > 0 {
				s.blendAt(px, py, r8, g8, b8, cov)
			}
		}
	}
}

// VLine / HLine helpers
func (s *Surface) VLine(x, y, h int, c uint32) { s.Fill(x, y, 1, h, c) }
func (s *Surface) HLine(x, y, w int, c uint32) { s.Fill(x, y, w, 1, c) }

// PolyAA fills a polygon (even-odd rule) with 3x3 supersampling.
func (s *Surface) PolyAA(pts [][2]float64, c uint32) {
	if len(pts) < 3 {
		return
	}
	r8, g8, b8 := byte(c>>16), byte(c>>8), byte(c)
	a8 := float64(byte(c>>24)) / 255
	minX, maxX := pts[0][0], pts[0][0]
	minY, maxY := pts[0][1], pts[0][1]
	for _, p := range pts[1:] {
		minX = math.Min(minX, p[0])
		maxX = math.Max(maxX, p[0])
		minY = math.Min(minY, p[1])
		maxY = math.Max(maxY, p[1])
	}
	x0, y0 := int(math.Floor(minX)), int(math.Floor(minY))
	x1, y1 := int(math.Ceil(maxX)), int(math.Ceil(maxY))
	inside := func(x, y float64) bool {
		in := false
		j := len(pts) - 1
		for i := 0; i < len(pts); i++ {
			xi, yi := pts[i][0], pts[i][1]
			xj, yj := pts[j][0], pts[j][1]
			if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
				in = !in
			}
			j = i
		}
		return in
	}
	for py := y0; py < y1; py++ {
		if py < 0 || py >= s.H {
			continue
		}
		for px := x0; px < x1; px++ {
			if px < 0 || px >= s.W {
				continue
			}
			cnt := 0
			for sy := 0; sy < 3; sy++ {
				for sx := 0; sx < 3; sx++ {
					if inside(float64(px)+(float64(sx)+0.5)/3, float64(py)+(float64(sy)+0.5)/3) {
						cnt++
					}
				}
			}
			if cnt > 0 {
				s.blendAt(px, py, r8, g8, b8, float64(cnt)/9*a8)
			}
		}
	}
}

// HStripes fills a horizontal band with 45-degree hazard stripes.
// phase shifts the pattern (pixels); stripeW is the width of one colour band.
func (s *Surface) HStripes(x, y, w, h int, stripeW float64, phase float64, cA, cB uint32) {
	if w <= 0 || h <= 0 {
		return
	}
	x0, y0, x1, y1 := x, y, x+w, y+h
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > s.W {
		x1 = s.W
	}
	if y1 > s.H {
		y1 = s.H
	}
	ar, ag, ab := float64(byte(cA>>16)), float64(byte(cA>>8)), float64(byte(cA))
	br, bg, bb := float64(byte(cB>>16)), float64(byte(cB>>8)), float64(byte(cB))
	period := stripeW * 2
	b := s.Bits
	for py := y0; py < y1; py++ {
		i := (py*s.W + x0) * 4
		for px := x0; px < x1; px++ {
			t := math.Mod(float64(px)+float64(py)+phase, period)
			if t < 0 {
				t += period
			}
			// coverage of colour A over B with 1px AA at both edges
			covA := clampF(t+0.5, 0, 1) * clampF(stripeW-t+0.5, 0, 1)
			// outside [0,stripeW] covA = 0
			if t > stripeW+0.5 {
				covA = 0
			}
			r := br + (ar-br)*covA
			g := bg + (ag-bg)*covA
			bl := bb + (ab-bb)*covA
			b[i] = byte(bl + 0.5)
			b[i+1] = byte(g + 0.5)
			b[i+2] = byte(r + 0.5)
			b[i+3] = 0xff
			i += 4
		}
	}
}

// VGradient fills a rectangle with a vertical multi-stop gradient.
// stops: positions (0..1) with colours (0xRRGGBB).
type gradStop struct {
	pos float64
	c   uint32
}

func (s *Surface) VGradient(x, y, w, h int, stops []gradStop) {
	if w <= 0 || h <= 0 || len(stops) == 0 {
		return
	}
	x0, y0, x1, y1 := x, y, x+w, y+h
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > s.W {
		x1 = s.W
	}
	if y1 > s.H {
		y1 = s.H
	}
	b := s.Bits
	for py := y0; py < y1; py++ {
		t := float64(py-y0) / float64(h)
		if t > 1 {
			t = 1
		}
		c := stops[len(stops)-1].c
		for i := 0; i < len(stops)-1; i++ {
			if t >= stops[i].pos && t <= stops[i+1].pos {
				span := stops[i+1].pos - stops[i].pos
				lf := 0.0
				if span > 0 {
					lf = (t - stops[i].pos) / span
				}
				r0, g0, b0 := float64((stops[i].c>>16)&0xff), float64((stops[i].c>>8)&0xff), float64(stops[i].c&0xff)
				r1, g1, b1 := float64((stops[i+1].c>>16)&0xff), float64((stops[i+1].c>>8)&0xff), float64(stops[i+1].c&0xff)
				c = uint32(uint8(r0+(r1-r0)*lf))<<16 | uint32(uint8(g0+(g1-g0)*lf))<<8 | uint32(uint8(b0+(b1-b0)*lf))
				break
			}
		}
		pr := byte(c >> 16)
		pg := byte(c >> 8)
		pb := byte(c)
		i := (py*s.W + x0) * 4
		for px := x0; px < x1; px++ {
			b[i] = pb
			b[i+1] = pg
			b[i+2] = pr
			b[i+3] = 0xff
			i += 4
		}
	}
}


// EnsureOpaque forces the alpha byte to 0xFF inside the given rectangle.
// GDI+ text/alpha blending on memory DIBs expects a sane alpha channel.
func (s *Surface) EnsureOpaque(x, y, w, h int) {
	if x < 0 {
		w += x
		x = 0
	}
	if y < 0 {
		h += y
		y = 0
	}
	if x+w > s.W {
		w = s.W - x
	}
	if y+h > s.H {
		h = s.H - y
	}
	if w <= 0 || h <= 0 {
		return
	}
	b := s.Bits
	for yy := y; yy < y+h; yy++ {
		i := (yy*s.W+x)*4 + 3
		for xx := 0; xx < w; xx++ {
			b[i] = 0xFF
			i += 4
		}
	}
}
