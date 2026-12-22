package main

// Helpers for per-pixel-alpha rendering (used by the edge-border overlay).

var (
	mSurf *Surface
	mGC   *GC
)

func cachedMeasure(text string, px, weight int, face string) (int, int) {
	if mSurf == nil {
		mSurf = NewSurface(8, 8)
		mGC = NewGC(mSurf)
	}
	return mGC.Measure(text, px, weight, face)
}

// textCoverage renders white text on a black background into a coverage DIB.
// Pixel value = glyph coverage (0..255) in all of B,G,R.
func textCoverage(text string, px, weight int, face string) (*Surface, int, int) {
	tw, th := cachedMeasure(text, px, weight, face)
	if tw < 1 {
		tw = 1
	}
	if th < 1 {
		th = 1
	}
	s := NewSurface(tw+2, th+2)
	s.Clear(0xFF000000)
	g := NewGC(s)
	g.TextA(0, 0, text, 0xFFFFFFFF, px, weight, face)
	g.Close()
	gdiFlush()
	return s, tw, th
}

// compCoverage composites a coverage surface onto a premultiplied BGRA destination.
func compCoverage(dst *Surface, cov *Surface, x0, y0 int, r, g, b byte, alpha float64) {
	cw, ch := cov.W, cov.H
	db := dst.Bits
	cb := cov.Bits
	if alpha < 0 {
		alpha = 0
	} else if alpha > 1 {
		alpha = 1
	}
	for y := 0; y < ch; y++ {
		dy := y0 + y
		if dy < 0 || dy >= dst.H {
			continue
		}
		rowC := y * cw * 4
		rowD := dy * dst.W * 4
		for x := 0; x < cw; x++ {
			dx := x0 + x
			if dx < 0 || dx >= dst.W {
				continue
			}
			ci := rowC + x*4
			cv := cb[ci]
			if cb[ci+1] > cv {
				cv = cb[ci+1]
			}
			if cb[ci+2] > cv {
				cv = cb[ci+2]
			}
			if cv == 0 {
				continue
			}
			sa := float64(cv) / 255.0 * alpha
			di := rowD + dx*4
			inv := 1 - sa
			nb := float64(db[di])*inv + float64(b)*sa + 0.5
			ng := float64(db[di+1])*inv + float64(g)*sa + 0.5
			nr := float64(db[di+2])*inv + float64(r)*sa + 0.5
			na := float64(db[di+3])*inv + sa*255 + 0.5
			if nb > 255 {
				nb = 255
			}
			if ng > 255 {
				ng = 255
			}
			if nr > 255 {
				nr = 255
			}
			if na > 255 {
				na = 255
			}
			db[di] = byte(nb)
			db[di+1] = byte(ng)
			db[di+2] = byte(nr)
			db[di+3] = byte(na)
		}
	}
}
