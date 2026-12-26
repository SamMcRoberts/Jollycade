//go:build !windows

package main

// Bluetooth and the HID listing are Windows-only: see ble_windows.go. Elsewhere newBLE
// stays nil, so Cabinet Lights says this build cannot use Bluetooth.

import (
	"errors"
	"time"
)

func hidDevices() []hidDevice { return nil }

var errNoHID = errors.New("This build of Jollycade cannot talk to HID devices.")

func hidListen(id string, d time.Duration, size int) ([]hidReport, error)     { return nil, errNoHID }
func hidGet(id string, reportID byte, size int, feature bool) ([]byte, error) { return nil, errNoHID }
func hidSend(id string, data []byte) error                                    { return errNoHID }
