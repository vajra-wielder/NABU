//go:build !windows

package sysutil

import (
	"bufio"
	"strings"
	"testing"
)

func TestMemTotal(t *testing.T) {
	sc := bufio.NewScanner(strings.NewReader("MemTotal:        3884380 kB\nMemFree:  12 kB\n"))
	if got := memTotal(sc); got != 3884380<<10 {
		t.Fatal(got)
	}
}
