//go:build linux

package sysutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPowerLinux(t *testing.T) {
	dir := t.TempDir()
	write := func(dev, name, v string) {
		os.MkdirAll(filepath.Join(dir, dev), 0o755)
		os.WriteFile(filepath.Join(dir, dev, name), []byte(v+"\n"), 0o644)
	}
	old := powerDir
	powerDir = dir
	defer func() { powerDir = old }()
	write("AC", "type", "Mains")
	write("AC", "online", "0")
	write("BAT0", "type", "Battery")
	write("BAT0", "capacity", "54")
	write("BAT0", "status", "Discharging")
	write("hidpp_battery_0", "type", "Battery") // a mouse
	write("hidpp_battery_0", "scope", "Device")
	write("hidpp_battery_0", "capacity", "5")
	if p := readPower(); !p.Known || !p.Battery || !p.OnBattery || p.Percent != 54 {
		t.Fatalf("on battery: %+v", p)
	}
	write("AC", "online", "1")
	write("BAT0", "status", "Charging")
	if p := readPower(); p.OnBattery || p.Percent != 54 {
		t.Fatalf("plugged in: %+v", p)
	}
	os.RemoveAll(dir)
	if p := readPower(); p.Known || p.OnBattery {
		t.Fatalf("a desktop: %+v", p)
	}
}
