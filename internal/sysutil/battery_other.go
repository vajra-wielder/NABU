//go:build !windows && !linux

package sysutil

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

var pmsetPercent = regexp.MustCompile(`(\d+)%`)

// readPower asks pmset (macOS); other systems say nothing.
func readPower() Power {
	out, err := exec.Command("pmset", "-g", "batt").Output()
	if err != nil {
		return Power{Percent: -1}
	}
	s := string(out)
	p := Power{Known: true, Percent: -1}
	if m := pmsetPercent.FindStringSubmatch(s); m != nil {
		p.Battery = true
		p.Percent, _ = strconv.Atoi(m[1])
	}
	p.OnBattery = p.Battery && strings.Contains(s, "'Battery Power'")
	return p
}
