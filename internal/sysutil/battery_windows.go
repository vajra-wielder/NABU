//go:build windows

package sysutil

import (
	"syscall"
	"unsafe"
)

var getSystemPowerStatus = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemPowerStatus")

func readPower() Power {
	var s struct {
		ACLineStatus        byte
		BatteryFlag         byte
		BatteryLifePercent  byte
		SystemStatusFlag    byte
		BatteryLifeTime     uint32
		BatteryFullLifeTime uint32
	}
	if r, _, _ := getSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); r == 0 {
		return Power{Percent: -1}
	}
	p := Power{Known: s.ACLineStatus != 255, Percent: -1}
	p.Battery = s.BatteryFlag != 128 && s.BatteryFlag != 255
	p.OnBattery = p.Battery && s.ACLineStatus == 0
	if s.BatteryLifePercent <= 100 {
		p.Percent = int(s.BatteryLifePercent)
	}
	return p
}
