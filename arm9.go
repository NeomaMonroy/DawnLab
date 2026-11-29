package main

import (
	"bytes"
	"errors"
)

const (
	itemTable  = 0x64a4c
	itemCount  = 278
	itemSize   = 28
	abilTable  = 0x62d54
	abilCount  = 618
	abilSize   = 12
	modMarker  = 0xDEC00621
)

func blzDecode(raw []byte) ([]byte, error) {
	if len(raw) < 8 {
		return nil, errors.New("short")
	}
	end := len(raw)
	encInfo := le.Uint32(raw[end-8:])
	inc := int(le.Uint32(raw[end-4:]))
	encLen := int(encInfo & 0xFFFFFF)
	hdrLen := int(encInfo >> 24)
	if encLen > end || hdrLen > encLen {
		return nil, errors.New("bad blz footer")
	}
	out := make([]byte, end+inc)
	copy(out, raw[:end])
	src := end - hdrLen
	dst := len(out)
	stop := end - encLen
	for src > stop {
		src--
		flags := raw[src]
		for b := 0; b < 8 && src > stop; b++ {
			if flags&0x80 == 0 {
				src--
				dst--
				out[dst] = raw[src]
			} else {
				src -= 2
				v := int(raw[src+1])<<8 | int(raw[src])
				ln := v>>12 + 3
				disp := v&0xFFF + 3
				for i := 0; i < ln; i++ {
					dst--
					if dst+disp >= len(out) {
						return nil, errors.New("blz bad ref")
					}
					out[dst] = out[dst+disp]
				}
			}
			flags <<= 1
		}
	}
	return out, nil
}

func (r *ROM) arm9Params() (raw []byte, paramsOff int, err error) {
	off := int(le.Uint32(r.Data[0x20:]))
	size := int(le.Uint32(r.Data[0x2C:]))
	raw = r.Data[off : off+size]
	var m [4]byte
	le.PutUint32(m[:], modMarker)
	i := bytes.Index(raw, m[:])
	if i < 0x1c {
		return raw, -1, errors.New("arm9 module params not found")
	}
	return raw, i - 0x1c, nil
}

func (g *Game) loadArm9() error {
	if g.arm9 != nil {
		return nil
	}
	raw, po, err := g.rom.arm9Params()
	if err != nil {
		return err
	}
	ramBase := le.Uint32(g.rom.Data[0x28:])
	cend := le.Uint32(raw[po+0x14:])
	if cend == 0 {
		g.arm9 = append([]byte(nil), raw...)
	} else {
		dec, err := blzDecode(raw[:cend-ramBase])
		if err != nil {
			return err
		}
		g.arm9 = dec
	}
	g.arm9Params = po
	if raw2 := g.rom.RawAt(int(le.Uint32(g.rom.Data[0x20:]))+0x1178, len(ffOrig)); bytes.Equal(raw2, ffPatch) {
		copy(g.arm9[0x1178:], ffPatch)
	}
	return nil
}

type Item struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Price   int    `json:"price"`
	Icon    int    `json:"icon"`
	Kind    int    `json:"kind"`
	Flags   int    `json:"flags"`
	Equip   int    `json:"equip"`
	Attack  int    `json:"attack"`
	Defense int    `json:"defense"`
	UseFlag int    `json:"useflag"`
	UseAbil int    `json:"useabil"`
	Element int    `json:"element"`
	Class   int    `json:"class"`
	Rank    int    `json:"rank"`
	Extra   [8]int `json:"extra"`
}

type Ability struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Target  int    `json:"target"`
	Type    int    `json:"type"`
	Element int    `json:"element"`
	Effect  int    `json:"effect"`
	Anim    int    `json:"anim"`
	Unk6    int    `json:"unk6"`
	Class   int    `json:"class"`
	Range   int    `json:"range"`
	PP      int    `json:"pp"`
	Power   int    `json:"power"`
}

func (g *Game) ItemList() ([]Item, error) {
	if err := g.loadArm9(); err != nil {
		return nil, err
	}
	var out []Item
	for i := 0; i < itemCount; i++ {
		b := g.arm9[itemTable+i*itemSize:]
		it := Item{ID: int(le.Uint16(b)), Price: int(le.Uint16(b[2:])), Icon: int(le.Uint16(b[4:])), Kind: int(b[6]), Flags: int(b[7]),
			Equip: int(le.Uint16(b[8:])), Attack: int(le.Uint16(b[10:])), Defense: int(b[12]), UseFlag: int(b[13]), UseAbil: int(le.Uint16(b[14:])),
			Element: int(b[16]), Class: int(b[17]), Rank: int(b[18])}
		for k := 0; k < 8; k++ {
			it.Extra[k] = int(b[19+k])
		}
		if i < len(g.Items) {
			it.Name = g.Items[i]
		}
		out = append(out, it)
	}
	return out, nil
}

func (g *Game) SetItems(items []Item) {
	for _, it := range items {
		if it.ID < 0 || it.ID >= itemCount {
			continue
		}
		b := g.arm9[itemTable+it.ID*itemSize:]
		le.PutUint16(b[2:], uint16(clamp(it.Price, 0, 65535)))
		le.PutUint16(b[4:], uint16(clamp(it.Icon, 0, 65535)))
		b[6] = byte(clamp(it.Kind, 0, 255))
		b[7] = byte(clamp(it.Flags, 0, 255))
		le.PutUint16(b[8:], uint16(clamp(it.Equip, 0, 65535)))
		le.PutUint16(b[10:], uint16(clamp(it.Attack, 0, 65535)))
		b[12] = byte(clamp(it.Defense, 0, 255))
		b[13] = byte(clamp(it.UseFlag, 0, 255))
		le.PutUint16(b[14:], uint16(clamp(it.UseAbil, 0, 65535)))
		b[16] = byte(clamp(it.Element, 0, 255))
		b[17] = byte(clamp(it.Class, 0, 255))
		b[18] = byte(clamp(it.Rank, 0, 255))
		for k := 0; k < 8; k++ {
			b[19+k] = byte(clamp(it.Extra[k], 0, 255))
		}
	}
	g.arm9Dirty = true
}

func (g *Game) Abilities2() ([]Ability, error) {
	if err := g.loadArm9(); err != nil {
		return nil, err
	}
	var out []Ability
	for i := 0; i < abilCount; i++ {
		b := g.arm9[abilTable+i*abilSize:]
		a := Ability{ID: i, Target: int(b[0]), Type: int(b[1]), Element: int(b[2]), Effect: int(b[3]), Anim: int(le.Uint16(b[4:])), Unk6: int(b[6]),
			Class: int(b[7]), Range: int(b[8]), PP: int(b[9]), Power: int(le.Uint16(b[10:]))}
		if i < len(g.Abilities) {
			a.Name = g.Abilities[i]
		}
		out = append(out, a)
	}
	return out, nil
}

func (g *Game) SetAbilities(ab []Ability) {
	for _, a := range ab {
		if a.ID < 0 || a.ID >= abilCount {
			continue
		}
		b := g.arm9[abilTable+a.ID*abilSize:]
		b[0] = byte(clamp(a.Target, 0, 255))
		b[1] = byte(clamp(a.Type, 0, 255))
		b[2] = byte(clamp(a.Element, 0, 255))
		b[3] = byte(clamp(a.Effect, 0, 255))
		le.PutUint16(b[4:], uint16(clamp(a.Anim, 0, 65535)))
		b[6] = byte(clamp(a.Unk6, 0, 255))
		b[7] = byte(clamp(a.Class, 0, 255))
		b[8] = byte(clamp(a.Range, 0, 255))
		b[9] = byte(clamp(a.PP, 0, 255))
		le.PutUint16(b[10:], uint16(clamp(a.Power, 0, 65535)))
	}
	g.arm9Dirty = true
}

func (g *Game) writeArm9() {
	if !g.arm9Dirty || g.arm9 == nil {
		return
	}
	d := append([]byte(nil), g.arm9...)
	le.PutUint32(d[g.arm9Params+0x14:], 0)
	g.rom.newArm9 = d
}
