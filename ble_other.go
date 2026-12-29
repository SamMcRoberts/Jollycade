//go:build !windows

package main

// Bluetooth and the HID listing are Windows-only: see ble_windows.go. Elsewhere newBLE
// stays nil, so Cabinet Lights says this build cannot use Bluetooth.

import (
	"errors"
	"os"
	"strings"
	"time"
)

func hidDevices() []hidDevice { return nil }

// JOLLYCADE_FAKE_HID names a file of device ids, one a line, that stand for what is plugged in.
func hidIDs() []string {
	b, _ := os.ReadFile(os.Getenv("JOLLYCADE_FAKE_HID"))
	return strings.Fields(string(b))
}

var errNoHID = errors.New("This build of Jollycade cannot talk to HID devices.")

func hidListen(id string, d time.Duration, size int) ([]hidReport, error)     { return nil, errNoHID }
func hidGet(id string, reportID byte, size int, feature bool) ([]byte, error) { return nil, errNoHID }
func hidSend(id string, data []byte) error                                    { return errNoHID }
