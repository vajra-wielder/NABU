//go:build windows

package sysutil

import (
	"runtime"
	"syscall"
	"unsafe"
)

// inhibitSleep asks Windows to stay awake: SetThreadExecutionState holds
// for as long as the thread that called it says so, so one thread is kept
// for it until released. It also asks Windows not to slow NABU down while
// it works (see fullSpeed).
func inhibitSleep() func() {
	restore := fullSpeed()
	proc := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	if proc.Find() != nil {
		return restore
	}
	const continuous, systemRequired = 0x80000000, 0x00000001
	stop := make(chan struct{})
	started := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		proc.Call(uintptr(continuous | systemRequired))
		close(started)
		<-stop
		proc.Call(uintptr(continuous))
	}()
	<-started
	return func() { close(stop); restore() }
}

// fullSpeed opts NABU out of Windows' power throttling (EcoQoS) while a
// long job runs. Windows 10 and 11 slow down, or move to a laptop's
// efficiency cores, programs they take for background work, such as a
// console window that is not in front: the English index then took two
// to three times as long, with the processor looking idle. Windows 7 and
// 8 have no such thing (the call is missing there, and nothing is done).
func fullSpeed() (restore func()) {
	k := syscall.NewLazyDLL("kernel32.dll")
	set := k.NewProc("SetProcessInformation")
	if set.Find() != nil {
		return func() {}
	}
	// PROCESS_POWER_THROTTLING_STATE
	type throttling struct {
		Version, ControlMask, StateMask uint32
	}
	const (
		processPowerThrottling = 4 // PROCESS_INFORMATION_CLASS
		executionSpeed         = 0x1
		currentProcess         = ^uintptr(0) // GetCurrentProcess() is the pseudo-handle -1
	)
	call := func(s throttling) bool {
		r, _, _ := set.Call(currentProcess, processPowerThrottling, uintptr(unsafe.Pointer(&s)), unsafe.Sizeof(s))
		return r != 0
	}
	// ControlMask on, StateMask off: never throttle the execution speed.
	if !call(throttling{Version: 1, ControlMask: executionSpeed, StateMask: 0}) {
		return func() {}
	}
	FullSpeedAsked = true
	// Both masks off: Windows decides again, as for any program.
	return func() { call(throttling{Version: 1}) }
}
