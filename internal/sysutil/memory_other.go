//go:build !windows

package sysutil

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// totalMemory reads /proc/meminfo (0 where there is none: macOS).
func totalMemory() int64 {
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
