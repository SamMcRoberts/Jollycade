//go:build !windows

package main

// Bluetooth and the HID listing are Windows-only: see ble_windows.go. Elsewhere newBLE
// stays nil, so Cabinet Lights says this build cannot use Bluetooth.

func hidDevices() []hidDevice { return nil }
