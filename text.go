package main

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

type msgTable struct {
	d     []byte
	offs  []uint32
	spans map[uint32][]byte
	order []uint32
}

func parseMsg(raw []byte) (*msgTable, error) {
	d := raw
	if len(raw) > 0 && raw[0] == 0x40 {
		var err error
		d, err = lz40Decode(raw)
		if err != nil {
			return nil, err
		}
	}
	if len(d) < 4 {
		return nil, errors.New("bad text file")
	}
	minOff := uint32(len(d))
	for i := 0; i+4 <= len(d) && uint32(i) < minOff; i += 4 {
		o := le.Uint32(d[i:])
		if o != 0xFFFFFFFF && o < minOff && o >= 4 {
			minOff = o
		}
	}
	n := int(minOff / 4)
	t := &msgTable{d: d, spans: map[uint32][]byte{}}
	for i := 0; i < n; i++ {
		t.offs = append(t.offs, le.Uint32(d[i*4:]))
	}
	var uniq []uint32
	seen := map[uint32]bool{}
	for _, o := range t.offs {
		if o != 0xFFFFFFFF && o <= uint32(len(d)) && !seen[o] {
			seen[o] = true
			uniq = append(uniq, o)
		}
	}
	sort.Slice(uniq, func(i, j int) bool { return uniq[i] < uniq[j] })
	for i, o := range uniq {
		e := uint32(len(d))
		if i+1 < len(uniq) {
			e = uniq[i+1]
		}
		t.spans[o] = d[o:e]
	}
	t.order = uniq
	return t, nil
}

func spanText(b []byte) string {
	var sb strings.Builder
	for j := 0; j+1 < len(b); j += 2 {
		c := le.Uint16(b[j:])
		if c == 0 {
			break
		}
		switch {
		case c >= 0xF000 && c <= 0xF1FF || c == '{' || c == '}' || c >= 0xD800 && c <= 0xDFFF:
			fmt.Fprintf(&sb, "{%04X}", c)
		default:
			sb.WriteRune(rune(c))
		}
	}
	return sb.String()
}

func (t *msgTable) texts() []*string {
	out := make([]*string, len(t.offs))
	for i, o := range t.offs {
		if sp, ok := t.spans[o]; ok {
			s := spanText(sp)
			out[i] = &s
		}
	}
	return out
}

func msgRaw(raw []byte) ([]string, error) {
	t, err := parseMsg(raw)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, p := range t.texts() {
		if p == nil {
			out = append(out, "")
		} else {
			out = append(out, *p)
		}
	}
	return out, nil
}

func encodeText(s string) []uint16 {
	var u []uint16
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] == '{' {
			j := i + 1
			for j < len(rs) && rs[j] != '}' && j-i <= 5 {
				j++
			}
			if j < len(rs) && rs[j] == '}' {
				if v, err := strconv.ParseUint(string(rs[i+1:j]), 16, 16); err == nil {
					u = append(u, uint16(v))
					i = j
					continue
				}
			}
		}
		if rs[i] == '\r' {
			continue
		}
		u = append(u, utf16.Encode([]rune{rs[i]})...)
	}
	return u
}

func msgRebuild(raw []byte, strs []*string) ([]byte, error) {
	t, err := parseMsg(raw)
	if err != nil {
		return nil, err
	}
	old := t.texts()
	n := len(strs)
	if n < len(t.offs) {
		n = len(t.offs)
	}
	newOffs := make([]uint32, n)
	out := make([]byte, n*4)
	remap := map[uint32]uint32{}
	for _, o := range t.order {
		remap[o] = uint32(len(out))
		out = append(out, t.spans[o]...)
	}
	for i := 0; i < n; i++ {
		var cur *string
		if i < len(strs) {
			cur = strs[i]
		}
		var was *string
		if i < len(old) {
			was = old[i]
		}
		switch {
		case i < len(t.offs) && ((cur == nil && was == nil) || (cur != nil && was != nil && *cur == *was)):
			if t.offs[i] == 0xFFFFFFFF {
				newOffs[i] = 0xFFFFFFFF
			} else {
				newOffs[i] = remap[t.offs[i]]
			}
		case cur == nil:
			newOffs[i] = 0xFFFFFFFF
		default:
			for len(out)%2 != 0 {
				out = append(out, 0)
			}
			newOffs[i] = uint32(len(out))
			for _, c := range encodeText(*cur) {
				out = append(out, byte(c), byte(c>>8))
			}
			out = append(out, 0, 0)
		}
	}
	for i, o := range newOffs {
		le.PutUint32(out[i*4:], o)
	}
	if len(t.offs) == n {
		same := true
		for i := range newOffs {
			if newOffs[i] != t.offs[i] {
				same = false
				break
			}
		}
		if same && len(out) == len(t.d) {
			return raw, nil
		}
	}
	return lz40Encode(out), nil
}

type TextFile struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

func (r *ROM) textFiles(lang string) []TextFile {
	var out []TextFile
	for _, n := range r.FilesUnder("data/msg/") {
		if !strings.HasSuffix(n, ".dat"+lang) {
			continue
		}
		s, err := msgRaw(r.File(r.ByName[n]))
		if err != nil || len(s) == 0 {
			continue
		}
		nm := strings.TrimSuffix(strings.TrimPrefix(n, "data/msg/msg_"), ".dat"+lang)
		out = append(out, TextFile{n, nm, len(s)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

type TextHit struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Index int    `json:"index"`
	Text  string `json:"text"`
}

func (r *ROM) textSearch(lang, q string) []TextHit {
	q = strings.ToLower(q)
	var out []TextHit
	for _, f := range r.textFiles(lang) {
		s, _ := msgRaw(r.File(r.ByName[f.Path]))
		for i, t := range s {
			if strings.Contains(strings.ToLower(t), q) {
				out = append(out, TextHit{f.Path, f.Name, i, t})
				if len(out) >= 500 {
					return out
				}
			}
		}
	}
	return out
}
