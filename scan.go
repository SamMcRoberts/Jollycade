package main

import (
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Game is one launchable file.
type Game struct {
	ID      string  `json:"id"`
	Sys     string  `json:"sys"`
	Path    string  `json:"path"`
	Title   string  `json:"title"`
	Tags    string  `json:"tags,omitempty"` // "(USA) (Rev 1)"
	Sort    string  `json:"-"`
	Key     string  `json:"-"` // de-dupe key inside the system
	Score   int     `json:"-"`
	PrimSys bool    `json:"-"` // best version inside its system
	PrimAll bool    `json:"-"` // best version inside its family
	Hidden  bool    `json:"hidden,omitempty"`
	Desc    string  `json:"desc,omitempty"`
	Genre   string  `json:"genre,omitempty"`
	Players string  `json:"players,omitempty"`
	Dev     string  `json:"dev,omitempty"`
	Pub     string  `json:"pub,omitempty"`
	Year    int     `json:"year,omitempty"`
	Rating  float64 `json:"rating,omitempty"`
	Image   string  `json:"-"`
	Marquee string  `json:"-"`
	Video   string  `json:"-"`
	Motion  string  `json:"-"` // moving tile art (tilemotion.go); may be the same file as Image
	// Choose Art: which of the two above is the owner's own choice (pickedImage,
	// pickedMarquee), and what the scan had picked before the choice went over it
	Picked      uint8  `json:"-"`
	AutoImage   string `json:"-"`
	AutoMarquee string `json:"-"`
	// what the Art Folder went over, when it did: kept so Choose Art can offer it
	UnderImage   string   `json:"-"`
	UnderMarquee string   `json:"-"`
	Size         int64    `json:"size,omitempty"`
	Dirs         []string `json:"-"` // PC store games: install folders, used to tell when the game is running
	Exe          string   `json:"-"`
	Args         string   `json:"-"`
	Work         string   `json:"-"`

	low string // Title and Tags in lower case, for search; set once by setGames
	ctl ctlSet // the controllers it suits (controllers.go); set with low
}

type glGame struct {
	Path      string `xml:"path"`
	Name      string `xml:"name"`
	Desc      string `xml:"desc"`
	Image     string `xml:"image"`
	Thumb     string `xml:"thumbnail"`
	Mix       string `xml:"mix"`
	Marquee   string `xml:"marquee"`
	Video     string `xml:"video"`
	Rating    string `xml:"rating"`
	Date      string `xml:"releasedate"`
	Developer string `xml:"developer"`
	Publisher string `xml:"publisher"`
	Genre     string `xml:"genre"`
	Players   string `xml:"players"`
	Hidden    string `xml:"hidden"`
}

func gameID(path string) string {
	h := fnv.New64a()
	h.Write([]byte(strings.ToLower(filepath.ToSlash(path))))
	return strconv.FormatUint(h.Sum64(), 36)
}

var (
	reTags    = regexp.MustCompile(`\s*[\(\[][^\)\]]*[\)\]]`)
	reNonAN   = regexp.MustCompile(`[^a-z0-9]+`)
	reRev     = regexp.MustCompile(`(?i)\(rev ?([0-9a-z]+)\)`)
	reVer     = regexp.MustCompile(`(?i)\(v([0-9]+)\.([0-9]+)`)
	reDisc    = regexp.MustCompile(`(?i)\((disc|disk|side) ?([0-9a-z]+)[^\)]*\)`)
	reBad     = regexp.MustCompile(`(?i)\((beta|proto|prototype|demo|sample|kiosk|pirate|unl|hack|alpha|debug|program|test)[^\)]*\)|\[(b|h|p|t|o|a|f)[0-9a-z ]*\]`)
	reArticle = regexp.MustCompile(`(?i)^(.*), (the|a|an|le|la|les|der|die|das|el|los)( - .*)?$`)
	reLead    = regexp.MustCompile(`^[0-9]{3,5} `)
	mediaDirs = map[string]bool{"images": true, "downloaded_images": true, "downloaded_wheels": true, "downloaded_videos": true, "videos": true, "wheel": true, "snap": true, "manuals": true, "boxart": true, "marquee": true, "media": true, "screenshots": true, "covers": true, "thumbnails": true}
)

func splitTitle(base string) (title, tags string) {
	loc := reTags.FindStringIndex(base)
	title = base
	if loc != nil && loc[0] > 0 {
		title = base[:loc[0]]
		tags = strings.TrimSpace(base[loc[0]:])
	}
	title = strings.TrimSpace(strings.ReplaceAll(title, "_", " "))
	if m := reArticle.FindStringSubmatch(title); m != nil {
		title = m[2] + " " + m[1] + m[3]
	}
	return
}

var keyMarks = strings.NewReplacer("&", "and", "'", "", "’", "") // built once: normKey runs for every ROM

func normKey(s string) string {
	s = strings.ToLower(s)
	s = keyMarks.Replace(s)
	s = reNonAN.ReplaceAllString(s, " ")
	f := strings.Fields(s)
	out := f[:0]
	for _, w := range f {
		if w == "the" || w == "a" || w == "an" {
			continue
		}
		out = append(out, w)
	}
	return strings.Join(out, "")
}

func regionScore(tags string) int {
	t := strings.ToLower(tags)
	s := 30
	switch {
	case strings.Contains(t, "usa") || strings.Contains(t, "(u)") || strings.Contains(t, "us "):
		s = 100
	case strings.Contains(t, "world") || strings.Contains(t, "(w)") || strings.Contains(t, "(ju)") || strings.Contains(t, "(ue)"):
		s = 90
	case strings.Contains(t, "europe") || strings.Contains(t, "(e)") || strings.Contains(t, "(uk)") || strings.Contains(t, "euro"):
		s = 70
	case strings.Contains(t, "japan") || strings.Contains(t, "(j)") || strings.Contains(t, "asia") || strings.Contains(t, "korea"):
		s = 40
	case tags == "":
		s = 80
	}
	if strings.Contains(t, "(en") || strings.Contains(t, ",en") || strings.Contains(t, "[t+eng") || strings.Contains(t, "[t-eng") {
		s += 8
	}
	if reBad.MatchString(tags) {
		s -= 60
	}
	if strings.Contains(t, "[!]") {
		s += 5
	}
	if m := reRev.FindStringSubmatch(tags); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil {
			s += n
		} else {
			s += int(strings.ToLower(m[1])[0]-'a') + 1
		}
	}
	if m := reVer.FindStringSubmatch(tags); m != nil {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		s += a*2 + b
	}
	if m := reDisc.FindStringSubmatch(tags); m != nil { // disc 1 wins over disc 2
		if n, err := strconv.Atoi(m[2]); err == nil {
			s -= n - 1
		} else {
			s -= int(strings.ToLower(m[2])[0] - 'a')
		}
	}
	return s
}

type scanProgress func(sys string, done, total int)

// scanRoots walks every ROM root and returns all games found plus folders that were not recognised.
func (a *App) scanRoots(roots []string, progress scanProgress) (games []*Game, unknown []string) {
	type job struct {
		dir string
		sys *System
	}
	var jobs []job
	for _, root := range roots {
		ents, err := os.ReadDir(root)
		if err != nil {
			logf("scan: cannot read %s: %v", root, err)
			continue
		}
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			if mediaDirs[strings.ToLower(e.Name())] {
				continue
			}
			if s := a.resolveFolder(filepath.Join(root, e.Name())); s != nil {
				jobs = append(jobs, job{filepath.Join(root, e.Name()), s})
			} else {
				unknown = append(unknown, filepath.Join(root, e.Name()))
			}
		}
	}
	loadPolycadeMeta(a.cfg.NoPolycadeList)
	art := a.artFolder()
	sig := scanSig(art)
	a.mu.RLock()
	prev := a.scanFolders
	a.mu.RUnlock()
	next := map[string]*folderScan{}
	reused := 0
	seen := map[string]bool{}
	for i, j := range jobs {
		if progress != nil {
			progress(j.sys.Name, i, len(jobs))
		}
		key := strings.ToLower(filepath.Clean(j.dir)) + "|" + j.sys.ID
		fsig := sig + "|" + sysSig(j.sys)
		var found []*Game
		if f := prev[key]; f != nil && f.Sig == fsig && f.unchanged() {
			// Copies, so markPrimaries below never writes to games the menu is showing.
			found = make([]*Game, len(f.games))
			for k, g := range f.games {
				c := *g
				found[k] = &c
			}
			next[key] = &folderScan{Key: key, Sig: fsig, Dirs: f.Dirs, games: found}
			reused++
		} else {
			var dirs []dirListing
			found, dirs = scanSystemListed(j.dir, j.sys, art, a.foundRoot(), a.chosenRoot())
			next[key] = &folderScan{Key: key, Sig: fsig, Dirs: dirs, games: found}
		}
		for _, g := range found {
			if !seen[g.ID] {
				seen[g.ID] = true
				games = append(games, g)
			}
		}
	}
	a.mu.Lock()
	a.scanFolders, a.scanReused = next, reused
	a.scanSame = reused == len(jobs) && len(prev) == len(next) // every folder as it was, and none gone
	a.mu.Unlock()
	if reused > 0 {
		logf("scan: reused %d of %d unchanged system folders", reused, len(jobs))
	}
	markPrimaries(games)
	sort.SliceStable(games, func(a, b int) bool { return games[a].Sort < games[b].Sort })
	return
}

func scanSystem(dir string, sys *System) []*Game {
	games, _ := scanSystemListed(dir, sys, "", "", "")
	return games
}

// scanSystemListed is scanSystem that also returns every folder it read, with a
// sum of what it saw there, so a later scan can tell whether anything changed.
// art is the owner's art folder and found where Find Missing Art keeps what it found,
// "" for none.
func scanSystemListed(dir string, sys *System, art, found, chosen string) ([]*Game, []dirListing) {
	ext := map[string]bool{}
	for _, e := range sys.Ext {
		ext[e] = true
	}
	// Each folder is listed once, before anything in it is read, so a change made
	// during the scan shows up as a changed folder next time.
	var listed []dirListing
	read := map[string][]os.DirEntry{}
	readDir := func(d string) []os.DirEntry {
		ents, ok := read[d]
		if !ok {
			var sum uint64
			ents, sum = readDirSum(d)
			read[d] = ents
			listed = append(listed, dirListing{d, sum})
		}
		return ents
	}
	readDir(dir) // gamelist.xml sits here
	// 1. metadata from gamelist.xml, keyed by lower-case relative path
	meta := map[string]*glGame{}
	if f, err := os.Open(filepath.Join(dir, "gamelist.xml")); err == nil {
		dec := xml.NewDecoder(f)
		dec.Strict = false
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "game" {
				var g glGame
				if dec.DecodeElement(&g, &se) == nil && g.Path != "" {
					rel := strings.ToLower(filepath.ToSlash(strings.TrimPrefix(strings.TrimPrefix(g.Path, "./"), "/")))
					gg := g
					meta[rel] = &gg
				}
			}
		}
		f.Close()
	}
	// 2. media index: "<media folder>/<lower-case stem>" -> path. Kept per owner (the
	// non-media folder the media folders sit in) so that USA/images/x.png and
	// Europe/images/x.png both survive; media holds the first one seen anywhere.
	media := map[string]string{}
	mediaAt := map[string]map[string]string{}
	type romFile struct {
		path string
		size int64 // -1: not known from the listing
	}
	var files []romFile
	var walk func(d string, depth int, inMedia bool, owner string)
	walk = func(d string, depth int, inMedia bool, owner string) {
		ents := readDir(d)
		for _, e := range ents {
			name := e.Name()
			p := filepath.Join(d, name)
			if e.IsDir() {
				m := inMedia || mediaDirs[strings.ToLower(name)]
				if m && depth < 3 {
					o := owner
					if !inMedia {
						o = d
					}
					walk(p, depth+1, true, o)
				} else if !m && depth < sys.Depth {
					walk(p, depth+1, false, "")
				}
				continue
			}
			x := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
			if inMedia {
				if x == "png" || x == "jpg" || x == "jpeg" || x == "webp" || x == "gif" || x == "mp4" || x == "webm" {
					stem := strings.ToLower(strings.TrimSuffix(name, filepath.Ext(name)))
					key := strings.ToLower(filepath.Base(d)) + "/" + stem
					if x == "mp4" || x == "webm" {
						if strings.HasPrefix(key, "marquee/") || strings.HasPrefix(key, "marquees/") {
							continue // a moving marquee (see marqueeMotion), not a preview clip
						}
						key = "video/" + stem
					}
					if _, dup := media[key]; !dup {
						media[key] = p
					}
					if mediaAt[owner] == nil {
						mediaAt[owner] = map[string]string{}
					}
					if _, dup := mediaAt[owner][key]; !dup {
						mediaAt[owner][key] = p
					}
				}
				continue
			}
			if ext[x] {
				// On Windows the listing carries each file's size, so asking again for every ROM is
				// one wasted call per ROM. A link is the exception: its own size is not the file's.
				size := int64(-1)
				if e.Type()&os.ModeSymlink == 0 {
					if fi, err := e.Info(); err == nil {
						size = fi.Size()
					}
				}
				files = append(files, romFile{p, size})
			}
		}
	}
	walk(dir, 1, false, "")

	// find looks in the media folders beside the ROM, then in each folder above
	// it up to the system folder, then anywhere in the system folder.
	find := func(romDir string, keys ...string) string {
		for d := romDir; ; d = filepath.Dir(d) {
			if m := mediaAt[d]; m != nil {
				for _, k := range keys {
					if p, ok := m[k]; ok {
						return p
					}
				}
			}
			if d == dir || filepath.Dir(d) == d || !strings.HasPrefix(d, dir) {
				break
			}
		}
		for _, k := range keys {
			if p, ok := media[k]; ok {
				return p
			}
		}
		return ""
	}
	fromList := func(rel string) string {
		if rel == "" || !strings.HasPrefix(rel, "./") {
			return ""
		}
		// gamelist.xml ships with ROM packs, so its paths are not trusted:
		// "./../../x" must not point the artwork server outside the system folder.
		p := filepath.Join(dir, filepath.FromSlash(rel[2:]))
		if !within(dir, p) {
			return ""
		}
		readDir(filepath.Dir(p)) // so art added there later is noticed
		return containedPath(dir, p)
	}

	own := &artIndex{root: art, readDir: readDir, seen: map[string]map[string]string{}}
	got := &artIndex{root: found, readDir: readDir, seen: map[string]map[string]string{}}
	picked := &artIndex{root: chosen, readDir: readDir, seen: map[string]map[string]string{}}
	var out []*Game
	for _, rf := range files {
		p := rf.path
		rel, _ := filepath.Rel(dir, p)
		relKey := strings.ToLower(filepath.ToSlash(rel))
		name := filepath.Base(p)
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		ls := strings.ToLower(stem)
		g := &Game{ID: gameID(p), Sys: sys.ID, Path: p}
		if rf.size >= 0 {
			g.Size = rf.size
		} else if st, err := os.Stat(p); err == nil {
			g.Size = st.Size()
		}
		m := meta[relKey]
		if sys.Arcade {
			g.Title = stem
			if m != nil && strings.TrimSpace(m.Name) != "" && !strings.EqualFold(m.Name, stem) {
				g.Title, g.Tags = splitTitle(strings.TrimSpace(m.Name))
			}
			if (g.Title == strings.ToUpper(g.Title) || g.Title == strings.ToLower(g.Title)) && len(g.Title) > 4 {
				g.Title = titleCase(g.Title)
			}
			if arcadeBIOS[ls] {
				g.Hidden = true
			}
			g.Key = normKey(g.Title)
			g.Score = regionScore(g.Tags) - len(stem) // parents usually have the shortest set name
		} else {
			g.Title, g.Tags = splitTitle(stem)
			g.Key = normKey(g.Title)
			g.Score = regionScore(g.Tags)
		}
		if g.Key == "" {
			g.Key = ls
		}
		if m != nil {
			if m.Hidden == "true" || strings.HasPrefix(m.Name, "ZZZ(") {
				g.Hidden = true
			}
			g.Desc = strings.TrimSpace(m.Desc)
			g.Genre = cleanGenre(m.Genre)
			g.Players = strings.TrimSpace(m.Players)
			g.Dev = strings.TrimSpace(m.Developer)
			g.Pub = strings.TrimSpace(m.Publisher)
			if len(m.Date) >= 4 {
				g.Year, _ = strconv.Atoi(m.Date[:4])
			}
			if r, err := strconv.ParseFloat(strings.TrimSpace(m.Rating), 64); err == nil && r > 0 && r <= 1 {
				g.Rating = r
			}
			g.Image = firstNonEmpty(fromList(m.Image), fromList(m.Mix), fromList(m.Thumb))
			g.Marquee = fromList(m.Marquee)
			g.Video = fromList(m.Video)
		}
		if g.Image == "" {
			g.Image = find(filepath.Dir(p), "images/"+ls+"-image", "downloaded_images/"+ls+"-mix", "downloaded_images/"+ls, "images/"+ls, "downloaded_images/"+ls+"-boxart", "images/"+ls+"-thumb", "boxart/"+ls, "covers/"+ls, "downloaded_images/"+ls+"-screenshot", "snap/"+ls)
		}
		if g.Marquee == "" {
			g.Marquee = find(filepath.Dir(p), "images/"+ls+"-marquee", "downloaded_wheels/"+ls+"-wheel", "downloaded_wheels/"+ls, "wheel/"+ls, "marquee/"+ls)
		}
		if g.Video == "" {
			g.Video = find(filepath.Dir(p), "video/"+ls, "video/"+ls+"-video")
		}
		// found art only fills gaps: it comes after every other source but the stand-ins
		foundMarquee := got.file(g, "marquees", stillExts...)
		applyPolycadeMeta(g, sys, m != nil && strings.TrimSpace(m.Name) != "", foundMarquee)
		if g.Marquee == "" {
			g.Marquee = foundMarquee
		}
		if g.Image == "" {
			g.Image = got.file(g, "images", stillExts...)
		}
		underImage, underMarquee := g.Image, g.Marquee
		applyArt(g, own.file)
		if g.Image != underImage {
			g.UnderImage = underImage
		}
		if g.Marquee != underMarquee {
			g.UnderMarquee = underMarquee
		}
		// the owner's own choice for this one game (Choose Art) goes over everything
		if p := picked.file(g, "images", stillExts...); p != "" {
			g.AutoImage, g.Image, g.Picked = g.Image, p, g.Picked|pickedImage
		}
		if p := picked.file(g, "marquees", stillExts...); p != "" {
			g.AutoMarquee, g.Marquee, g.Picked = g.Marquee, p, g.Picked|pickedMarquee
		}
		applyTileMotion(g, own.file)
		if g.Hidden {
			g.Score -= 200
		}
		g.Sort = normKey(g.Title) + " " + fmt.Sprintf("%04d", 5000-g.Score)
		out = append(out, g)
	}
	return out, listed
}

func markPrimaries(games []*Game) {
	bestSys := map[string]*Game{}
	bestAll := map[string]*Game{}
	rank := func(g *Game) int { return g.Score*10 + systemByID[g.Sys].Rank }
	for _, g := range games {
		g.PrimSys, g.PrimAll = false, false
		if g.Hidden {
			continue
		}
		ks := g.Sys + "|" + g.Key
		if b := bestSys[ks]; b == nil || g.Score > b.Score || (g.Score == b.Score && g.Path < b.Path) {
			bestSys[ks] = g
		}
		ka := systemByID[g.Sys].Family + "|" + g.Key
		if b := bestAll[ka]; b == nil || rank(g) > rank(b) || (rank(g) == rank(b) && g.Path < b.Path) {
			bestAll[ka] = g
		}
	}
	for _, g := range bestSys {
		g.PrimSys = true
	}
	for _, g := range bestAll {
		g.PrimAll = true
	}
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func titleCase(s string) string {
	w := strings.Fields(strings.ToLower(s))
	for i, x := range w {
		if len(x) > 0 && (i == 0 || len(x) > 3 || !strings.Contains(" of the and a an in on to vs ", " "+x+" ")) {
			if isRoman(x) {
				w[i] = strings.ToUpper(x)
			} else {
				w[i] = strings.ToUpper(x[:1]) + x[1:]
			}
		}
	}
	return strings.Join(w, " ")
}

func isRoman(s string) bool {
	if len(s) < 2 || len(s) > 4 {
		return false
	}
	for _, c := range s {
		if c != 'i' && c != 'v' && c != 'x' {
			return false
		}
	}
	return true
}

func cleanGenre(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, ",/"); i > 0 {
		s = strings.TrimSpace(s[:i])
	}
	if i := strings.Index(s, "-"); i > 0 && i < len(s)-1 && !strings.Contains(s[:i], " ") && strings.Contains(s[i+1:], s[:i]) {
		s = s[:i]
	}
	if len(s) > 28 {
		s = s[:28]
	}
	return s
}

var _ = reLead
