package main

import (
	"bytes"
	"encoding/hex"
	"errors"
)

var ffOrig, _ = hex.DecodeString("0d0300eb040450e10600003a0a0300eb040440e02004a0e1010080e2020050e30200a0a3004084e0")
var ffPatch, _ = hex.DecodeString("b420d6e1080015e30950c5130100021201002012005085110000a0e10000a0e10000a0e10000a0e1")

func (r *ROM) arm9Off() int {
	return int(le.Uint32(r.Data[0x20:]))
}

type SkipState struct {
	FastText     bool `json:"fastText"`
	FastTextOK   bool `json:"fastTextOk"`
	SkipIntro    bool `json:"skipIntro"`
	SkipIntroOK  bool `json:"skipIntroOk"`
}

func (g *Game) Skips() SkipState {
	r := g.rom
	off := r.arm9Off() + 0x1178
	b := r.RawAt(off, len(ffOrig))
	st := SkipState{}
	switch {
	case bytes.Equal(b, ffOrig):
		st.FastTextOK = true
	case bytes.Equal(b, ffPatch):
		st.FastTextOK, st.FastText = true, true
	}
	st.SkipIntroOK, st.SkipIntro = g.introState()
	return st
}

func (g *Game) SetFastText(on bool) error {
	st := g.Skips()
	if !st.FastTextOK {
		return errors.New("the button code in this ROM is not the one DawnLab knows")
	}
	off := g.rom.arm9Off() + 0x1178
	p := ffOrig
	if on {
		p = ffPatch
	}
	g.rom.SetRaw(off, p)
	if g.loadArm9() == nil {
		copy(g.arm9[0x1178:], p)
	}
	return nil
}

func (g *Game) introState() (bool, bool) {
	d := g.narration()
	if d == nil || len(d) < narOff+len(narOrig) {
		return false, false
	}
	cur := d[narOff : narOff+len(narOrig)]
	if bytes.Equal(cur, narOrig) {
		return true, false
	}
	if bytes.Equal(cur, narPatch) {
		return true, true
	}
	return false, false
}

const narOvl = 345
const narOff = 0x2180138 - 0x2170ac0

var narOrig, _ = hex.DecodeString("1c1094e5013081e2a32fa0e1831f62e01c3084e5e11f92e0d000001a")
var narPatch, _ = hex.DecodeString("0113a0e3301191e5080011e30010a0032c1084053010840534108405")

func (g *Game) narration() []byte {
	if g.ovNar == nil {
		d, err := g.rom.overlay(narOvl)
		if err != nil {
			return nil
		}
		g.ovNar = d
	}
	return g.ovNar
}

func (g *Game) SetSkipIntro(on bool) error {
	d := g.narration()
	if d == nil || len(d) < narOff+len(narOrig) {
		return errors.New("intro code not found")
	}
	cur := d[narOff : narOff+len(narOrig)]
	if !bytes.Equal(cur, narOrig) && !bytes.Equal(cur, narPatch) {
		return errors.New("the intro code in this ROM is not the one DawnLab knows")
	}
	if on {
		copy(cur, narPatch)
	} else {
		copy(cur, narOrig)
	}
	g.narDirty = true
	return nil
}
