package main

import (
	"errors"
)

type InstRec struct {
	Kind  int     `json:"kind"`
	Index int32   `json:"index"`
	Flag  uint32  `json:"flag"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	Z     float64 `json:"z"`
	SX    float64 `json:"sx"`
	SY    float64 `json:"sy"`
	SZ    float64 `json:"sz"`
	RotY  float64 `json:"roty"`
	Raw   []byte  `json:"-"`
}

type InstKind struct {
	Type   uint32 `json:"type"`
	Name   string `json:"name"`
	Gap    []byte `json:"-"`
}

type InstFile struct {
	Header []byte     `json:"-"`
	Kinds  []InstKind `json:"kinds"`
	Recs   []InstRec  `json:"recs"`
}

func validKindAt(d []byte, p int) bool {
	if p+12 > len(d) {
		return false
	}
	c := le.Uint32(d[p+4:])
	ln := int(le.Uint32(d[p+8:]))
	if c > 512 || ln < 1 || ln > 40 || p+12+ln > len(d) {
		return false
	}
	for _, ch := range d[p+12 : p+12+ln] {
		if !(ch == '_' || ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z') {
			return false
		}
	}
	return p+12+ln+int(c)*0x4c <= len(d)
}

func ParseInst(d []byte) (*InstFile, error) {
	if len(d) < 9 {
		return nil, errors.New("short")
	}
	f := &InstFile{Header: append([]byte(nil), d[:5]...)}
	nk := int(le.Uint32(d[5:]))
	if nk > 200 {
		return nil, errors.New("bad kinds")
	}
	p := 9
	for k := 0; k < nk; k++ {
		if !validKindAt(d, p) {
			return nil, errors.New("bad kind header")
		}
		t, c, ln := le.Uint32(d[p:]), int(le.Uint32(d[p+4:])), int(le.Uint32(d[p+8:]))
		p += 12
		kd := InstKind{Type: t, Name: string(d[p : p+ln])}
		p += ln
		for i := 0; i < c; i++ {
			r := d[p : p+0x4c]
			rec := InstRec{Kind: k, Index: int32(le.Uint32(r)), Flag: le.Uint32(r[4:]),
				X: fx32(r, 8), Y: fx32(r, 12), Z: fx32(r, 16), SX: fx32(r, 20), SY: fx32(r, 24), SZ: fx32(r, 28), RotY: float64(int32(le.Uint32(r[32:]))) * 360 / 65536,
				Raw: append([]byte(nil), r...)}
			f.Recs = append(f.Recs, rec)
			p += 0x4c
		}
		end := len(d)
		if k < nk-1 {
			end = -1
			for g := 0; g <= 32 && p+g < len(d); g++ {
				if validKindAt(d, p+g) {
					end = p + g
					break
				}
			}
			if end < 0 {
				return nil, errors.New("next kind not found")
			}
		}
		kd.Gap = append([]byte(nil), d[p:end]...)
		p = end
		f.Kinds = append(f.Kinds, kd)
	}
	return f, nil
}

func putfx(b []byte, o int, v float64) {
	le.PutUint32(b[o:], uint32(int32(v*4096)))
}

func (f *InstFile) Build() []byte {
	out := append([]byte(nil), f.Header...)
	out = append(out, 0, 0, 0, 0)
	le.PutUint32(out[5:], uint32(len(f.Kinds)))
	for k, kd := range f.Kinds {
		var recs []InstRec
		for _, r := range f.Recs {
			if r.Kind == k {
				recs = append(recs, r)
			}
		}
		h := make([]byte, 12)
		le.PutUint32(h, kd.Type)
		le.PutUint32(h[4:], uint32(len(recs)))
		le.PutUint32(h[8:], uint32(len(kd.Name)))
		out = append(out, h...)
		out = append(out, kd.Name...)
		for _, r := range recs {
			b := make([]byte, 0x4c)
			copy(b, r.Raw)
			le.PutUint32(b, uint32(r.Index))
			le.PutUint32(b[4:], r.Flag)
			putfx(b, 8, r.X)
			putfx(b, 12, r.Y)
			putfx(b, 16, r.Z)
			putfx(b, 20, r.SX)
			putfx(b, 24, r.SY)
			putfx(b, 28, r.SZ)
			le.PutUint32(b[32:], uint32(int32(r.RotY*65536/360+0.5*sign(r.RotY))))
			out = append(out, b...)
		}
		out = append(out, kd.Gap...)
	}
	return out
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}
