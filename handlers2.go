package main

import (
	"encoding/json"
	"math"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
)

type mapView struct {
	png []byte
	b   Bounds
}

func (a *App) sdatLoad() (*SDAT, error) {
	if a.sdat != nil {
		return a.sdat, nil
	}
	fid, ok := a.rom.ByName[sdatPath]
	if !ok {
		return nil, errors.New("sound archive not found")
	}
	s, err := ParseSDAT(append([]byte(nil), a.rom.File(fid)...))
	if err != nil {
		return nil, err
	}
	a.sdat = s
	return s, nil
}

func (a *App) sdatCommit() {
	a.rom.SetFile(a.rom.ByName[sdatPath], a.sdat.d)
	if s, err := ParseSDAT(a.sdat.d); err == nil {
		a.sdat = s
	}
	a.extraDirty = true
}

func body(r *http.Request, max int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r.Body, max))
}

func download(w http.ResponseWriter, name, ctype string, b []byte) {
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Write(b)
}

func (a *App) instFor(folder string) (*InstFile, int, error) {
	path := "mapdata/flmap/" + folder + "/" + folder + ".inst"
	fid, ok := a.rom.ByName[path]
	if !ok {
		return nil, 0, errors.New("this map has no object file")
	}
	d := a.rom.File(fid)
	if len(d) > 0 && d[0] == 0x40 {
		x, err := lz40Decode(d)
		if err != nil {
			return nil, 0, err
		}
		d = x
	}
	f, err := ParseInst(d)
	return f, fid, err
}

func (a *App) mapFolders() []string {
	seen := map[string]bool{}
	var out []string
	for _, n := range a.rom.FilesUnder("mapdata/flmap/") {
		parts := strings.Split(n, "/")
		if len(parts) >= 4 && strings.HasSuffix(n, ".nsbmd") && !seen[parts[2]] {
			seen[parts[2]] = true
			out = append(out, parts[2])
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) routes2(mux *http.ServeMux) {
	need := func(w http.ResponseWriter) bool {
		if a.rom == nil {
			fail(w, errors.New("open a ROM first"))
			return false
		}
		return true
	}
	mux.HandleFunc("/api/dirty", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		writeJSON(w, map[string]bool{"dirty": a.extraDirty})
	})
	mux.HandleFunc("/api/text/files", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		writeJSON(w, a.rom.textFiles(r.URL.Query().Get("lang")))
	})
	mux.HandleFunc("/api/text/get", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		fid, ok := a.rom.ByName[r.URL.Query().Get("path")]
		if !ok || !strings.HasPrefix(r.URL.Query().Get("path"), "data/msg/") {
			fail(w, errors.New("unknown text file"))
			return
		}
		t, err := parseMsg(a.rom.File(fid))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, t.texts())
	})
	mux.HandleFunc("/api/text/set", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Path    string   `json:"path"`
			Strings []*string `json:"strings"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		fid, ok := a.rom.ByName[req.Path]
		if !ok || !strings.HasPrefix(req.Path, "data/msg/") {
			fail(w, errors.New("unknown text file"))
			return
		}
		nb, err := msgRebuild(a.rom.File(fid), req.Strings)
		if err != nil {
			fail(w, err)
			return
		}
		a.rom.SetFile(fid, nb)
		a.extraDirty = true
		writeJSON(w, map[string]int{"count": len(req.Strings)})
	})
	mux.HandleFunc("/api/text/search", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		q := r.URL.Query().Get("q")
		if len(q) < 2 {
			writeJSON(w, []TextHit{})
			return
		}
		writeJSON(w, a.rom.textSearch(r.URL.Query().Get("lang"), q))
	})

	mux.HandleFunc("/api/music", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]interface{}{"seqs": s.Seqs, "strms": s.Strms, "banks": len(s.banks)})
	})
	seqByID := func(s *SDAT, id int) (SeqInfo, bool) {
		for _, q := range s.Seqs {
			if q.ID == id {
				return q, true
			}
		}
		return SeqInfo{}, false
	}
	strmByID := func(s *SDAT, id int) (StrmInfo, bool) {
		for _, q := range s.Strms {
			if q.ID == id {
				return q, true
			}
		}
		return StrmInfo{}, false
	}
	mux.HandleFunc("/api/music/midi", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		seq, ok := seqByID(s, id)
		if !ok {
			fail(w, errors.New("unknown song"))
			return
		}
		if r.Method == "POST" {
			b, err := body(r, 8<<20)
			if err != nil {
				fail(w, err)
				return
			}
			out, err := MIDIToSeq(b, r.URL.Query().Get("loop") == "1")
			if err != nil {
				fail(w, err)
				return
			}
			s.Replace(seq.FileID, out)
			if bk, err := strconv.Atoi(r.URL.Query().Get("bank")); err == nil && bk >= 0 && bk < len(s.banks) {
				s.SetSeqBank(seq, bk)
			}
			a.sdatCommit()
			writeJSON(w, map[string]int{"bytes": len(out)})
			return
		}
		m, err := SeqToMIDI(s.File(seq.FileID))
		if err != nil {
			fail(w, err)
			return
		}
		download(w, seq.Name+".mid", "audio/midi", m)
	})
	mux.HandleFunc("/api/music/remix", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID        int     `json:"id"`
			Tempo     float64 `json:"tempo"`
			Transpose int     `json:"transpose"`
			Volume    float64 `json:"volume"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		seq, ok := seqByID(s, req.ID)
		if !ok {
			fail(w, errors.New("unknown song"))
			return
		}
		n, err := s.Remix(seq, req.Tempo, req.Transpose, req.Volume)
		if err != nil {
			fail(w, err)
			return
		}
		a.sdatCommit()
		writeJSON(w, map[string]int{"changed": n})
	})
	mux.HandleFunc("/api/music/seqinfo", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int `json:"id"`
			Bank   int `json:"bank"`
			Volume int `json:"volume"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		seq, ok := seqByID(s, req.ID)
		if !ok || req.Bank < 0 || req.Bank >= len(s.banks) {
			fail(w, errors.New("bad song or bank"))
			return
		}
		s.SetSeqBank(seq, req.Bank)
		s.SetSeqVolume(seq, req.Volume)
		a.sdatCommit()
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/music/wav", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		st, ok := strmByID(s, id)
		if !ok {
			fail(w, errors.New("unknown stream"))
			return
		}
		if r.Method == "POST" {
			b, err := body(r, 200<<20)
			if err != nil {
				fail(w, err)
				return
			}
			out, err := WAVToStrm(b, s.File(st.FileID), r.URL.Query().Get("loop") == "1")
			if err != nil {
				fail(w, err)
				return
			}
			s.Replace(st.FileID, out)
			a.sdatCommit()
			writeJSON(w, map[string]int{"bytes": len(out)})
			return
		}
		wav, err := StrmToWAV(s.File(st.FileID))
		if err != nil {
			fail(w, err)
			return
		}
		if r.URL.Query().Get("dl") == "1" {
			download(w, st.Name+".wav", "audio/wav", wav)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})

	modelPathOK := func(p string) bool {
		return strings.HasPrefix(p, "model/btlchr/en/") || strings.HasPrefix(p, "mapdata/flmap/")
	}
	mux.HandleFunc("/api/models/swap", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
			Source string `json:"source"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		tf, ok1 := a.rom.ByName[modelPath(req.Target)]
		sf, ok2 := a.rom.ByName[modelPath(req.Source)]
		if !ok1 || !ok2 {
			fail(w, errors.New("unknown model"))
			return
		}
		a.rom.SetFile(tf, append([]byte(nil), a.rom.File(sf)...))
		a.sprites = map[string][]byte{}
		a.extraDirty = true
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/models/raw", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		folder := r.URL.Query().Get("folder")
		fid, ok := a.rom.ByName[modelPath(folder)]
		if !ok {
			fail(w, errors.New("unknown model"))
			return
		}
		if r.Method == "POST" {
			b, err := body(r, 16<<20)
			if err != nil {
				fail(w, err)
				return
			}
			if narcFiles(b) == nil {
				fail(w, errors.New("that is not a .cbarc model archive"))
				return
			}
			a.rom.SetFile(fid, b)
			a.sprites = map[string][]byte{}
			a.extraDirty = true
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
		download(w, folder+".cbarc", "application/octet-stream", a.rom.File(fid))
	})
	mux.HandleFunc("/api/models/nsbmd", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		folder := r.URL.Query().Get("folder")
		c, err := a.rom.modelContainer(modelPath(folder))
		if err != nil {
			fail(w, err)
			return
		}
		if r.Method == "POST" {
			b, err := body(r, 16<<20)
			if err != nil {
				fail(w, err)
				return
			}
			nd, err := replaceBMD(c.data, b)
			if err != nil {
				fail(w, err)
				return
			}
			c.commit(nd)
			a.sprites = map[string][]byte{}
			a.extraDirty = true
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
		bm := findBMD(c.data)
		if bm == nil {
			fail(w, errors.New("no model"))
			return
		}
		download(w, folder+".nsbmd", "application/octet-stream", bm[:int(le.Uint32(bm[8:]))])
	})
	objFor := func(path string) ([]tri, error) {
		if strings.HasPrefix(path, "mapdata/flmap/") {
			parts := strings.Split(path, "/")
			base := "mapdata/flmap/" + parts[2] + "/" + parts[2]
			bmd := findBMD(loadBMDFile(a.rom, base+".nsbmd"))
			if bmd == nil {
				return nil, errors.New("no map model")
			}
			return buildModelEx(bmd, loadBMDFile(a.rom, base+".nsbtx"))
		}
		c, err := a.rom.modelContainer(path)
		if err != nil {
			return nil, err
		}
		return buildModel(findBMD(c.data))
	}
	mux.HandleFunc("/api/models/obj", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		folder := r.URL.Query().Get("folder")
		path := modelPath(folder)
		if r.URL.Query().Get("map") == "1" {
			path = "mapdata/flmap/" + folder + "/" + folder + ".nsbmd"
		}
		tris, err := objFor(path)
		if err != nil {
			fail(w, err)
			return
		}
		download(w, folder+"_obj.zip", "application/zip", objZip(tris, folder))
	})
	texTarget := func(q map[string][]string) (string, map[string]string) {
		folder := ""
		if v := q["folder"]; len(v) > 0 {
			folder = v[0]
		}
		if v := q["map"]; len(v) > 0 && v[0] == "1" {
			base := "mapdata/flmap/" + folder + "/" + folder
			return base + ".nsbtx", materialBinding(loadBMDFile(a.rom, base+".nsbmd"))
		}
		return modelPath(folder), nil
	}
	mux.HandleFunc("/api/models/textures", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		path, bind := texTarget(r.URL.Query())
		if !modelPathOK(path) {
			fail(w, errors.New("bad path"))
			return
		}
		c, err := a.rom.modelContainer(path)
		if err != nil {
			fail(w, err)
			return
		}
		if bind == nil {
			bind = materialBinding(c.data)
		}
		type T struct {
			TexInfo
			FormatName string `json:"formatName"`
		}
		var out []T
		for _, t := range listTextures(c.data, bind) {
			out = append(out, T{t, texFormatNames[t.Format]})
		}
		writeJSON(w, out)
	})
	mux.HandleFunc("/api/models/tex", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		path, bind := texTarget(r.URL.Query())
		if !modelPathOK(path) {
			fail(w, errors.New("bad path"))
			return
		}
		c, err := a.rom.modelContainer(path)
		if err != nil {
			fail(w, err)
			return
		}
		if bind == nil {
			bind = materialBinding(c.data)
		}
		name := r.URL.Query().Get("name")
		var ti *TexInfo
		for _, t := range listTextures(c.data, bind) {
			if t.Name == name {
				tt := t
				ti = &tt
			}
		}
		if ti == nil {
			fail(w, errors.New("texture not found"))
			return
		}
		if r.Method == "POST" {
			b, err := body(r, 8<<20)
			if err != nil {
				fail(w, err)
				return
			}
			if err := importTexturePNG(c.data, *ti, b); err != nil {
				fail(w, err)
				return
			}
			c.commit(c.data)
			a.sprites = map[string][]byte{}
			a.mapViews = map[string]mapView{}
			a.extraDirty = true
			writeJSON(w, map[string]bool{"ok": true})
			return
		}
		p := texturePNG(c.data, *ti)
		if p == nil {
			fail(w, errors.New("could not decode texture"))
			return
		}
		if r.URL.Query().Get("dl") == "1" {
			download(w, name+".png", "image/png", p)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(p)
	})

	mux.HandleFunc("/api/camera", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		if r.Method == "POST" {
			var req struct {
				Enabled bool    `json:"enabled"`
				Dist    float64 `json:"dist"`
				Tilt    float64 `json:"tilt"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				fail(w, err)
				return
			}
			st, err := a.game.SetCamera(req.Enabled, req.Dist, req.Tilt)
			if err != nil {
				fail(w, err)
				return
			}
			a.extraDirty = true
			writeJSON(w, st)
			return
		}
		writeJSON(w, a.game.Camera())
	})
	mux.HandleFunc("/api/music/tracks", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		seq, ok := seqByID(s, id)
		if !ok {
			fail(w, errors.New("unknown song"))
			return
		}
		sp, err := parseSeq(s.File(seq.FileID))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]interface{}{"tracks": sp.tracks, "bank": seq.Bank, "instruments": s.BankInstruments(seq.Bank), "seconds": math.Round(sp.tickTime(sp.end))})
	})
	mux.HandleFunc("/api/music/play", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		id, _ := strconv.Atoi(r.URL.Query().Get("id"))
		seq, ok := seqByID(s, id)
		if !ok {
			fail(w, errors.New("unknown song"))
			return
		}
		mute := map[int]bool{}
		for _, m := range strings.Split(r.URL.Query().Get("mute"), ",") {
			if v, err := strconv.Atoi(m); err == nil {
				mute[v] = true
			}
		}
		wav, err := s.RenderSeq(seq, mute, 180)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})
	mux.HandleFunc("/api/music/inst", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		q := r.URL.Query()
		bank, _ := strconv.Atoi(q.Get("bank"))
		prog, _ := strconv.Atoi(q.Get("prog"))
		key, err := strconv.Atoi(q.Get("key"))
		if err != nil {
			key = 60
		}
		wav, err := s.RenderInstrument(bank, prog, key)
		if err != nil {
			fail(w, err)
			return
		}
		w.Header().Set("Content-Type", "audio/wav")
		w.Write(wav)
	})
	mux.HandleFunc("/api/music/track", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID    int  `json:"id"`
			Track int  `json:"track"`
			Mute  bool `json:"mute"`
			Prog  int  `json:"prog"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		s, err := a.sdatLoad()
		if err != nil {
			fail(w, err)
			return
		}
		seq, ok := seqByID(s, req.ID)
		if !ok {
			fail(w, errors.New("unknown song"))
			return
		}
		n, err := s.EditTrack(seq, req.Track, req.Mute, req.Prog)
		if err != nil {
			fail(w, err)
			return
		}
		a.sdatCommit()
		writeJSON(w, map[string]int{"changed": n})
	})
	mux.HandleFunc("/api/chars", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		var field, battle []string
		for _, n := range a.rom.FilesUnder("flmodel/") {
			b := n[strings.LastIndex(n, "/")+1:]
			if strings.HasPrefix(b, "f_") && strings.HasSuffix(b, ".narc") {
				field = append(field, n)
			}
		}
		for _, n := range a.rom.FilesUnder("model/btlchr/pc/") {
			if strings.HasSuffix(n, ".cbarc") {
				battle = append(battle, n)
			}
		}
		writeJSON(w, map[string]interface{}{"field": field, "battle": battle})
	})
	mux.HandleFunc("/api/chars/swap", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Target string `json:"target"`
			Source string `json:"source"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		ok := func(p string) bool {
			return strings.HasPrefix(p, "flmodel/") || strings.HasPrefix(p, "model/btlchr/pc/")
		}
		tf, ok1 := a.rom.ByName[req.Target]
		sf, ok2 := a.rom.ByName[req.Source]
		if !ok1 || !ok2 || !ok(req.Target) || !ok(req.Source) {
			fail(w, errors.New("unknown model"))
			return
		}
		a.rom.SetFile(tf, append([]byte(nil), a.rom.File(sf)...))
		a.sprites = map[string][]byte{}
		a.extraDirty = true
		writeJSON(w, map[string]bool{"ok": true})
	})
	mux.HandleFunc("/api/sprite2", func(w http.ResponseWriter, r *http.Request) {
		path := r.URL.Query().Get("path")
		size, _ := strconv.Atoi(r.URL.Query().Get("s"))
		if size < 32 || size > 512 {
			size = 128
		}
		a.mu.Lock()
		rom := a.rom
		key := path + "@" + strconv.Itoa(size)
		b, ok := a.sprites[key]
		a.mu.Unlock()
		if rom == nil || !(strings.HasPrefix(path, "model/") || strings.HasPrefix(path, "flmodel/")) {
			http.NotFound(w, r)
			return
		}
		if !ok {
			var err error
			b, err = RenderEnemyModel(rom, path, size)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			a.mu.Lock()
			a.sprites[key] = b
			a.mu.Unlock()
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(b)
	})
	mux.HandleFunc("/api/skips", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		if r.Method == "POST" {
			var req struct {
				FastText  bool `json:"fastText"`
				SkipIntro bool `json:"skipIntro"`
			}
			json.NewDecoder(r.Body).Decode(&req)
			if err := a.game.SetFastText(req.FastText); err != nil {
				fail(w, err)
				return
			}
			if err := a.game.SetSkipIntro(req.SkipIntro); err != nil {
				fail(w, err)
				return
			}
			a.extraDirty = true
		}
		writeJSON(w, a.game.Skips())
	})
	mux.HandleFunc("/api/items", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		g := a.game
		kfid := a.rom.ByName["data/msg/msg_kernel.dat1"]
		if r.Method == "POST" {
			var req struct {
				Items     []Item            `json:"items"`
				Abilities []Ability         `json:"abilities"`
				Names     map[string]string `json:"names"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				fail(w, err)
				return
			}
			if err := g.loadArm9(); err != nil {
				fail(w, err)
				return
			}
			g.SetItems(req.Items)
			g.SetAbilities(req.Abilities)
			if len(req.Names) > 0 {
				t, err := parseMsg(a.rom.File(kfid))
				if err != nil {
					fail(w, err)
					return
				}
				strs := t.texts()
				for k, v := range req.Names {
					idx, err := strconv.Atoi(k)
					if err != nil || idx < 0 || idx >= len(strs) {
						continue
					}
					old := ""
					if strs[idx] != nil {
						old = *strs[idx]
					}
					prefix := ""
					if rs := []rune(old); len(rs) > 0 && rs[0] >= 0xF100 && rs[0] <= 0xF1FF {
						prefix = string(rs[0])
					}
					if strings.HasPrefix(old, "{F1") && len(old) >= 6 {
						prefix = old[:6]
					}
					nv := prefix + v
					strs[idx] = &nv
				}
				nb, err := msgRebuild(a.rom.File(kfid), strs)
				if err != nil {
					fail(w, err)
					return
				}
				a.rom.SetFile(kfid, nb)
				if k2, err := msgStrings(nb); err == nil {
					for i := range g.Items {
						g.Items[i] = at(k2, 181+i)
					}
					for i := range g.Abilities {
						g.Abilities[i] = at(k2, 1015+i)
					}
					g.Items[0], g.Abilities[0] = "(none)", "(none)"
				}
			}
			a.extraDirty = true
		}
		items, err := g.ItemList()
		if err != nil {
			fail(w, err)
			return
		}
		abs, _ := g.Abilities2()
		writeJSON(w, map[string]interface{}{"items": items, "abilities": abs})
	})
	mux.HandleFunc("/api/maps", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		writeJSON(w, a.mapFolders())
	})
	mux.HandleFunc("/api/map/view", func(w http.ResponseWriter, r *http.Request) {
		folder := r.URL.Query().Get("folder")
		a.mu.Lock()
		if a.rom == nil {
			a.mu.Unlock()
			http.NotFound(w, r)
			return
		}
		v, ok := a.mapViews[folder]
		rom := a.rom
		a.mu.Unlock()
		if !ok {
			p, b, err := RenderMapTop(rom, folder, 1024)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			v = mapView{p, b}
			a.mu.Lock()
			a.mapViews[folder] = v
			a.mu.Unlock()
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(v.png)
	})
	mux.HandleFunc("/api/map/info", func(w http.ResponseWriter, r *http.Request) {
		folder := r.URL.Query().Get("folder")
		a.mu.Lock()
		if a.rom == nil {
			a.mu.Unlock()
			fail(w, errors.New("open a ROM first"))
			return
		}
		v, ok := a.mapViews[folder]
		rom := a.rom
		a.mu.Unlock()
		if !ok {
			p, b, err := RenderMapTop(rom, folder, 1024)
			if err != nil {
				fail(w, err)
				return
			}
			v = mapView{p, b}
			a.mu.Lock()
			a.mapViews[folder] = v
			a.mu.Unlock()
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		f, _, err := a.instFor(folder)
		res := map[string]interface{}{"bounds": v.b}
		if err == nil {
			res["kinds"] = f.Kinds
			res["recs"] = f.Recs
		} else {
			res["kinds"] = []InstKind{}
			res["recs"] = []InstRec{}
			res["instError"] = err.Error()
		}
		writeJSON(w, res)
	})
	mux.HandleFunc("/api/map/kinds", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		if a.allKinds == nil {
			seen := map[string]uint32{}
			for _, folder := range a.mapFolders() {
				if f, _, err := a.instFor(folder); err == nil {
					for _, k := range f.Kinds {
						seen[k.Name] = k.Type
					}
				}
			}
			for n, t := range seen {
				a.allKinds = append(a.allKinds, InstKind{Type: t, Name: n})
			}
			sort.Slice(a.allKinds, func(i, j int) bool { return a.allKinds[i].Name < a.allKinds[j].Name })
		}
		writeJSON(w, a.allKinds)
	})
	mux.HandleFunc("/api/map/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Folder string `json:"folder"`
			Kinds  []struct {
				Type uint32 `json:"type"`
				Name string `json:"name"`
				Src  int    `json:"src"`
			} `json:"kinds"`
			Recs []struct {
				InstRec
				Src int `json:"src"`
			} `json:"recs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if !need(w) {
			return
		}
		f, fid, err := a.instFor(req.Folder)
		if err != nil {
			fail(w, err)
			return
		}
		if len(f.Kinds) == 0 {
			fail(w, errors.New("this map has no object list to extend"))
			return
		}
		n := len(f.Kinds)
		order := make([]int, 0, len(req.Kinds))
		var added []int
		for i, k := range req.Kinds {
			if len(k.Name) == 0 || len(k.Name) > 40 {
				fail(w, errors.New("bad object name"))
				return
			}
			if k.Src >= 0 && k.Src < n {
				if k.Src != n-1 {
					order = append(order, i)
				}
			} else {
				added = append(added, i)
			}
		}
		order = append(order, added...)
		for i, k := range req.Kinds {
			if k.Src == n-1 {
				order = append(order, i)
			}
		}
		if len(order) != len(req.Kinds) {
			fail(w, errors.New("object types do not match this map"))
			return
		}
		remap := make([]int, len(req.Kinds))
		nf := &InstFile{Header: f.Header}
		between := f.Kinds[0].Gap
		if n == 1 {
			between = f.Kinds[n-1].Gap
		}
		for pos, i := range order {
			k := req.Kinds[i]
			remap[i] = pos
			nk := InstKind{Type: k.Type, Name: k.Name, Gap: between}
			if k.Src >= 0 && k.Src < n {
				nk.Gap = f.Kinds[k.Src].Gap
			}
			nf.Kinds = append(nf.Kinds, nk)
		}
		var tmpl []byte
		if len(f.Recs) > 0 {
			tmpl = f.Recs[0].Raw
		} else {
			tmpl = make([]byte, 0x4c)
			for i := 0x44; i < 0x4c; i++ {
				tmpl[i] = 0xFF
			}
		}
		for _, rc := range req.Recs {
			nr := rc.InstRec
			if nr.Kind < 0 || nr.Kind >= len(req.Kinds) {
				fail(w, errors.New("object with unknown type"))
				return
			}
			nr.Kind = remap[nr.Kind]
			if rc.Src >= 0 && rc.Src < len(f.Recs) {
				nr.Raw = f.Recs[rc.Src].Raw
			} else {
				nr.Raw = tmpl
				if nr.Flag == 0 {
					nr.Flag = 1
				}
			}
			nf.Recs = append(nf.Recs, nr)
		}
		a.rom.SetFile(fid, lz40Encode(nf.Build()))
		a.extraDirty = true
		writeJSON(w, map[string]int{"objects": len(nf.Recs)})
	})
}
