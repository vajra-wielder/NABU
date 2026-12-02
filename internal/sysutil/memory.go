package sysutil

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// TotalMemory is the computer's memory in bytes, or 0 when not known (it
// is read on Linux, where small machines such as a Raspberry Pi with 1 GB
// are found).
func TotalMemory() int64 {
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
