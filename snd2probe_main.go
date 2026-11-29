package main

import (
	"bytes"
	"fmt"
	"os"
)

func snd2Probe(path string) {
	r, _ := LoadROM(path)
	s, _ := ParseSDAT(append([]byte(nil), r.File(r.ByName[sdatPath])...))
	for _, q := range s.Seqs {
		fmt.Print(q.ID, ":", q.Name, " ")
	}
	fmt.Println()
	q := s.Seqs[14]
	sp, err := parseSeq(s.File(q.FileID))
	fmt.Println(err, len(sp.notes), len(sp.tracks), sp.end, sp.tickTime(sp.end))
	for _, t := range sp.tracks {
		fmt.Println(" track", t.Index, t.Notes, t.Programs)
	}
	w, err := s.RenderSeq(q, nil, 30)
	fmt.Println("wav", len(w), err)
	os.WriteFile("/tmp/song.wav", w, 0644)
	iw, err := s.RenderInstrument(q.Bank, sp.tracks[1].Programs[0], 60)
	fmt.Println("inst", len(iw), err)
	os.WriteFile("/tmp/inst.wav", iw, 0644)
}

func rend2(path string, p string, out string) {
	r, _ := LoadROM(path)
	b, err := RenderEnemyModel(r, p, 192)
	fmt.Println(err)
	os.WriteFile(out, b, 0644)
}

func nodesOf(r *ROM, path string) {
	raw := r.File(r.ByName[path])
	files := narcFiles(raw)
	fmt.Println(path, "members", len(files))
	for i, f := range files {
		d := f
		if len(f) > 0 && f[0] == 0x40 {
			d, _ = lz40Decode(f)
		}
		sig := ""
		for _, s := range []string{"BMD0", "BCA0", "BTX0", "BTA0", "BMA0", "BTP0", "BVA0"} {
			if bytes.Contains(d[:min(len(d), 64)], []byte(s)) {
				sig = s
			}
		}
		fmt.Print(" ", i, ":", sig, ":", len(d))
		if sig == "BMD0" {
			b := findBMD(d)
			mdl := int(le.Uint32(b[0x10:]))
			m := readDict(b, mdl+8)
			M := mdl + int(le.Uint32(m[0].data))
			var names []string
			for _, n := range readDict(b, M+0x40) {
				names = append(names, n.name)
			}
			fmt.Print(" nodes", len(names), names)
		}
	}
	fmt.Println()
}

func nodesProbe(path string) {
	r, _ := LoadROM(path)
	nodesOf(r, "model/btlchr/pc/mut/mut.cbarc")
	nodesOf(r, "flmodel/f_alex.narc")
	nodesOf(r, "flmodel/f_mut00.narc")
}
