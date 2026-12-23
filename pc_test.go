package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func wr(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func acf(id, name, dir, flags string) string {
	return "\"AppState\"\n{\n\t\"appid\"\t\t\"" + id + "\"\n\t\"Universe\"\t\t\"1\"\n\t\"name\"\t\t\"" + name + "\"\n\t\"StateFlags\"\t\t\"" + flags + "\"\n\t\"installdir\"\t\t\"" + dir + "\"\n\t\"UserConfig\"\n\t{\n\t\t\"name\"\t\t\"wrong\"\n\t}\n}\n"
}

func TestSteam(t *testing.T) {
	root, lib2 := filepath.Join(t.TempDir(), "Steam"), filepath.Join(t.TempDir(), "Games [SSD]", "SteamLibrary")
	wr(t, filepath.Join(root, "steamapps", "libraryfolders.vdf"), "\"libraryfolders\"\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\""+strings.ReplaceAll(root, `\`, `\\`)+"\"\n\t}\n\t\"1\"\n\t{\n\t\t\"path\"\t\t\""+strings.ReplaceAll(lib2, `\`, `\\`)+"\"\n\t\t\"label\"\t\t\"\"\n\t}\n}\n")
	wr(t, filepath.Join(root, "steamapps", "appmanifest_220.acf"), acf("220", "Half-Life 2", "Half-Life 2", "4"))
	wr(t, filepath.Join(root, "steamapps", "common", "Half-Life 2", "hl2.exe"), "x")
	wr(t, filepath.Join(root, "steamapps", "appmanifest_228980.acf"), acf("228980", "Steamworks Common Redistributables", "Steamworks Shared", "4"))
	wr(t, filepath.Join(root, "steamapps", "common", "Steamworks Shared", "x"), "x")
	wr(t, filepath.Join(root, "steamapps", "appmanifest_1493710.acf"), acf("1493710", "Proton Experimental", "Proton - Experimental", "4"))
	wr(t, filepath.Join(root, "steamapps", "common", "Proton - Experimental", "x"), "x")
	wr(t, filepath.Join(root, "steamapps", "appmanifest_999.acf"), acf("999", "Half Downloaded", "Half", "1026"))
	wr(t, filepath.Join(root, "steamapps", "common", "Half", "x"), "x")
	wr(t, filepath.Join(root, "steamapps", "appmanifest_555.acf"), acf("555", "Folder Gone", "Gone", "4"))
	wr(t, filepath.Join(lib2, "steamapps", "appmanifest_1145360.acf"), acf("1145360", "Hades™", "Hades", "4"))
	wr(t, filepath.Join(lib2, "steamapps", "common", "Hades", "x64", "Hades.exe"), "x")
	wr(t, filepath.Join(root, "appcache", "librarycache", "220_header.jpg"), "old layout")
	wr(t, filepath.Join(root, "appcache", "librarycache", "220_logo.png"), "logo")
	wr(t, filepath.Join(root, "appcache", "librarycache", "1145360", "library_600x900.jpg"), "tall")
	wr(t, filepath.Join(root, "appcache", "librarycache", "1145360", "a1b2c3", "library_hero.jpg"), "new layout")

	gs := steamGames(root)
	got := map[string]*Game{}
	for _, g := range gs {
		got[g.Title] = g
	}
	if len(gs) != 2 || got["Half-Life 2"] == nil || got["Hades"] == nil {
		t.Fatalf("games: %v", got)
	}
	h, d := got["Half-Life 2"], got["Hades"]
	if h.Path != "steam://rungameid/220" || !strings.HasSuffix(h.Image, "220_header.jpg") || !strings.HasSuffix(h.Marquee, "220_logo.png") || h.Dirs[0] != filepath.Join(root, "steamapps", "common", "Half-Life 2") {
		t.Fatalf("hl2: %+v", h)
	}
	if !strings.HasSuffix(d.Image, "library_hero.jpg") || d.Dirs[0] != filepath.Join(lib2, "steamapps", "common", "Hades") || d.Sys != "steam" {
		t.Fatalf("hades: %+v", d)
	}
}

func TestXboxAndGOG(t *testing.T) {
	base := t.TempDir()
	rootA := filepath.Join(base, "WindowsApps", "Microsoft.HaloGame_1.2.3.0_x64__8wekyb3d8bbwe")
	wr(t, filepath.Join(rootA, "MicrosoftGame.config"), "\xef\xbb\xbf<?xml version=\"1.0\" encoding=\"utf-8\"?>\n<Game configVersion=\"1\">\n <Identity Name=\"Microsoft.HaloGame\" Publisher=\"CN=x\" Version=\"1.2.3.0\"/>\n <ExecutableList><Executable Name=\"halo.exe\" Id=\"Game\"/></ExecutableList>\n <ShellVisuals DefaultDisplayName=\"Halo Infinite\" Square150x150Logo=\"Assets\\Logo.png\" SplashScreenImage=\"Assets\\Splash.png\"/>\n</Game>")
	wr(t, filepath.Join(rootA, "AppxManifest.xml"), "<?xml version=\"1.0\"?><Package xmlns=\"http://schemas.microsoft.com/appx/manifest/foundation/windows10\"><Applications><Application Id=\"HaloApp\" Executable=\"halo.exe\"/></Applications></Package>")
	wr(t, filepath.Join(rootA, "Assets", "Logo.scale-100.png"), "s")
	wr(t, filepath.Join(rootA, "Assets", "Logo.scale-200.png"), "b")
	// UTF-16, name only in the registry, no manifest
	rootB := filepath.Join(base, "WindowsApps", "Studio.Sea_3.0.0.0_x64__abcdefgh12345")
	u := utf16.Encode([]rune("<?xml version=\"1.0\" encoding=\"utf-16\"?><Game><Identity Name=\"Studio.Sea\"/><ExecutableList><Executable Name=\"sea.exe\" Id=\"SeaMain\"/></ExecutableList><ShellVisuals DefaultDisplayName=\"ms-resource:AppName\" StoreLogo=\"StoreLogo.png\"/></Game>"))
	raw := []byte{0xFF, 0xFE}
	for _, c := range u {
		raw = append(raw, byte(c), byte(c>>8))
	}
	os.MkdirAll(rootB, 0o755)
	os.WriteFile(filepath.Join(rootB, "MicrosoftGame.config"), raw, 0o644)
	wr(t, filepath.Join(rootB, "StoreLogo.png"), "x")
	rootC := filepath.Join(base, "WindowsApps", "Microsoft.WindowsCalculator_11.0.0.0_x64__8wekyb3d8bbwe") // an app, not a game
	wr(t, filepath.Join(rootC, "AppxManifest.xml"), "<Package/>")
	rootD := filepath.Join(base, "WindowsApps", "Nameless.Game_1.0.0.0_x64__zzzz") // no readable title anywhere
	wr(t, filepath.Join(rootD, "MicrosoftGame.config"), "<Game><Identity Name=\"Nameless.Game\"/><ShellVisuals DefaultDisplayName=\"ms-resource:X\"/></Game>")

	gs := xboxGames([]pcPkg{
		{"Microsoft.HaloGame_1.2.3.0_x64__8wekyb3d8bbwe", rootA, "@{Microsoft.HaloGame?ms-resource://x}"},
		{"Studio.Sea_3.0.0.0_x64__abcdefgh12345", rootB, "Sea of Something"},
		{"Microsoft.WindowsCalculator_11.0.0.0_x64__8wekyb3d8bbwe", rootC, "Calculator"},
		{"Nameless.Game_1.0.0.0_x64__zzzz", rootD, "@{x}"},
		{"Broken", "", ""},
	}, map[string]string{"microsoft.halogame": `X:\XboxGames\Halo Infinite\Content`})
	if len(gs) != 2 {
		t.Fatalf("xbox count %d: %+v", len(gs), gs)
	}
	a, b := gs[0], gs[1]
	if a.Title != "Halo Infinite" || a.Path != `shell:AppsFolder\Microsoft.HaloGame_8wekyb3d8bbwe!HaloApp` || !strings.HasSuffix(a.Image, "Logo.scale-200.png") || len(a.Dirs) != 2 || a.Sys != "xboxapp" {
		t.Fatalf("halo: %+v", a)
	}
	if b.Title != "Sea of Something" || b.Path != `shell:AppsFolder\Studio.Sea_abcdefgh12345!SeaMain` || !strings.HasSuffix(b.Image, "StoreLogo.png") {
		t.Fatalf("sea: %+v", b)
	}

	exe := filepath.Join(base, "GOG Games", "Witcher", "bin", "witcher.exe")
	wr(t, exe, "x")
	gg := gogGames([]gogEntry{
		{ID: "1207658924", Name: "The Witcher®: Enhanced Edition", Exe: exe, Dir: filepath.Join(base, "GOG Games", "Witcher"), Args: `-fullscreen "-lang en"`},
		{ID: "1207658925", Name: "The Witcher - Soundtrack", Exe: exe, DependsOn: "1207658924"},
		{ID: "5", Name: "Uninstalled", Exe: filepath.Join(base, "nope.exe")},
	})
	if len(gg) != 1 || gg[0].Title != "The Witcher: Enhanced Edition" || gg[0].Sys != "gog" || gg[0].Dirs[0] != filepath.Join(base, "GOG Games", "Witcher") {
		t.Fatalf("gog: %+v", gg)
	}
	if a := splitArgs(gg[0].Args); len(a) != 2 || a[1] != "-lang en" {
		t.Fatalf("args: %q", a)
	}
}

// A store game's session lasts for as long as a program from its folder is running.
func TestPCSession(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses the non-Windows fake process and store backend; real store launches are tested by hand")
	}
	dir := t.TempDir()
	flag := filepath.Join(dir, "running")
	t.Setenv("JOLLYCADE_FAKE_RUNNING", flag)
	a := &App{dir: dir, byID: map[string]*Game{}, subs: map[chan string]bool{}}
	a.st.Plays = map[string]*PlayStat{}
	os.MkdirAll(filepath.Join(dir, "data"), 0o755)
	g := pcGame("steam", "220", "Half-Life 2", "steam://rungameid/220", dir)
	a.setGames(a.withPCList([]*Game{g}), nil)
	if err := a.launch(g.ID, "fresh"); err != nil {
		t.Fatal(err)
	}
	s := a.session()
	if s == nil || !s.pc || a.launch(g.ID, "fresh") == nil {
		t.Fatal("session not started, or a second launch was allowed")
	}
	time.Sleep(1500 * time.Millisecond) // the store is still starting the game: the session must wait
	select {
	case <-s.done:
		t.Fatal("ended before the game appeared")
	default:
	}
	os.WriteFile(flag, nil, 0o644)
	time.Sleep(2500 * time.Millisecond)
	if len(s.livePIDs()) == 0 {
		t.Fatal("running game not seen")
	}
	a.openMenu(s)
	if s.suspended {
		t.Fatal("a store game must never be frozen")
	}
	a.closeMenu(s)
	os.Rename(flag, flag+".gone") // the player quits the game
	select {
	case <-s.done:
	case <-time.After(8 * time.Second):
		t.Fatal("did not notice the game closing")
	}
	// watchPC clears the session just after closing s.done
	for end := time.Now().Add(2 * time.Second); a.session() != nil && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if a.session() != nil || a.st.Plays[g.ID].N != 1 {
		t.Fatalf("session not cleared or play not counted: %+v", a.st.Plays[g.ID])
	}
	// cancelling a game that never appeared
	if err := a.launch(g.ID, "fresh"); err != nil {
		t.Fatal(err)
	}
	s = a.session()
	a.exitGame()
	select {
	case <-s.done:
	case <-time.After(4 * time.Second):
		t.Fatal("cancel did not end the session")
	}
}

func TestStoresStayOutOfRomFoldersAndCache(t *testing.T) {
	a := &App{dir: t.TempDir()}
	for _, n := range []string{"steam", "Steam", "gog", "xboxapp", "Xbox"} {
		if a.resolveFolder(filepath.Join("/roms", n)) != nil {
			t.Fatalf("ROM folder %q was taken for a game store", n)
		}
	}
	if a.resolveFolder("/roms/snes") == nil || a.resolveFolder("/roms/Super Nintendo") == nil {
		t.Fatal("ROM folders broke")
	}
	os.MkdirAll(a.p("data"), 0o755)
	rom := &Game{ID: "r1", Sys: "snes", Path: "/roms/snes/x.sfc", Title: "X", Key: "x", Sort: "x"}
	pc := pcGame("gog", "1", "Y", "/y.exe", "/y")
	a.setGames([]*Game{rom, pc}, nil)
	a.saveCache()
	b := &App{dir: a.dir, byID: map[string]*Game{}}
	b.loadCache()
	if len(b.games) != 1 || b.games[0].ID != "r1" {
		t.Fatalf("cache held %d games", len(b.games))
	}
}
