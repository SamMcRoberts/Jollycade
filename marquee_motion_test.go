package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMarqueeMotion(t *testing.T) {
	d := t.TempDir()
	put := func(body string, p ...string) string {
		f := filepath.Join(append([]string{d}, p...)...)
		os.MkdirAll(filepath.Dir(f), 0o755)
		if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return f
	}
	const mp4, gif = "\x00\x00\x00\x18ftypmp42\x00\x00\x00\x00mp42isom", "GIF89a"
	g := &Game{ID: "g", Title: "Galaga", Path: put("rom", "arcade", "galaga.zip")}
	a := &App{byID: map[string]*Game{"g": g}}
	get := func(k string) string {
		w := httptest.NewRecorder()
		a.hImg(w, httptest.NewRequest("GET", "/img?id=g&k="+k, nil))
		return w.Body.String()
	}
	if st := a.marqueeState("g"); st["motion"] != "" || st["art"] != false {
		t.Fatalf("no art at all: %v", st)
	}
	put(gif, "arcade", "marquee", "galaga.gif")
	if st := a.marqueeState("g"); st["motion"] != "image" || get("motion") != gif {
		t.Fatalf("animated picture next to the ROM: %v", st)
	}
	g.Marquee = put("still", "arcade", "images", "galaga-marquee.png")
	v := put(mp4, "arcade", "images", "galaga-marquee.mp4")
	st := a.marqueeState("g")
	if st["motion"] != "video" || get("motion") != mp4 || get("marquee") != "still" {
		t.Fatalf("the video beside the still wins, the still stays: %v", st)
	}
	os.Chtimes(v, time.Now(), time.Now().Add(-time.Hour))
	now := a.marqueeState("g")["v"].(string)
	if now == st["v"] {
		t.Fatal("a replaced file must get a new address")
	}
	for v, want := range map[string]string{now: "max-age=86400", "older": "no-store"} {
		w := httptest.NewRecorder()
		a.hImg(w, httptest.NewRequest("GET", "/img?id=g&k=motion&v="+v, nil))
		if c := w.Header().Get("Cache-Control"); c != want {
			t.Fatalf("cache for %q: %q", v, c)
		}
	}
	g.Image = g.Marquee // the tile picture standing in: the clip beside it is a preview
	if p := a.marqueeMotion(g); filepath.Ext(p) != ".gif" {
		t.Fatalf("preview clip taken for a marquee: %q", p)
	}
}

func TestMarqueeVideoIsNoPreview(t *testing.T) {
	d := filepath.Join(t.TempDir(), "nes")
	for _, f := range []string{"Game.nes", "marquee/Game.mp4", "marquee/Game.png", "videos/Game.mp4", "Other.nes", "marquee/Other.mp4"} {
		p := filepath.Join(d, filepath.FromSlash(f))
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("x"), 0o644)
	}
	gs := scanSystem(d, systemByID["nes"])
	if len(gs) != 2 {
		t.Fatalf("games: %d", len(gs))
	}
	for _, g := range gs {
		if p := (&App{}).marqueeMotion(g); p != filepath.Join(d, "marquee", g.Title+".mp4") {
			t.Fatalf("%s: moving marquee %q", g.Title, p)
		}
		want := ""
		if g.Title == "Game" {
			want = filepath.Join(d, "videos", "Game.mp4")
		}
		if g.Video != want {
			t.Fatalf("%s: preview %q", g.Title, g.Video)
		}
	}
}
