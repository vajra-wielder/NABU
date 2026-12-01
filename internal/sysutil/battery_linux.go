//go:build linux

package sysutil

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// powerDir is where Linux describes the power supplies (tests change it).
var powerDir = "/sys/class/power_supply"

func readPower() Power {
	p := Power{Percent: -1}
	ents, err := os.ReadDir(powerDir)
	if err != nil {
		return p
	}
	read := func(dir, name string) string {
		b, _ := os.ReadFile(filepath.Join(powerDir, dir, name))
		return strings.TrimSpace(string(b))
	}
	mains := false
	for _, e := range ents {
		switch read(e.Name(), "type") {
		case "Mains", "USB":
			p.Known = true
			if read(e.Name(), "online") == "1" {
				mains = true
			}
		case "Battery":
			if read(e.Name(), "scope") == "Device" {
				continue // a mouse's or keyboard's battery
			}
			p.Known, p.Battery = true, true
			if n, err := strconv.Atoi(read(e.Name(), "capacity")); err == nil {
				p.Percent = n
			}
			if read(e.Name(), "status") == "Discharging" {
				p.OnBattery = true
			}
		}
	}
	if mains {
		p.OnBattery = false
	}
	return p
}
