package main

import (
	"encoding/binary"
	"errors"
	"os"
	"sort"
	"strings"
)

var le = binary.LittleEndian

type ROM struct {
	Path     string
	Data     []byte
	Code     string
	FatOff   uint32
	NumFiles int
	Names    map[int]string
	ByName   map[string]int
	OvlFid   map[int]int
	patched  map[int][]byte
	raw      map[int][]byte
	newArm9  []byte
}

func LoadROM(path string) (*ROM, error) {
	d, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(d) < 0x200 {
		return nil, errors.New("file too small")
	}
	r := &ROM{Path: path, Data: d, Names: map[int]string{}, ByName: map[string]int{}, OvlFid: map[int]int{}, patched: map[int][]byte{}, raw: map[int][]byte{}}
	r.Code = string(d[0xC:0x10])
	fntOff := le.Uint32(d[0x40:])
	r.FatOff = le.Uint32(d[0x48:])
	fatLen := le.Uint32(d[0x4C:])
	r.NumFiles = int(fatLen / 8)
	ovtOff := le.Uint32(d[0x50:])
	ovtLen := le.Uint32(d[0x54:])
	for i := uint32(0); i+32 <= ovtLen; i += 32 {
		e := d[ovtOff+i:]
		r.OvlFid[int(le.Uint32(e[0:]))] = int(le.Uint32(e[24:]))
	}
	var walk func(dirID int, prefix string)
	walk = func(dirID int, prefix string) {
		ent := fntOff + uint32(dirID&0xFFF)*8
		sub := fntOff + le.Uint32(d[ent:])
		fid := int(le.Uint16(d[ent+4:]))
		p := sub
		for {
			l := d[p]
			p++
			if l == 0 {
				break
			}
			isDir := l&0x80 != 0
			nl := int(l & 0x7F)
			name := string(d[p : p+uint32(nl)])
			p += uint32(nl)
			if isDir {
				id := int(le.Uint16(d[p:]))
				p += 2
				walk(id, prefix+name+"/")
			} else {
				r.Names[fid] = prefix + name
				r.ByName[prefix+name] = fid
				fid++
			}
		}
	}
	walk(0xF000, "")
	return r, nil
}

func (r *ROM) File(fid int) []byte {
	if p, ok := r.patched[fid]; ok {
		return p
	}
	s := le.Uint32(r.Data[r.FatOff+uint32(fid)*8:])
	e := le.Uint32(r.Data[r.FatOff+uint32(fid)*8+4:])
	return r.Data[s:e]
}

func (r *ROM) SetFile(fid int, b []byte) {
	r.patched[fid] = b
}

func (r *ROM) FilesUnder(prefix string) []string {
	var out []string
	for n := range r.ByName {
		if strings.HasPrefix(n, prefix) {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

func crc16(data []byte) uint16 {
	crc := uint16(0xFFFF)
	for _, b := range data {
		crc ^= uint16(b)
		for i := 0; i < 8; i++ {
			if crc&1 != 0 {
				crc = crc>>1 ^ 0xA001
			} else {
				crc >>= 1
			}
		}
	}
	return crc
}

func (r *ROM) Build() []byte {
	out := make([]byte, len(r.Data))
	copy(out, r.Data)
	used := le.Uint32(out[0x80:])
	fids := make([]int, 0, len(r.patched))
	for f := range r.patched {
		fids = append(fids, f)
	}
	sort.Ints(fids)
	for _, fid := range fids {
		b := r.patched[fid]
		fe := r.FatOff + uint32(fid)*8
		s := le.Uint32(out[fe:])
		e := le.Uint32(out[fe+4:])
		if uint32(len(b)) <= e-s {
			copy(out[s:], b)
			for i := s + uint32(len(b)); i < e; i++ {
				out[i] = 0xFF
			}
			le.PutUint32(out[fe+4:], s+uint32(len(b)))
			continue
		}
		ns := (used + 0x1FF) &^ 0x1FF
		ne := ns + uint32(len(b))
		if int(ne) > len(out) {
			grow := make([]byte, int(ne)-len(out))
			for i := range grow {
				grow[i] = 0xFF
			}
			out = append(out, grow...)
		}
		copy(out[ns:], b)
		for i := s; i < e; i++ {
			out[i] = 0xFF
		}
		le.PutUint32(out[fe:], ns)
		le.PutUint32(out[fe+4:], ne)
		used = ne
	}
	for off, b := range r.raw {
		copy(out[off:], b)
	}
	if r.newArm9 != nil {
		oldOff := le.Uint32(out[0x20:])
		oldSize := le.Uint32(out[0x2C:])
		var footer []byte
		if int(oldOff+oldSize+12) <= len(r.Data) && le.Uint32(r.Data[oldOff+oldSize:]) == 0xDEC00621 {
			footer = r.Data[oldOff+oldSize : oldOff+oldSize+12]
		}
		ns := (used + 0x1FF) &^ 0x1FF
		blk := append(append([]byte(nil), r.newArm9...), footer...)
		ne := ns + uint32(len(blk))
		if int(ne) > len(out) {
			grow := make([]byte, int(ne)-len(out))
			for i := range grow {
				grow[i] = 0xFF
			}
			out = append(out, grow...)
		}
		copy(out[ns:], blk)
		le.PutUint32(out[0x20:], ns)
		le.PutUint32(out[0x2C:], uint32(len(r.newArm9)))
		used = ne
	}
	le.PutUint32(out[0x80:], used)
	le.PutUint16(out[0x15E:], crc16(out[:0x15E]))
	return out
}

func (r *ROM) RawAt(off, n int) []byte {
	if b, ok := r.raw[off]; ok && len(b) == n {
		return b
	}
	return r.Data[off : off+n]
}

func (r *ROM) SetRaw(off int, b []byte) {
	r.raw[off] = append([]byte(nil), b...)
}
