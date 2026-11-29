package main

import (
	"bytes"
	"fmt"
	"os"
)

func textCheck(path string) {
	r, _ := LoadROM(path)
	bad := 0
	for _, n := range r.FilesUnder("data/msg/") {
		raw := r.File(r.ByName[n])
		if len(raw) == 0 || raw[0] != 0x40 {
			continue
		}
		orig, _ := lz40Decode(raw)
		t, err := parseMsg(raw)
		if err != nil {
			continue
		}
		strs := t.texts()
		for i := range strs {
			if strs[i] != nil {
				v := *strs[i] + ""
				strs[i] = &v
			}
		}
		rb, _ := msgRebuild(raw, strs)
		mine, _ := lz40Decode(rb)
		if len(strs) > 3 && strs[3] != nil {
			e := *strs[3] + " X"
			strs[3] = &e
			nb, _ := msgRebuild(raw, strs)
			t2, _ := parseMsg(nb)
			s2 := t2.texts()
			ok := s2[3] != nil && *s2[3] == e
			for i := range strs {
				if i == 3 { continue }
				if (strs[i] == nil) != (s2[i] == nil) || (strs[i] != nil && *strs[i] != *s2[i]) { ok = false }
			}
			if !ok { fmt.Println("edit roundtrip failed", n) }
		}
		if !bytes.Equal(orig, mine) {
			bad++
			if bad < 4 {
				i := 0
				for i < len(orig) && i < len(mine) && orig[i] == mine[i] {
					i++
				}
				lo := i - 16
				if lo < 0 {
					lo = 0
				}
				fmt.Println(n, len(orig), len(mine), "first diff", i, fmt.Sprintf("% x | % x", orig[lo:min(i+16, len(orig))], mine[lo:min(i+16, len(mine))]))
			}
		}
	}
	fmt.Println("text files differing:", bad)
}

func bootProbe(path, mode, out string) {
	r, _ := LoadROM(path)
	switch mode {
	case "none":
	case "ov340", "ov0":
		id := 340
		if mode == "ov0" {
			id = 0
		}
		d, _ := lz40Decode(r.File(r.OvlFid[id]))
		r.SetFile(r.OvlFid[id], lz40Encode(d))
	case "ov100":
		d, _ := lz40Decode(r.File(r.OvlFid[100]))
		r.SetFile(r.OvlFid[100], lz40Encode(d))
	case "text":
		fid := r.ByName["data/msg/msg_kernel.dat1"]
		t, _ := parseMsg(r.File(fid))
		strs := t.texts()
		v := *strs[1] + "!"
		strs[1] = &v
		nb, _ := msgRebuild(r.File(fid), strs)
		r.SetFile(fid, nb)
	case "ov340pad":
		orig := r.File(r.OvlFid[340])
		d, _ := lz40Decode(orig)
		e := lz40Encode(d)
		for len(e) < len(orig) {
			e = append(e, 0)
		}
		r.SetFile(r.OvlFid[340], e)
	case "ov340same":
		orig := r.File(r.OvlFid[340])
		e := append([]byte(nil), orig...)
		e[len(e)-1] ^= 0
		r.SetFile(r.OvlFid[340], e)
	case "ov340raw":
		r.SetFile(r.OvlFid[340], append([]byte(nil), r.File(r.OvlFid[340])...))
	}
	os.WriteFile(out, r.Build(), 0644)
}
