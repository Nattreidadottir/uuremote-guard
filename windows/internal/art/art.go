// Package art renders the app / tray icons procedurally (AA vector shapes via
// supersampling), so no external image assets are needed at build time.
package art

import (
	"image"
	"image/color"
	"math"
)

// Variant selects the icon flavour.
type Variant int

const (
	Idle     Variant = iota // shield + check (guarding, not controlled)
	Alert                   // shield + exclamation, bright red (controlled)
	AlertDim                // shield + exclamation, dim red (blink off-phase)
	Watch                   // shield + play triangle, blue (controlling others)
)

type rgb struct{ r, g, b float64 }

func hex(v uint32) rgb {
	return rgb{float64((v >> 16) & 0xff), float64((v >> 8) & 0xff), float64(v & 0xff)}
}

func lerp(a, b rgb, t float64) rgb {
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return rgb{a.r + (b.r-a.r)*t, a.g + (b.g-a.g)*t, a.b + (b.b-a.b)*t}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// roundedRect reports whether (x,y) is inside a rounded rectangle.
func inRoundRect(x, y, cx, cy, hw, hh, r float64) bool {
	r = math.Min(r, math.Min(hw, hh))
	dx := math.Abs(x-cx) - (hw - r)
	dy := math.Abs(y-cy) - (hh - r)
	if dx <= 0 && dy <= 0 {
		return true
	}
	if dx <= 0 {
		return math.Abs(y-cy) <= hh
	}
	if dy <= 0 {
		return math.Abs(x-cx) <= hw
	}
	return dx*dx+dy*dy <= r*r
}

// inShield: normalized shield centred at cx, top at cy, half-width hw, height hh.
func inShield(x, y, cx, top, hw, hh float64) bool {
	u := (x - cx) / hw
	if u < -1 || u > 1 {
		return false
	}
	v := (y - top) / hh
	if v < 0 || v > 1 {
		return false
	}
	au := math.Abs(u)
	// top corners slightly rounded
	if v < 0.10 {
		// quarter-circle shaping at top corners
		c := 1 - 0.10
		if au > c {
			ddx := au - c
			ddy := 0.10 - v
			if ddx*ddx+ddy*ddy > 0.10*0.10 {
				return false
			}
		}
		if v < 0.02 {
			return false
		}
		return true
	}
	var xmax float64
	const shoulder = 0.46
	if v < shoulder {
		xmax = 1.0
	} else {
		t := (v - shoulder) / (1 - shoulder)
		// shield taper, slightly convex
		xmax = math.Pow(1-t, 1.35)
		// small pointed tip rounding
		if t > 0.965 {
			xmax = math.Min(xmax, 1.9*math.Sqrt(math.Max(0, (1-t)/0.035))*0.42)
		}
	}
	return au <= xmax
}

func inTriangle(x, y, cx, top, hw, hh float64) bool {
	if y < top || y > top+hh {
		return false
	}
	t := (y - top) / hh
	h := hw * t
	return math.Abs(x-cx) <= h
}

// Icon renders an RGBA icon of the given square size.
func Icon(size int, v Variant) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	n := float64(size)

	// palette
	bgTop, bgBot := hex(0x262B36), hex(0x13161C)
	var shTop, shBot, accent rgb
	switch v {
	case Alert:
		shTop, shBot = hex(0xFF6B6E), hex(0xC4242E)
		accent = hex(0xFFFFFF)
	case AlertDim:
		shTop, shBot = hex(0x9C3A3F), hex(0x6E1D24)
		accent = hex(0xE9C9C9)
	case Watch:
		shTop, shBot = hex(0x6FB6FF), hex(0x2563EB)
		accent = hex(0xFFFFFF)
	default:
		shTop, shBot = hex(0x4FE3A6), hex(0x16915F)
		accent = hex(0xFFFFFF)
	}

	const ss = 4 // supersampling per axis
	inv := 1.0 / float64(ss*ss)

	// white glyph layers are composited over the shield
	glyphCover := func(x, y float64) (float64, float64) {
		// returns (bar/dot coverage, triangle coverage)
		if v == Watch {
			tri := 0.0
			if inTriangle(x, y, n*0.53, n*0.40, n*0.115, n*0.24) {
				tri = 1
			}
			return 0, tri
		}
		if v == Idle {
			// check mark: two thick rounded strokes approximated by segments with round caps
			c := 0.0
			if inCapsule(x, y, n*0.345, n*0.525, n*0.445, n*0.625, n*0.048) {
				c = 1
			}
			if inCapsule(x, y, n*0.445, n*0.625, n*0.665, n*0.415, n*0.048) {
				c = 1
			}
			return c, 0
		}
		// Alert: exclamation bar + dot
		c := 0.0
		if inCapsule(x, y, n*0.5, n*0.325, n*0.5, n*0.535, n*0.058) {
			c = 1
		}
		dx, dy := x-n*0.5, y-n*0.675
		if dx*dx+dy*dy <= (n*0.068)*(n*0.068) {
			c = 1
		}
		return c, 0
	}

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var bgCov, shCov, glCov, triCov float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					x := float64(px) + (float64(sx)+0.5)/ss
					y := float64(py) + (float64(sy)+0.5)/ss
					if inRoundRect(x, y, n/2, n/2, n*0.47, n*0.47, n*0.205) {
						bgCov += inv
					}
					if inShield(x, y, n*0.5, n*0.155, n*0.285, n*0.685) {
						shCov += inv
					}
					g, tr := glyphCover(x, y)
					glCov += inv * g
					triCov += inv * tr
				}
			}
			// base colour: transparent
			var R, G, B, A float64
			if bgCov > 0 {
				t := float64(py) / n
				c := lerp(bgTop, bgBot, t)
				R, G, B, A = c.r, c.g, c.b, bgCov*255
			}
			if shCov > 0 {
				t := clamp01((float64(py)/n - 0.15) / 0.70)
				c := lerp(shTop, shBot, t)
				// small specular hint on upper-left
				R, G, B = c.r, c.g, c.b
				A = shCov * 255
			}
			gc := math.Max(glCov, triCov)
			if gc > 0 {
				R, G, B = accent.r, accent.g, accent.b
				A = gc * 255
			}
			if A > 0 {
				// image.RGBA is straight (non-premultiplied) alpha
				img.SetRGBA(px, py, color.RGBA{uint8(clamp01(R/255) * 255), uint8(clamp01(G/255) * 255), uint8(clamp01(B/255) * 255), uint8(clamp01(A/255) * 255)})
			}
		}
	}
	return img
}

func inCapsule(x, y, x0, y0, x1, y1, r float64) bool {
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	if l2 == 0 {
		return (x-x0)*(x-x0)+(y-y0)*(y-y0) <= r*r
	}
	t := clamp01(((x-x0)*dx + (y-y0)*dy) / l2)
	px, py := x0+t*dx, y0+t*dy
	return (x-px)*(x-px)+(y-py)*(y-py) <= r*r
}
