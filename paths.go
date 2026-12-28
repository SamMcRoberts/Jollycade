package main

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// containedPath returns p, cleaned, only when it is a regular file inside root, else "".
// ".." is worked out first, so "./../../x" cannot reach a file outside root.
//
// Use this for paths that come from files shipped with ROM packs, such as
// gamelist.xml, which could otherwise point the artwork server anywhere on
// the cabinet.
//
// Links are followed, on purpose. An owner who keeps artwork on another drive
// behind a link or junction inside the system folder put that link there, and
// it worked before this check existed; a gamelist.xml cannot create one. It
// also keeps the check to one file lookup per picture, which matters on a scan
// of tens of thousands of games.
func containedPath(root, p string) string {
	if root == "" || p == "" {
		return ""
	}
	p = filepath.Clean(p)
	if !within(root, p) {
		return ""
	}
	if st, err := os.Stat(p); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return p
}

// within reports whether p, once ".." is worked out, lies inside root.
// instanceURL is the address a running copy left in data\instance.txt, when it is what
// Jollycade writes there: http://127.0.0.1:<port>/<token>/ and nothing else. "" otherwise.
func instanceURL(s string) string {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	if t := strings.Trim(u.Path, "/"); t == "" || strings.Contains(t, "/") || !strings.HasSuffix(u.Path, "/") {
		return ""
	}
	return s
}

// dlPath is where a release file named by somebody else's server is kept while it is
// unpacked: always a plain file directly in data\dl, whatever the name says. A name with
// a folder in it, or one that is no name at all, is refused.
func (a *App) dlPath(name string) (string, error) {
	base := filepath.Base(filepath.FromSlash(strings.ReplaceAll(name, `\`, "/")))
	if name == "" || base != name || base == "." || base == ".." || strings.ContainsAny(base, `<>:"|?*`) {
		return "", fmt.Errorf("a download named %q is not taken", name)
	}
	p := a.p("data", "dl", base)
	if !within(a.p("data", "dl"), p) {
		return "", fmt.Errorf("a download named %q is not taken", name)
	}
	return p, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(p))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// validSlot reports whether slot is a save-slot name Jollycade itself uses:
// "auto" or a single digit 1-9. The slot ends up in a file name, so anything
// else (such as "../..") must not reach statePath.
func validSlot(slot string) bool {
	return slot == "auto" || (len(slot) == 1 && slot[0] >= '1' && slot[0] <= '9')
}
