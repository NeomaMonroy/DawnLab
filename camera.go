package main

import (
	"bytes"
	"encoding/hex"
	"errors"
	"math"
)

const camOff = 0x21422d8 - 0x210a1c0

var camOrig, _ = hex.DecodeString("4102a0e18020a0e1011082e2ec009fe58260a0e18120a0e1f67090e1041294e5f26090e1970102e0960101e041c6a0e14512a0e18170a0e14312a0e18150a0e1f511d4e5016087e2013085e287e0a0e18660a0e18570a0e18380a0e14236a0e118c08de51c308de520c08de5")
var camPatch, _ = hex.DecodeString("f8009fe5010951e30100002af30e51e3f31ea0832112a0e1012180e0f070d2e1f260d2e1041294e5120a51e3121aa0c3970102e0960101e041c6a0e12552a0e105e1a0e102608ee22332a0e10371a0e1028087e24236a0e1f511d4e518c08de51c308de520c08de50000a0e1")

type CamState struct {
	Supported bool    `json:"supported"`
	Enabled   bool    `json:"enabled"`
	Dist      float64 `json:"dist"`
	Tilt      float64 `json:"tilt"`
}

func armImm(v uint32) (uint32, bool) {
	for r := uint32(0); r < 16; r++ {
		imm := v<<(2*r) | v>>(32-2*r)
		if r == 0 {
			imm = v
		}
		if imm < 256 {
			return r<<8 | imm, true
		}
	}
	return 0, false
}

func armImmDown(v uint32) (uint32, uint32) {
	for x := v; x > 0; x-- {
		if e, ok := armImm(x); ok {
			return e, x
		}
	}
	return 0, 0
}

func decodeImm(w uint32) uint32 {
	r := (w >> 8 & 15) * 2
	imm := w & 0xFF
	if r == 0 {
		return imm
	}
	return imm>>r | imm<<(32-r)
}

func (g *Game) Camera() CamState {
	b := g.ovMain[camOff : camOff+len(camOrig)]
	if bytes.Equal(b, camOrig) {
		return CamState{Supported: true, Dist: 18, Tilt: 21.4}
	}
	if bytes.Equal(b[:12], camPatch[:12]) && bytes.Equal(b[20:40], camPatch[20:40]) {
		tilt := float64(decodeImm(le.Uint32(b[12:]))) * 360 / 65536
		dist := float64(decodeImm(le.Uint32(b[40:]))) / 4096
		return CamState{Supported: true, Enabled: true, Dist: math.Round(dist*100) / 100, Tilt: math.Round(tilt*10) / 10}
	}
	return CamState{}
}

func (g *Game) SetCamera(on bool, dist, tilt float64) (CamState, error) {
	if !g.Camera().Supported {
		return CamState{}, errors.New("camera code in this ROM is not the one DawnLab knows")
	}
	b := g.ovMain[camOff : camOff+len(camOrig)]
	if !on {
		copy(b, camOrig)
		return g.Camera(), nil
	}
	if dist < 4 {
		dist = 4
	}
	if dist > 120 {
		dist = 120
	}
	if tilt < 1 {
		tilt = 1
	}
	if tilt > 85 {
		tilt = 85
	}
	copy(b, camPatch)
	pe, _ := armImmDown(uint32(tilt * 65536 / 360))
	de, _ := armImmDown(uint32(dist * 4096))
	le.PutUint32(b[12:], 0xE3510000|pe)
	le.PutUint32(b[16:], 0x83A01000|pe)
	le.PutUint32(b[40:], 0xE3510000|de)
	le.PutUint32(b[44:], 0xC3A01000|de)
	return g.Camera(), nil
}
