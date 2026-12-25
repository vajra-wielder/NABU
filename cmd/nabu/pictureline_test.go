package main

import (
	"strings"
	"testing"
	"time"

	"github.com/vajra-wielder/nabu/internal/library"
)

// The picture progress fits a window 80 characters wide.
func TestPictureLineFits(t *testing.T) {
	st := library.PicStatus{State: library.PicRunning, Done: 1218, Total: 2651670, Pictures: 61796, Shared: 800000,
		Bytes: 1 << 30, SBytes: 12 << 30, Want: 3291000, ETA: 270 * time.Hour}
	line := pictureLine(st) + ", waiting"
	if len(line) > 79 {
		t.Fatalf("%d characters: %q", len(line), line)
	}
	if !strings.Contains(line, "26.2%") || !strings.Contains(line, "pass 1/3") || !strings.Contains(line, "11 days left") {
		t.Fatalf("%q", line)
	}
	t.Log(line)
}
