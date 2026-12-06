//go:build windows

package sysutil

import "testing"

// Windows 10 and 11 (and the test machines' Windows Server) take the
// request not to throttle a long job.
func TestFullSpeed(t *testing.T) {
	restore := fullSpeed()
	if !FullSpeedAsked {
		t.Fatal("Windows refused to stop power throttling")
	}
	restore()
	done := KeepAwake()
	if !Awake() {
		t.Fatal("not kept awake")
	}
	done()
}

func TestTotalMemoryOnWindows(t *testing.T) {
	if m := TotalMemory(); m < 1<<30 {
		t.Fatalf("memory %d", m)
	}
}
