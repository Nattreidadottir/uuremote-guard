// icongen renders the multi-resolution application icon (.ico) plus a preview PNG
// from the procedural vector art package.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"uurguard/internal/art"
)

func main() {
	out := flag.String("out", "app.ico", "output .ico path")
	prev := flag.String("preview", "", "optional preview png path")
	flag.Parse()

	sizes := []int{256, 128, 64, 48, 32, 24, 16}
	var entries []struct {
		size int
		data []byte
	}
	for _, sz := range sizes {
		img := art.Icon(sz, art.Alert)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			panic(err)
		}
		entries = append(entries, struct {
			size int
			data []byte
		}{sz, buf.Bytes()})
	}

	var outBuf bytes.Buffer
	write := func(v any) { _ = binary.Write(&outBuf, binary.LittleEndian, v) }
	write(uint16(0))
	write(uint16(1))
	write(uint16(len(entries)))
	offset := 6 + 16*len(entries)
	for _, e := range entries {
		w := byte(e.size)
		if e.size >= 256 {
			w = 0
		}
		outBuf.Write([]byte{w, w, 0, 0})
		write(uint16(1))
		write(uint16(32))
		write(uint32(len(e.data)))
		write(uint32(offset))
		offset += len(e.data)
	}
	for _, e := range entries {
		outBuf.Write(e.data)
	}
	if err := os.MkdirAll(filepath.Dir(*out), 0o755); err != nil && filepath.Dir(*out) != "." {
		panic(err)
	}
	if err := os.WriteFile(*out, outBuf.Bytes(), 0o644); err != nil {
		panic(err)
	}
	if *prev != "" {
		// sheet: all sizes on dark background + all variants at 128
		sheet := image.NewRGBA(image.Rect(0, 0, 760, 400))
		bg := color.RGBA{0x17, 0x19, 0x1e, 0xff}
		for y := 0; y < 400; y++ {
			for x := 0; x < 760; x++ {
				sheet.SetRGBA(x, y, bg)
			}
		}
		x := 16
		for _, sz := range sizes {
			img := art.Icon(sz, art.Alert)
			for yy := 0; yy < sz; yy++ {
				for xx := 0; xx < sz; xx++ {
					c := img.RGBAAt(xx, yy)
					if c.A == 0 {
						continue
					}
					dst := sheet.RGBAAt(x+xx, 16+yy)
					a := float64(c.A) / 255
					dst.R = uint8(float64(c.R)*a + float64(dst.R)*(1-a))
					dst.G = uint8(float64(c.G)*a + float64(dst.G)*(1-a))
					dst.B = uint8(float64(c.B)*a + float64(dst.B)*(1-a))
					sheet.SetRGBA(x+xx, 16+yy, dst)
				}
			}
			x += sz + 16
		}
		vs := []art.Variant{art.Idle, art.Alert, art.AlertDim, art.Watch}
		for i, v := range vs {
			img := art.Icon(128, v)
			ox := 16 + i*140
			for yy := 0; yy < 128; yy++ {
				for xx := 0; xx < 128; xx++ {
					c := img.RGBAAt(xx, yy)
					if c.A == 0 {
						continue
					}
					dst := sheet.RGBAAt(ox+xx, 250+yy)
					a := float64(c.A) / 255
					dst.R = uint8(float64(c.R)*a + float64(dst.R)*(1-a))
					dst.G = uint8(float64(c.G)*a + float64(dst.G)*(1-a))
					dst.B = uint8(float64(c.B)*a + float64(dst.B)*(1-a))
					sheet.SetRGBA(ox+xx, 250+yy, dst)
				}
			}
		}
		f, err := os.Create(*prev)
		if err != nil {
			panic(err)
		}
		_ = png.Encode(f, sheet)
		_ = f.Close()
	}
}
