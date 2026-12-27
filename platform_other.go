//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"time"
)

func defaultImportFrom() string                   { return "" }
func procAttr(cmd *exec.Cmd)                      {}
func runUI(url, dataPath string, fullscreen bool) {}
func quitUI()                                     {}
func focusUI()                                    {}
func focusProcess(pid int) bool                   { return false }
func hasWindow(pid int) bool                      { return false }
func closeProcessWindow(pid int)                  {}
func lowerWindows(pid int) []uintptr              { return nil }
func raiseWindows(hs []uintptr)                   {}
func foregroundExe() string                       { return "" }
func foregroundPID() int                          { return 0 }
func raiseWindow(h uintptr)                       {}
func minimizeForeground(exes ...string) bool      { return false }
func visibleWindows() map[uintptr]string          { return nil }
func suspendProcess(pid int)                      {}
func resumeProcess(pid int)                       {}
func padWatcher(cb func(string)) {
	if os.Getenv("JOLLYCADE_FAKE_PAD") != "" { // tests: one pad with A and Right held, left trigger half down
		setPad(0, padState{true, 0x1008, 128, 0, 0, 0})
	}
}
func autostartOn() bool          { return false }
func setAutostart(on bool) error { return nil }
func ensureShortcut()            {}
func padsConnected() int         { return 0 }
func uiIsForeground() bool       { return true }

const isWindows = false

func startDetached(exe string) {}
func removeShortcut()          {}

// Store libraries: on a development machine they come from a fake tree named in the environment.
func steamRoot() string        { return os.Getenv("JOLLYCADE_FAKE_STEAM") }
func storePackages() []pcPkg   { return nil }
func gogInstalled() []gogEntry { return nil }
func fixedDrives() []string    { return nil }
func shellOpen(t string) error { return nil }
func pidsUnder(d []string) []int {
	if f := os.Getenv("JOLLYCADE_FAKE_RUNNING"); f != "" && exists(f) {
		return []int{1}
	}
	return nil
}
func killPID(pid int) {}

func hasMarqueeDisplay() bool                { return os.Getenv("JOLLYCADE_FAKE_MARQUEE") != "" }
func startMarquee(url, dataPath string) bool { return false }

func handOffToNewName() bool { return false }
func migrateOldName()        {}

func refreshShellIcons() {}

func trackballWatcher(on func() bool, cb func(string)) {}

func firewallAlert(before map[uintptr]string) uintptr { return 0 }

// Controllers outside XInput are found and read on Windows only (hidpad_windows.go).
func hidPads() []hidPad                { return nil }
func xinputInfo(int) (xinputPad, bool) { return xinputPad{}, false }

// The PC's hardware is read on Windows only (perf_windows.go).
func readHardware() hardware { return hardware{CPU: "unknown", Threads: 4} }

// Pairing a controller is done on Windows only (hidpair_windows.go).
var padNotice = func(msg string, ok bool) {}

func pairSwitchPad(wait time.Duration) error {
	return errors.New("This build of Jollycade cannot pair a controller.")
}
