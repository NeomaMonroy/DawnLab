package main

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed web/index.html
var webFS embed.FS

type Config struct {
	LastROM string         `json:"lastRom"`
	LastOut string         `json:"lastOut"`
	Models  map[int]string `json:"models"`
}

type App struct {
	mu         sync.Mutex
	game       *Game
	rom        *ROM
	cfg        Config
	cfgPath    string
	sprites    map[string][]byte
	lastPing   time.Time
	sdat       *SDAT
	extraDirty bool
	mapViews   map[string]mapView
	allKinds   []InstKind
}

func (a *App) loadConfig() {
	dir, _ := os.UserConfigDir()
	if dir == "" {
		dir = filepath.Join(os.Getenv("HOME"), ".config")
	}
	a.cfgPath = filepath.Join(dir, "dawnlab", "config.json")
	b, err := os.ReadFile(a.cfgPath)
	if err == nil {
		json.Unmarshal(b, &a.cfg)
	}
	if a.cfg.Models == nil {
		a.cfg.Models = map[int]string{}
	}
}

func (a *App) saveConfig() {
	os.MkdirAll(filepath.Dir(a.cfgPath), 0755)
	b, _ := json.MarshalIndent(a.cfg, "", "  ")
	os.WriteFile(a.cfgPath, b, 0644)
}

func (a *App) models() map[int]string {
	m := defaultModels()
	for k, v := range a.cfg.Models {
		m[k] = v
	}
	return m
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(400)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func (a *App) payload() map[string]interface{} {
	var folders []string
	for _, n := range a.rom.FilesUnder("model/btlchr/en/") {
		if strings.HasSuffix(n, ".cbarc") {
			parts := strings.Split(n, "/")
			folders = append(folders, parts[len(parts)-2])
		}
	}
	sort.Strings(folders)
	return map[string]interface{}{
		"rom":          a.rom.Path,
		"enemies":      a.game.Enemies,
		"groups":       a.game.Groups,
		"tables":       a.game.Tables,
		"areas":        a.game.Areas,
		"abilities":    a.game.Abilities,
		"abilityDesc":  a.game.AbilDesc,
		"items":        a.game.Items,
		"models":       a.models(),
		"modelFolders": folders,
		"suggestOut":   a.suggestOut(),
	}
}

func (a *App) suggestOut() string {
	if a.rom == nil {
		return ""
	}
	if a.cfg.LastOut != "" && a.cfg.LastOut != a.rom.Path {
		return a.cfg.LastOut
	}
	dir := filepath.Dir(a.rom.Path)
	base := strings.TrimSuffix(filepath.Base(a.rom.Path), filepath.Ext(a.rom.Path))
	if strings.HasSuffix(base, " [Hard]") {
		return a.rom.Path
	}
	return filepath.Join(dir, base+" [Hard].nds")
}

func (a *App) open(path string) error {
	path = strings.TrimSpace(path)
	if strings.HasPrefix(path, "file://") {
		path = strings.TrimPrefix(path, "file://")
	}
	r, err := LoadROM(path)
	if err != nil {
		return err
	}
	g, err := LoadGame(r)
	if err != nil {
		return err
	}
	a.rom, a.game = r, g
	a.sprites = map[string][]byte{}
	a.sdat = nil
	a.extraDirty = false
	a.mapViews = map[string]mapView{}
	a.allKinds = nil
	a.cfg.LastROM = path
	a.saveConfig()
	return nil
}

func pickFile(save bool, start string) (string, error) {
	args := []string{"--file-selection", "--title=DawnLab"}
	if save {
		args = append(args, "--save", "--confirm-overwrite")
	}
	if start != "" {
		args = append(args, "--filename="+start)
	}
	args = append(args, "--file-filter=Nintendo DS ROM | *.nds *.NDS", "--file-filter=All files | *")
	if _, err := exec.LookPath("zenity"); err == nil {
		out, err := exec.Command("zenity", args...).Output()
		if err != nil {
			return "", errors.New("cancelled")
		}
		return strings.TrimSpace(string(out)), nil
	}
	if _, err := exec.LookPath("kdialog"); err == nil {
		mode := "--getopenfilename"
		if save {
			mode = "--getsavefilename"
		}
		out, err := exec.Command("kdialog", mode, start, "*.nds").Output()
		if err != nil {
			return "", errors.New("cancelled")
		}
		return strings.TrimSpace(string(out)), nil
	}
	return "", errors.New("no file dialog found, type the path instead")
}

func (a *App) routes() *http.ServeMux {
	mux := http.NewServeMux()
	a.routes2(mux)
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		b, _ := webFS.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(b)
	})
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.lastPing = time.Now()
		a.mu.Unlock()
		w.Write([]byte("ok"))
	})
	mux.HandleFunc("/api/state", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.game == nil {
			writeJSON(w, map[string]interface{}{"loaded": false, "lastRom": a.cfg.LastROM})
			return
		}
		p := a.payload()
		p["loaded"] = true
		writeJSON(w, p)
	})
	mux.HandleFunc("/api/browse", func(w http.ResponseWriter, r *http.Request) {
		save := r.URL.Query().Get("save") == "1"
		p, err := pickFile(save, r.URL.Query().Get("start"))
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, map[string]string{"path": p})
	})
	mux.HandleFunc("/api/open", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Path string }
		json.NewDecoder(r.Body).Decode(&req)
		a.mu.Lock()
		defer a.mu.Unlock()
		if err := a.open(req.Path); err != nil {
			fail(w, err)
			return
		}
		p := a.payload()
		p["loaded"] = true
		writeJSON(w, p)
	})
	mux.HandleFunc("/api/save", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enemies []Enemy    `json:"enemies"`
			Groups  []Group    `json:"groups"`
			Tables  []EncTable `json:"tables"`
			Out     string     `json:"out"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, err)
			return
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		if a.game == nil {
			fail(w, errors.New("no ROM loaded"))
			return
		}
		out := strings.TrimSpace(req.Out)
		if out == "" {
			fail(w, errors.New("choose where to save the new ROM"))
			return
		}
		if !strings.HasSuffix(strings.ToLower(out), ".nds") {
			out += ".nds"
		}
		src, _ := filepath.Abs(a.rom.Path)
		dst, _ := filepath.Abs(out)
		orig := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
		if src == dst && !strings.HasSuffix(orig, " [Hard]") {
			fail(w, errors.New("that is your original ROM, pick a different file name so the original stays safe"))
			return
		}
		a.game.Apply(req.Enemies, req.Groups, req.Tables)
		if err := a.game.Save(dst); err != nil {
			fail(w, err)
			return
		}
		a.cfg.LastOut = dst
		a.extraDirty = false
		a.saveConfig()
		writeJSON(w, map[string]string{"saved": dst})
	})
	mux.HandleFunc("/api/model", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int    `json:"id"`
			Folder string `json:"folder"`
		}
		json.NewDecoder(r.Body).Decode(&req)
		a.mu.Lock()
		defer a.mu.Unlock()
		if req.Folder == "" {
			delete(a.cfg.Models, req.ID)
		} else {
			a.cfg.Models[req.ID] = req.Folder
		}
		a.saveConfig()
		writeJSON(w, a.models())
	})
	mux.HandleFunc("/sprite/", func(w http.ResponseWriter, r *http.Request) {
		folder := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/sprite/"), ".png")
		size, _ := strconv.Atoi(r.URL.Query().Get("s"))
		if size < 32 || size > 512 {
			size = 128
		}
		a.mu.Lock()
		rom := a.rom
		key := fmt.Sprintf("%s@%d", folder, size)
		b, ok := a.sprites[key]
		a.mu.Unlock()
		if rom == nil {
			http.NotFound(w, r)
			return
		}
		if !ok {
			var err error
			b, err = RenderEnemyModel(rom, modelPath(folder), size)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			a.mu.Lock()
			a.sprites[key] = b
			a.mu.Unlock()
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(b)
	})
	return mux
}

func openWindow(url string) {
	if b := strings.TrimSpace(os.Getenv("DAWNLAB_BROWSER")); b != "" {
		f := strings.Fields(b)
		cmd := exec.Command(f[0], append(f[1:], url)...)
		if cmd.Start() == nil {
			go cmd.Wait()
			return
		}
	}
	app := "--app=" + url
	if runtime.GOOS == "windows" {
		var paths []string
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
			base := os.Getenv(env)
			if base == "" {
				continue
			}
			paths = append(paths,
				filepath.Join(base, "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
				filepath.Join(base, "Google", "Chrome", "Application", "chrome.exe"),
				filepath.Join(base, "Microsoft", "Edge", "Application", "msedge.exe"),
				filepath.Join(base, "Vivaldi", "Application", "vivaldi.exe"),
				filepath.Join(base, "Chromium", "Application", "chrome.exe"))
		}
		for _, p := range paths {
			if _, err := os.Stat(p); err == nil {
				cmd := exec.Command(p, app)
				if cmd.Start() == nil {
					go cmd.Wait()
					return
				}
			}
		}
		cmd := exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
		if cmd.Start() == nil {
			go cmd.Wait()
			return
		}
		fmt.Println("Open this address in your browser:", url)
		return
	}
	native := [][]string{
		{"brave-browser", app},
		{"brave", app},
		{"chromium", app},
		{"chromium-browser", app},
		{"google-chrome", app},
		{"google-chrome-stable", app},
		{"microsoft-edge", app},
		{"microsoft-edge-stable", app},
		{"vivaldi", app},
		{"vivaldi-stable", app},
		{"opera", app},
		{"firefox", "--new-window", url},
		{"firefox-esr", "--new-window", url},
		{"librewolf", "--new-window", url},
		{"waterfox", "--new-window", url},
		{"falkon", url},
		{"epiphany", url},
		{"midori", url},
	}
	flat := [][]string{
		{"com.brave.Browser", app},
		{"org.chromium.Chromium", app},
		{"com.google.Chrome", app},
		{"com.microsoft.Edge", app},
		{"com.vivaldi.Vivaldi", app},
		{"io.github.ungoogled_software.ungoogled_chromium", app},
		{"org.mozilla.firefox", "--new-window", url},
		{"io.gitlab.librewolf-community", "--new-window", url},
	}
	start := func(name string, args ...string) bool {
		cmd := exec.Command(name, args...)
		if cmd.Start() != nil {
			return false
		}
		go cmd.Wait()
		return true
	}
	_, hasFlatpak := exec.LookPath("flatpak")
	if hasFlatpak == nil && exec.Command("flatpak", "info", "com.brave.Browser").Run() == nil {
		if start("flatpak", "run", "com.brave.Browser", app, "--new-window") {
			return
		}
	}
	for _, t := range native {
		if _, err := exec.LookPath(t[0]); err == nil && start(t[0], t[1:]...) {
			return
		}
	}
	if hasFlatpak == nil {
		for _, t := range flat {
			if exec.Command("flatpak", "info", t[0]).Run() == nil && start("flatpak", append([]string{"run", t[0]}, t[1:]...)...) {
				return
			}
		}
	}
	for _, t := range [][]string{{"xdg-open", url}, {"gio", "open", url}, {"sensible-browser", url}, {"x-www-browser", url}, {"exo-open", url}} {
		if _, err := exec.LookPath(t[0]); err == nil && start(t[0], t[1:]...) {
			return
		}
	}
	fmt.Println("Open this address in your browser:", url)
}

func main() {
	if len(os.Args) > 2 && os.Args[1] == "--selftest" {
		selftest(os.Args[2])
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "--render" {
		rendertest(os.Args[2], os.Args[3:])
		return
	}
	if len(os.Args) > 4 && os.Args[1] == "--rend2" {
		rend2(os.Args[2], os.Args[3], os.Args[4])
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "--ffrom" {
		ffROM(os.Args[2], os.Args[3])
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "--a9" {
		a9Probe(os.Args[2], os.Args[3])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--nodes" {
		nodesProbe(os.Args[2])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--snd2" {
		snd2Probe(os.Args[2])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--wm" {
		if len(os.Args) == 6 {
			tx, _ := strconv.Atoi(os.Args[3])
			tz, _ := strconv.Atoi(os.Args[4])
			wmTop(os.Args[2], tx, tz, os.Args[5])
		} else if len(os.Args) > 9 {
			tx, _ := strconv.Atoi(os.Args[3])
			tz, _ := strconv.Atoi(os.Args[4])
			d, _ := strconv.ParseFloat(os.Args[6], 64)
			pd, _ := strconv.ParseFloat(os.Args[7], 64)
			ox, _ := strconv.ParseFloat(os.Args[8], 64)
			oz, _ := strconv.ParseFloat(os.Args[9], 64)
			wmPreview(os.Args[2], tx, tz, os.Args[5], d, pd, ox, oz)
		} else {
			wmBest(os.Args[2])
		}
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--textcheck" {
		textCheck(os.Args[2])
		return
	}
	if len(os.Args) > 4 && os.Args[1] == "--bootprobe" {
		bootProbe(os.Args[2], os.Args[3], os.Args[4])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--kinds" {
		kindNames(os.Args[2])
		return
	}
	if len(os.Args) > 3 && os.Args[1] == "--maptest" {
		mapTest(os.Args[2], os.Args[3])
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "--probe-inst" {
		probeInst(os.Args[2])
		return
	}
	a := &App{sprites: map[string][]byte{}, mapViews: map[string]mapView{}, lastPing: time.Now()}
	a.loadConfig()
	for _, arg := range os.Args[1:] {
		if strings.HasSuffix(strings.ToLower(arg), ".nds") {
			if err := a.open(arg); err != nil {
				fmt.Println(err)
			}
		}
	}
	if a.game == nil && a.cfg.LastROM != "" {
		a.open(a.cfg.LastROM)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	url := fmt.Sprintf("http://127.0.0.1:%d/", ln.Addr().(*net.TCPAddr).Port)
	go func() {
		time.Sleep(15 * time.Second)
		for {
			time.Sleep(5 * time.Second)
			a.mu.Lock()
			idle := time.Since(a.lastPing)
			a.mu.Unlock()
			if idle > 150*time.Second {
				os.Exit(0)
			}
		}
	}()
	openWindow(url)
	fmt.Println("DawnLab running at", url)
	http.Serve(ln, a.routes())
}
