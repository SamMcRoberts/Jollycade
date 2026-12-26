package main

// Polycade's own game list. On a Polycade, the AGS app keeps a title, description,
// artwork, a marquee and sometimes a trailer for every game it has seen, in
// %AppData%\Polycade AGS\games.json, keyed by the ROM's full path. The art files
// themselves sit under %AppData%\polycade\assets. Jollycade reads the list in place
// and never writes to it. It only fills in what a gamelist.xml or media folder next
// to the ROMs did not give.

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
)

type pcMeta struct {
	Title, Desc, Dev, Pub string
	Year                  int
	Image, Marquee, Video string
	Logo, Bezel           string
}

var (
	pcMetaMu  sync.Mutex
	pcMetaMap map[string]*pcMeta // lower-case clean ROM path -> metadata
)

// polycadeGameList is where Polycade AGS keeps its game list, when it is installed.
func polycadeGameList() string {
	d, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "Polycade AGS", "games.json")
}

func jsonStr(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// fileIfExists returns p when it names a file, else "". The list can point at art
// that Polycade has not downloaded (yet), and a tile with a broken picture is worse
// than one with none.
func fileIfExists(p string) string {
	if p == "" {
		return ""
	}
	if st, err := os.Stat(p); err == nil && !st.IsDir() {
		return p
	}
	return ""
}

// loadPolycadeMeta reads the list once per scan. With off set, or without a
// Polycade install, the map is empty and the scan is unchanged.
func loadPolycadeMeta(off bool) {
	m := map[string]*pcMeta{}
	defer func() {
		pcMetaMu.Lock()
		pcMetaMap = m
		pcMetaMu.Unlock()
	}()
	if off {
		return
	}
	path := polycadeGameList()
	b, err := os.ReadFile(path)
	if err != nil {
		return // not a Polycade, or AGS has never run
	}
	// Only the fields used here are decoded, each loosely: the file is Polycade's
	// and its shape is not a contract.
	var doc struct {
		GamesMetadata map[string]struct {
			ScanPath         any            `json:"scanPath"`
			Title            any            `json:"title"`
			ShortDescription any            `json:"shortDescription"`
			LongDescription  any            `json:"longDescription"`
			Developer        any            `json:"developer"`
			Publisher        any            `json:"publisher"`
			ReleaseDate      any            `json:"releaseDate"`
			Images           map[string]any `json:"images"`
			Videos           map[string]any `json:"videos"`
			GameType         any            `json:"gameType"`
			Game             struct {
				Slug any `json:"slug"`
			} `json:"game"`
		} `json:"gamesMetadata"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		logf("polycade game list: cannot read %s: %v", path, err)
		return
	}
	// The list can hold several entries for one ROM. Going through them in a fixed
	// order means the same one wins every scan, not whichever the map gave first.
	ids := make([]string, 0, len(doc.GamesMetadata))
	for id := range doc.GamesMetadata {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		g := doc.GamesMetadata[id]
		sp := jsonStr(g.ScanPath)
		if sp == "" {
			continue // store and PC games have no ROM path
		}
		pm := &pcMeta{
			Title: jsonStr(g.Title),
			Desc:  firstNonEmpty(jsonStr(g.LongDescription), jsonStr(g.ShortDescription)),
			Dev:   jsonStr(g.Developer),
			Pub:   jsonStr(g.Publisher),
		}
		if d := jsonStr(g.ReleaseDate); len(d) >= 4 {
			pm.Year, _ = strconv.Atoi(d[:4])
		}
		// Art the list does not name, or names but has lost, can still sit in the
		// game's own asset folder: art tools write marquee-, header- and logo- files
		// and MAME bezels there, and Polycade AGS shows them. Only the gaps are filled.
		dir := polycadeAssetDir(path, jsonStr(g.GameType), jsonStr(g.Game.Slug))
		// This runs for every entry at every start, so nothing is looked at that cannot change the
		// answer: the folder is read only when the list leaves a gap, and a fallback file is only
		// checked when the one before it is missing.
		var loose map[string]string
		looked := false
		gap := func(kind string) string {
			if !looked {
				loose, looked = looseArt(dir), true
			}
			return loose[kind]
		}
		header := fileIfExists(jsonStr(g.Images["header"]))
		if header == "" {
			header = gap("header")
		}
		if pm.Logo = fileIfExists(jsonStr(g.Images["logo"])); pm.Logo == "" {
			pm.Logo = gap("logo")
		}
		// header is the wide tile picture Polycade itself shows; hero and logo are fallbacks
		if pm.Image = header; pm.Image == "" {
			pm.Image = firstNonEmpty(fileIfExists(jsonStr(g.Images["hero"])), pm.Logo)
		}
		if pm.Marquee = fileIfExists(jsonStr(g.Images["marquee"])); pm.Marquee == "" {
			pm.Marquee = gap("marquee")
		}
		pm.Bezel = fileIfExists(jsonStr(g.Images["bezel"]))
		if pm.Bezel == "" && dir != "" {
			pm.Bezel = fileIfExists(filepath.Join(dir, stem(sp)+".zip")) // MAME only opens artwork named after the set
		}
		if pm.Video = fileIfExists(jsonStr(g.Videos["trailerShort"])); pm.Video == "" {
			pm.Video = fileIfExists(jsonStr(g.Videos["trailerLong"]))
		}
		m[strings.ToLower(filepath.Clean(sp))] = pm
	}
	logf("polycade game list: %d games from %s", len(m), path)
}

// polycadeMetaSig sums everything the last loadPolycadeMeta found, including
// which art files exist, so a scan can tell whether the list changed.
func polycadeMetaSig() uint64 {
	pcMetaMu.Lock()
	defer pcMetaMu.Unlock()
	keys := make([]string, 0, len(pcMetaMap))
	for k := range pcMetaMap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := fnv.New64a()
	for _, k := range keys {
		pm := pcMetaMap[k]
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%s\x00%d\x00%s\x00%s\x00%s\x00%s\x00%s\x00", k, pm.Title, pm.Desc, pm.Dev, pm.Pub, pm.Year, pm.Image, pm.Marquee, pm.Video, pm.Logo, pm.Bezel)
	}
	return h.Sum64()
}

func polycadeMetaFor(path string) *pcMeta {
	pcMetaMu.Lock()
	defer pcMetaMu.Unlock()
	return pcMetaMap[strings.ToLower(filepath.Clean(path))]
}

// mameBezelDir finds the folder with a MAME artwork file for the game: the art folder, else
// where Polycade keeps them, beside the bezel its game list names or in the folder that holds
// its emulators. "" when there is none.
func (a *App) mameBezelDir(g *Game) string { return a.mameBezelDirFrom(g, true) }

// mameBezelDirFrom is mameBezelDir with or without the owner's own choice for the game
// (Choose Art), which comes before every other source.
func (a *App) mameBezelDirFrom(g *Game, withChosen bool) string {
	var dirs []string
	if withChosen {
		if p := artFile(a.chosenRoot(), g, "bezels", ".zip"); p != "" {
			dirs = append(dirs, filepath.Dir(p))
		}
	}
	if p := artFile(a.artFolder(), g, "bezels", ".zip"); p != "" {
		dirs = append(dirs, filepath.Dir(p))
	}
	if pm := polycadeMetaFor(g.Path); pm != nil && pm.Bezel != "" {
		dirs = append(dirs, filepath.Dir(pm.Bezel))
	}
	if a.cfg.ImportFrom != "" {
		dirs = append(dirs, filepath.Dir(filepath.Clean(a.cfg.ImportFrom)))
	}
	if p := artFile(a.foundRoot(), g, "bezels", ".zip"); p != "" { // from Artcade, last
		dirs = append(dirs, filepath.Dir(p))
	}
	for _, d := range dirs {
		if fileIfExists(filepath.Join(d, stem(g.Path)+".zip")) != "" { // MAME only opens artwork named after the set
			return d
		}
	}
	return ""
}

// applyPolycadeMeta fills in what gamelist.xml and the media folders did not give.
// hadName: gamelist.xml already named the game, so its title stays. foundMarquee is a
// marquee Find Missing Art made, which beats the logo and tile picture as stand-ins.
func applyPolycadeMeta(g *Game, sys *System, hadName bool, foundMarquee string) {
	pm := polycadeMetaFor(g.Path)
	if pm == nil {
		return
	}
	// Arcade sets are named by their short MAME name (1943.zip), so Polycade's title is
	// far better. Console ROM names already carry the title and their region tags,
	// which duplicate grouping needs, so those stay.
	if sys.Arcade && !hadName && pm.Title != "" {
		g.Title, g.Tags = splitTitle(pm.Title)
		if k := normKey(g.Title); k != "" {
			g.Key = k
		}
	}
	if g.Desc == "" {
		g.Desc = pm.Desc
	}
	if g.Dev == "" {
		g.Dev = pm.Dev
	}
	if g.Pub == "" {
		g.Pub = pm.Pub
	}
	if g.Year == 0 {
		g.Year = pm.Year
	}
	if g.Image == "" {
		g.Image = pm.Image
	}
	if g.Marquee == "" {
		g.Marquee = firstNonEmpty(pm.Marquee, foundMarquee, pm.Logo, pm.Image) // no marquee art: one found, else the logo, else the tile picture
	}
	if g.Video == "" {
		g.Video = pm.Video
	}
}

// polycadeAssetDir is the folder Polycade keeps one game's art in:
// polycade\assets\<type>\<slug> beside the folder that holds games.json. "" when
// the list does not say, or says something that is not a plain folder name.
func polycadeAssetDir(list, gameType, slug string) string {
	for _, s := range []string{gameType, slug} {
		if s == "" || s == "." || s == ".." || strings.ContainsAny(s, `/\:`) {
			return ""
		}
	}
	return filepath.Join(filepath.Dir(filepath.Dir(list)), "polycade", "assets", gameType, slug)
}

// looseArt finds the pictures named header-, logo- or marquee-<anything> directly in
// dir, keyed by that word, the newest of each when there are several. Polycade's own
// downloads sit in numbered folders under it.
func looseArt(dir string) map[string]string {
	if dir == "" {
		return nil
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	best, bestT := map[string]string{}, map[string]int64{}
	for _, e := range ents {
		n := strings.ToLower(e.Name())
		kind, _, ok := strings.Cut(n, "-")
		if e.IsDir() || !ok || (kind != "header" && kind != "logo" && kind != "marquee") {
			continue
		}
		switch filepath.Ext(n) {
		case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".bmp":
		default:
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		prev, had := best[kind]
		if t := info.ModTime().UnixNano(); !had || t > bestT[kind] || (t == bestT[kind] && e.Name() < filepath.Base(prev)) {
			best[kind], bestT[kind] = filepath.Join(dir, e.Name()), t
		}
	}
	return best
}
