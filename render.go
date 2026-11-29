package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"math"
)

type mat4 [12]float64

func ident() mat4 { return mat4{1, 0, 0, 0, 1, 0, 0, 0, 1, 0, 0, 0} }

func mul(a, b mat4) mat4 {
	var r mat4
	for i := 0; i < 3; i++ {
		for j := 0; j < 3; j++ {
			r[i*3+j] = a[i*3]*b[j] + a[i*3+1]*b[3+j] + a[i*3+2]*b[6+j]
		}
	}
	for j := 0; j < 3; j++ {
		r[9+j] = a[9]*b[j] + a[10]*b[3+j] + a[11]*b[6+j] + b[9+j]
	}
	return r
}

func (m mat4) apply(x, y, z float64) (float64, float64, float64) {
	return x*m[0] + y*m[3] + z*m[6] + m[9], x*m[1] + y*m[4] + z*m[7] + m[10], x*m[2] + y*m[5] + z*m[8] + m[11]
}

func fx16(b []byte, o int) float64 { return float64(int16(le.Uint16(b[o:]))) / 4096 }
func fx32(b []byte, o int) float64 { return float64(int32(le.Uint32(b[o:]))) / 4096 }

type dictEntry struct {
	name string
	data []byte
}

func readDict(b []byte, base int) []dictEntry {
	if base+8 > len(b) {
		return nil
	}
	n := int(b[base+1])
	info := base + int(le.Uint16(b[base+6:]))
	if info+4 > len(b) {
		return nil
	}
	unit := int(le.Uint16(b[info:]))
	names := info + int(le.Uint16(b[info+2:]))
	var out []dictEntry
	for i := 0; i < n; i++ {
		d := info + 4 + i*unit
		nm := names + i*16
		if d+unit > len(b) || nm+16 > len(b) {
			break
		}
		name := string(bytes.TrimRight(b[nm:nm+16], "\x00"))
		out = append(out, dictEntry{name, b[d : d+unit]})
	}
	return out
}

type texImg struct {
	w, h int
	pix  []color.NRGBA
}

type material struct {
	tex       *texImg
	diffuse   color.NRGBA
	repS      bool
	repT      bool
	flipS     bool
	flipT     bool
	alpha     float64
	scaleS    float64
	scaleT    float64
	texName   string
	palName   string
}

type vtx struct {
	x, y, z float64
	s, t    float64
	c       color.NRGBA
}

type tri struct {
	v   [3]vtx
	mat *material
}

func rgb15(c uint16) color.NRGBA {
	r := uint8(c & 31)
	g := uint8(c >> 5 & 31)
	b := uint8(c >> 10 & 31)
	return color.NRGBA{r<<3 | r>>2, g<<3 | g>>2, b<<3 | b>>2, 255}
}

func findBMD(b []byte) []byte {
	i := bytes.Index(b, []byte("BMD0"))
	if i < 0 {
		return nil
	}
	return b[i:]
}

func narcFiles(b []byte) [][]byte {
	if len(b) < 16 || string(b[0:4]) != "NARC" {
		return nil
	}
	p := 16
	if string(b[p:p+4]) != "BTAF" {
		return nil
	}
	btafSize := int(le.Uint32(b[p+4:]))
	n := int(le.Uint16(b[p+8:]))
	btnf := p + btafSize
	if btnf+8 > len(b) {
		return nil
	}
	gmif := btnf + int(le.Uint32(b[btnf+4:]))
	data := gmif + 8
	var out [][]byte
	for i := 0; i < n; i++ {
		s := int(le.Uint32(b[p+12+i*8:]))
		e := int(le.Uint32(b[p+16+i*8:]))
		if data+e > len(b) || s > e {
			break
		}
		out = append(out, b[data+s:data+e])
	}
	return out
}

func decodeTextures(bmd []byte) (map[string]func(pal []byte) *texImg, map[string][]byte) {
	nb := int(le.Uint16(bmd[0xE:]))
	for i := 0; i < nb; i++ {
		o := int(le.Uint32(bmd[0x10+i*4:]))
		if o+4 <= len(bmd) && string(bmd[o:o+4]) == "TEX0" {
			return decodeTEX0(bmd[o:])
		}
	}
	return map[string]func(pal []byte) *texImg{}, map[string][]byte{}
}

func decodeTEX0(tb []byte) (map[string]func(pal []byte) *texImg, map[string][]byte) {
	texs := map[string]func(pal []byte) *texImg{}
	pals := map[string][]byte{}
	texDict := int(le.Uint16(tb[0x0E:]))
	texData := int(le.Uint32(tb[0x14:]))
	compData := int(le.Uint32(tb[0x24:]))
	compInfo := int(le.Uint32(tb[0x28:]))
	palDict := int(le.Uint32(tb[0x34:]))
	palData := int(le.Uint32(tb[0x38:]))
	for _, e := range readDict(tb, palDict) {
		off := int(le.Uint16(e.data)) << 3
		if palData+off < len(tb) {
			pals[e.name] = tb[palData+off:]
		}
	}
	for _, e := range readDict(tb, texDict) {
		param := le.Uint32(e.data)
		off := int(param&0xFFFF) << 3
		w := 8 << (param >> 20 & 7)
		h := 8 << (param >> 23 & 7)
		f := int(param >> 26 & 7)
		c0 := param>>29&1 != 0
		texs[e.name] = func(pal []byte) *texImg {
			img := &texImg{w: w, h: h, pix: make([]color.NRGBA, w*h)}
			pc := func(i int) color.NRGBA {
				if pal == nil || i*2+1 >= len(pal) {
					return color.NRGBA{255, 0, 255, 255}
				}
				return rgb15(le.Uint16(pal[i*2:]))
			}
			src := tb
			base := texData + off
			get := func(i int) byte {
				if base+i < len(src) && base+i >= 0 {
					return src[base+i]
				}
				return 0
			}
			for y := 0; y < h; y++ {
				for x := 0; x < w; x++ {
					i := y*w + x
					var c color.NRGBA
					switch f {
					case 1:
						v := get(i)
						c = pc(int(v & 31))
						a := v >> 5
						c.A = uint8((int(a)*4 + int(a)/2) * 255 / 31)
					case 2:
						v := get(i/4) >> uint(i%4*2) & 3
						c = pc(int(v))
						if c0 && v == 0 {
							c.A = 0
						}
					case 3:
						v := get(i/2) >> uint(i%2*4) & 15
						c = pc(int(v))
						if c0 && v == 0 {
							c.A = 0
						}
					case 4:
						v := get(i)
						c = pc(int(v))
						if c0 && v == 0 {
							c.A = 0
						}
					case 6:
						v := get(i)
						c = pc(int(v & 7))
						c.A = uint8(int(v>>3) * 255 / 31)
					case 7:
						v := uint16(get(i*2)) | uint16(get(i*2+1))<<8
						c = rgb15(v)
						if v&0x8000 == 0 {
							c.A = 0
						}
					case 5:
						c = decode4x4(tb, compData+off, compInfo+off/2, w, x, y, pal)
					}
					img.pix[i] = c
				}
			}
			return img
		}
	}
	return texs, pals
}

func decode4x4(tb []byte, data, info, w, x, y int, pal []byte) color.NRGBA {
	bx, by := x/4, y/4
	blk := by*(w/4) + bx
	if data+blk*4+4 > len(tb) || info+blk*2+2 > len(tb) {
		return color.NRGBA{}
	}
	bits := le.Uint32(tb[data+blk*4:])
	pi := le.Uint16(tb[info+blk*2:])
	idx := bits >> uint(((y%4)*4+(x%4))*2) & 3
	pofs := int(pi&0x3FFF) * 4
	mode := pi >> 14
	pc := func(i int) color.NRGBA {
		o := pofs + i*2
		if pal == nil || o+1 >= len(pal) {
			return color.NRGBA{255, 0, 255, 255}
		}
		return rgb15(le.Uint16(pal[o:]))
	}
	mix := func(a, b color.NRGBA, wa, wb int) color.NRGBA {
		s := wa + wb
		return color.NRGBA{uint8((int(a.R)*wa + int(b.R)*wb) / s), uint8((int(a.G)*wa + int(b.G)*wb) / s), uint8((int(a.B)*wa + int(b.B)*wb) / s), 255}
	}
	switch mode {
	case 0:
		if idx == 3 {
			return color.NRGBA{}
		}
		return pc(int(idx))
	case 1:
		switch idx {
		case 2:
			return mix(pc(0), pc(1), 1, 1)
		case 3:
			return color.NRGBA{}
		}
		return pc(int(idx))
	case 2:
		return pc(int(idx))
	default:
		switch idx {
		case 2:
			return mix(pc(0), pc(1), 5, 3)
		case 3:
			return mix(pc(0), pc(1), 3, 5)
		}
		return pc(int(idx))
	}
}

func pivotMat(sel, neg int, a, b float64) [9]float64 {
	one := 1.0
	if neg&1 != 0 {
		one = -1
	}
	bb := b
	if neg&2 != 0 {
		bb = -b
	}
	c := b
	if neg&4 != 0 {
		c = -b
	}
	d := a
	if neg&8 != 0 {
		d = -a
	}
	var m [9]float64
	r, cc := sel/3, sel%3
	m[r*3+cc] = one
	var rs, cs []int
	for i := 0; i < 3; i++ {
		if i != r {
			rs = append(rs, i)
		}
		if i != cc {
			cs = append(cs, i)
		}
	}
	m[rs[0]*3+cs[0]] = a
	m[rs[0]*3+cs[1]] = bb
	m[rs[1]*3+cs[0]] = c
	m[rs[1]*3+cs[1]] = d
	return m
}

func nodeMatrix(b []byte, o int) mat4 {
	flag := int(le.Uint16(b[o:]))
	m00 := fx16(b, o+2)
	p := o + 4
	var tx, ty, tz float64
	if flag&1 == 0 {
		tx, ty, tz = fx32(b, p), fx32(b, p+4), fx32(b, p+8)
		p += 12
	}
	rot := [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}
	if flag&2 == 0 {
		if flag&8 != 0 {
			rot = pivotMat(flag>>4&15, flag>>8&15, fx16(b, p), fx16(b, p+2))
			p += 4
		} else {
			rot = [9]float64{m00, fx16(b, p), fx16(b, p+2), fx16(b, p+4), fx16(b, p+6), fx16(b, p+8), fx16(b, p+10), fx16(b, p+12), fx16(b, p+14)}
			p += 16
		}
	}
	sx, sy, sz := 1.0, 1.0, 1.0
	if flag&4 == 0 {
		sx, sy, sz = fx32(b, p), fx32(b, p+4), fx32(b, p+8)
	}
	m := mat4{rot[0] * sx, rot[1] * sx, rot[2] * sx, rot[3] * sy, rot[4] * sy, rot[5] * sy, rot[6] * sz, rot[7] * sz, rot[8] * sz, tx, ty, tz}
	return m
}

func buildModel(bmd []byte) ([]tri, error) {
	return buildModelEx(bmd)
}

func buildModelEx(bmd []byte, extTexs ...[]byte) ([]tri, error) {
	if len(bmd) < 0x18 || string(bmd[0:4]) != "BMD0" {
		return nil, errors.New("no BMD0")
	}
	mdl := int(le.Uint32(bmd[0x10:]))
	if string(bmd[mdl:mdl+4]) != "MDL0" {
		return nil, errors.New("no MDL0")
	}
	models := readDict(bmd, mdl+8)
	if len(models) == 0 {
		return nil, errors.New("no model")
	}
	M := mdl + int(le.Uint32(models[0].data))
	sbc := M + int(le.Uint32(bmd[M+4:]))
	matB := M + int(le.Uint32(bmd[M+8:]))
	shpB := M + int(le.Uint32(bmd[M+12:]))
	evp := M + int(le.Uint32(bmd[M+16:]))
	posScale := fx32(bmd, M+0x1C)
	nodesBase := M + 0x40
	nodes := readDict(bmd, nodesBase)
	nodeM := make([]mat4, len(nodes))
	for i, n := range nodes {
		nodeM[i] = nodeMatrix(bmd, nodesBase+int(le.Uint32(n.data)))
	}
	texs, pals := decodeTextures(bmd)
	for _, extTex := range extTexs {
		if extTex == nil {
			continue
		}
		if i := bytes.Index(extTex, []byte("TEX0")); i >= 0 {
			et, ep := decodeTEX0(extTex[i:])
			for k, v := range et {
				if _, ok := texs[k]; !ok {
					texs[k] = v
				}
			}
			for k, v := range ep {
				if _, ok := pals[k]; !ok {
					pals[k] = v
				}
			}
		}
	}
	matDicts := readDict(bmd, matB+4)
	mats := make([]*material, len(matDicts))
	for i, e := range matDicts {
		o := matB + int(le.Uint32(e.data))
		m := &material{alpha: 1, scaleS: 1, scaleT: 1}
		da := le.Uint16(bmd[o+4:])
		m.diffuse = rgb15(da & 0x7FFF)
		pa := le.Uint32(bmd[o+0xC:])
		m.alpha = float64(pa>>16&31) / 31
		if m.alpha == 0 {
			m.alpha = 1
		}
		tp := le.Uint32(bmd[o+0x14:])
		m.repS, m.repT, m.flipS, m.flipT = tp>>16&1 != 0, tp>>17&1 != 0, tp>>18&1 != 0, tp>>19&1 != 0
		fl := le.Uint16(bmd[o+0x1E:])
		if fl&1 != 0 && fl&2 == 0 {
			m.scaleS = fx32(bmd, o+0x2C)
			m.scaleT = fx32(bmd, o+0x30)
		}
		mats[i] = m
	}
	bind := func(dictOfs int, set func(m *material, name string)) {
		for _, e := range readDict(bmd, matB+dictOfs) {
			lo := matB + int(le.Uint16(e.data))
			cnt := int(e.data[2])
			for k := 0; k < cnt; k++ {
				id := int(bmd[lo+k])
				if id < len(mats) {
					set(mats[id], e.name)
				}
			}
		}
	}
	bind(int(le.Uint16(bmd[matB:])), func(m *material, n string) { m.texName = n })
	bind(int(le.Uint16(bmd[matB+2:])), func(m *material, n string) { m.palName = n })
	for _, m := range mats {
		if f, ok := texs[m.texName]; ok {
			m.tex = f(pals[m.palName])
		}
	}
	shps := readDict(bmd, shpB)
	var stack [32]mat4
	for i := range stack {
		stack[i] = ident()
	}
	cur := ident()
	var curMat *material
	var out []tri
	invBind := func(node int) mat4 {
		o := evp + node*(21*4)
		if o+48 > len(bmd) {
			return ident()
		}
		var m mat4
		for k := 0; k < 12; k++ {
			m[k] = fx32(bmd, o+k*4)
		}
		return m
	}
	drawShape := func(id int) {
		if id >= len(shps) {
			return
		}
		so := shpB + int(le.Uint32(shps[id].data))
		dl := so + int(le.Uint32(bmd[so+8:]))
		dlEnd := dl + int(le.Uint32(bmd[so+12:]))
		vm := cur
		var v vtx
		v.c = color.NRGBA{255, 255, 255, 255}
		var px, py, pz float64
		prim := 0
		var buf []vtx
		emit := func() {
			x, y, z := vm.apply(px*posScale, py*posScale, pz*posScale)
			nv := v
			nv.x, nv.y, nv.z = x, y, z
			buf = append(buf, nv)
			n := len(buf)
			switch prim {
			case 0:
				if n%3 == 0 {
					out = append(out, tri{[3]vtx{buf[n-3], buf[n-2], buf[n-1]}, curMat})
				}
			case 1:
				if n%4 == 0 {
					out = append(out, tri{[3]vtx{buf[n-4], buf[n-3], buf[n-2]}, curMat}, tri{[3]vtx{buf[n-4], buf[n-2], buf[n-1]}, curMat})
				}
			case 2:
				if n >= 3 {
					if n%2 == 1 {
						out = append(out, tri{[3]vtx{buf[n-3], buf[n-2], buf[n-1]}, curMat})
					} else {
						out = append(out, tri{[3]vtx{buf[n-2], buf[n-3], buf[n-1]}, curMat})
					}
				}
			case 3:
				if n >= 4 && n%2 == 0 {
					out = append(out, tri{[3]vtx{buf[n-4], buf[n-3], buf[n-1]}, curMat}, tri{[3]vtx{buf[n-4], buf[n-1], buf[n-2]}, curMat})
				}
			}
		}
		pcount := map[byte]int{0x10: 1, 0x11: 0, 0x12: 1, 0x13: 1, 0x14: 1, 0x15: 0, 0x16: 16, 0x17: 12, 0x18: 16, 0x19: 12, 0x1A: 9, 0x1B: 3, 0x1C: 3, 0x20: 1, 0x21: 1, 0x22: 1, 0x23: 2, 0x24: 1, 0x25: 1, 0x26: 1, 0x27: 1, 0x28: 1, 0x29: 1, 0x2A: 1, 0x2B: 1, 0x30: 1, 0x31: 1, 0x32: 1, 0x33: 1, 0x34: 32, 0x40: 1, 0x41: 0, 0x50: 1, 0x60: 1, 0x70: 3, 0x71: 2, 0x72: 1}
		p := dl
		for p+4 <= dlEnd {
			cmds := bmd[p : p+4]
			p += 4
			for _, c := range cmds {
				if c == 0 {
					continue
				}
				n, ok := pcount[c]
				if !ok {
					return
				}
				if p+n*4 > len(bmd) {
					return
				}
				prm := func(i int) uint32 { return le.Uint32(bmd[p+i*4:]) }
				switch c {
				case 0x14:
					vm = stack[prm(0)&31]
				case 0x20:
					v.c = rgb15(uint16(prm(0)))
				case 0x22:
					a := prm(0)
					v.s = float64(int16(a&0xFFFF)) / 16
					v.t = float64(int16(a>>16)) / 16
				case 0x23:
					a, b := prm(0), prm(1)
					px = float64(int16(a&0xFFFF)) / 4096
					py = float64(int16(a>>16)) / 4096
					pz = float64(int16(b&0xFFFF)) / 4096
					emit()
				case 0x24:
					a := prm(0)
					px = float64(int32(a<<22)>>22) / 64
					py = float64(int32(a<<12)>>22) / 64
					pz = float64(int32(a<<2)>>22) / 64
					emit()
				case 0x25:
					a := prm(0)
					px = float64(int16(a&0xFFFF)) / 4096
					py = float64(int16(a>>16)) / 4096
					emit()
				case 0x26:
					a := prm(0)
					px = float64(int16(a&0xFFFF)) / 4096
					pz = float64(int16(a>>16)) / 4096
					emit()
				case 0x27:
					a := prm(0)
					py = float64(int16(a&0xFFFF)) / 4096
					pz = float64(int16(a>>16)) / 4096
					emit()
				case 0x28:
					a := prm(0)
					px += float64(int32(a<<22)>>22) / 4096
					py += float64(int32(a<<12)>>22) / 4096
					pz += float64(int32(a<<2)>>22) / 4096
					emit()
				case 0x40:
					prim = int(prm(0) & 3)
					buf = buf[:0]
				case 0x41:
					buf = buf[:0]
				}
				p += n * 4
			}
		}
	}
	p := sbc
	for steps := 0; p < len(bmd) && steps < 20000; steps++ {
		op := bmd[p]
		switch op & 0x1F {
		case 0x00:
			p++
		case 0x01:
			p = len(bmd)
		case 0x02:
			p += 3
		case 0x03:
			cur = stack[bmd[p+1]&31]
			p += 2
		case 0x04:
			id := int(bmd[p+1])
			if id < len(mats) {
				curMat = mats[id]
			}
			p += 2
		case 0x05:
			drawShape(int(bmd[p+1]))
			p += 2
		case 0x06:
			node := int(bmd[p+1])
			q := p + 4
			dest, src := -1, -1
			if op&0x20 != 0 {
				dest = int(bmd[q])
				q++
			}
			if op&0x40 != 0 {
				src = int(bmd[q])
				q++
			}
			if src >= 0 {
				cur = stack[src&31]
			}
			if node < len(nodeM) {
				cur = mul(nodeM[node], cur)
			}
			if dest >= 0 {
				stack[dest&31] = cur
			}
			p = q
		case 0x07, 0x08:
			q := p + 2
			if op&0x20 != 0 {
				q++
			}
			if op&0x40 != 0 {
				q++
			}
			p = q
		case 0x09:
			dest := int(bmd[p+1])
			n := int(bmd[p+2])
			var acc mat4
			for k := 0; k < n; k++ {
				si := int(bmd[p+3+k*3])
				nd := int(bmd[p+4+k*3])
				w := float64(bmd[p+5+k*3]) / 256
				m := mul(invBind(nd), stack[si&31])
				for j := range acc {
					acc[j] += m[j] * w
				}
			}
			stack[dest&31] = acc
			cur = acc
			p += 3 + n*3
		case 0x0A:
			p += 9
		case 0x0B:
			p++
		case 0x0C, 0x0D:
			p += 3
		default:
			p = len(bmd)
		}
	}
	return out, nil
}

type Bounds struct {
	MinX  float64 `json:"minX"`
	MinY  float64 `json:"minY"`
	Scale float64 `json:"scale"`
	Size  int     `json:"size"`
}

func renderPNG(tris []tri, size int, yaw float64) []byte {
	cy, sy := math.Cos(yaw), math.Sin(yaw)
	b, _ := renderProj(tris, size, func(v vtx) (float64, float64, float64) {
		x := v.x*cy + v.z*sy
		z := -v.x*sy + v.z*cy
		return x, v.y, z
	}, false)
	return b
}

func renderTop(tris []tri, size int) ([]byte, Bounds) {
	return renderProj(tris, size, func(v vtx) (float64, float64, float64) {
		return v.x, -v.z, v.y
	}, true)
}

func renderProj(tris []tri, size int, tr func(v vtx) (float64, float64, float64), opaque bool) ([]byte, Bounds) {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	if len(tris) == 0 {
		var b bytes.Buffer
		png.Encode(&b, img)
		return b.Bytes(), Bounds{Scale: 1, Size: size}
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, t := range tris {
		for _, v := range t.v {
			x, y, _ := tr(v)
			minX, maxX = math.Min(minX, x), math.Max(maxX, x)
			minY, maxY = math.Min(minY, y), math.Max(maxY, y)
		}
	}
	span := math.Max(maxX-minX, maxY-minY)
	if span <= 0 {
		span = 1
	}
	sc := float64(size) * 0.92 / span
	if opaque {
		sc = float64(size) * 0.98 / span
	}
	cx, cyy := (minX+maxX)/2, (minY+maxY)/2
	bd := Bounds{MinX: cx - float64(size)/2/sc, MinY: cyy + float64(size)/2/sc, Scale: sc, Size: size}
	zb := make([]float64, size*size)
	for i := range zb {
		zb[i] = math.Inf(-1)
	}
	type sv struct{ x, y, z, s, t float64; c color.NRGBA }
	for _, t := range tris {
		var p [3]sv
		for i, v := range t.v {
			x, y, z := tr(v)
			p[i] = sv{(x-cx)*sc + float64(size)/2, float64(size)/2 - (y-cyy)*sc, z, v.s, v.t, v.c}
		}
		area := (p[1].x-p[0].x)*(p[2].y-p[0].y) - (p[2].x-p[0].x)*(p[1].y-p[0].y)
		if area == 0 {
			continue
		}
		x0 := int(math.Max(0, math.Floor(math.Min(p[0].x, math.Min(p[1].x, p[2].x)))))
		x1 := int(math.Min(float64(size-1), math.Ceil(math.Max(p[0].x, math.Max(p[1].x, p[2].x)))))
		y0 := int(math.Max(0, math.Floor(math.Min(p[0].y, math.Min(p[1].y, p[2].y)))))
		y1 := int(math.Min(float64(size-1), math.Ceil(math.Max(p[0].y, math.Max(p[1].y, p[2].y)))))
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
				z := w0*p[0].z + w1*p[1].z + w2*p[2].z
				idx := y*size + x
				if z <= zb[idx] {
					continue
				}
				c := color.NRGBA{200, 200, 200, 255}
				vc := color.NRGBA{
					uint8(w0*float64(p[0].c.R) + w1*float64(p[1].c.R) + w2*float64(p[2].c.R)),
					uint8(w0*float64(p[0].c.G) + w1*float64(p[1].c.G) + w2*float64(p[2].c.G)),
					uint8(w0*float64(p[0].c.B) + w1*float64(p[1].c.B) + w2*float64(p[2].c.B)), 255}
				if m != nil {
					c = m.diffuse
					if m.tex != nil {
						s := (w0*p[0].s + w1*p[1].s + w2*p[2].s) * m.scaleS
						tt := (w0*p[0].t + w1*p[1].t + w2*p[2].t) * m.scaleT
						c = sample(m, s, tt)
						if c.A < 128 {
							continue
						}
						c.R = uint8(int(c.R) * int(vc.R) / 255)
						c.G = uint8(int(c.G) * int(vc.G) / 255)
						c.B = uint8(int(c.B) * int(vc.B) / 255)
					} else {
						c = vc
					}
				}
				zb[idx] = z
				img.Pix[idx*4], img.Pix[idx*4+1], img.Pix[idx*4+2], img.Pix[idx*4+3] = c.R, c.G, c.B, 255
			}
		}
	}
	var b bytes.Buffer
	png.Encode(&b, img)
	return b.Bytes(), bd
}

func wrap(v float64, n int, rep, flip bool) int {
	i := int(math.Floor(v))
	if !rep {
		if i < 0 {
			return 0
		}
		if i >= n {
			return n - 1
		}
		return i
	}
	if flip {
		p := ((i % (2 * n)) + 2*n) % (2 * n)
		if p >= n {
			return 2*n - 1 - p
		}
		return p
	}
	return ((i % n) + n) % n
}

func sample(m *material, s, t float64) color.NRGBA {
	tx := m.tex
	x := wrap(s, tx.w, m.repS, m.flipS)
	y := wrap(t, tx.h, m.repT, m.flipT)
	return tx.pix[y*tx.w+x]
}

func RenderEnemyModel(r *ROM, path string, size int) ([]byte, error) {
	fid, ok := r.ByName[path]
	if !ok {
		return nil, errors.New("model not found")
	}
	raw := r.File(fid)
	var bmdSrc []byte
	var texs [][]byte
	if files := narcFiles(raw); files != nil {
		for _, f := range files {
			d := f
			if len(f) > 0 && f[0] == 0x40 {
				if x, err := lz40Decode(f); err == nil {
					d = x
				}
			}
			if b := findBMD(d); b != nil && bmdSrc == nil {
				bmdSrc = b
			} else if bytes.Contains(d, []byte("TEX0")) {
				texs = append(texs, d)
			}
		}
	} else {
		d := raw
		if len(raw) > 0 && raw[0] == 0x40 {
			if x, err := lz40Decode(raw); err == nil {
				d = x
			}
		}
		bmdSrc = findBMD(d)
	}
	if bmdSrc == nil {
		return nil, errors.New("no model data")
	}
	tris, err := buildModelEx(bmdSrc, texs...)
	if err != nil {
		return nil, err
	}
	return renderPNG(tris, size, 0.35), nil
}

func loadBMDFile(r *ROM, path string) []byte {
	fid, ok := r.ByName[path]
	if !ok {
		return nil
	}
	d := r.File(fid)
	if len(d) > 0 && d[0] == 0x40 {
		if x, err := lz40Decode(d); err == nil {
			d = x
		}
	}
	return d
}

func RenderMapTop(r *ROM, folder string, size int) ([]byte, Bounds, error) {
	base := "mapdata/flmap/" + folder + "/" + folder
	bmd := findBMD(loadBMDFile(r, base+".nsbmd"))
	if bmd == nil {
		return nil, Bounds{}, errors.New("no map model")
	}
	tris, err := buildModelEx(bmd, loadBMDFile(r, base+".nsbtx"))
	if err != nil {
		return nil, Bounds{}, err
	}
	png, b := renderTop(tris, size)
	return png, b, nil
}
