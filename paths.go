package main

import (
	"os"
	"path/filepath"
	"strings"
)

// containedPath returns p only when it is a regular file inside root, else "".
// Both sides are resolved through symlinks and ".." first, so neither
// "./../../x" nor a link inside root can reach a file outside it.
//
// Use this for paths that come from files shipped with ROM packs, such as
// gamelist.xml, which could otherwise point the artwork server anywhere on
// the cabinet.
//
// The returned path is the caller's (cleaned) path, not the resolved one: on
// Windows EvalSymlinks also expands short names (RUNNER~1 becomes
// runneradmin), which would make served paths differ from the ones the rest of
// the app built. Containment is checked on the resolved paths.
func containedPath(root, p string) string {
	if root == "" || p == "" {
		return ""
	}
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return ""
	}
	realPath, err := filepath.EvalSymlinks(p)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(realRoot, realPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return ""
	}
	if st, err := os.Stat(realPath); err != nil || !st.Mode().IsRegular() {
		return ""
	}
	return filepath.Clean(p)
}

// validSlot reports whether slot is a save-slot name Jollycade itself uses:
// "auto" or a single digit 1-9. The slot ends up in a file name, so anything
// else (such as "../..") must not reach statePath.
func validSlot(slot string) bool {
	return slot == "auto" || (len(slot) == 1 && slot[0] >= '1' && slot[0] <= '9')
}
