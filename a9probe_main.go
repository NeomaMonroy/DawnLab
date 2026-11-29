package main

import (
	"bytes"
	"fmt"
	"os"
)

func a9Probe(path, out string) {
	r, _ := LoadROM(path)
	g, _ := LoadGame(r)
	if err := g.loadArm9(); err != nil {
		fmt.Println(err)
		return
	}
	ref, _ := os.ReadFile("/home/claude/work/ex/arm9_dec.bin")
	fmt.Println("dec equal ref", bytes.Equal(g.arm9, ref), len(g.arm9), len(ref))
	it, _ := g.ItemList()
	fmt.Println(it[1].Name, it[1].Price, it[1].Attack, it[13].Name, it[13].Element)
	ab, _ := g.Abilities2()
	fmt.Println(ab[39].Name, ab[39].PP, ab[39].Power)
	it[1].Attack = 99
	g.SetItems(it[1:2])
	ab[39].Power = 50
	g.SetAbilities(ab[39:40])
	g.Save(out)
	r2, _ := LoadROM(out)
	g2, _ := LoadGame(r2)
	it2, err := g2.ItemList()
	ab2, _ := g2.Abilities2()
	fmt.Println("reload", err, it2[1].Attack, ab2[39].Power, "arm9 off", fmt.Sprintf("%x", le.Uint32(r2.Data[0x20:])))
}
