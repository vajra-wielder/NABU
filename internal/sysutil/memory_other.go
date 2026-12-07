//go:build !windows

package sysutil

import (
	"bufio"
	"os"
)

func totalMemory() int64 { return linuxMemory() }

// linuxMemory reads /proc/meminfo (0 where there is none: macOS).
func linuxMemory() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	return memTotal(bufio.NewScanner(f))
}
