package sysutil

import (
	"sync"
	"time"
)

// Power is the state of the computer's power.
type Power struct {
	Known     bool // whether the system says
	Battery   bool // has a battery
	OnBattery bool // running on it, not plugged in
	Percent   int  // charge left, 0-100 (-1: not known)
}

var (
	powerMu   sync.Mutex
	powerAt   time.Time
	powerLast Power
)

// PowerNow tells whether the computer runs on battery and how full it is.
// Asked often (every page shows it), it reads the system at most every
// 20 seconds.
func PowerNow() Power {
	powerMu.Lock()
	defer powerMu.Unlock()
	if time.Since(powerAt) > 20*time.Second {
		powerLast, powerAt = readPower(), time.Now()
	}
	return powerLast
}
