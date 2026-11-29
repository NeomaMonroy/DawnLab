package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sort"
)

const sdatPath = "data/sound/test_data.sdat"

type SDAT struct {
	d       []byte
	fatOff  int
	fileOff int
	Seqs    []SeqInfo  `json:"seqs"`
	Strms   []StrmInfo `json:"strms"`
	banks   []int
}

type SeqInfo struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	FileID int    `json:"fileId"`
	Bank   int    `json:"bank"`
	Volume int    `json:"volume"`
	infoAt int
}

type StrmInfo struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	FileID   int    `json:"fileId"`
	Volume   int    `json:"volume"`
	Rate     int    `json:"rate"`
	Channels int    `json:"channels"`
	Seconds  float64 `json:"seconds"`
	infoAt   int
}

func cstr(b []byte, o int) string {
	if o <= 0 || o >= len(b) {
		return ""
	}
	e := bytes.IndexByte(b[o:], 0)
	if e < 0 {
		return ""
	}
	return string(b[o : o+e])
}

func ParseSDAT(d []byte) (*SDAT, error) {
	if len(d) < 0x40 || string(d[0:4]) != "SDAT" {
		return nil, errors.New("not SDAT")
	}
	s := &SDAT{d: d}
	symb := int(le.Uint32(d[0x10:]))
	info := int(le.Uint32(d[0x18:]))
	s.fatOff = int(le.Uint32(d[0x20:]))
	s.fileOff = int(le.Uint32(d[0x28:]))
	names := func(rec int) []string {
		if symb == 0 {
			return nil
		}
		ro := symb + int(le.Uint32(d[symb+8+rec*4:]))
		n := int(le.Uint32(d[ro:]))
		out := make([]string, n)
		for i := 0; i < n; i++ {
			o := int(le.Uint32(d[ro+4+i*4:]))
			if o != 0 {
				out[i] = cstr(d, symb+o)
			}
		}
		return out
	}
	infoRec := func(rec int) []int {
		ro := info + int(le.Uint32(d[info+8+rec*4:]))
		n := int(le.Uint32(d[ro:]))
		out := make([]int, n)
		for i := 0; i < n; i++ {
			o := int(le.Uint32(d[ro+4+i*4:]))
			if o != 0 {
				out[i] = info + o
			} else {
				out[i] = -1
			}
		}
		return out
	}
	sn := names(0)
	for i, p := range infoRec(0) {
		if p < 0 {
			continue
		}
		nm := fmt.Sprintf("SEQ_%d", i)
		if i < len(sn) && sn[i] != "" {
			nm = sn[i]
		}
		s.Seqs = append(s.Seqs, SeqInfo{ID: i, Name: nm, FileID: int(le.Uint16(d[p:])), Bank: int(le.Uint16(d[p+4:])), Volume: int(d[p+6]), infoAt: p})
	}
	for _, p := range infoRec(2) {
		if p < 0 {
			s.banks = append(s.banks, -1)
			continue
		}
		s.banks = append(s.banks, int(le.Uint16(d[p:])))
	}
	tn := names(7)
	for i, p := range infoRec(7) {
		if p < 0 {
			continue
		}
		nm := fmt.Sprintf("STRM_%d", i)
		if i < len(tn) && tn[i] != "" {
			nm = tn[i]
		}
		st := StrmInfo{ID: i, Name: nm, FileID: int(le.Uint16(d[p:])), Volume: int(d[p+4]), infoAt: p}
		if f := s.File(st.FileID); len(f) > 0x40 && string(f[0:4]) == "STRM" {
			st.Rate = int(le.Uint16(f[0x1C:]))
			st.Channels = int(f[0x1A])
			if st.Rate > 0 {
				st.Seconds = math.Round(float64(le.Uint32(f[0x24:]))/float64(st.Rate)*10) / 10
			}
		}
		s.Strms = append(s.Strms, st)
	}
	return s, nil
}

func (s *SDAT) File(id int) []byte {
	e := s.fatOff + 12 + id*16
	if e+8 > len(s.d) {
		return nil
	}
	o := int(le.Uint32(s.d[e:]))
	n := int(le.Uint32(s.d[e+4:]))
	if o+n > len(s.d) {
		return nil
	}
	return s.d[o : o+n]
}

func (s *SDAT) Replace(id int, data []byte) {
	e := s.fatOff + 12 + id*16
	old := int(le.Uint32(s.d[e+4:]))
	oo := int(le.Uint32(s.d[e:]))
	if len(data) <= old {
		copy(s.d[oo:], data)
		for i := oo + len(data); i < oo+old; i++ {
			s.d[i] = 0
		}
		le.PutUint32(s.d[e+4:], uint32(len(data)))
		return
	}
	for len(s.d)%32 != 0 {
		s.d = append(s.d, 0)
	}
	no := len(s.d)
	s.d = append(s.d, data...)
	le.PutUint32(s.d[e:], uint32(no))
	le.PutUint32(s.d[e+4:], uint32(len(data)))
	for len(s.d)%4 != 0 {
		s.d = append(s.d, 0)
	}
	fsz := len(s.d) - s.fileOff
	le.PutUint32(s.d[s.fileOff+4:], uint32(fsz))
	le.PutUint32(s.d[0x2C:], uint32(fsz))
	le.PutUint32(s.d[0x08:], uint32(len(s.d)))
}

func (s *SDAT) SetSeqVolume(seq SeqInfo, v int) {
	s.d[seq.infoAt+6] = byte(clamp(v, 0, 127))
}

func (s *SDAT) SetSeqBank(seq SeqInfo, b int) {
	le.PutUint16(s.d[seq.infoAt+4:], uint16(b))
}

func (s *SDAT) drumPrograms(bank int) map[int]bool {
	out := map[int]bool{}
	if bank < 0 || bank >= len(s.banks) || s.banks[bank] < 0 {
		return out
	}
	b := s.File(s.banks[bank])
	if len(b) < 0x3C || string(b[0:4]) != "SBNK" {
		return out
	}
	n := int(le.Uint32(b[0x38:]))
	for i := 0; i < n && 0x3C+i*4 < len(b); i++ {
		if b[0x3C+i*4] == 16 {
			out[i] = true
		}
	}
	return out
}

func readVar(d []byte, p int) (int, int) {
	v := 0
	for i := 0; i < 4 && p < len(d); i++ {
		c := d[p]
		p++
		v = v<<7 | int(c&0x7F)
		if c&0x80 == 0 {
			break
		}
	}
	return v, p
}

func cmdArgLen(d []byte, p int, cmd byte) int {
	switch {
	case cmd < 0x80:
		_, e := readVar(d, p+1)
		return e - p
	case cmd == 0x80 || cmd == 0x81:
		_, e := readVar(d, p)
		return e - p
	case cmd == 0x93:
		return 4
	case cmd == 0x94 || cmd == 0x95:
		return 3
	case cmd >= 0xB0 && cmd <= 0xBD:
		return 3
	case cmd >= 0xC0 && cmd <= 0xD7:
		return 1
	case cmd == 0xE0 || cmd == 0xE1 || cmd == 0xE3 || cmd == 0xFE:
		return 2
	}
	return 0
}

type seqEvent struct {
	at   int
	cmd  byte
	prog int
}

func sseqData(f []byte) (int, error) {
	if len(f) < 0x1C || string(f[0:4]) != "SSEQ" {
		return 0, errors.New("not a sequence")
	}
	return int(le.Uint32(f[0x18:])), nil
}

func scanSeq(f []byte) ([]seqEvent, error) {
	base, err := sseqData(f)
	if err != nil {
		return nil, err
	}
	var trackStarts []int
	trackStarts = append(trackStarts, base)
	var evs []seqEvent
	p := base
	prog := 0
	for p < len(f) {
		for _, t := range trackStarts {
			if t == p {
				prog = 0
			}
		}
		c := f[p]
		at := p
		p++
		switch c {
		case 0xA0:
			sc := f[p]
			p++
			switch {
			case sc < 0x80 || (sc >= 0xB0 && sc <= 0xBD):
				p += 1 + 4
			default:
				p += 4
			}
			continue
		case 0xA1:
			sc := f[p]
			p++
			if sc < 0x80 || (sc >= 0xB0 && sc <= 0xBD) {
				p += 2
			} else {
				p++
			}
			continue
		case 0xA2:
			continue
		case 0x93:
			off := int(f[p+1]) | int(f[p+2])<<8 | int(f[p+3])<<16
			trackStarts = append(trackStarts, base+off)
		case 0x81:
			v, _ := readVar(f, p)
			prog = v
		}
		evs = append(evs, seqEvent{at, c, prog})
		p += cmdArgLen(f, p, c)
	}
	return evs, nil
}

func (s *SDAT) Remix(seq SeqInfo, tempoPct float64, transpose int, volPct float64) (int, error) {
	f := append([]byte(nil), s.File(seq.FileID)...)
	evs, err := scanSeq(f)
	if err != nil {
		return 0, err
	}
	drums := s.drumPrograms(seq.Bank)
	n := 0
	for _, e := range evs {
		switch {
		case e.cmd < 0x80 && transpose != 0 && !drums[e.prog]:
			f[e.at] = byte(clamp(int(e.cmd)+transpose, 0, 127))
			n++
		case e.cmd == 0xE1 && tempoPct != 100:
			t := float64(le.Uint16(f[e.at+1:]))
			le.PutUint16(f[e.at+1:], uint16(clamp(int(math.Round(t*tempoPct/100)), 1, 1023)))
			n++
		case e.cmd == 0xC2 && volPct != 100:
			f[e.at+1] = byte(clamp(int(math.Round(float64(f[e.at+1])*volPct/100)), 0, 127))
			n++
		}
	}
	if volPct != 100 {
		s.SetSeqVolume(seq, int(math.Round(float64(seq.Volume)*volPct/100)))
	}
	s.Replace(seq.FileID, f)
	return n, nil
}

type midiEv struct {
	tick int
	ord  int
	data []byte
}

func writeVar(b *bytes.Buffer, v int) {
	var tmp [5]byte
	i := 4
	tmp[i] = byte(v & 0x7F)
	v >>= 7
	for v > 0 {
		i--
		tmp[i] = byte(v&0x7F | 0x80)
		v >>= 7
	}
	b.Write(tmp[i:])
}

func SeqToMIDI(f []byte) ([]byte, error) {
	base, err := sseqData(f)
	if err != nil {
		return nil, err
	}
	const maxTick = 48 * 4 * 600
	type track struct {
		ch  int
		evs []midiEv
	}
	var tracks []*track
	chans := []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 10, 11, 12, 13, 14, 15, 9}
	var run func(start, idx int)
	var queue []int
	ord := 0
	run = func(start, idx int) {
		t := &track{ch: chans[idx%16]}
		tracks = append(tracks, t)
		add := func(tick int, b ...byte) {
			ord++
			t.evs = append(t.evs, midiEv{tick, ord, b})
		}
		p := start
		tick := 0
		wait := true
		var stack []int
		type loop struct{ at, count int }
		var loops []loop
		visited := map[int]bool{}
		ch := byte(t.ch)
		for steps := 0; p < len(f) && tick < maxTick && steps < 200000; steps++ {
			c := f[p]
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
				vel := f[p]
				dur, e := readVar(f, p+1)
				p = e
				add(tick, 0x90|ch, c, vel&0x7F|1)
				add(tick+dur, 0x80|ch, c, 0)
				if wait {
					tick += dur
				}
			case c == 0x80:
				v, e := readVar(f, p)
				p = e
				tick += v
			case c == 0x81:
				v, e := readVar(f, p)
				p = e
				add(tick, 0xC0|ch, byte(v&0x7F))
			case c == 0x93:
				off := int(f[p+1]) | int(f[p+2])<<8 | int(f[p+3])<<16
				queue = append(queue, base+off)
				p += 4
			case c == 0x94:
				off := base + (int(f[p]) | int(f[p+1])<<8 | int(f[p+2])<<16)
				if visited[off] || off <= p {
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
				loops = append(loops, loop{p + 1, int(f[p])})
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
				add(tick, 0xB0|ch, 10, f[p]&0x7F)
				p++
			case c == 0xC1:
				add(tick, 0xB0|ch, 7, f[p]&0x7F)
				p++
			case c == 0xD5:
				add(tick, 0xB0|ch, 11, f[p]&0x7F)
				p++
			case c == 0xC4:
				v := 8192 + int(int8(f[p]))*64
				add(tick, 0xE0|ch, byte(v&0x7F), byte(v>>7&0x7F))
				p++
			case c == 0xC7:
				wait = f[p] != 0
				p++
			case c == 0xE1:
				bpm := int(le.Uint16(f[p:]))
				if bpm > 0 {
					us := 60000000 / bpm
					add(tick, 0xFF, 0x51, 3, byte(us>>16), byte(us>>8), byte(us))
				}
				p += 2
			case c == 0xFF:
				p = len(f)
			default:
				p += cmdArgLen(f, p, c)
			}
			visited[p] = true
		}
	}
	run(base, 0)
	for i := 0; i < len(queue) && len(tracks) < 16; i++ {
		run(queue[i], len(tracks))
	}
	var out bytes.Buffer
	out.WriteString("MThd")
	binary.Write(&out, binary.BigEndian, uint32(6))
	binary.Write(&out, binary.BigEndian, uint16(1))
	binary.Write(&out, binary.BigEndian, uint16(len(tracks)))
	binary.Write(&out, binary.BigEndian, uint16(48))
	for _, t := range tracks {
		sort.SliceStable(t.evs, func(i, j int) bool {
			if t.evs[i].tick != t.evs[j].tick {
				return t.evs[i].tick < t.evs[j].tick
			}
			ai, aj := t.evs[i].data[0]&0xF0 == 0x80, t.evs[j].data[0]&0xF0 == 0x80
			if ai != aj {
				return ai
			}
			return t.evs[i].ord < t.evs[j].ord
		})
		var tb bytes.Buffer
		last := 0
		for _, e := range t.evs {
			writeVar(&tb, e.tick-last)
			last = e.tick
			tb.Write(e.data)
		}
		tb.Write([]byte{0, 0xFF, 0x2F, 0})
		out.WriteString("MTrk")
		binary.Write(&out, binary.BigEndian, uint32(tb.Len()))
		out.Write(tb.Bytes())
	}
	return out.Bytes(), nil
}

type mEv struct {
	tick   int
	kind   int
	a, b   int
	dur    int
	order  int
}

func MIDIToSeq(m []byte, loop bool) ([]byte, error) {
	if len(m) < 14 || string(m[0:4]) != "MThd" {
		return nil, errors.New("not a MIDI file")
	}
	ntr := int(binary.BigEndian.Uint16(m[10:]))
	div := int(binary.BigEndian.Uint16(m[12:]))
	if div&0x8000 != 0 || div == 0 {
		return nil, errors.New("SMPTE timing MIDI files are not supported")
	}
	p := 8 + int(binary.BigEndian.Uint32(m[4:]))
	perCh := map[int][]mEv{}
	var tempos []mEv
	loopTick := -1
	ord := 0
	conv := func(t int) int { return int(math.Round(float64(t) * 48 / float64(div))) }
	for t := 0; t < ntr && p+8 <= len(m); t++ {
		if string(m[p:p+4]) != "MTrk" {
			break
		}
		ln := int(binary.BigEndian.Uint32(m[p+4:]))
		q := p + 8
		end := q + ln
		if end > len(m) {
			end = len(m)
		}
		p = end
		tick := 0
		var status byte
		open := map[[2]int][]int{}
		for q < end {
			dv, e := midiVar(m, q)
			q = e
			tick += dv
			if q >= end {
				break
			}
			c := m[q]
			if c&0x80 != 0 {
				q++
				if c < 0xF0 {
					status = c
				}
			} else {
				c = status
			}
			switch {
			case c == 0xFF:
				typ := m[q]
				l, e := midiVar(m, q+1)
				data := m[e : e+l]
				q = e + l
				switch typ {
				case 0x51:
					if len(data) == 3 {
						us := int(data[0])<<16 | int(data[1])<<8 | int(data[2])
						if us > 0 {
							ord++
							tempos = append(tempos, mEv{tick: conv(tick), kind: 4, a: int(math.Round(60000000 / float64(us))), order: ord})
						}
					}
				case 0x06, 0x01:
					s := string(data)
					if s == "loopStart" || s == "loop" || s == "[" {
						loopTick = conv(tick)
					}
				}
			case c == 0xF0 || c == 0xF7:
				l, e := midiVar(m, q)
				q = e + l
			default:
				ch := int(c & 0x0F)
				hi := c & 0xF0
				n := 2
				if hi == 0xC0 || hi == 0xD0 {
					n = 1
				}
				if q+n > end {
					q = end
					break
				}
				a := int(m[q])
				b := 0
				if n == 2 {
					b = int(m[q+1])
				}
				q += n
				ord++
				switch {
				case hi == 0x90 && b > 0:
					key := [2]int{ch, a}
					perCh[ch] = append(perCh[ch], mEv{tick: tick, kind: 0, a: a, b: b, order: ord})
					open[key] = append(open[key], len(perCh[ch])-1)
				case hi == 0x80 || (hi == 0x90 && b == 0):
					key := [2]int{ch, a}
					if l := open[key]; len(l) > 0 {
						i := l[0]
						open[key] = l[1:]
						perCh[ch][i].dur = tick - perCh[ch][i].tick
					}
				case hi == 0xC0:
					perCh[ch] = append(perCh[ch], mEv{tick: tick, kind: 1, a: a, order: ord})
				case hi == 0xB0:
					if a == 111 {
						loopTick = conv(tick)
					}
					perCh[ch] = append(perCh[ch], mEv{tick: tick, kind: 2, a: a, b: b, order: ord})
				case hi == 0xE0:
					perCh[ch] = append(perCh[ch], mEv{tick: tick, kind: 3, a: (b<<7 | a) - 8192, order: ord})
				}
			}
		}
		for _, l := range open {
			for _, i := range l {
				_ = i
			}
		}
	}
	var chans []int
	for ch := range perCh {
		chans = append(chans, ch)
	}
	sort.Ints(chans)
	if len(chans) == 0 {
		return nil, errors.New("the MIDI file has no notes")
	}
	if len(chans) > 16 {
		chans = chans[:16]
	}
	songEnd := 0
	for _, ch := range chans {
		for i := range perCh[ch] {
			e := &perCh[ch][i]
			st := conv(e.tick)
			if e.kind == 0 {
				d := conv(e.tick+e.dur) - st
				if e.dur <= 0 || d < 1 {
					d = 1
				}
				e.dur = d
				if st+d > songEnd {
					songEnd = st + d
				}
			}
			e.tick = st
			if st > songEnd {
				songEnd = st
			}
		}
	}
	songEnd = (songEnd + 47) / 48 * 48
	if loopTick < 0 || loopTick >= songEnd {
		loopTick = 0
	}
	type built struct {
		data   []byte
		loopAt int
	}
	buildTrack := func(evs []mEv, withTempo bool) built {
		if withTempo {
			evs = append(append([]mEv(nil), evs...), tempos...)
		}
		sort.SliceStable(evs, func(i, j int) bool {
			if evs[i].tick != evs[j].tick {
				return evs[i].tick < evs[j].tick
			}
			return evs[i].order < evs[j].order
		})
		var b bytes.Buffer
		b.Write([]byte{0xC7, 0x00, 0xC5, 0x02})
		if len(tempos) == 0 && withTempo {
			b.Write([]byte{0xE1, 120, 0})
		}
		cur := 0
		loopAt := -1
		rest := func(to int) {
			for to > cur {
				d := to - cur
				if loop && loopAt < 0 && cur < loopTick && to > loopTick {
					d = loopTick - cur
				}
				b.WriteByte(0x80)
				writeVar(&b, d)
				cur += d
				if loop && loopAt < 0 && cur == loopTick {
					loopAt = b.Len()
				}
			}
		}
		if loop && loopTick == 0 {
			loopAt = b.Len()
		}
		for _, e := range evs {
			rest(e.tick)
			if loop && loopAt < 0 && cur >= loopTick {
				loopAt = b.Len()
			}
			switch e.kind {
			case 0:
				b.WriteByte(byte(e.a & 0x7F))
				b.WriteByte(byte(clamp(e.b, 1, 127)))
				writeVar(&b, e.dur)
			case 1:
				b.WriteByte(0x81)
				writeVar(&b, e.a)
			case 2:
				switch e.a {
				case 7:
					b.Write([]byte{0xC1, byte(e.b)})
				case 10:
					b.Write([]byte{0xC0, byte(e.b)})
				case 11:
					b.Write([]byte{0xD5, byte(e.b)})
				case 1:
					b.Write([]byte{0xCA, byte(e.b)})
				}
			case 3:
				b.Write([]byte{0xC4, byte(int8(clamp(e.a/64, -128, 127)))})
			case 4:
				b.WriteByte(0xE1)
				var t [2]byte
				le.PutUint16(t[:], uint16(clamp(e.a, 1, 1023)))
				b.Write(t[:])
			}
		}
		rest(songEnd)
		if loopAt < 0 {
			loopAt = 4
		}
		return built{b.Bytes(), loopAt}
	}
	var parts []built
	for i, ch := range chans {
		parts = append(parts, buildTrack(perCh[ch], i == 0))
	}
	header := 3 + 5*(len(parts)-1)
	var data bytes.Buffer
	mask := uint16(0)
	for i := range parts {
		mask |= 1 << uint(i)
	}
	data.WriteByte(0xFE)
	var t2 [2]byte
	le.PutUint16(t2[:], mask)
	data.Write(t2[:])
	offs := make([]int, len(parts))
	pos := header
	offs[0] = pos
	pos += len(parts[0].data) + 4
	for i := 1; i < len(parts); i++ {
		offs[i] = pos
		pos += len(parts[i].data) + 4
	}
	for i := 1; i < len(parts); i++ {
		o := offs[i]
		data.Write([]byte{0x93, byte(i), byte(o), byte(o >> 8), byte(o >> 16)})
	}
	emit := func(i int) {
		data.Write(parts[i].data)
		target := offs[i] + parts[i].loopAt
		if loop {
			data.Write([]byte{0x94, byte(target), byte(target >> 8), byte(target >> 16)})
		} else {
			data.Write([]byte{0xFF, 0, 0, 0})
		}
	}
	emit(0)
	for i := 1; i < len(parts); i++ {
		emit(i)
	}
	body := data.Bytes()
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	out := make([]byte, 0x1C, 0x1C+len(body))
	copy(out, []byte("SSEQ"))
	le.PutUint16(out[4:], 0xFEFF)
	le.PutUint16(out[6:], 0x0100)
	le.PutUint32(out[8:], uint32(0x1C+len(body)))
	le.PutUint16(out[12:], 0x10)
	le.PutUint16(out[14:], 1)
	copy(out[16:], []byte("DATA"))
	le.PutUint32(out[20:], uint32(0xC+len(body)))
	le.PutUint32(out[24:], 0x1C)
	out = append(out, body...)
	return out, nil
}

func midiVar(d []byte, p int) (int, int) {
	v := 0
	for i := 0; i < 4 && p < len(d); i++ {
		c := d[p]
		p++
		v = v<<7 | int(c&0x7F)
		if c&0x80 == 0 {
			break
		}
	}
	return v, p
}

var imaIndex = []int{-1, -1, -1, -1, 2, 4, 6, 8}
var imaStep = []int{7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66, 73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796, 876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894, 6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767}

func StrmToWAV(f []byte) ([]byte, error) {
	if len(f) < 0x68 || string(f[0:4]) != "STRM" {
		return nil, errors.New("not a stream")
	}
	enc := f[0x18]
	ch := int(f[0x1A])
	rate := int(le.Uint16(f[0x1C:]))
	nb := int(le.Uint32(f[0x2C:]))
	bl := int(le.Uint32(f[0x30:]))
	spb := int(le.Uint32(f[0x34:]))
	lbl := int(le.Uint32(f[0x38:]))
	lbs := int(le.Uint32(f[0x3C:]))
	data := int(le.Uint32(f[0x28:]))
	if ch < 1 || ch > 2 {
		return nil, errors.New("unsupported channel count")
	}
	pcm := make([][]int16, ch)
	p := data
	for b := 0; b < nb; b++ {
		size, ns := bl, spb
		if b == nb-1 {
			size, ns = (lbl+3)&^3, lbs
		}
		for c := 0; c < ch; c++ {
			if p+size > len(f) {
				break
			}
			blk := f[p : p+size]
			p += size
			switch enc {
			case 0:
				for i := 0; i < ns && i < len(blk); i++ {
					pcm[c] = append(pcm[c], int16(int8(blk[i]))<<8)
				}
			case 1:
				for i := 0; i < ns && i*2+1 < len(blk); i++ {
					pcm[c] = append(pcm[c], int16(le.Uint16(blk[i*2:])))
				}
			case 2:
				if len(blk) < 4 {
					continue
				}
				smp := int(int16(le.Uint16(blk)))
				idx := clamp(int(le.Uint16(blk[2:])), 0, 88)
				cnt := 0
				for i := 4; i < len(blk) && cnt < ns; i++ {
					for _, nib := range []int{int(blk[i] & 15), int(blk[i] >> 4)} {
						if cnt >= ns {
							break
						}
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
						pcm[c] = append(pcm[c], int16(smp))
						cnt++
					}
				}
			}
		}
	}
	n := len(pcm[0])
	for c := 1; c < ch; c++ {
		if len(pcm[c]) < n {
			n = len(pcm[c])
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.Write(&out, binary.LittleEndian, uint32(36+n*ch*2))
	out.WriteString("WAVEfmt ")
	binary.Write(&out, binary.LittleEndian, uint32(16))
	binary.Write(&out, binary.LittleEndian, uint16(1))
	binary.Write(&out, binary.LittleEndian, uint16(ch))
	binary.Write(&out, binary.LittleEndian, uint32(rate))
	binary.Write(&out, binary.LittleEndian, uint32(rate*ch*2))
	binary.Write(&out, binary.LittleEndian, uint16(ch*2))
	binary.Write(&out, binary.LittleEndian, uint16(16))
	out.WriteString("data")
	binary.Write(&out, binary.LittleEndian, uint32(n*ch*2))
	buf := make([]byte, 2)
	for i := 0; i < n; i++ {
		for c := 0; c < ch; c++ {
			le.PutUint16(buf, uint16(pcm[c][i]))
			out.Write(buf)
		}
	}
	return out.Bytes(), nil
}

func WAVToStrm(w []byte, orig []byte, loop bool) ([]byte, error) {
	if len(w) < 12 || string(w[0:4]) != "RIFF" || string(w[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var ch, rate, bits, fmtTag int
	var pcm []byte
	p := 12
	for p+8 <= len(w) {
		id := string(w[p : p+4])
		n := int(le.Uint32(w[p+4:]))
		body := w[p+8:]
		if n > len(body) {
			n = len(body)
		}
		switch id {
		case "fmt ":
			fmtTag = int(le.Uint16(body))
			ch = int(le.Uint16(body[2:]))
			rate = int(le.Uint32(body[4:]))
			bits = int(le.Uint16(body[14:]))
		case "data":
			pcm = body[:n]
		}
		p += 8 + n + n%2
	}
	if fmtTag != 1 || (bits != 16 && bits != 8) {
		return nil, errors.New("WAV must be plain PCM, 8 or 16 bit")
	}
	if ch < 1 || ch > 2 {
		return nil, errors.New("WAV must be mono or stereo")
	}
	srcRate := rate
	frames := len(pcm) / (ch * bits / 8)
	sample := func(i, c int) float64 {
		if bits == 16 {
			return float64(int16(le.Uint16(pcm[(i*ch+c)*2:])))
		}
		return float64(int(pcm[i*ch+c])-128) * 256
	}
	if rate > 32728 {
		rate = 32728
	}
	outFrames := int(float64(frames) * float64(rate) / float64(srcRate))
	chans := make([][]int16, ch)
	for c := 0; c < ch; c++ {
		chans[c] = make([]int16, outFrames)
		for i := 0; i < outFrames; i++ {
			x := float64(i) * float64(srcRate) / float64(rate)
			i0 := int(x)
			fr := x - float64(i0)
			a := sample(clamp(i0, 0, frames-1), c)
			b := sample(clamp(i0+1, 0, frames-1), c)
			chans[c][i] = int16(clamp(int(a+(b-a)*fr), -32768, 32767))
		}
	}
	const spb = 256
	bl := spb * 2
	nb := (outFrames + spb - 1) / spb
	if nb == 0 {
		return nil, errors.New("WAV is empty")
	}
	lbs := outFrames - (nb-1)*spb
	lbl := lbs * 2
	lpad := (lbl + 3) &^ 3
	var data bytes.Buffer
	for b := 0; b < nb; b++ {
		ns, size := spb, bl
		if b == nb-1 {
			ns, size = lbs, lpad
		}
		for c := 0; c < ch; c++ {
			blk := make([]byte, size)
			for i := 0; i < ns; i++ {
				le.PutUint16(blk[i*2:], uint16(chans[c][b*spb+i]))
			}
			data.Write(blk)
		}
	}
	out := make([]byte, 0x68)
	copy(out, []byte("STRM"))
	le.PutUint16(out[4:], 0xFEFF)
	le.PutUint16(out[6:], 0x0100)
	le.PutUint16(out[12:], 0x10)
	le.PutUint16(out[14:], 2)
	copy(out[0x10:], []byte("HEAD"))
	le.PutUint32(out[0x14:], 0x50)
	out[0x18] = 1
	if loop {
		out[0x19] = 1
	}
	out[0x1A] = byte(ch)
	le.PutUint16(out[0x1C:], uint16(rate))
	le.PutUint16(out[0x1E:], uint16(16756991/32/rate))
	le.PutUint32(out[0x20:], 0)
	le.PutUint32(out[0x24:], uint32(outFrames))
	le.PutUint32(out[0x28:], 0x68)
	le.PutUint32(out[0x2C:], uint32(nb))
	le.PutUint32(out[0x30:], uint32(bl))
	le.PutUint32(out[0x34:], spb)
	le.PutUint32(out[0x38:], uint32(lbl))
	le.PutUint32(out[0x3C:], uint32(lbs))
	copy(out[0x60:], []byte("DATA"))
	le.PutUint32(out[0x64:], uint32(8+data.Len()))
	out = append(out, data.Bytes()...)
	le.PutUint32(out[8:], uint32(len(out)))
	_ = orig
	return out, nil
}
