package main

// Choose Art: the owner's own pick of one game's tile picture, marquee or bezel.
//
// A game's page lists every piece of art Jollycade knows of for it (the Art Folder, what
// came with the ROMs, Polycade's own, what Find Missing Art saved, a box art cover), then
// asks SteamGridDB, and Artcade when it is on, what else there is. The one chosen is
// copied to data\art\chosen, laid out like the Art Folder:
//
//	data\art\chosen\<system folder>\images\<rom name>.png      marquees\...jpg   bezels\...zip
//
// The scan reads that folder last, so a choice wins over every other source, and it is a
// plain file: delete it, or choose Automatic, and the game goes back to what the scan
// would pick. Nothing else on the disk is changed.

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

func (a *App) chosenRoot() string { return a.p("data", "art", "chosen") }

// Picked bits on a Game: which of its art is the owner's own choice.
const (
	pickedImage   = 1
	pickedMarquee = 2
)

// pickKinds are the kinds of art that can be chosen, in the order the page shows them.
var pickKinds = []struct{ kind, label string }{
	{"images", "Tile Picture"},
	{"marquees", "Marquee"},
	{"bezels", "Bezel"},
}

// pickCand is one piece of art on offer.
type pickCand struct {
	kind   string
	source string // shown under it: where it comes from
	path   string // on this disk
	// online, fetched only when looked at or chosen:
	thumb   string // a small copy's address, for the preview
	full    string // the picture itself
	logo    string // SteamGridDB: the logo that goes over a hero to make a marquee
	logoTh  string
	artcade string // an Artcade key
	auto    bool   // what the scan picks when nothing is chosen
	current bool   // showing now
	none    bool   // the "nothing" the scan would show: choosing it only clears the choice

	mu      sync.Mutex
	preview []byte // made once
	prevCT  string
	body    []byte // the downloaded file, kept so choosing after looking does not fetch twice
}

// pickSession is the list one page of Choose Art is working from, by game. A few are
// kept: with one, the menu and a second page (the marquee display's, a test's) looking
// at different games made each other's lists "out of date".
type pickSession struct {
	id     string
	cands  []*pickCand
	online bool // the online look has been done
	notes  []string
}

// artcadeCache keeps Artcade's listing between looks at single games: reading it takes
// a few dozen requests, and the collection does not change by the minute.
type artcadeCache struct {
	at      time.Time
	ix      artcadeIndex
	folders map[string]bool
}

const artcadeCacheFor = 6 * time.Hour

func samePath(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

// autoArt is what the scan picked for the game before the owner's choice went over it.
func autoArt(g *Game) (image, marquee string) {
	image, marquee = g.Image, g.Marquee
	if g.Picked&pickedImage != 0 {
		image = g.AutoImage
	}
	if g.Picked&pickedMarquee != 0 {
		marquee = g.AutoMarquee
	}
	return
}

// artSource names where a file on this disk comes from, for the label under it.
func (a *App) artSource(p string, pm *pcMeta) string {
	switch art := a.artFolder(); {
	case within(a.chosenRoot(), p):
		return "Your choice"
	case art != "" && within(art, p):
		return "Your Art Folder"
	case within(a.foundRoot(), p):
		return "Found by Find Missing Art"
	case within(a.p("data", "art"), p):
		return "Box art"
	case pm != nil && (samePath(p, pm.Image) || samePath(p, pm.Marquee) || samePath(p, pm.Bezel)):
		return "Polycade"
	case pm != nil && samePath(p, pm.Logo):
		return "Polycade's logo"
	}
	return "With the ROMs"
}

// localCands lists the art for the game that is already on this disk.
func (a *App) localCands(g *Game) []*pickCand {
	var out []*pickCand
	pm := polycadeMetaFor(g.Path)
	art, found, chosen := a.artFolder(), a.foundRoot(), a.chosenRoot()
	autoImage, autoMarquee := autoArt(g)
	add := func(kind, p, current, auto string) {
		if p == "" || !exists(p) {
			return
		}
		for _, c := range out {
			if c.kind == kind && samePath(c.path, p) {
				return
			}
		}
		out = append(out, &pickCand{kind: kind, path: p, source: a.artSource(p, pm), current: samePath(p, current), auto: samePath(p, auto)})
	}
	// tile pictures
	add("images", g.Image, g.Image, autoImage)
	add("images", autoImage, g.Image, autoImage)
	add("images", artFile(art, g, "images", stillExts...), g.Image, autoImage)
	add("images", g.UnderImage, g.Image, autoImage)
	if pm != nil {
		add("images", pm.Image, g.Image, autoImage)
	}
	add("images", artFile(found, g, "images", stillExts...), g.Image, autoImage)
	if thumbSys[g.Sys] != "" {
		add("images", a.coverFile(g), g.Image, autoImage)
	}
	// marquees
	add("marquees", g.Marquee, g.Marquee, autoMarquee)
	add("marquees", autoMarquee, g.Marquee, autoMarquee)
	add("marquees", artFile(art, g, "marquees", stillExts...), g.Marquee, autoMarquee)
	add("marquees", g.UnderMarquee, g.Marquee, autoMarquee)
	if pm != nil {
		add("marquees", pm.Marquee, g.Marquee, autoMarquee)
		add("marquees", pm.Logo, g.Marquee, autoMarquee)
	}
	add("marquees", artFile(found, g, "marquees", stillExts...), g.Marquee, autoMarquee)
	// bezels, for games MAME runs: the file must be named after the set
	if s := systemByID[g.Sys]; s != nil && s.Emu == "mame" {
		file := stem(g.Path) + ".zip"
		cur, auto := "", ""
		if d := a.mameBezelDir(g); d != "" {
			cur = filepath.Join(d, file)
		}
		if d := a.mameBezelDirFrom(g, false); d != "" {
			auto = filepath.Join(d, file)
		}
		add("bezels", cur, cur, auto)
		add("bezels", auto, cur, auto)
		add("bezels", artFile(chosen, g, "bezels", ".zip"), cur, auto)
		add("bezels", artFile(art, g, "bezels", ".zip"), cur, auto)
		if pm != nil && pm.Bezel != "" {
			add("bezels", filepath.Join(filepath.Dir(pm.Bezel), file), cur, auto)
		}
		add("bezels", artFile(found, g, "bezels", ".zip"), cur, auto)
	}
	// a choice is showing where the scan would show nothing: offer the nothing back
	if g.Picked&pickedImage != 0 && autoImage == "" {
		out = append(out, &pickCand{kind: "images", source: "No picture", auto: true, none: true})
	}
	if g.Picked&pickedMarquee != 0 && autoMarquee == "" {
		out = append(out, &pickCand{kind: "marquees", source: "No marquee", auto: true, none: true})
	}
	if s := systemByID[g.Sys]; s != nil && s.Emu == "mame" && artFile(chosen, g, "bezels", ".zip") != "" && a.mameBezelDirFrom(g, false) == "" {
		out = append(out, &pickCand{kind: "bezels", source: "No bezel", auto: true, none: true})
	}
	return out
}

// onlineCands asks SteamGridDB, Artcade when it is on, and the box art source what they
// have for the game. Nothing is downloaded but the lists. notes say, in the owner's
// words, what could not be asked.
func (a *App) onlineCands(ctx context.Context, g *Game, have []*pickCand) (out []*pickCand, notes []string) {
	hasPath := func(p string) bool {
		for _, c := range have {
			if samePath(c.path, p) {
				return true
			}
		}
		return false
	}
	// box art: the same cover Download Box Art would fetch
	if thumbSys[g.Sys] != "" && !hasPath(a.coverFile(g)) {
		if p := a.fetchArt(ctx, g); p != "" && !hasPath(p) {
			out = append(out, &pickCand{kind: "images", path: p, source: "Box art"})
		}
	}
	if key := a.sgdbKey(); key == "" {
		notes = append(notes, "SteamGridDB was not asked: no key yet (Settings, Games, SteamGridDB Key).")
	} else {
		// Every game of this exact name, not only the one whose year fits. Find Missing Art
		// goes by the year so that it never takes another game's art unseen (a console port
		// years after the arcade game gets nothing). Here the owner is looking, and decides.
		c := &sgdbClient{key: key, cl: http.Client{Timeout: 20 * time.Second}}
		ms, err := c.sameName(g.Title)
		near := false
		if err == nil && len(ms) == 0 { // no game of that name: what SteamGridDB's search offers for it, named
			ms, err = c.nearName(g.Title, 3)
			near = len(ms) > 0
		}
		switch {
		case errors.Is(err, errSGDBKey):
			notes = append(notes, "SteamGridDB did not accept the key.")
		case err != nil:
			logf("artpick: %s: %v", g.Title, err)
			notes = append(notes, "SteamGridDB could not be reached.")
		case len(ms) == 0:
			notes = append(notes, "SteamGridDB has no game by this name or one near it.")
		default:
			if strict, _ := c.findGame(g.Title, g.Year); strict != 0 { // the one Find Missing Art would use, first
				sort.SliceStable(ms, func(i, j int) bool { return ms[i].ID == strict && ms[j].ID != strict })
			}
			if len(ms) > 3 {
				ms = ms[:3]
			}
			usable := func(p sgdbImage) bool {
				return p.URL != "" && p.Width > 0 && p.Height > 0 && p.Width*p.Height <= maxArtPixels
			}
			th := func(p sgdbImage) string { return firstNonEmpty(p.Thumb, p.URL) }
			nGrids, nHeroes, failed := 0, 0, false
			for _, m := range ms {
				src := "SteamGridDB"
				if near { // not this game's name: say whose art it is
					src = "SteamGridDB: " + m.Name
				}
				if (near || len(ms) > 1) && m.Year > 0 { // several: the year tells them apart
					src += fmt.Sprintf(" (%d)", m.Year)
				}
				grids, err1 := c.pictures("grids", m.ID)
				heroes, err2 := c.pictures("heroes", m.ID)
				logos, err3 := c.pictures("logos", m.ID)
				if err := errors.Join(err1, err2, err3); err != nil {
					logf("artpick: %s: %v", g.Title, err)
					failed = true
				}
				// wide pictures first: that is the tile's shape
				sort.SliceStable(grids, func(i, j int) bool { return grids[i].Width*grids[j].Height > grids[j].Width*grids[i].Height })
				for _, p := range grids {
					if usable(p) && nGrids < 12 {
						nGrids++
						out = append(out, &pickCand{kind: "images", source: src, thumb: th(p), full: p.URL})
					}
				}
				var logo sgdbImage
				for _, p := range logos { // SteamGridDB lists the best first
					if usable(p) {
						logo = p
						break
					}
				}
				for _, p := range heroes {
					if usable(p) && nHeroes < 8 {
						nHeroes++
						out = append(out, &pickCand{kind: "marquees", source: src, thumb: th(p), full: p.URL, logo: logo.URL, logoTh: th(logo)})
					}
				}
				if logo.URL != "" {
					out = append(out, &pickCand{kind: "marquees", source: src + ", logo alone", logo: logo.URL, logoTh: th(logo)})
				}
			}
			if failed {
				notes = append(notes, "SteamGridDB did not answer for everything.")
			}
			if near {
				notes = append(notes, "SteamGridDB has no game by this exact name. These are the nearest it has: check the name under each.")
			}
		}
	}
	if a.artcadeOn() {
		ix, err := a.artcadeIndexFor(g)
		if err != nil {
			logf("artpick: artcade: %v", err)
			notes = append(notes, "Artcade could not be reached.")
		}
		limits := map[string]int{"images": 6, "marquees": 6, "bezels": 4}
		for _, k := range pickKinds {
			if k.kind == "bezels" {
				if s := systemByID[g.Sys]; s == nil || s.Emu != "mame" {
					continue
				}
			}
			for i, key := range ix.find(k.kind, g) {
				if i == limits[k.kind] {
					break
				}
				src := "Artcade"
				if strings.HasPrefix(key, "Community-") {
					src = "Artcade, community"
				}
				out = append(out, &pickCand{kind: k.kind, source: src, artcade: key})
			}
		}
	}
	return
}

// artcadeIndexFor is Artcade's listing of the folders one game's art can be in, read once
// and kept for a few hours.
func (a *App) artcadeIndexFor(g *Game) (artcadeIndex, error) {
	a.acMu.Lock() // one read of the listing at a time; held across it so two looks do not both fetch
	defer a.acMu.Unlock()
	need := artcadeFolders(g)
	if c := a.acCache; c != nil && time.Since(c.at) < artcadeCacheFor {
		all := true
		for _, f := range need {
			all = all && c.folders[f]
		}
		if all {
			return c.ix, nil
		}
	}
	ac := &artcadeClient{cl: http.Client{Timeout: 30 * time.Second}}
	ix, err := ac.load([]*Game{g}, map[string]bool{"marquees": true, "images": true, "bezels": true})
	if err != nil {
		return nil, err
	}
	c := &artcadeCache{at: time.Now(), ix: ix, folders: map[string]bool{}}
	for _, f := range need {
		c.folders[f] = true
	}
	if old := a.acCache; old != nil && time.Since(old.at) < artcadeCacheFor { // keep what other games' looks read
		for kind, byFolder := range old.ix {
			for f, names := range byFolder {
				if !c.folders[f] {
					if c.ix[kind] == nil {
						c.ix[kind] = map[string]map[string][]string{}
					}
					c.ix[kind][f] = names
				}
			}
		}
		for f := range old.folders {
			c.folders[f] = true
		}
		c.at = old.at // the oldest part decides when all of it is read again
	}
	a.acCache = c
	return c.ix, nil
}

// bezelPicture is the picture inside a MAME artwork zip, for the preview: its largest PNG.
func bezelPicture(b []byte) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	var best *zip.File
	for _, f := range zr.File {
		if strings.EqualFold(filepath.Ext(f.Name), ".png") && f.UncompressedSize64 <= 48<<20 && (best == nil || f.UncompressedSize64 > best.UncompressedSize64) {
			best = f
		}
	}
	if best == nil {
		return nil, errors.New("no picture in the bezel file")
	}
	r, err := best.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, 48<<20))
}

func jpegOf(m image.Image) ([]byte, error) {
	var buf bytes.Buffer
	err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: 90})
	return buf.Bytes(), err
}

// fetch brings an online candidate's file here, once: body is what would be saved.
// Marquees are made the way Find Missing Art makes them.
func (a *App) fetchCand(c *pickCand) error {
	if c.body != nil || c.path != "" || c.none {
		return nil
	}
	switch {
	case c.artcade != "":
		ac := &artcadeClient{cl: http.Client{Timeout: 30 * time.Second}}
		switch c.kind {
		case "bezels":
			b, err := ac.get(artcadeURL(c.artcade), 64<<20)
			if err == nil {
				err = checkBezelZip(b)
			}
			if err != nil {
				return err
			}
			c.body = b
		case "marquees":
			img, _, _, err := ac.picture(c.artcade)
			if err != nil {
				return err
			}
			b, err := jpegOf(fitMarquee(img))
			if err != nil {
				return err
			}
			c.body = b
		default:
			_, b, _, err := ac.picture(c.artcade)
			if err != nil {
				return err
			}
			c.body = b
		}
	case c.kind == "marquees":
		sc := &sgdbClient{cl: http.Client{Timeout: 20 * time.Second}}
		var hero, logo image.Image
		var err error
		if c.full != "" {
			if hero, _, _, err = sc.download(c.full); err != nil {
				return err
			}
		}
		if c.logo != "" {
			if logo, _, _, err = sc.download(c.logo); err != nil && hero == nil {
				return err
			}
		}
		b, err := jpegOf(buildMarquee(hero, logo))
		if err != nil {
			return err
		}
		c.body = b
	default:
		sc := &sgdbClient{cl: http.Client{Timeout: 20 * time.Second}}
		_, b, _, err := sc.download(c.full)
		if err != nil {
			return err
		}
		c.body = b
	}
	return nil
}

// previewOf is what the page shows for a candidate: the file itself when it is on this
// disk, a small copy when it is online. path is set when a file can be served as it is.
func (a *App) previewOf(c *pickCand) (path string, b []byte, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.preview != nil {
		return "", c.preview, nil
	}
	switch {
	case c.none:
		return "", nil, errors.New("nothing to show")
	case c.kind == "bezels":
		zipped := c.body
		if c.path != "" {
			if st, serr := os.Stat(c.path); serr != nil || st.Size() > 64<<20 {
				return "", nil, errors.New("the bezel file cannot be opened")
			}
			if zipped, err = os.ReadFile(c.path); err != nil {
				return "", nil, err
			}
		} else if zipped == nil {
			if err = a.fetchCand(c); err != nil {
				return "", nil, err
			}
			zipped = c.body
		}
		if c.preview, err = bezelPicture(zipped); err != nil {
			return "", nil, err
		}
	case c.path != "":
		return c.path, nil, nil
	case c.artcade != "":
		if err = a.fetchCand(c); err != nil {
			return "", nil, err
		}
		c.preview = c.body
	case c.kind == "marquees": // the marquee as it would be made, from the small copies
		sc := &sgdbClient{cl: http.Client{Timeout: 20 * time.Second}}
		var hero, logo image.Image
		if c.thumb != "" {
			if hero, _, _, err = sc.download(c.thumb); err != nil {
				return "", nil, err
			}
		}
		if c.logoTh != "" {
			if logo, _, _, err = sc.download(c.logoTh); err != nil && hero == nil {
				return "", nil, err
			}
		}
		if c.preview, err = jpegOf(buildMarquee(hero, logo)); err != nil {
			return "", nil, err
		}
	default:
		sc := &sgdbClient{cl: http.Client{Timeout: 20 * time.Second}}
		if _, c.preview, _, err = sc.download(c.thumb); err != nil {
			return "", nil, err
		}
	}
	return "", c.preview, nil
}

// chosenFiles are the files a choice of this kind for this game can be in.
func (a *App) chosenFiles(g *Game, kind string) []string {
	sys, name := artPlace(g)
	if sys == "" {
		return nil
	}
	exts := stillExts
	if kind == "bezels" {
		exts = []string{".zip"}
	}
	var out []string
	for _, x := range exts {
		out = append(out, filepath.Join(a.chosenRoot(), sys, kind, name+x))
	}
	return out
}

// choose makes the candidate the game's art: its file is copied to the chosen folder,
// and any earlier choice of that kind is taken out. Choosing what the scan would pick
// anyway only takes the earlier choice out. Only files in data\art\chosen are ever
// written or removed.
func (a *App) choose(g *Game, c *pickCand) error {
	files := a.chosenFiles(g, c.kind)
	if len(files) == 0 {
		return errors.New("this game's folder is not one art can be kept for")
	}
	clear := func(keep string) {
		for _, f := range files {
			if f != keep {
				os.Remove(f)
			}
		}
	}
	if c.auto || c.none {
		clear("")
		return nil
	}
	if c.path != "" && within(a.chosenRoot(), c.path) {
		return nil // already the choice
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	body := c.body
	if c.path != "" {
		st, err := os.Stat(c.path)
		if err != nil {
			return err
		}
		if st.Size() > 64<<20 {
			return errors.New("that file is too big to copy")
		}
		if body, err = os.ReadFile(c.path); err != nil {
			return err
		}
	} else if body == nil {
		if err := a.fetchCand(c); err != nil {
			return err
		}
		body = c.body
	}
	ext := ".zip"
	if c.kind != "bezels" {
		_, format, err := image.DecodeConfig(bytes.NewReader(body))
		if err != nil {
			return fmt.Errorf("that is not a picture Jollycade can show: %v", err)
		}
		switch format {
		case "jpeg":
			ext = ".jpg"
		case "png":
			ext = ".png"
		case "gif":
			ext = ".gif"
		case "webp":
			ext = ".webp"
		default:
			return errors.New("that is not a kind of picture Jollycade keeps")
		}
		ok := false
		for _, x := range stillExts {
			ok = ok || x == ext
		}
		if !ok {
			return errors.New("that is not a kind of picture Jollycade keeps")
		}
	}
	sys, name := artPlace(g)
	dst := filepath.Join(a.chosenRoot(), sys, c.kind, name+ext)
	if err := writeFileAtomic(dst, body); err != nil {
		return err
	}
	clear(dst)
	return nil
}

const pickSessions = 4

func (a *App) pickFor(id string) *pickSession {
	a.pickMu.Lock()
	defer a.pickMu.Unlock()
	for _, s := range a.picks {
		if s.id == id {
			return s
		}
	}
	return nil
}

func (a *App) setPick(s *pickSession) {
	a.pickMu.Lock()
	defer a.pickMu.Unlock()
	keep := a.picks[:0:0]
	for _, old := range a.picks {
		if old.id != s.id {
			keep = append(keep, old)
		}
	}
	keep = append(keep, s)
	if len(keep) > pickSessions {
		keep = keep[len(keep)-pickSessions:]
	}
	a.picks = keep
}

// showChoice puts the game's art as the chosen folder now has it, without a scan: a
// copy of the game with its picture and marquee set takes the old one's place in the
// list. A scan gives the same answer (it reads the chosen folder last), but on a big
// library it takes one to five seconds, longer while Find Missing Art is saving art, and
// the owner is waiting on a button press.
func (a *App) showChoice(g *Game) *Game {
	autoImage, autoMarquee := autoArt(g)
	ng := *g
	ng.Picked, ng.Image, ng.Marquee, ng.AutoImage, ng.AutoMarquee = 0, autoImage, autoMarquee, "", ""
	if p := artFile(a.chosenRoot(), g, "images", stillExts...); p != "" {
		ng.AutoImage, ng.Image, ng.Picked = autoImage, p, ng.Picked|pickedImage
	}
	if p := artFile(a.chosenRoot(), g, "marquees", stillExts...); p != "" {
		ng.AutoMarquee, ng.Marquee, ng.Picked = autoMarquee, p, ng.Picked|pickedMarquee
	}
	art := a.artFolder()
	applyTileMotion(&ng, func(g *Game, kind string, exts ...string) string { return artFile(art, g, kind, exts...) })
	a.mu.Lock()
	games := make([]*Game, len(a.games)) // a new list: the one being shown is never changed in place
	copy(games, a.games)
	for i, old := range games {
		if old == g || old.ID == g.ID {
			games[i] = &ng
			break
		}
	}
	a.games = games
	if a.byID != nil {
		a.byID[ng.ID] = &ng
	}
	n := len(games)
	a.mu.Unlock()
	a.emit("library", map[string]any{"count": n})
	return &ng
}

func (a *App) pickList(s *pickSession) map[string]any {
	type row struct {
		N       int    `json:"n"`
		Source  string `json:"source"`
		Current bool   `json:"current,omitempty"`
		Auto    bool   `json:"auto,omitempty"`
		None    bool   `json:"none,omitempty"`
		Online  bool   `json:"online,omitempty"`
	}
	var kinds []map[string]any
	for _, k := range pickKinds {
		rows := []row{}
		for n, c := range s.cands {
			if c.kind == k.kind {
				rows = append(rows, row{N: n, Source: c.source, Current: c.current, Auto: c.auto, None: c.none, Online: c.path == "" && !c.none})
			}
		}
		if len(rows) > 0 || k.kind != "bezels" {
			kinds = append(kinds, map[string]any{"kind": k.kind, "label": k.label, "cands": rows})
		}
	}
	return map[string]any{"ok": true, "id": s.id, "kinds": kinds, "online": s.online, "notes": s.notes}
}

// hArtPick serves Choose Art for one game:
//
//	?id=G             what is on this disk
//	?id=G&online=1    the same, with what SteamGridDB, Artcade and box art have added
//	?id=G&pic=N       candidate N, to look at
//	?id=G&choose=N    make candidate N the game's art
func (a *App) hArtPick(w http.ResponseWriter, r *http.Request) {
	a.pickWG.Add(1)
	defer a.pickWG.Done()
	q := r.URL.Query()
	fail := func(msg string) { writeJSON(w, map[string]any{"ok": false, "error": msg}) }
	a.mu.RLock()
	g := a.byID[q.Get("id")]
	a.mu.RUnlock()
	if g == nil || isPC(g) {
		fail("Art can be chosen for ROM games only.")
		return
	}
	s := a.pickFor(g.ID)
	cand := func(v string) *pickCand {
		n, err := strconv.Atoi(v)
		if err != nil || s == nil || s.id != g.ID || n < 0 || n >= len(s.cands) {
			return nil
		}
		return s.cands[n]
	}
	switch {
	case q.Get("pic") != "":
		c := cand(q.Get("pic"))
		if c == nil {
			http.NotFound(w, r)
			return
		}
		p, b, err := a.previewOf(c)
		if err != nil {
			logf("artpick: %s: a preview: %v", g.Title, err)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if p != "" {
			http.ServeFile(w, r, p)
			return
		}
		ct := http.DetectContentType(b)
		if !strings.HasPrefix(ct, "image/") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", ct)
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write(b)
	case q.Get("choose") != "":
		c := cand(q.Get("choose"))
		if c == nil {
			fail("That list is out of date. Open Choose Art again.")
			return
		}
		if err := a.choose(g, c); err != nil {
			logf("artpick: %s: %v", g.Title, err)
			fail("That could not be used: " + err.Error())
			return
		}
		logf("artpick: %s: %s set to %s", g.Title, c.kind, c.source)
		if c.kind != "bezels" { // a bezel is looked for when the game starts
			g = a.showChoice(g)
		}
		// the list again as the disk now stands, keeping what the online look brought
		fresh := &pickSession{id: g.ID, cands: a.localCands(g), online: s.online, notes: s.notes}
		for _, old := range s.cands {
			if old.none {
				continue
			}
			dup := false
			for _, n := range fresh.cands {
				dup = dup || old.path != "" && n.kind == old.kind && samePath(n.path, old.path)
			}
			if !dup && (old.path == "" || exists(old.path)) {
				fresh.cands = append(fresh.cands, &pickCand{kind: old.kind, source: old.source, path: old.path, thumb: old.thumb, full: old.full, logo: old.logo, logoTh: old.logoTh, artcade: old.artcade, preview: old.preview, body: old.body})
			}
		}
		a.setPick(fresh)
		writeJSON(w, map[string]any{"ok": true})
	case q.Get("online") == "1":
		if s == nil || s.id != g.ID {
			s = &pickSession{id: g.ID, cands: a.localCands(g)}
		}
		if !s.online {
			more, notes := a.onlineCands(r.Context(), g, s.cands)
			s = &pickSession{id: g.ID, cands: append(append([]*pickCand{}, s.cands...), more...), online: true, notes: notes}
			a.setPick(s)
		}
		writeJSON(w, a.pickList(s))
	default:
		s = &pickSession{id: g.ID, cands: a.localCands(g)}
		a.setPick(s)
		writeJSON(w, a.pickList(s))
	}
}
