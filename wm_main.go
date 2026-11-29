package main

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
)

var wmTex [][]byte
var wmIdx map[string]int

func narcNames(b []byte) []string {
	btnf := 0x10 + int(le.Uint32(b[0x14:]))
	base := btnf + 8
	sub := base + int(le.Uint32(b[base:]))
	var out []string
	for p := sub; p < len(b); {
		l := int(b[p])
		p++
		if l == 0 || l&0x80 != 0 {
			break
		}
		out = append(out, string(b[p:p+l]))
		p += l
	}
	return out
}

func wmInit(r *ROM) {
	if wmIdx != nil {
		return
	}
	raw := r.File(r.ByName["mapdata/wldmap/worldmap.narc"])
	wmIdx = map[string]int{}
	files := narcFiles(raw)
	for i, n := range narcNames(raw) {
		wmIdx[n] = i
		if n == "worldtex.narc" {
			f := files[i]
			if f[0] == 0x40 {
				f, _ = lz40Decode(f)
			}
			for _, m := range narcFiles(f) {
				d := m
				if len(d) > 0 && d[0] == 0x40 {
					d, _ = lz40Decode(d)
				}
				wmTex = append(wmTex, d)
			}
			if len(wmTex) == 0 {
				wmTex = append(wmTex, f)
			}
		}
	}
}

func wmTile(r *ROM, x, z int) []tri {
	wmInit(r)
	outer := narcFiles(r.File(r.ByName["mapdata/wldmap/worldmap.narc"]))
	idx, ok := wmIdx[fmt.Sprintf("wm%02dx_%02dz.bin", x, z)]
	if !ok {
		return nil
	}
	f := outer[idx]
	if len(f) > 0 && f[0] == 0x40 {
		f, _ = lz40Decode(f)
	}
	inner := narcFiles(f)
	var bmd, tex []byte
	for _, m := range inner {
		d := m
		if len(m) > 0 && m[0] == 0x40 {
			d, _ = lz40Decode(m)
		}
		if b := findBMD(d); b != nil && bmd == nil {
			bmd = b
		}
		if len(d) > 4 && string(d[:4]) == "BTX0" {
			tex = d
		}
	}
	if bmd == nil {
		return nil
	}
	t, err := buildModelEx(bmd, append([][]byte{tex}, wmTex...)...)
	if err != nil {
		return nil
	}
	return t
}

func wmProbe(path string) {
	r, _ := LoadROM(path)
	for _, c := range [][2]int{{5, 5}, {5, 6}, {6, 5}} {
		t := wmTile(r, c[0], c[1])
		mnx, mxx, mnz, mxz, mny, mxy := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
		for _, tr := range t {
			for _, v := range tr.v {
				mnx, mxx = math.Min(mnx, v.x), math.Max(mxx, v.x)
				mnz, mxz = math.Min(mnz, v.z), math.Max(mxz, v.z)
				mny, mxy = math.Min(mny, v.y), math.Max(mxy, v.y)
			}
		}
		fmt.Println(c, len(t), mnx, mxx, mny, mxy, mnz, mxz)
	}
}

func wmScene(r *ROM, cx, cz, rad int) []tri {
	var out []tri
	for x := cx - rad; x <= cx+rad; x++ {
		for z := cz - rad; z <= cz+rad; z++ {
			if x < 0 || z < 0 {
				continue
			}
			for _, t := range wmTile(r, x, z) {
				ok := true
				for _, v := range t.v {
					if math.Abs(v.x) > 26 || math.Abs(v.z) > 26 {
						ok = false
					}
				}
				if !ok {
					continue
				}
				for k := range t.v {
					t.v[k].x += float64(x) * 48
					t.v[k].z += float64(z) * 48
				}
				out = append(out, t)
			}
		}
	}
	return out
}

func wmBest(path string) {
	r, _ := LoadROM(path)
	type c struct{ x, z, n int }
	var best []c
	for x := 0; x < 60; x++ {
		for z := 0; z < 60; z++ {
			best = append(best, c{x, z, len(wmTile(r, x, z))})
		}
	}
	for _, b := range best {
		if b.n > 900 {
			fmt.Print(b, " ")
		}
	}
	fmt.Println()
}

func renderPersp(tris []tri, W, H int, cx, cy, cz, pitch, fovy float64) []byte {
	sp, cp := math.Sin(pitch), math.Cos(pitch)
	f := float64(H) / 2 / math.Tan(fovy/2)
	img := make([]uint8, W*H*4)
	zb := make([]float64, W*H)
	for i := range zb {
		zb[i] = math.Inf(1)
	}
	for i := 0; i < W*H; i++ {
		img[i*4], img[i*4+1], img[i*4+2], img[i*4+3] = 120, 160, 220, 255
	}
	type sv struct{ x, y, z, s, t float64 }
	for _, t := range tris {
		var p [3]sv
		bad := false
		for i, v := range t.v {
			rx, ry, rz := v.x-cx, v.y-cy, v.z-cz
			xc := rx
			yc := ry*cp - rz*sp
			zc := -ry*sp - rz*cp
			if zc < 0.5 {
				bad = true
				break
			}
			p[i] = sv{float64(W)/2 + xc/zc*f, float64(H)/2 - yc/zc*f, zc, v.s, v.t}
		}
		if bad {
			continue
		}
		area := (p[1].x-p[0].x)*(p[2].y-p[0].y) - (p[2].x-p[0].x)*(p[1].y-p[0].y)
		if area == 0 {
			continue
		}
		x0 := int(math.Max(0, math.Floor(math.Min(p[0].x, math.Min(p[1].x, p[2].x)))))
		x1 := int(math.Min(float64(W-1), math.Ceil(math.Max(p[0].x, math.Max(p[1].x, p[2].x)))))
		y0 := int(math.Max(0, math.Floor(math.Min(p[0].y, math.Min(p[1].y, p[2].y)))))
		y1 := int(math.Min(float64(H-1), math.Ceil(math.Max(p[0].y, math.Max(p[1].y, p[2].y)))))
		if x1-x0 > 2000 || y1-y0 > 2000 {
			continue
		}
		m := t.mat
		for y := y0; y <= y1; y++ {
			for x := x0; x <= x1; x++ {
				fx, fy := float64(x)+0.5, float64(y)+0.5
				w0 := ((p[1].x-fx)*(p[2].y-fy) - (p[2].x-fx)*(p[1].y-fy)) / area
				w1 := ((p[2].x-fx)*(p[0].y-fy) - (p[0].x-fx)*(p[2].y-fy)) / area
				w2 := 1 - w0 - w1
				if w0 < 0 || w1 < 0 || w2 < 0 {
					continue
				}
				iz := w0/p[0].z + w1/p[1].z + w2/p[2].z
				z := 1 / iz
				idx := y*W + x
				if z >= zb[idx] {
					continue
				}
				c := [3]uint8{180, 180, 180}
				if m != nil {
					c = [3]uint8{m.diffuse.R, m.diffuse.G, m.diffuse.B}
					if m.tex != nil {
						s := (w0*p[0].s/p[0].z + w1*p[1].s/p[1].z + w2*p[2].s/p[2].z) * z * m.scaleS
						tt := (w0*p[0].t/p[0].z + w1*p[1].t/p[1].z + w2*p[2].t/p[2].z) * z * m.scaleT
						cc := sample(m, s, tt)
						if cc.A < 128 {
							continue
						}
						c = [3]uint8{cc.R, cc.G, cc.B}
					}
				}
				zb[idx] = z
				img[idx*4], img[idx*4+1], img[idx*4+2] = c[0], c[1], c[2]
			}
		}
	}
	return encodeRGBA(img, W, H)
}

func wmPreview(path string, tx, tz int, out string, dist, pitchDeg, ox, oz float64) {
	r, _ := LoadROM(path)
	tris := wmScene(r, tx, tz, 1)
	cx, cz := float64(tx)*48+ox, float64(tz)*48+oz
	var sy, n float64
	for _, t := range tris {
		for _, v := range t.v {
			if math.Abs(v.x-cx) < 4 && math.Abs(v.z-cz) < 4 {
				sy += v.y
				n++
			}
		}
	}
	gy := 0.0
	if n > 0 {
		gy = sy / n
	}
	p := pitchDeg * math.Pi / 180
	b := renderPersp(tris, 512, 384, cx, gy+dist*math.Sin(p), cz+dist*math.Cos(p), p, 32*math.Pi/180)
	os.WriteFile(out, b, 0644)
}

func encodeRGBA(px []uint8, w, h int) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, px)
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes()
}

func wmTop(path string, tx, tz int, out string) {
	r, _ := LoadROM(path)
	f := narcFiles(r.File(r.ByName["mapdata/wldmap/worldmap.narc"]))[tx*12+tz]
	if f[0] == 0x40 {
		f, _ = lz40Decode(f)
	}
	for i, m := range narcFiles(f) {
		d := m
		if len(m) > 0 && m[0] == 0x40 {
			d, _ = lz40Decode(m)
		}
		fmt.Println("member", i, len(d), fmt.Sprintf("% x", d[:48]), bytes.Index(d, []byte("TEX0")))
	}
	tris := wmScene(r, tx, tz, 0)
	notex := 0
	for _, t := range tris {
		if t.mat == nil || t.mat.tex == nil {
			notex++
		}
	}
	fmt.Println("tris", len(tris), "untextured", notex)
	b, _ := renderTop(tris, 512)
	os.WriteFile(out, b, 0644)
}
