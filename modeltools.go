package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"sort"
	"strings"
)

type texContainer struct {
	data   []byte
	commit func([]byte)
}

func narcBuild(orig []byte, files [][]byte) []byte {
	btafSize := int(le.Uint32(orig[0x14:]))
	btnf := 0x10 + btafSize
	btnfSize := int(le.Uint32(orig[btnf+4:]))
	head := append([]byte(nil), orig[:btnf+btnfSize]...)
	var gm bytes.Buffer
	for i, f := range files {
		for gm.Len()%4 != 0 {
			gm.WriteByte(0xFF)
		}
		s := gm.Len()
		gm.Write(f)
		le.PutUint32(head[0x1C+i*8:], uint32(s))
		le.PutUint32(head[0x20+i*8:], uint32(gm.Len()))
	}
	for gm.Len()%4 != 0 {
		gm.WriteByte(0xFF)
	}
	out := append(head, []byte("GMIF")...)
	sz := make([]byte, 4)
	le.PutUint32(sz, uint32(8+gm.Len()))
	out = append(out, sz...)
	out = append(out, gm.Bytes()...)
	le.PutUint32(out[8:], uint32(len(out)))
	return out
}

func (r *ROM) modelContainer(path string) (*texContainer, error) {
	fid, ok := r.ByName[path]
	if !ok {
		return nil, errors.New("file not found")
	}
	raw := r.File(fid)
	if files := narcFiles(raw); files != nil {
		for i, f := range files {
			d := f
			comp := len(f) > 0 && f[0] == 0x40
			if comp {
				x, err := lz40Decode(f)
				if err != nil {
					continue
				}
				d = x
			}
			if bytes.Contains(d, []byte("BMD0")) {
				idx := i
				orig := append([]byte(nil), raw...)
				all := make([][]byte, len(files))
				for k := range files {
					all[k] = append([]byte(nil), files[k]...)
				}
				return &texContainer{data: append([]byte(nil), d...), commit: func(nd []byte) {
					m := nd
					if comp {
						m = lz40Encode(nd)
					}
					all[idx] = m
					r.SetFile(fid, narcBuild(orig, all))
				}}, nil
			}
		}
		return nil, errors.New("no model inside archive")
	}
	d := raw
	comp := len(raw) > 0 && raw[0] == 0x40
	if comp {
		x, err := lz40Decode(raw)
		if err != nil {
			return nil, err
		}
		d = x
	}
	return &texContainer{data: append([]byte(nil), d...), commit: func(nd []byte) {
		if comp {
			r.SetFile(fid, lz40Encode(nd))
		} else {
			r.SetFile(fid, nd)
		}
	}}, nil
}

type TexInfo struct {
	Name    string `json:"name"`
	W       int    `json:"w"`
	H       int    `json:"h"`
	Format  int    `json:"format"`
	Palette string `json:"palette"`
	Colors  int    `json:"colors"`
	tex0    int
	param   uint32
	palOff  int
	palLen  int
}

var texFormatNames = []string{"none", "A3I5", "4 colors", "16 colors", "256 colors", "4x4 compressed", "A5I3", "direct color"}

func listTextures(data []byte, binding map[string]string) []TexInfo {
	t0 := bytes.Index(data, []byte("TEX0"))
	if t0 < 0 {
		return nil
	}
	tb := data[t0:]
	texDict := int(le.Uint16(tb[0x0E:]))
	palDictO := int(le.Uint32(tb[0x34:]))
	palData := int(le.Uint32(tb[0x38:]))
	palSize := int(le.Uint32(tb[0x30:])) << 3
	type pe struct {
		name string
		off  int
	}
	var pals []pe
	for _, e := range readDict(tb, palDictO) {
		pals = append(pals, pe{e.name, int(le.Uint16(e.data)) << 3})
	}
	sorted := append([]pe(nil), pals...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].off < sorted[j].off })
	palLen := map[string]int{}
	palOff := map[string]int{}
	for i, p := range sorted {
		end := palSize
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j].off > p.off {
				end = sorted[j].off
				break
			}
		}
		palLen[p.name] = (end - p.off) / 2
		palOff[p.name] = p.off
	}
	var out []TexInfo
	for _, e := range readDict(tb, texDict) {
		param := le.Uint32(e.data)
		ti := TexInfo{Name: e.name, W: 8 << (param >> 20 & 7), H: 8 << (param >> 23 & 7), Format: int(param >> 26 & 7), tex0: t0, param: param}
		pn := binding[e.name]
		if pn == "" {
			for _, c := range []string{e.name + "_pl", e.name} {
				if _, ok := palOff[c]; ok {
					pn = c
					break
				}
			}
		}
		if pn == "" && len(pals) == 1 {
			pn = pals[0].name
		}
		ti.Palette = pn
		if pn != "" {
			ti.palOff = palData + palOff[pn]
			ti.palLen = palLen[pn]
		}
		switch ti.Format {
		case 1:
			ti.Colors = 32
		case 2:
			ti.Colors = 4
		case 3:
			ti.Colors = 16
		case 4:
			ti.Colors = 256
		case 6:
			ti.Colors = 8
		}
		if ti.Colors > ti.palLen && ti.palLen > 0 {
			ti.Colors = ti.palLen
		}
		out = append(out, ti)
	}
	return out
}

func materialBinding(data []byte) map[string]string {
	out := map[string]string{}
	bmd := findBMD(data)
	if bmd == nil {
		return out
	}
	mdl := int(le.Uint32(bmd[0x10:]))
	if mdl+4 > len(bmd) || string(bmd[mdl:mdl+4]) != "MDL0" {
		return out
	}
	models := readDict(bmd, mdl+8)
	if len(models) == 0 {
		return out
	}
	M := mdl + int(le.Uint32(models[0].data))
	matB := M + int(le.Uint32(bmd[M+8:]))
	texOf := map[int]string{}
	palOf := map[int]string{}
	bind := func(dictOfs int, dst map[int]string) {
		for _, e := range readDict(bmd, matB+dictOfs) {
			lo := matB + int(le.Uint16(e.data))
			for k := 0; k < int(e.data[2]); k++ {
				dst[int(bmd[lo+k])] = e.name
			}
		}
	}
	bind(int(le.Uint16(bmd[matB:])), texOf)
	bind(int(le.Uint16(bmd[matB+2:])), palOf)
	for m, t := range texOf {
		if p, ok := palOf[m]; ok {
			out[t] = p
		}
	}
	return out
}

func texturePNG(data []byte, ti TexInfo) []byte {
	tb := data[ti.tex0:]
	texs, pals := decodeTEX0(tb)
	f := texs[ti.Name]
	if f == nil {
		return nil
	}
	img := f(pals[ti.Palette])
	out := image.NewNRGBA(image.Rect(0, 0, img.w, img.h))
	for i, c := range img.pix {
		out.Pix[i*4], out.Pix[i*4+1], out.Pix[i*4+2], out.Pix[i*4+3] = c.R, c.G, c.B, c.A
	}
	var b bytes.Buffer
	png.Encode(&b, out)
	return b.Bytes()
}

func to15(c color.NRGBA) uint16 {
	return uint16(c.R>>3) | uint16(c.G>>3)<<5 | uint16(c.B>>3)<<10
}

func quantize(px []color.NRGBA, k int) ([]color.NRGBA, []int) {
	type box struct{ idx []int }
	var opaque []int
	for i, c := range px {
		if c.A >= 128 {
			opaque = append(opaque, i)
		}
	}
	if k < 1 {
		k = 1
	}
	boxes := []box{{opaque}}
	chan_ := func(c color.NRGBA, ch int) int {
		switch ch {
		case 0:
			return int(c.R)
		case 1:
			return int(c.G)
		}
		return int(c.B)
	}
	for len(boxes) < k {
		bi, bch, brange := -1, 0, -1
		for i, b := range boxes {
			if len(b.idx) < 2 {
				continue
			}
			for ch := 0; ch < 3; ch++ {
				lo, hi := 255, 0
				for _, p := range b.idx {
					v := chan_(px[p], ch)
					if v < lo {
						lo = v
					}
					if v > hi {
						hi = v
					}
				}
				if hi-lo > brange {
					bi, bch, brange = i, ch, hi-lo
				}
			}
		}
		if bi < 0 || brange <= 0 {
			break
		}
		b := boxes[bi]
		sort.Slice(b.idx, func(x, y int) bool { return chan_(px[b.idx[x]], bch) < chan_(px[b.idx[y]], bch) })
		m := len(b.idx) / 2
		boxes[bi] = box{b.idx[:m]}
		boxes = append(boxes, box{b.idx[m:]})
	}
	pal := make([]color.NRGBA, 0, k)
	for _, b := range boxes {
		if len(b.idx) == 0 {
			continue
		}
		var r, g, bl int
		for _, p := range b.idx {
			r += int(px[p].R)
			g += int(px[p].G)
			bl += int(px[p].B)
		}
		n := len(b.idx)
		pal = append(pal, color.NRGBA{uint8(r / n), uint8(g / n), uint8(bl / n), 255})
	}
	if len(pal) == 0 {
		pal = append(pal, color.NRGBA{0, 0, 0, 255})
	}
	idx := make([]int, len(px))
	for i, c := range px {
		best, bd := 0, math.MaxInt32
		for j, p := range pal {
			dr, dg, db := int(c.R)-int(p.R), int(c.G)-int(p.G), int(c.B)-int(p.B)
			d := dr*dr + dg*dg + db*db
			if d < bd {
				best, bd = j, d
			}
		}
		idx[i] = best
	}
	return pal, idx
}

func importTexturePNG(data []byte, ti TexInfo, pngData []byte) error {
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		return errors.New("could not read the PNG")
	}
	b := img.Bounds()
	if b.Dx() != ti.W || b.Dy() != ti.H {
		return fmt.Errorf("the PNG must be %dx%d (same size as the original texture)", ti.W, ti.H)
	}
	px := make([]color.NRGBA, ti.W*ti.H)
	for y := 0; y < ti.H; y++ {
		for x := 0; x < ti.W; x++ {
			px[y*ti.W+x] = color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
		}
	}
	tb := data[ti.tex0:]
	texData := int(le.Uint32(tb[0x14:]))
	off := ti.tex0 + texData + int(ti.param&0xFFFF)<<3
	c0 := ti.param>>29&1 != 0
	n := ti.W * ti.H
	switch ti.Format {
	case 7:
		for i, c := range px {
			v := to15(c)
			if c.A >= 128 {
				v |= 0x8000
			}
			le.PutUint16(data[off+i*2:], v)
		}
		return nil
	case 2, 3, 4, 1, 6:
	default:
		return errors.New("this texture uses 4x4 compression, which can't be imported yet")
	}
	if ti.Palette == "" || ti.palLen == 0 {
		return errors.New("no palette found for this texture")
	}
	k := ti.Colors
	reserve := 0
	if c0 && (ti.Format == 2 || ti.Format == 3 || ti.Format == 4) {
		reserve = 1
	}
	pal, idx := quantize(px, k-reserve)
	pofs := ti.tex0 + 0
	_ = pofs
	po := ti.palOff + ti.tex0
	for i := 0; i < k && i < ti.palLen; i++ {
		var v uint16
		if i >= reserve && i-reserve < len(pal) {
			v = to15(pal[i-reserve])
		}
		le.PutUint16(data[po+i*2:], v)
	}
	switch ti.Format {
	case 2:
		for i := 0; i < n/4; i++ {
			data[off+i] = 0
		}
		for i := 0; i < n; i++ {
			v := idx[i] + reserve
			if reserve == 1 && px[i].A < 128 {
				v = 0
			}
			data[off+i/4] |= byte(v&3) << uint(i%4*2)
		}
	case 3:
		for i := 0; i < n/2; i++ {
			data[off+i] = 0
		}
		for i := 0; i < n; i++ {
			v := idx[i] + reserve
			if reserve == 1 && px[i].A < 128 {
				v = 0
			}
			data[off+i/2] |= byte(v&15) << uint(i%2*4)
		}
	case 4:
		for i := 0; i < n; i++ {
			v := idx[i] + reserve
			if reserve == 1 && px[i].A < 128 {
				v = 0
			}
			data[off+i] = byte(v)
		}
	case 1:
		for i := 0; i < n; i++ {
			a := int(px[i].A) * 7 / 255
			data[off+i] = byte(idx[i]&31) | byte(a)<<5
		}
	case 6:
		for i := 0; i < n; i++ {
			a := int(px[i].A) * 31 / 255
			data[off+i] = byte(idx[i]&7) | byte(a)<<3
		}
	}
	return nil
}

func objZip(tris []tri, name string) []byte {
	var zb bytes.Buffer
	zw := zip.NewWriter(&zb)
	mats := map[*material]int{}
	var order []*material
	for _, t := range tris {
		if _, ok := mats[t.mat]; !ok {
			mats[t.mat] = len(order)
			order = append(order, t.mat)
		}
	}
	var mtl bytes.Buffer
	for i, m := range order {
		fmt.Fprintf(&mtl, "newmtl mat%d\nKd 1 1 1\n", i)
		if m != nil && m.tex != nil {
			img := image.NewNRGBA(image.Rect(0, 0, m.tex.w, m.tex.h))
			for j, c := range m.tex.pix {
				img.Pix[j*4], img.Pix[j*4+1], img.Pix[j*4+2], img.Pix[j*4+3] = c.R, c.G, c.B, c.A
			}
			fn := fmt.Sprintf("tex%d_%s.png", i, strings.ReplaceAll(m.texName, "/", "_"))
			w, _ := zw.Create(fn)
			png.Encode(w, img)
			fmt.Fprintf(&mtl, "map_Kd %s\n", fn)
		} else if m != nil {
			fmt.Fprintf(&mtl, "Kd %.3f %.3f %.3f\n", float64(m.diffuse.R)/255, float64(m.diffuse.G)/255, float64(m.diffuse.B)/255)
		}
		mtl.WriteString("\n")
	}
	w, _ := zw.Create(name + ".mtl")
	w.Write(mtl.Bytes())
	var ob bytes.Buffer
	fmt.Fprintf(&ob, "mtllib %s.mtl\n", name)
	byMat := map[int][]tri{}
	for _, t := range tris {
		byMat[mats[t.mat]] = append(byMat[mats[t.mat]], t)
	}
	vi := 1
	for i, m := range order {
		fmt.Fprintf(&ob, "usemtl mat%d\n", i)
		for _, t := range byMat[i] {
			for _, v := range t.v {
				fmt.Fprintf(&ob, "v %.5f %.5f %.5f\n", v.x, v.y, v.z)
				u, vv := 0.0, 0.0
				if m != nil && m.tex != nil {
					u = v.s * m.scaleS / float64(m.tex.w)
					vv = 1 - v.t*m.scaleT/float64(m.tex.h)
				}
				fmt.Fprintf(&ob, "vt %.5f %.5f\n", u, vv)
			}
			fmt.Fprintf(&ob, "f %d/%d %d/%d %d/%d\n", vi, vi, vi+1, vi+1, vi+2, vi+2)
			vi += 3
		}
	}
	w, _ = zw.Create(name + ".obj")
	w.Write(ob.Bytes())
	zw.Close()
	return zb.Bytes()
}

func replaceBMD(data []byte, nsbmd []byte) ([]byte, error) {
	nb := findBMD(nsbmd)
	if nb == nil {
		return nil, errors.New("that file is not an NSBMD model")
	}
	nb = nb[:int(le.Uint32(nb[8:]))]
	i := bytes.Index(data, []byte("BMD0"))
	if i < 0 {
		return nil, errors.New("no model in target")
	}
	oldSize := int(le.Uint32(data[i+8:]))
	delta := len(nb) - oldSize
	out := append([]byte(nil), data[:i]...)
	if i >= 8 {
		cnt := int(le.Uint32(out))
		if cnt > 0 && cnt < 16 && 4+cnt*4 <= i {
			for k := 0; k < cnt; k++ {
				e := le.Uint32(out[4+k*4:])
				o := int(e & 0xFFFFFF)
				if o > i {
					le.PutUint32(out[4+k*4:], e&0xFF000000|uint32(o+delta)&0xFFFFFF)
				}
			}
		}
	}
	out = append(out, nb...)
	out = append(out, data[i+oldSize:]...)
	return out, nil
}
