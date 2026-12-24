package main

import (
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
