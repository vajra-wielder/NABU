package library

import (
	"testing"

	"github.com/vajra-wielder/nabu/internal/pictures"
)

// A job that spent hours going back over passes it had done, fetching
// little, then downloaded steadily: the time left goes by the recent pace,
// not by its whole life.
func TestPaceIsRecent(t *testing.T) {
	ps := &picState{}
	// 10 hours, 2,000 pictures: going back over passes already done.
	for s := 0; s <= 36000; s += 60 {
		ps.notePace(pictures.Job{Seconds: float64(s), Fetched: s / 18})
	}
	base := 36000 / 18
	// Then an hour at 9,000 pictures an hour.
	for s := 60; s <= 3600; s += 60 {
		ps.notePace(pictures.Job{Seconds: float64(36000 + s), Fetched: base + s*9000/3600})
	}
	if got := ps.perHour(); got < 8900 || got > 9100 {
		t.Fatalf("pace %d an hour, want about 9000", got)
	}
	if len(ps.pace) > 32 {
		t.Fatalf("%d samples kept, want about half an hour's", len(ps.pace))
	}

	// Too little to tell, and a new job starting over.
	short := &picState{}
	short.notePace(pictures.Job{Seconds: 0, Fetched: 0})
	short.notePace(pictures.Job{Seconds: 300, Fetched: 750})
	if got := short.perHour(); got != 0 {
		t.Fatalf("pace after 5 minutes %d, want none yet", got)
	}
	ps.notePace(pictures.Job{Seconds: 10, Fetched: 5})
	if len(ps.pace) != 1 {
		t.Fatalf("a new job kept %d old samples", len(ps.pace)-1)
	}
}
