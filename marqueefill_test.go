package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMarqueeFillPref(t *testing.T) {
	a := v2App(t)
	mux := http.NewServeMux()
	a.routes(mux, "/t")
	srv := httptest.NewServer(mux)
	defer srv.Close()
	fill := func() bool {
		menu, display := a.boot()["state"].(map[string]any)["marqueeFill"].(bool), a.marqueeState("")["fill"].(bool)
		if menu != display {
			t.Fatalf("the menu says fill=%v and the marquee display %v", menu, display)
		}
		return menu
	}
	set := func(q string) {
		r, err := http.Post(srv.URL+"/t/api/pref?"+q, "", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
	}
	saved := func() bool {
		b, _ := os.ReadFile(a.p("data", "state.json"))
		return strings.Contains(string(b), `"marqueeBorder":true`)
	}

	if !fill() {
		t.Fatal("filling the display is the default")
	}
	set("marqueeFill=0")
	if fill() || !saved() {
		t.Fatal("the border is reported and saved")
	}
	set("sounds=1")
	if fill() {
		t.Fatal("another setting leaves it alone")
	}
	set("marqueeFill=1")
	if !fill() || saved() {
		t.Fatal("filling again is reported and saved")
	}
}

// The marquee page itself, at the size of a Polycade's marquee display: a picture of that
// shape reaches every edge, the setting changes it while it is up, and a game with no
// marquee keeps the margin around its lit name.
func TestUIMarqueeFill(t *testing.T) {
	b := openBrowser(t)
	a, url := uiApp(t)
	withLibrary(t, a)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 1920, 360))); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "marquee.png")
	if err := os.WriteFile(p, pic.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	with, without := "", ""
	a.mu.Lock()
	for _, g := range a.games {
		switch g.Title {
		case "Alpha":
			g.Marquee, with = p, g.ID
		case "Beta":
			without = g.ID
		}
	}
	a.mu.Unlock()
	b.call("Emulation.setDeviceMetricsOverride", map[string]any{"width": 1920, "height": 360, "deviceScaleFactor": 1, "mobile": false})
	b.call("Page.navigate", map[string]any{"url": url + "marquee.html"})
	b.until("the marquee page", `document.readyState === 'complete' && !!document.querySelector('.sign .name')`)
	const box = `(() => { const i = document.querySelector('.sign img'), r = i.getBoundingClientRect(); return i.naturalWidth === 1920 && [r.left, r.top, r.right, r.bottom].map(Math.round).join() })()`

	a.showMarquee(with)
	b.until("the picture to reach every edge", box+` === '0,0,1920,360'`)
	b.eval(`fetch('api/pref?marqueeFill=0', { method: 'POST' }).then(r => r.ok)`)
	b.until("the border", box+` === '58,14,1862,346'`)
	b.eval(`fetch('api/pref?marqueeFill=1', { method: 'POST' }).then(r => r.ok)`)
	b.until("the picture to reach every edge again", box+` === '0,0,1920,360'`)
	a.showMarquee(without)
	b.until("the lit name with its margin", `document.querySelector('.sign .name').textContent === 'Beta' && getComputedStyle(document.querySelector('.sign')).paddingTop !== '0px'`)

	// and from the menu
	t.Setenv("JOLLYCADE_FAKE_MARQUEE", "1")
	b.open(url)
	b.eval(`document.querySelector('.side button[data-view=settings]').click()`)
	b.until("Settings to open", `S.secShown === S.setSec && document.querySelectorAll('#settings .set-tab').length === 5`)
	b.eval(`[...document.querySelectorAll('#settings .set-tab')].find(x => x.textContent === 'Screensavers').click()`)
	b.press("Game Marquees")
	b.until("the menu to say there is a border", jsButtons+`.some(x => x.textContent.includes('with a border'))`)
	if a.marqueeState("")["fill"] != false {
		t.Fatal("Game Marquees did not reach the marquee display")
	}
	b.clean()
}
