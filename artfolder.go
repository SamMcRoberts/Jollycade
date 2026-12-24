package main

// The art folder: a folder of the owner's own artwork, kept apart from the ROMs. Polycade's
// ROM folders belong to Polycade, and a scraper may clear the folders it writes to, so art
// chosen by hand needs a place of its own. It is laid out like this:
//
//	<art folder>\<system folder>\images\<rom name>.png     tile picture
//	<art folder>\<system folder>\marquees\<rom name>.png   marquee, still or moving
//	<art folder>\<system folder>\videos\<rom name>.mp4     preview clip
//	<art folder>\<system folder>\bezels\<rom name>.zip     MAME artwork file
//
// <system folder> is the name of the folder the ROM is in. A Steam game goes by "steam" and
// its app id. A folder named "extra" in the art folder is laid out the same way and is looked
// in first. What is found here wins over every other source.

import (
	"os"
	"path/filepath"
	"strings"
)

var (
	stillExts  = []string{".png", ".jpg", ".jpeg", ".webp"}
	clipExts   = []string{".mp4", ".webm"}
	motionExts = []string{".mp4", ".webm", ".gif", ".webp"}
)

func (a *App) artFolder() string {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg.ArtFolder
}

func (a *App) setArtFolder(dir string) {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	a.cfg.ArtFolder = dir
	a.saveConfigLocked()
}

// artPlace is where a game's art would be: its system folder's name and its file name without
// the extension. "" for a store game other than Steam's, which has no name to go by.
func artPlace(g *Game) (sys, name string) {
	if id, ok := strings.CutPrefix(g.Path, "steam://rungameid/"); ok {
		return "steam", id
	}
	if isPC(g) {
		return "", ""
	}
	return filepath.Base(filepath.Dir(g.Path)), stem(g.Path)
}

func artDirs(root, sys, kind string) []string {
	if root == "" || sys == "" {
		return nil
	}
	return []string{filepath.Join(root, "extra", sys, kind), filepath.Join(root, sys, kind)}
}

// artFile looks for one piece of a game's art on the disk, for art used one game at a time.
func artFile(root string, g *Game, kind string, exts ...string) string {
	sys, name := artPlace(g)
	for _, d := range artDirs(root, sys, kind) {
		for _, x := range exts {
			if p := fileIfExists(filepath.Join(d, name+x)); p != "" {
				return p
			}
		}
	}
	return ""
}

// artIndex answers the same question for a whole scan, from one listing of each folder
// instead of several lookups for every game.
type artIndex struct {
	root    string
	readDir func(string) []os.DirEntry
	seen    map[string]map[string]string // folder -> lower-case file name -> path
}

func (x *artIndex) file(g *Game, kind string, exts ...string) string {
	sys, name := artPlace(g)
	for _, d := range artDirs(x.root, sys, kind) {
		names, ok := x.seen[d]
		if !ok {
			names = map[string]string{}
			for _, e := range x.readDir(d) {
				if !e.IsDir() {
					names[strings.ToLower(e.Name())] = filepath.Join(d, e.Name())
				}
			}
			x.seen[d] = names
		}
		for _, ext := range exts {
			if p := names[strings.ToLower(name)+ext]; p != "" {
				return p
			}
		}
	}
	return ""
}

// applyArt puts the art folder's pictures and clip on a game, over what it already has.
func applyArt(g *Game, find func(g *Game, kind string, exts ...string) string) {
	if p := find(g, "images", stillExts...); p != "" {
		g.Image = p
	}
	if p := find(g, "marquees", stillExts...); p != "" {
		g.Marquee = p
	}
	if p := find(g, "videos", clipExts...); p != "" {
		g.Video = p
	}
}
