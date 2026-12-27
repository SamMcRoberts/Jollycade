package main

import (
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// The display adapters Windows has set up, under their device class in the registry.
const displayClass = `SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}`

// readHardware reads the processor's name and the graphics adapter with the most memory
// of its own from the registry: no COM, no WMI, nothing started.
func readHardware() (h hardware) {
	h.Threads = runtime.NumCPU()
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		h.CPU, _, _ = k.GetStringValue("ProcessorNameString")
		h.CPU = strings.TrimSpace(h.CPU)
		k.Close()
	}
	for i := 0; i < 16; i++ {
		k, err := registry.OpenKey(registry.LOCAL_MACHINE, displayClass+fmt.Sprintf(`\%04d`, i), registry.QUERY_VALUE)
		if err != nil {
			continue // numbers can have gaps, and some need rights Jollycade does not have
		}
		name, _, _ := k.GetStringValue("DriverDesc")
		mem, _, err := k.GetIntegerValue("HardwareInformation.qwMemorySize")
		if err != nil {
			if b, _, err := k.GetBinaryValue("HardwareInformation.MemorySize"); err == nil && len(b) >= 4 {
				mem = uint64(b[0]) | uint64(b[1])<<8 | uint64(b[2])<<16 | uint64(b[3])<<24
			} else if v, _, err := k.GetIntegerValue("HardwareInformation.MemorySize"); err == nil {
				mem = v
			}
		}
		k.Close()
		if name == "" || strings.Contains(strings.ToLower(name), "microsoft basic") {
			continue
		}
		if h.GPU == "" || mem > h.VRAM {
			h.GPU, h.VRAM = strings.TrimSpace(name), mem
		}
	}
	return h
}
