package main

import (
	"os"
	"image"
	"image/color"
	"image/png"
	"bytes"
	"fmt"
	"strings"
)

func probeInst(path string) {
	r, _ := LoadROM(path)
	ok, bad, same := 0, 0, 0
	for name, fid := range r.ByName {
		if !strings.HasSuffix(name, ".inst") {
			continue
		}
		d := r.File(fid)
		if len(d) > 0 && d[0] == 0x40 {
			d, _ = lz40Decode(d)
		}
		f, err := ParseInst(d)
		if err != nil {
			bad++
			fmt.Println("bad", name, err, fmt.Sprintf("% x", d[:9]))
			continue
		}
		ok++
		if bytes.Equal(f.Build(), d) {
			same++
		}
	}
	fmt.Println("ok", ok, "bad", bad, "roundtrip", same)
}

func mapTest(path, folder string) {
	r, _ := LoadROM(path)
	b, bd, err := RenderMapTop(r, folder, 768)
	if err != nil { fmt.Println(err); return }
	img, _ := png.Decode(bytes.NewReader(b))
	m := image.NewNRGBA(img.Bounds())
	for y := 0; y < 768; y++ { for x := 0; x < 768; x++ { c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA); if c.A == 0 { c = color.NRGBA{30,30,40,255} }; m.Set(x, y, c) } }
	d := r.File(r.ByName["mapdata/flmap/"+folder+"/"+folder+".inst"])
	if d[0] == 0x40 { d, _ = lz40Decode(d) }
	f, _ := ParseInst(d)
	for _, rc := range f.Recs {
		px := int((rc.X - bd.MinX) * bd.Scale)
		py := int((bd.MinY - (-rc.Z)) * bd.Scale)
		for dy := -3; dy <= 3; dy++ { for dx := -3; dx <= 3; dx++ { m.Set(px+dx, py+dy, color.NRGBA{255, 0, 0, 255}) } }
		fmt.Println(f.Kinds[rc.Kind].Name, rc.X, rc.Y, rc.Z, rc.RotY, px, py)
	}
	var o bytes.Buffer
	png.Encode(&o, m)
	os.WriteFile("/tmp/map_"+folder+".png", o.Bytes(), 0644)
}

func kindNames(path string) {
	r, _ := LoadROM(path)
	c := map[string]int{}
	for name, fid := range r.ByName {
		if !strings.HasSuffix(name, ".inst") { continue }
		d := r.File(fid)
		if len(d) > 0 && d[0] == 0x40 { d, _ = lz40Decode(d) }
		f, err := ParseInst(d)
		if err != nil { continue }
		for _, k := range f.Kinds { c[fmt.Sprintf("%s/%d", k.Name, k.Type)]++ }
	}
	for k, v := range c { fmt.Println(v, k) }
}
