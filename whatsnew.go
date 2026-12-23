package main

// What's New: the "NEW IN <version>" section of README.txt, shown once after an update and
// from Settings > General. README.txt is built into the exe, so the screen always matches the
// version that is running.

import (
	_ "embed"
	"net/http"
	"strings"
)

//go:embed README.txt
var readmeText string

// whatsNew reads one version's section: an optional opening line, then rows of a short label
// (from column 3) and its text (from column 17, carried on by lines indented that far).
func whatsNew(ver string) (intro string, items [][2]string) {
	lines := strings.Split(strings.ReplaceAll(readmeText, "\r\n", "\n"), "\n")
	i := 0
	for ; i < len(lines); i++ {
		if strings.TrimSpace(lines[i]) == "NEW IN "+ver {
			break
		}
	}
	if i >= len(lines) {
		return "", nil
	}
	i++
	if i < len(lines) && strings.HasPrefix(lines[i], "---") {
		i++
	}
	const col = 16
	for ; i < len(lines) && strings.TrimSpace(lines[i]) != ""; i++ {
		r := []rune(strings.TrimRight(lines[i], " \t"))
		indent := 0
		for indent < len(r) && r[indent] == ' ' {
			indent++
		}
		text := strings.TrimSpace(string(r))
		switch {
		case indent >= col && len(items) > 0: // the row above goes on
			items[len(items)-1][1] += " " + text
		case indent == 2 && len(r) > col:
			items = append(items, [2]string{strings.TrimSpace(string(r[2:col])), strings.TrimSpace(string(r[col:]))})
		case indent == 2:
			items = append(items, [2]string{text, ""})
		default:
			intro = strings.TrimSpace(intro + " " + text)
		}
	}
	return intro, items
}

func (a *App) whatsNewRoutes(h func(string, http.HandlerFunc)) {
	h("/api/whatsnew", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("seen") == "1" { // shown after the update: not again on a reload
			a.upMu.Lock()
			a.updatedFrom = ""
			a.upMu.Unlock()
		}
		intro, items := whatsNew(version)
		if items == nil {
			items = [][2]string{}
		}
		writeJSON(w, map[string]any{"version": version, "intro": intro, "items": items})
	})
}
