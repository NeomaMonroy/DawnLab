package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/rand"
	"sort"
)

type region struct {
	lo, hi    int
	typ       int
	swav      int
	swar      int
	note      int
	a, d, s, r int
	pan       int
}

type instrument struct {
	Type    int `json:"type"`
	regions []region
}

type wave struct {
	data      []float32
	rate      int
	loop      bool
	loopStart int
}

type bankData struct {
	insts []instrument
	wars  [4]int
	waves map[[2]int]*wave
}

func (s *SDAT) infoEntry(rec, id int) int {
	info := int(le.Uint32(s.d[0x18:]))
	ro := info + int(le.Uint32(s.d[info+8+rec*4:]))
	n := int(le.Uint32(s.d[ro:]))
	if id < 0 || id >= n {
		return -1
	}
	o := int(le.Uint32(s.d[ro+4+id*4:]))
	if o == 0 {
		return -1
	}
	return info + o
}

func readRegion(b []byte, p, typ int) region {
	if p+10 > len(b) {
		return region{typ: typ}
	}
	return region{typ: typ, swav: int(le.Uint16(b[p:])), swar: int(le.Uint16(b[p+2:])), note: int(b[p+4]), a: int(b[p+5]), d: int(b[p+6]), s: int(b[p+7]), r: int(b[p+8]), pan: int(b[p+9])}
}

func (s *SDAT) loadBank(id int) (*bankData, error) {
	p := s.infoEntry(2, id)
	if p < 0 {
		return nil, errors.New("no bank")
	}
	bd := &bankData{waves: map[[2]int]*wave{}}
	for k := 0; k < 4; k++ {
		bd.wars[k] = int(le.Uint16(s.d[p+4+k*2:]))
	}
	b := s.File(int(le.Uint16(s.d[p:])))
	if len(b) < 0x3C || string(b[0:4]) != "SBNK" {
		return nil, errors.New("bad bank")
	}
	n := int(le.Uint32(b[0x38:]))
	for i := 0; i < n; i++ {
		e := 0x3C + i*4
		if e+4 > len(b) {
			break
		}
		typ := int(b[e])
		off := int(le.Uint16(b[e+1:]))
		in := instrument{Type: typ}
		switch {
		case typ == 0:
		case typ < 16:
			r := readRegion(b, off, typ)
			r.lo, r.hi = 0, 127
			in.regions = append(in.regions, r)
		case typ == 16:
			lo, hi := int(b[off]), int(b[off+1])
			for k := lo; k <= hi; k++ {
				q := off + 2 + (k-lo)*12
				r := readRegion(b, q+2, int(le.Uint16(b[q:])))
				r.lo, r.hi = k, k
				in.regions = append(in.regions, r)
			}
		case typ == 17:
			prev := 0
			q := off + 8
			for k := 0; k < 8; k++ {
				up := int(b[off+k])
				if up == 0 {
					break
				}
				r := readRegion(b, q+2, int(le.Uint16(b[q:])))
				r.lo, r.hi = prev, up
				prev = up + 1
				in.regions = append(in.regions, r)
				q += 12
			}
		}
		bd.insts = append(bd.insts, in)
	}
	return bd, nil
}

func (s *SDAT) loadWave(bd *bankData, r region) *wave {
	key := [2]int{r.swar, r.swav}
	if w, ok := bd.waves[key]; ok {
		return w
	}
	bd.waves[key] = nil
	if r.swar < 0 || r.swar > 3 {
		return nil
	}
	p := s.infoEntry(3, bd.wars[r.swar])
	if p < 0 {
		return nil
	}
	f := s.File(int(le.Uint16(s.d[p:])))
	if len(f) < 0x3C || string(f[0:4]) != "SWAR" {
		return nil
	}
	n := int(le.Uint32(f[0x38:]))
	if r.swav >= n {
		return nil
	}
	o := int(le.Uint32(f[0x3C+r.swav*4:]))
	if o+12 > len(f) {
		return nil
	}
	typ := f[o]
	w := &wave{rate: int(le.Uint16(f[o+2:])), loop: f[o+1] != 0}
	ls := int(le.Uint16(f[o+6:])) * 4
	ll := int(le.Uint32(f[o+8:])) * 4
	d := f[o+12:]
	if ls+ll < len(d) {
		d = d[:ls+ll]
	}
	switch typ {
	case 0:
		for _, v := range d {
			w.data = append(w.data, float32(int8(v))/128)
		}
		w.loopStart = ls
	case 1:
		for i := 0; i+1 < len(d); i += 2 {
			w.data = append(w.data, float32(int16(le.Uint16(d[i:])))/32768)
		}
		w.loopStart = ls / 2
	case 2:
		if len(d) < 4 {
			return nil
		}
		smp := int(int16(le.Uint16(d)))
		idx := clamp(int(le.Uint16(d[2:])), 0, 88)
		for i := 4; i < len(d); i++ {
			for _, nib := range []int{int(d[i] & 15), int(d[i] >> 4)} {
				st := imaStep[idx]
				diff := st >> 3
				if nib&1 != 0 {
					diff += st >> 2
				}
				if nib&2 != 0 {
					diff += st >> 1
				}
				if nib&4 != 0 {
					diff += st
				}
				if nib&8 != 0 {
					smp -= diff
				} else {
					smp += diff
				}
				smp = clamp(smp, -32768, 32767)
				idx = clamp(idx+imaIndex[nib&7], 0, 88)
				w.data = append(w.data, float32(smp)/32768)
			}
		}
		w.loopStart = (ls - 4) * 2
		if w.loopStart < 0 {
			w.loopStart = 0
		}
	}
	if w.rate == 0 || len(w.data) == 0 {
		return nil
	}
	bd.waves[key] = w
	return w
}

type seqNote struct {
	track, tick, key, vel, dur, prog, vol, pan, expr int
}

type TrackInfo struct {
	Index    int   `json:"index"`
	Notes    int   `json:"notes"`
	Programs []int `json:"programs"`
	noteAt   []int
	progAt   []int
}

type seqParse struct {
	notes  []seqNote
	tempo  [][2]int
	tracks []*TrackInfo
	end    int
}

func parseSeq(f []byte) (*seqParse, error) {
	base, err := sseqData(f)
	if err != nil {
		return nil, err
	}
	sp := &seqParse{}
	const maxTick = 48 * 4 * 300
	var queue []int
	run := func(start, idx int) {
		ti := &TrackInfo{Index: idx}
		sp.tracks = append(sp.tracks, ti)
		progs := map[int]bool{}
		p, tick, wait := start, 0, true
		prog, vol, pan, expr := 0, 127, 64, 127
		var stack []int
		type lp struct{ at, count int }
		var loops []lp
		visited := map[int]bool{}
		seenNote := map[int]bool{}
		seenProg := map[int]bool{}
		for steps := 0; p < len(f) && tick < maxTick && steps < 300000; steps++ {
			c := f[p]
			at := p
			p++
			if c == 0xA2 {
				continue
			}
			if c == 0xA0 || c == 0xA1 {
				sc := f[p]
				p++
				if sc < 0x80 || (sc >= 0xB0 && sc <= 0xBD) {
					if c == 0xA0 {
						p += 5
					} else {
						p += 2
					}
				} else if c == 0xA0 {
					p += 4
				} else {
					p++
				}
				continue
			}
			switch {
			case c < 0x80:
				vel := int(f[p])
				dur, e := readVar(f, p+1)
				p = e
				sp.notes = append(sp.notes, seqNote{idx, tick, int(c), vel & 0x7F, dur, prog, vol, pan, expr})
				if !seenNote[at] {
					seenNote[at] = true
					ti.noteAt = append(ti.noteAt, at)
				}
				ti.Notes++
				if wait {
					tick += dur
				}
			case c == 0x80:
				v, e := readVar(f, p)
				p = e
				tick += v
			case c == 0x81:
				v, e := readVar(f, p)
				if !seenProg[at] {
					seenProg[at] = true
					ti.progAt = append(ti.progAt, at)
				}
				p = e
				prog = v
				progs[v] = true
			case c == 0x93:
				off := int(f[p+1]) | int(f[p+2])<<8 | int(f[p+3])<<16
				queue = append(queue, base+off)
				p += 4
			case c == 0x94:
				off := base + (int(f[p]) | int(f[p+1])<<8 | int(f[p+2])<<16)
				if visited[off] || off <= at {
					p = len(f)
					break
				}
				p = off
			case c == 0x95:
				off := base + (int(f[p]) | int(f[p+1])<<8 | int(f[p+2])<<16)
				stack = append(stack, p+3)
				p = off
			case c == 0xFD:
				if len(stack) == 0 {
					p = len(f)
					break
				}
				p = stack[len(stack)-1]
				stack = stack[:len(stack)-1]
			case c == 0xD4:
				loops = append(loops, lp{p + 1, int(f[p])})
				p++
			case c == 0xFC:
				if len(loops) > 0 {
					l := &loops[len(loops)-1]
					if l.count > 1 {
						l.count--
						p = l.at
					} else {
						loops = loops[:len(loops)-1]
					}
				}
			case c == 0xC0:
				pan = int(f[p])
				p++
			case c == 0xC1:
				vol = int(f[p])
				p++
			case c == 0xD5:
				expr = int(f[p])
				p++
			case c == 0xC7:
				wait = f[p] != 0
				p++
			case c == 0xE1:
				if bpm := int(le.Uint16(f[p:])); bpm > 0 {
					sp.tempo = append(sp.tempo, [2]int{tick, bpm})
				}
				p += 2
			case c == 0xFF:
				p = len(f)
			default:
				p += cmdArgLen(f, p, c)
			}
			visited[p] = true
		}
		if tick > sp.end {
			sp.end = tick
		}
		for k := range progs {
			ti.Programs = append(ti.Programs, k)
		}
		sort.Ints(ti.Programs)
	}
	run(base, 0)
	for i := 0; i < len(queue) && len(sp.tracks) < 16; i++ {
		run(queue[i], len(sp.tracks))
	}
	sort.Slice(sp.tempo, func(i, j int) bool { return sp.tempo[i][0] < sp.tempo[j][0] })
	return sp, nil
}

func (sp *seqParse) tickTime(t int) float64 {
	bpm := 120.0
	last := 0
	sec := 0.0
	for _, e := range sp.tempo {
		if e[0] >= t {
			break
		}
		sec += float64(e[0]-last) * 60 / (bpm * 48)
		last = e[0]
		bpm = float64(e[1])
	}
	return sec + float64(t-last)*60/(bpm*48)
}

const outRate = 22050

func mixNote(buf []float32, bd *bankData, s *SDAT, prog, key, vel int, start, length float64, gain, pan float64) {
	if prog < 0 || prog >= len(bd.insts) {
		return
	}
	var r *region
	for i := range bd.insts[prog].regions {
		rg := &bd.insts[prog].regions[i]
		if key >= rg.lo && key <= rg.hi {
			r = rg
			break
		}
	}
	if r == nil {
		return
	}
	amp := float64(vel) / 127 * gain
	rel := 0.06 + float64(127-clamp(r.r, 0, 127))/127*0.5
	n0 := int(start * outRate)
	nl := int((length + rel) * outRate)
	lg := math.Sqrt(1 - pan)
	rg := math.Sqrt(pan)
	att := 0.002 + float64(127-clamp(r.a, 0, 127))/127*0.2
	sus := math.Pow(float64(clamp(r.s, 0, 127))/127, 2)
	if r.s == 0 {
		sus = 0.05
	}
	dec := 0.05 + float64(127-clamp(r.d, 0, 127))/127*1.5
	env := func(t float64) float64 {
		var e float64
		switch {
		case t < att:
			e = t / att
		case t < att+dec:
			e = 1 - (1-sus)*(t-att)/dec
		default:
			e = sus
		}
		if t > length {
			e *= math.Max(0, 1-(t-length)/rel)
		}
		return e
	}
	if r.typ == 2 || r.typ == 3 {
		freq := 440 * math.Pow(2, float64(key-69)/12)
		for i := 0; i < nl; i++ {
			j := n0 + i
			if j*2+1 >= len(buf) {
				break
			}
			t := float64(i) / outRate
			var v float64
			if r.typ == 2 {
				if math.Mod(t*freq, 1) < 0.5 {
					v = 0.3
				} else {
					v = -0.3
				}
			} else {
				v = rand.Float64()*0.6 - 0.3
			}
			v *= amp * env(t)
			buf[j*2] += float32(v * lg)
			buf[j*2+1] += float32(v * rg)
		}
		return
	}
	w := s.loadWave(bd, *r)
	if w == nil {
		return
	}
	step := math.Pow(2, float64(key-r.note)/12) * float64(w.rate) / outRate
	pos := 0.0
	for i := 0; i < nl; i++ {
		j := n0 + i
		if j*2+1 >= len(buf) {
			break
		}
		ip := int(pos)
		if ip >= len(w.data) {
			if !w.loop || w.loopStart >= len(w.data)-1 {
				break
			}
			pos = float64(w.loopStart) + math.Mod(pos-float64(w.loopStart), float64(len(w.data)-w.loopStart))
			ip = int(pos)
		}
		fr := pos - float64(ip)
		a := w.data[ip]
		b := a
		if ip+1 < len(w.data) {
			b = w.data[ip+1]
		}
		v := (float64(a) + (float64(b)-float64(a))*fr) * amp * env(float64(i)/outRate)
		buf[j*2] += float32(v * lg)
		buf[j*2+1] += float32(v * rg)
		pos += step
	}
}

func wavStereo(buf []float32) []byte {
	peak := float32(0)
	for _, v := range buf {
		if v > peak {
			peak = v
		}
		if -v > peak {
			peak = -v
		}
	}
	scale := float32(1)
	if peak > 0 {
		scale = 0.9 / peak
	}
	n := len(buf) / 2
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, uint32(36+n*4))
	out.WriteString("WAVEfmt ")
	binary.Write(&out, binary.LittleEndian, []uint32{16})
	binary.Write(&out, binary.LittleEndian, []uint16{1, 2})
	binary.Write(&out, binary.LittleEndian, []uint32{outRate, outRate * 4})
	binary.Write(&out, binary.LittleEndian, []uint16{4, 16})
	out.WriteString("data")
	binary.Write(&out, binary.LittleEndian, uint32(n*4))
	pcm := make([]byte, n*4)
	for i, v := range buf {
		le.PutUint16(pcm[i*2:], uint16(int16(clamp(int(v*scale*32767), -32768, 32767))))
	}
	out.Write(pcm)
	return out.Bytes()
}

func (s *SDAT) RenderSeq(seq SeqInfo, mute map[int]bool, maxSec float64) ([]byte, error) {
	f := s.File(seq.FileID)
	sp, err := parseSeq(f)
	if err != nil {
		return nil, err
	}
	bd, err := s.loadBank(seq.Bank)
	if err != nil {
		return nil, err
	}
	total := sp.tickTime(sp.end) + 1
	if total > maxSec {
		total = maxSec
	}
	buf := make([]float32, int(total*outRate)*2)
	for _, n := range sp.notes {
		if mute[n.track] {
			continue
		}
		st := sp.tickTime(n.tick)
		if st >= total {
			continue
		}
		ln := sp.tickTime(n.tick+n.dur) - st
		g := 0.22 * float64(n.vol) / 127 * float64(n.expr) / 127 * float64(seq.Volume) / 127
		mixNote(buf, bd, s, n.prog, n.key, n.vel, st, ln, g, float64(n.pan)/127)
	}
	return wavStereo(buf), nil
}

func (s *SDAT) RenderInstrument(bank, prog, key int) ([]byte, error) {
	bd, err := s.loadBank(bank)
	if err != nil {
		return nil, err
	}
	if prog < 0 || prog >= len(bd.insts) {
		return nil, errors.New("no such instrument")
	}
	in := bd.insts[prog]
	buf := make([]float32, int(2.2*outRate)*2)
	if in.Type == 16 && len(in.regions) > 0 {
		t := 0.0
		for i := 0; i < len(in.regions) && t < 1.8; i += 1 + len(in.regions)/8 {
			mixNote(buf, bd, s, prog, in.regions[i].lo, 110, t, 0.2, 0.8, 0.5)
			t += 0.25
		}
	} else {
		for i, k := range []int{key, key + 4, key + 7} {
			mixNote(buf, bd, s, prog, k, 110, float64(i)*0.35, 0.3, 0.7, 0.5)
		}
		mixNote(buf, bd, s, prog, key, 110, 1.1, 0.8, 0.7, 0.5)
	}
	return wavStereo(buf), nil
}

func (s *SDAT) BankInstruments(bank int) []int {
	bd, err := s.loadBank(bank)
	if err != nil {
		return nil
	}
	out := make([]int, len(bd.insts))
	for i, in := range bd.insts {
		out[i] = in.Type
	}
	return out
}

func (s *SDAT) EditTrack(seq SeqInfo, track int, mute bool, newProg int) (int, error) {
	f := append([]byte(nil), s.File(seq.FileID)...)
	sp, err := parseSeq(f)
	if err != nil {
		return 0, err
	}
	if track < 0 || track >= len(sp.tracks) {
		return 0, errors.New("no such track")
	}
	ti := sp.tracks[track]
	n := 0
	if mute {
		for _, at := range ti.noteAt {
			f[at+1] = 0
			n++
		}
	}
	if newProg >= 0 {
		if newProg > 127 {
			return 0, errors.New("instrument number must be 0 to 127")
		}
		for _, at := range ti.progAt {
			if f[at+1] < 0x80 {
				f[at+1] = byte(newProg)
				n++
			}
		}
		if len(ti.progAt) == 0 {
			return 0, errors.New("this track never picks an instrument, it uses instrument 0")
		}
	}
	s.Replace(seq.FileID, f)
	return n, nil
}
