package sysutil

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// TotalMemory is the computer's memory in bytes, or 0 when not known
// (Windows and Linux say; small machines such as a Raspberry Pi with 1 GB
// run Linux).
func TotalMemory() int64 { return totalMemory() }

// linuxMemory reads /proc/meminfo (0 where there is none: macOS).
func linuxMemory() int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0
	}
	defer f.Close()
	return memTotal(bufio.NewScanner(f))
}

func memTotal(sc *bufio.Scanner) int64 {
	for sc.Scan() {
		// MemTotal:        3884380 kB
		if f := strings.Fields(sc.Text()); len(f) >= 2 && f[0] == "MemTotal:" {
			if kb, err := strconv.ParseInt(f[1], 10, 64); err == nil {
				return kb << 10
			}
		}
	}
	return 0
}
