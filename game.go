package main

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf16"
)

const (
	enemyOvl      = 340
	enemyOff      = 0x67ac
	enemyFirst    = 11
	enemyCount    = 221
	enemySize     = 88
	groupOff      = 0x386c
	groupCount    = 503
	groupSize     = 24
	encOff        = 0xba180
	encCount      = 146
	encSize       = 28
	areaListStart = 0xb9d38
)

type Enemy struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Level     int       `json:"level"`
	LvFlag    int       `json:"lvflag"`
	HP        int       `json:"hp"`
	PP        int       `json:"pp"`
	Atk       int       `json:"atk"`
	Def       int       `json:"def"`
	Agi       int       `json:"agi"`
	Luck      int       `json:"luck"`
	Turns     int       `json:"turns"`
	HPRegen   int       `json:"hpregen"`
	PPRegen   int       `json:"ppregen"`
	Element   int       `json:"element"`
	ELv       [4]int    `json:"elv"`
	Pow       [4]int    `json:"pow"`
	Res       [4]int    `json:"res"`
	Attacks   [8]int    `json:"attacks"`
	AI        [4]int    `json:"ai"`
	Coins     int       `json:"coins"`
	Item      int       `json:"item"`
	Rate      int       `json:"rate"`
	Exp       int       `json:"exp"`
}

type Slot struct {
	Enemy int `json:"enemy"`
	Min   int `json:"min"`
	Max   int `json:"max"`
}

type Group struct {
	ID    int     `json:"id"`
	Kind  int     `json:"kind"`
	Slots [5]Slot `json:"slots"`
}

type EncTable struct {
	ID      int    `json:"id"`
	Rate    int    `json:"rate"`
	Area    int    `json:"area"`
	Groups  [8]int `json:"groups"`
	Weights [8]int `json:"weights"`
}

type Area struct {
	Code int   `json:"code"`
	Maps []int `json:"maps"`
}

type Game struct {
	rom       *ROM
	ovEnemy   []byte
	ovMain    []byte
	ovNar     []byte
	arm9      []byte
	arm9Params int
	arm9Dirty bool
	narDirty  bool
	Enemies   []Enemy    `json:"enemies"`
	Groups    []Group    `json:"groups"`
	Tables    []EncTable `json:"tables"`
	Areas     []Area     `json:"areas"`
	Abilities []string   `json:"abilities"`
	AbilDesc  []string   `json:"abilityDesc"`
	Items     []string   `json:"items"`
	Scenes    []string   `json:"scenes"`
}

func msgStrings(raw []byte) ([]string, error) {
	t, err := parseMsg(raw)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range t.texts() {
		if p == nil {
			out = append(out, "")
			continue
		}
		out = append(out, cleanText(decodeTokens(*p)))
	}
	return out, nil
}

func decodeTokens(s string) string {
	u := encodeText(s)
	return string(utf16.Decode(u))
}

func cleanText(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 0xF000 && r <= 0xF1FF {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func (r *ROM) overlay(id int) ([]byte, error) {
	fid, ok := r.OvlFid[id]
	if !ok {
		return nil, fmt.Errorf("overlay %d missing", id)
	}
	return lz40Decode(r.File(fid))
}

func LoadGame(r *ROM) (*Game, error) {
	if r.Code != "BO5E" {
		return nil, fmt.Errorf("this ROM is %q, DawnLab needs Golden Sun Dark Dawn USA (BO5E)", r.Code)
	}
	g := &Game{rom: r}
	var err error
	if g.ovEnemy, err = r.overlay(enemyOvl); err != nil {
		return nil, err
	}
	if g.ovMain, err = r.overlay(0); err != nil {
		return nil, err
	}
	if le.Uint32(g.ovEnemy[enemyOff:]) != enemyFirst || le.Uint32(g.ovEnemy[enemyOff+enemySize:]) != enemyFirst+1 {
		return nil, errors.New("enemy table not where expected")
	}
	battle, err := msgStrings(r.File(r.ByName["data/msg/msg_battle.dat1"]))
	if err != nil {
		return nil, err
	}
	kernel, err := msgStrings(r.File(r.ByName["data/msg/msg_kernel.dat1"]))
	if err != nil {
		return nil, err
	}
	if fid, ok := r.ByName["data/msg/msg_scenename.dat1"]; ok {
		g.Scenes, _ = msgStrings(r.File(fid))
	}
	for i := 0; i <= 617; i++ {
		g.Abilities = append(g.Abilities, at(kernel, 1015+i))
		g.AbilDesc = append(g.AbilDesc, at(kernel, 1634+i))
	}
	g.Abilities[0] = "(none)"
	for i := 0; i < 278; i++ {
		g.Items = append(g.Items, at(kernel, 181+i))
	}
	g.Items[0] = "(none)"
	e := g.ovEnemy
	for i := 0; i < enemyCount; i++ {
		o := enemyOff + i*enemySize
		x := Enemy{ID: int(le.Uint32(e[o:]))}
		x.Name = at(battle, 366+x.ID-enemyFirst)
		if x.ID == enemyFirst {
			x.Name = "(empty)"
		}
		x.Level = int(e[o+4])
		x.LvFlag = int(e[o+5])
		x.HP = int(le.Uint16(e[o+6:]))
		x.PP = int(le.Uint16(e[o+8:]))
		x.Atk = int(le.Uint16(e[o+10:]))
		x.Def = int(le.Uint16(e[o+12:]))
		x.Agi = int(le.Uint16(e[o+14:]))
		x.Luck = int(e[o+16])
		x.Turns = int(e[o+17])
		x.HPRegen = int(e[o+18])
		x.PPRegen = int(e[o+19])
		x.Element = int(e[o+0x20])
		for k := 0; k < 4; k++ {
			x.ELv[k] = int(e[o+0x21+k])
			x.Pow[k] = int(le.Uint16(e[o+0x26+k*4:]))
			x.Res[k] = int(le.Uint16(e[o+0x28+k*4:]))
			x.AI[k] = int(e[o+0x36+k])
		}
		for k := 0; k < 8; k++ {
			x.Attacks[k] = int(le.Uint16(e[o+0x3a+k*2:]))
		}
		x.Coins = int(le.Uint16(e[o+0x4e:]))
		x.Item = int(le.Uint16(e[o+0x50:]))
		x.Rate = int(le.Uint16(e[o+0x52:]))
		x.Exp = int(le.Uint32(e[o+0x54:]))
		g.Enemies = append(g.Enemies, x)
	}
	for i := 0; i < groupCount; i++ {
		o := groupOff + i*groupSize
		gr := Group{ID: i, Kind: int(le.Uint32(e[o:]))}
		for k := 0; k < 5; k++ {
			p := o + 4 + k*4
			gr.Slots[k] = Slot{int(le.Uint16(e[p:])), int(e[p+2]), int(e[p+3])}
		}
		g.Groups = append(g.Groups, gr)
	}
	m := g.ovMain
	for i := 0; i < encCount; i++ {
		o := encOff + i*encSize
		t := EncTable{ID: i, Rate: int(le.Uint16(m[o:])), Area: int(le.Uint16(m[o+2:]))}
		for k := 0; k < 8; k++ {
			t.Groups[k] = int(le.Uint16(m[o+4+k*2:]))
			t.Weights[k] = int(m[o+20+k])
		}
		g.Tables = append(g.Tables, t)
	}
	var cur *Area
	for p := areaListStart; p < encOff; p += 4 {
		v := le.Uint32(m[p:])
		if v&0x80000000 != 0 {
			g.Areas = append(g.Areas, Area{Code: int(v & 0x7fffffff)})
			cur = &g.Areas[len(g.Areas)-1]
		} else if cur != nil {
			cur.Maps = append(cur.Maps, int(v))
		}
	}
	return g, nil
}

func at(s []string, i int) string {
	if i >= 0 && i < len(s) {
		return s[i]
	}
	return ""
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (g *Game) Apply(enemies []Enemy, groups []Group, tables []EncTable) {
	e := g.ovEnemy
	for _, x := range enemies {
		i := x.ID - enemyFirst
		if i < 0 || i >= enemyCount {
			continue
		}
		o := enemyOff + i*enemySize
		e[o+4] = byte(clamp(x.Level, 0, 255))
		e[o+5] = byte(clamp(x.LvFlag, 0, 255))
		le.PutUint16(e[o+6:], uint16(clamp(x.HP, 0, 65535)))
		le.PutUint16(e[o+8:], uint16(clamp(x.PP, 0, 65535)))
		le.PutUint16(e[o+10:], uint16(clamp(x.Atk, 0, 65535)))
		le.PutUint16(e[o+12:], uint16(clamp(x.Def, 0, 65535)))
		le.PutUint16(e[o+14:], uint16(clamp(x.Agi, 0, 65535)))
		e[o+16] = byte(clamp(x.Luck, 0, 255))
		e[o+17] = byte(clamp(x.Turns, 1, 255))
		e[o+18] = byte(clamp(x.HPRegen, 0, 255))
		e[o+19] = byte(clamp(x.PPRegen, 0, 255))
		e[o+0x20] = byte(clamp(x.Element, 0, 4))
		for k := 0; k < 4; k++ {
			e[o+0x21+k] = byte(clamp(x.ELv[k], 0, 255))
			le.PutUint16(e[o+0x26+k*4:], uint16(clamp(x.Pow[k], 0, 65535)))
			le.PutUint16(e[o+0x28+k*4:], uint16(clamp(x.Res[k], 0, 65535)))
			e[o+0x36+k] = byte(clamp(x.AI[k], 0, 255))
		}
		for k := 0; k < 8; k++ {
			le.PutUint16(e[o+0x3a+k*2:], uint16(clamp(x.Attacks[k], 0, 617)))
		}
		le.PutUint16(e[o+0x4e:], uint16(clamp(x.Coins, 0, 65535)))
		le.PutUint16(e[o+0x50:], uint16(clamp(x.Item, 0, 277)))
		le.PutUint16(e[o+0x52:], uint16(clamp(x.Rate, 0, 255)))
		le.PutUint32(e[o+0x54:], uint32(clamp(x.Exp, 0, 9999999)))
	}
	for _, gr := range groups {
		if gr.ID < 0 || gr.ID >= groupCount {
			continue
		}
		o := groupOff + gr.ID*groupSize
		le.PutUint32(e[o:], uint32(clamp(gr.Kind, 0, 255)))
		for k := 0; k < 5; k++ {
			p := o + 4 + k*4
			s := gr.Slots[k]
			en := clamp(s.Enemy, enemyFirst, enemyFirst+enemyCount-1)
			le.PutUint16(e[p:], uint16(en))
			mn := clamp(s.Min, 0, 9)
			mx := clamp(s.Max, mn, 9)
			e[p+2] = byte(mn)
			e[p+3] = byte(mx)
		}
	}
	m := g.ovMain
	for _, t := range tables {
		if t.ID < 0 || t.ID >= encCount {
			continue
		}
		o := encOff + t.ID*encSize
		le.PutUint16(m[o:], uint16(clamp(t.Rate, 0, 255)))
		le.PutUint16(m[o+2:], uint16(clamp(t.Area, 0, 999)))
		for k := 0; k < 8; k++ {
			le.PutUint16(m[o+4+k*2:], uint16(clamp(t.Groups[k], 0, groupCount-1)))
			m[o+20+k] = byte(clamp(t.Weights[k], 0, 255))
		}
	}
	if len(enemies) > 0 {
		g.Enemies = enemies
	}
	if len(groups) > 0 {
		g.Groups = groups
	}
	if len(tables) > 0 {
		g.Tables = tables
	}
}

func (g *Game) Save(path string) error {
	r := g.rom
	r.SetFile(r.OvlFid[enemyOvl], lz40Encode(g.ovEnemy))
	r.SetFile(r.OvlFid[0], lz40Encode(g.ovMain))
	if g.narDirty && g.ovNar != nil {
		r.SetFile(r.OvlFid[narOvl], lz40Encode(g.ovNar))
	}
	g.writeArm9()
	out := r.Build()
	return writeFileAtomic(path, out)
}
