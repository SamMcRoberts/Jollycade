package main

// Reusing system folders that did not change since the last scan. A folder's
// games are reused only when every folder the last scan read in it lists exactly
// the same names, sizes and modification times, and nothing else the scan reads
// (Polycade's game list, the system's definition, which art folder is set, this
// version of Jollycade) changed either. Anything else, or any doubt, and the
// folder is scanned again.

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"os"
	"strings"
)

// scanCacheVersion guards against reusing folders saved by different scan
// logic. Bump it whenever scanSystem's output changes. The cache is also
// ignored after any change of version.
const scanCacheVersion = 5 // 2: media beside the ROM is matched first (#25); 3: art from Find Missing Art; 4: Choose Art; 5: moving tiles

// dirListing is one folder a scan read and a sum of what it found there.
type dirListing struct {
	Dir string
	Sum uint64
}

// folderScan is what the last scan found in one system folder.
type folderScan struct {
	Key  string // lower-case folder | system id
	Sig  string // scanSig and sysSig at the time
	Dirs []dirListing
	IDs  []string // the games it gave, for library.gob

	games []*Game
}

// unchanged reports whether every folder the scan read still lists the same.
func (f *folderScan) unchanged() bool {
	if len(f.Dirs) == 0 {
		return false
	}
	for _, d := range f.Dirs {
		if _, sum := readDirSum(d.Dir); sum != d.Sum {
			return false
		}
	}
	return true
}

// readDirSum lists a folder and sums the names of everything in it and the size
// and modification time of each file. On Windows the listing already carries sizes and times,
// so this costs no more than the listing.
func readDirSum(d string) ([]os.DirEntry, uint64) {
	h := fnv.New64a()
	ents, err := os.ReadDir(d)
	if err != nil {
		h.Write([]byte("\x00unreadable"))
		return nil, h.Sum64()
	}
	var b [8]byte
	num := func(v int64) {
		binary.LittleEndian.PutUint64(b[:], uint64(v))
		h.Write(b[:])
	}
	for _, e := range ents {
		h.Write([]byte(e.Name()))
		h.Write([]byte{0})
		if e.IsDir() {
			// Only the name: NTFS refreshes the times it keeps for a subfolder in its
			// parent's listing late, and a subfolder the scan reads is summed itself.
			h.Write([]byte("\x00dir"))
			continue
		}
		info, err := e.Info()
		if err != nil {
			h.Write([]byte("\x00gone"))
			continue
		}
		num(int64(info.Mode()))
		num(info.Size())
		num(info.ModTime().UnixNano())
	}
	return ents, h.Sum64()
}

// scanSig covers what every folder's scan depends on besides the folder itself.
// It must be taken after loadPolycadeMeta.
func scanSig(art string) string {
	return fmt.Sprintf("%d|%s|%x|%s", scanCacheVersion, version, polycadeMetaSig(), art)
}

// sysSig covers the parts of a system's definition that scanSystem reads.
func sysSig(s *System) string {
	return fmt.Sprintf("%s|%s|%d|%v", s.ID, strings.Join(s.Ext, ","), s.Depth, s.Arcade)
}
