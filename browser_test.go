package main

// A small driver for headless Chrome, for the tests in ui_test.go that run the real
// menu (ui/app.js) against a real App. It speaks the DevTools protocol over a
// WebSocket by hand, so the tests add no dependency. Any JavaScript error the page
// throws, including a rejected promise nobody handled, is collected and fails the test:
// that is how a page that "just closes the dialog" gets caught.
//
// Chrome is looked for in JOLLYCADE_CHROME and the usual places. Without one the
// tests are skipped, unless JOLLYCADE_REQUIRE_BROWSER=1 (set in CI and for releases),
// where a missing browser is a failure.

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type browser struct {
	t      *testing.T
	conn   net.Conn
	br     *bufio.Reader
	wmu    sync.Mutex
	mu     sync.Mutex
	nextID int
	wait   map[int]chan json.RawMessage
	errs   []string
}

func findChrome() string {
	if p := os.Getenv("JOLLYCADE_CHROME"); p != "" {
		return p
	}
	for _, n := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, p := range []string{"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"} {
		if exists(p) {
			return p
		}
	}
	return ""
}

// openBrowser starts headless Chrome and attaches to its one page.
func openBrowser(t *testing.T) *browser {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the menu is the same on every system; it is driven in a browser on Linux (CI) only")
	}
	exe := findChrome()
	if exe == "" {
		if os.Getenv("JOLLYCADE_REQUIRE_BROWSER") == "1" {
			t.Fatal("no Chrome or Chromium found, and JOLLYCADE_REQUIRE_BROWSER=1")
		}
		t.Skip("no Chrome or Chromium found; set JOLLYCADE_CHROME to run the menu tests")
	}
	profile, err := os.MkdirTemp("", "jollycade-chrome-")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "--headless=new", "--remote-debugging-port=0", "--user-data-dir="+profile, "--no-first-run", "--no-default-browser-check",
		"--disable-gpu", "--no-sandbox", "--disable-background-networking", "--disable-extensions", "--mute-audio", "--window-size=1920,1080", "about:blank")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cmd.Process.Kill()
		cmd.Wait()
		time.Sleep(200 * time.Millisecond) // its helper processes let go of the profile
		os.RemoveAll(profile)
	})
	// Chrome writes the port it picked into the profile folder
	port := ""
	for end := time.Now().Add(30 * time.Second); port == "" && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if b, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort")); err == nil {
			if lines := strings.Split(string(b), "\n"); len(lines) > 0 && strings.TrimSpace(lines[0]) != "" {
				port = strings.TrimSpace(lines[0])
			}
		}
	}
	if port == "" {
		t.Fatal("Chrome did not open its DevTools port")
	}
	ws := ""
	for end := time.Now().Add(15 * time.Second); ws == "" && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Get("http://127.0.0.1:" + port + "/json/list")
		if err != nil {
			continue
		}
		var targets []struct {
			Type string `json:"type"`
			WS   string `json:"webSocketDebuggerUrl"`
		}
		json.NewDecoder(resp.Body).Decode(&targets)
		resp.Body.Close()
		for _, tg := range targets {
			if tg.Type == "page" {
				ws = tg.WS
			}
		}
	}
	if ws == "" {
		t.Fatal("Chrome has no page to attach to")
	}
	b := &browser{t: t, wait: map[int]chan json.RawMessage{}}
	if err := b.dial(ws); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.conn.Close() })
	go b.readLoop()
	b.call("Runtime.enable", nil)
	b.call("Page.enable", nil)
	return b
}

func (b *browser) dial(ws string) error {
	u, err := url.Parse(ws)
	if err != nil {
		return err
	}
	c, err := net.DialTimeout("tcp", u.Host, 5*time.Second)
	if err != nil {
		return err
	}
	key := make([]byte, 16)
	rand.Read(key)
	fmt.Fprintf(c, "GET %s HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", u.RequestURI(), u.Host, base64.StdEncoding.EncodeToString(key))
	br := bufio.NewReader(c)
	status, err := br.ReadString('\n')
	if err != nil || !strings.Contains(status, " 101 ") {
		c.Close()
		return fmt.Errorf("websocket handshake: %q %v", strings.TrimSpace(status), err)
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			c.Close()
			return err
		}
		if strings.TrimSpace(line) == "" {
			break
		}
	}
	b.conn, b.br = c, br
	return nil
}

// frame writes one masked frame, as a WebSocket client must.
func (b *browser) frame(op byte, payload []byte) error {
	b.wmu.Lock()
	defer b.wmu.Unlock()
	head := []byte{0x80 | op}
	switch n := len(payload); {
	case n < 126:
		head = append(head, 0x80|byte(n))
	case n < 1<<16:
		head = append(head, 0x80|126, byte(n>>8), byte(n))
	default:
		head = append(head, 0x80|127)
		head = binary.BigEndian.AppendUint64(head, uint64(n))
	}
	var mask [4]byte
	rand.Read(mask[:])
	out := append(head, mask[:]...)
	for i, c := range payload {
		out = append(out, c^mask[i%4])
	}
	_, err := b.conn.Write(out)
	return err
}

func (b *browser) readLoop() {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(b.br, h[:]); err != nil {
			return
		}
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var x [2]byte
			if _, err := io.ReadFull(b.br, x[:]); err != nil {
				return
			}
			n = uint64(binary.BigEndian.Uint16(x[:]))
		case 127:
			var x [8]byte
			if _, err := io.ReadFull(b.br, x[:]); err != nil {
				return
			}
			n = binary.BigEndian.Uint64(x[:])
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(b.br, data); err != nil {
			return
		}
		switch h[0] & 0x0f {
		case 0x8: // close
			return
		case 0x9: // ping
			b.frame(0xA, data)
			continue
		case 0xA:
			continue
		}
		msg = append(msg, data...)
		if h[0]&0x80 == 0 { // more pieces of this message follow
			continue
		}
		b.handle(msg)
		msg = nil
	}
}

func (b *browser) handle(msg []byte) {
	var m struct {
		ID     int             `json:"id"`
		Method string          `json:"method"`
		Result json.RawMessage `json:"result"`
		Error  json.RawMessage `json:"error"`
		Params struct {
			Details struct {
				Text      string `json:"text"`
				URL       string `json:"url"`
				Line      int    `json:"lineNumber"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		} `json:"params"`
	}
	if json.Unmarshal(msg, &m) != nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if m.Method == "Runtime.exceptionThrown" {
		d := m.Params.Details
		b.errs = append(b.errs, fmt.Sprintf("%s %s (%s line %d)", d.Text, d.Exception.Description, filepath.Base(d.URL), d.Line+1))
		return
	}
	if ch := b.wait[m.ID]; ch != nil {
		delete(b.wait, m.ID)
		if m.Error != nil {
			ch <- m.Error
		} else {
			ch <- m.Result
		}
	}
}

func (b *browser) call(method string, params any) json.RawMessage {
	b.t.Helper()
	b.mu.Lock()
	b.nextID++
	id := b.nextID
	ch := make(chan json.RawMessage, 1)
	b.wait[id] = ch
	b.mu.Unlock()
	req := map[string]any{"id": id, "method": method}
	if params != nil {
		req["params"] = params
	}
	out, _ := json.Marshal(req)
	if err := b.frame(0x1, out); err != nil {
		b.t.Fatalf("%s: %v", method, err)
	}
	select {
	case r := <-ch:
		return r
	case <-time.After(30 * time.Second):
		b.t.Fatalf("%s: Chrome did not answer", method)
		return nil
	}
}

// eval runs JavaScript in the page and returns its value. A thrown error fails the test.
func (b *browser) eval(js string) any {
	b.t.Helper()
	raw := b.call("Runtime.evaluate", map[string]any{"expression": js, "awaitPromise": true, "returnByValue": true})
	var r struct {
		Result struct {
			Value any `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		b.t.Fatalf("eval %s: %v in %s", js, err, raw)
	}
	if r.Exception != nil {
		b.t.Fatalf("eval %s: %s %s", js, r.Exception.Text, r.Exception.Exception.Description)
	}
	return r.Result.Value
}

func (b *browser) open(u string) {
	b.t.Helper()
	b.call("Page.navigate", map[string]any{"url": u})
	b.until("the page to load", `document.readyState === 'complete' && typeof S !== 'undefined' && !!S.boot`)
}

// until waits for a JavaScript condition to hold, and fails the test with what is on screen when it does not.
func (b *browser) until(what, cond string) {
	b.t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if v, _ := b.eval(`(() => { try { return !!(` + cond + `) } catch (e) { return false } })()`).(bool); v {
			return
		}
	}
	b.t.Fatalf("waited for %s, but it did not happen.\non screen: %v\npage errors: %v", what, b.screen(), b.errors())
}

const jsButtons = `[...document.querySelectorAll('button')].filter(x => !x.closest('[inert]') && !x.disabled && x.offsetParent !== null)`
const jsLabel = `(x => ((x.querySelector('.lbl') || x.querySelector('.t') || x).textContent || '').trim())`

// screen says what is showing: the titles of the open dialogs and the buttons that can be pressed.
func (b *browser) screen() any {
	return b.eval(`({dialogs: [...document.querySelectorAll('#overlays h2')].map(e => e.textContent), view: document.querySelector('#viewTitle').textContent, buttons: ` + jsButtons + `.map(` + jsLabel + `).slice(0, 40), toast: document.querySelector('#toast').textContent})`)
}

// dialog is the title of the dialog on top, "" when none is open.
func (b *browser) dialog() string {
	s, _ := b.eval(`(() => { const h = [...document.querySelectorAll('#overlays > *')].pop(); const t = h && h.querySelector('h2'); return t ? t.textContent : '' })()`).(string)
	return s
}

func (b *browser) untilDialog(title string) {
	b.t.Helper()
	b.until("the dialog "+title, `(() => { const h = [...document.querySelectorAll('#overlays > *')].pop(); const t = h && h.querySelector('h2'); return t && t.textContent === `+jsString(title)+` })()`)
}

func (b *browser) hasButton(label string) bool {
	v, _ := b.eval(jsButtons + `.some(x => ` + jsLabel + `(x) === ` + jsString(label) + `)`).(bool)
	return v
}

// press clicks the button with that label, waiting for it to show up first.
func (b *browser) press(label string) {
	b.t.Helper()
	b.until("a button "+label, jsButtons+`.some(x => `+jsLabel+`(x) === `+jsString(label)+`)`)
	b.eval(jsButtons + `.find(x => ` + jsLabel + `(x) === ` + jsString(label) + `).click()`)
}

func (b *browser) key(k string) {
	b.eval(`window.dispatchEvent(new KeyboardEvent('keydown', {key: ` + jsString(k) + `, bubbles: true, cancelable: true}))`)
}

func (b *browser) errors() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.errs...)
}

// clean fails the test when the page threw anything.
func (b *browser) clean() {
	b.t.Helper()
	time.Sleep(150 * time.Millisecond) // a late rejection still counts
	if e := b.errors(); len(e) > 0 {
		b.t.Fatalf("the page threw: %v", e)
	}
}

func jsString(s string) string { b, _ := json.Marshal(s); return string(b) }
