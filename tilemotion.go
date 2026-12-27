package main

// Moving tiles: a game's tile can show an animated picture or a short video in place of its
// still picture. The art comes from the art folder, beside the still ones:
//
//	<art folder>\<system folder>\images\<rom name>.gif     also .webp, .mp4, .webm
//
// An animated picture under a still picture's name (.jpeg and so on) counts too: Polycade's
// own launcher takes no .gif, so its owners share animated tiles renamed that way. A game with
// no moving art can play its preview clip instead, on the highlighted tile only. Which tiles
// move is the owner's setting (Settings > Games > Moving Tiles).

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// What a game list says about one tile, for the menu. The numbers are also in ui/app.js.
const (
	tileStill   = '0'
	tilePicture = '1' // an animated picture
	tileVideo   = '2' // a video made for the tile
	tilePreview = '3' // only the game's preview clip
)

// movingPicture tells an animated picture from a still one by how the file starts, whatever its
// name ends in: a GIF, a WebP with its animation flag set, or a PNG with an animation chunk.
func movingPicture(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 4096)
	n, _ := io.ReadFull(f, b)
	b = b[:n]
	switch {
	case bytes.HasPrefix(b, []byte("GIF8")):
		return true
	case len(b) > 20 && string(b[:4]) == "RIFF" && string(b[8:16]) == "WEBPVP8X":
		return b[20]&2 != 0
	case bytes.HasPrefix(b, []byte("\x89PNG")): // the chunk has to come before the picture's own data
		head, _, _ := bytes.Cut(b, []byte("IDAT"))
		return bytes.Contains(head, []byte("acTL"))
	}
	return false
}

// applyTileMotion finds a game's moving tile art. It runs after the still picture is settled:
// a picture the owner chose for this game (Choose Art) is what the tile shows, moving or not.
func applyTileMotion(g *Game, find func(g *Game, kind string, exts ...string) string) {
	g.Motion = ""
	if g.Picked&pickedImage == 0 {
		if p := find(g, "images", motionExts...); p != "" && (isClip(p) || movingPicture(p)) {
			g.Motion = p
		}
	}
	if own := find(g, "images", stillExts...); g.Motion == "" && own != "" && own == g.Image && movingPicture(own) {
		g.Motion = own
	}
	if g.Image == "" && g.Motion != "" && !isClip(g.Motion) {
		g.Image = g.Motion // its first frame is the still
	}
}

func isClip(p string) bool {
	x := strings.ToLower(filepath.Ext(p))
	return x == ".mp4" || x == ".webm"
}

func tileKind(g *Game) byte {
	switch {
	case g.Motion != "" && isClip(g.Motion):
		return tileVideo
	case g.Motion != "":
		return tilePicture
	case g.Video != "":
		return tilePreview
	}
	return tileStill
}
