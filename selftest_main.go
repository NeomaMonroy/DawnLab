package main

import (
	"bytes"
	"fmt"
	"os"
)

func selftest(path string) {
	r, err := LoadROM(path)
	if err != nil { fmt.Println(err); os.Exit(1) }
	g, err := LoadGame(r)
	if err != nil { fmt.Println(err); os.Exit(1) }
	fmt.Println("enemies", len(g.Enemies), g.Enemies[1].Name, g.Enemies[1].HP, "tables", len(g.Tables), "areas", len(g.Areas))
	en := append([]Enemy(nil), g.Enemies...)
	en[1].HP = 999
	en[1].Exp = 1
	g.Apply(en, g.Groups, g.Tables)
	out := "/tmp/test_out.nds"
	if err := g.Save(out); err != nil { fmt.Println(err); os.Exit(1) }
	r2, _ := LoadROM(out)
	g2, err := LoadGame(r2)
	if err != nil { fmt.Println("reload", err); os.Exit(1) }
	fmt.Println("reloaded slime hp", g2.Enemies[1].HP, "exp", g2.Enemies[1].Exp, "ooze hp", g2.Enemies[2].HP)
	a, _ := os.ReadFile(path)
	b, _ := os.ReadFile(out)
	diff := 0
	for i := range a { if i < len(b) && a[i] != b[i] { diff++ } }
	fmt.Println("size", len(a), len(b), "bytes changed", diff, "crc ok", crc16(b[:0x15E]) == le.Uint16(b[0x15E:]))
	_ = bytes.Equal
}

func rendertest(path string, names []string) {
	r, _ := LoadROM(path)
	for _, n := range names {
		b, err := RenderEnemyModel(r, modelPath(n), 192)
		if err != nil { fmt.Println(n, err); continue }
		os.WriteFile("/tmp/r_"+n+".png", b, 0644)
	}
}
