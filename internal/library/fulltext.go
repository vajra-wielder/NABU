package library

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/vajra-wielder/nabu/internal/drivefile"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/fulltext"
	"github.com/vajra-wielder/nabu/internal/sysutil"
)

// Full-text index states. Search inside article text is optional: it
// means reading the whole dump once, so the reader chooses when.
const (
	FTNone     = ""
	FTQueued   = "queued"
	FTBuilding = "building"
	FTReady    = "ready"
	FTFailed   = "failed"
)

type ftState struct {
	state   string
	done    int64
	total   int64
	err     string
	started time.Time
	index   *fulltext.Index
	stop    chan struct{}
}

// FTStatus is a snapshot of a book's full-text index.
type FTStatus struct {
	State   string
	Done    int64 // streams read
	Total   int64
	Err     string
	Elapsed time.Duration
	ETA     time.Duration
	Meta    *fulltext.Meta
}

func (l *Library) ftPath(f *dump.Files) string {
	return l.Drive.FullText(f.Key())
}

// openFullText opens an existing full-text index. The caller holds b.mu
// or b is not yet shared.
func (l *Library) openFullText(b *Book) {
	ix, err := fulltext.Open(l.ftPath(b.Files), b.Files)
	if err != nil {
		// Only an index of another dump (or one cut short) goes; one that
		// could not be read just now (a drive with a loose connection)
		// is kept for next time: it took hours to build.
		if errors.Is(err, fulltext.ErrStale) {
			os.Remove(l.ftPath(b.Files))
		}
		return
	}
	b.ft.index, b.ft.state = ix, FTReady
}

// closeFullText releases the index; the caller holds b.mu.
func (b *Book) closeFullText() {
	if b.ft.index != nil {
		b.ft.index.Close()
		b.ft.index = nil
	}
}

// FullText returns the full-text index, or nil.
func (b *Book) FullText() *fulltext.Index {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.ft.index
}

// FTStatus reports the state of the book's full-text index.
func (b *Book) FTStatus() FTStatus {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := FTStatus{State: b.ft.state, Done: b.ft.done, Total: b.ft.total, Err: b.ft.err}
	if b.ft.state == FTBuilding && !b.ft.started.IsZero() {
		s.Elapsed = time.Since(b.ft.started)
		if b.ft.done > 0 && b.ft.total > b.ft.done {
			s.ETA = time.Duration(float64(s.Elapsed) * float64(b.ft.total-b.ft.done) / float64(b.ft.done))
		}
	}
	if b.ft.index != nil {
		m := b.ft.index.Meta
		s.Meta = &m
	}
	return s
}

// BuildFullText queues building the full-text index of a ready book.
func (l *Library) BuildFullText(id string) error {
	b := l.Get(id)
	if b == nil {
		return errors.New("no such book")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.reader == nil {
		return errors.New("this Wikipedia is still being prepared")
	}
	switch b.ft.state {
	case FTQueued, FTBuilding:
		return nil
	}
	l.setWanted(b.Files.DB, true)
	b.ft = ftState{state: FTQueued, index: b.ft.index, stop: make(chan struct{})}
	select {
	case l.ftQueue <- b:
		return nil
	default:
		b.ft.state = FTNone
		return errors.New("too many builds waiting")
	}
}

// CancelFullText stops a queued or running build.
func (l *Library) CancelFullText(id string) {
	if b := l.Get(id); b != nil {
		l.setWanted(b.Files.DB, false)
		b.mu.Lock()
		if b.ft.stop != nil && (b.ft.state == FTQueued || b.ft.state == FTBuilding) {
			close(b.ft.stop)
			b.ft.stop = nil
		}
		b.mu.Unlock()
	}
}

// ftWorker builds one full-text index at a time.
func (l *Library) ftWorker() {
	for b := range l.ftQueue {
		l.buildFullText(b)
	}
}

func (l *Library) buildFullText(b *Book) {
	b.mu.Lock()
	rd, stop := b.reader, b.ft.stop
	if b.ft.state != FTQueued || rd == nil || stop == nil {
		if b.ft.state == FTQueued {
			b.ft.state = FTNone
		}
		b.mu.Unlock()
		return
	}
	b.mu.Unlock()
	// Not on the battery: building reads the whole dump for an hour or more.
	for waited := false; l.onBattery != nil && l.onBattery(); waited = true {
		if !waited {
			b.mu.Lock()
			b.ft.err = "Waiting for the computer to be plugged in (building search inside articles takes long, and the battery is for reading)."
			b.mu.Unlock()
		}
		select {
		case <-stop:
			b.mu.Lock()
			b.ft.state, b.ft.err = FTNone, ""
			b.mu.Unlock()
			return
		case <-time.After(30 * time.Second):
		}
	}
	b.mu.Lock()
	b.ft.err = ""
	b.ft.state, b.ft.started = FTBuilding, time.Now()
	// Windows cannot replace a file that is open, so the old index (if
	// any) closes now; search inside articles returns when this finishes.
	b.closeFullText()
	b.mu.Unlock()

	defer sysutil.KeepAwake()()
	out := l.ftPath(b.Files)
	tmp := l.Drive.Temp(b.Files.Key() + "-fts")
	os.MkdirAll(filepath.Dir(out), 0o755)
	err := fulltext.Build(rd, out, tmp, fulltext.Options{
		MemBudget: BuildBudget(),
		Stop:      stop,
		Progress: func(done, total int64) {
			b.mu.Lock()
			b.ft.done, b.ft.total = done, total
			b.mu.Unlock()
		},
	})
	os.RemoveAll(tmp)
	var ix *fulltext.Index
	if err == nil {
		ix, err = fulltext.Open(out, b.Files)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.ft.stop = nil
	switch {
	case errors.Is(err, fulltext.ErrStopped):
		b.ft.state = FTNone
		l.openFullText(b) // the previous index, if it is still there
	case err != nil:
		b.ft.state, b.ft.err = FTFailed, fmt.Sprintf("could not build full-text search: %v", err)
	default:
		b.closeFullText()
		b.ft.index, b.ft.state = ix, FTReady
	}
}

// FullTextEstimate guesses build time and size from the dump size
// alone, until BuildEstimate has measured it. Measured on English
// Wikipedia: 22.8 GB in 2 h 24 min on a laptop. Simple English goes three
// times faster per byte (shorter articles, fewer templates), so the guess
// takes the slower: about 0.6 MB a second for each core, counting at
// most 4 (more share the memory and run hot).
func FullTextEstimate(dumpBytes int64, cores int) (minutes int, bytes int64) {
	if cores < 1 {
		cores = 1
	}
	if cores > 4 {
		cores = 4
	}
	secs := float64(dumpBytes) / (0.6e6 * float64(cores))
	return int(secs/60) + 1, dumpBytes / 9
}

// BuildEstimate is how long building b's search inside articles would
// take on this computer: timed on a sample of the dump (a few seconds,
// in the background, once), and until then guessed from its size.
func (l *Library) BuildEstimate(b *Book) (minutes int, bytes int64, measured bool) {
	minutes, bytes = FullTextEstimate(b.Files.Size, runtime.NumCPU()-1)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ftEst > 0 {
		return int(b.ftEst.Minutes()) + 1, bytes, true
	}
	if !b.ftTiming && b.reader != nil {
		b.ftTiming = true
		rd := b.reader
		go func() {
			est, ok := fulltext.Estimate(rd, 3*time.Second)
			b.mu.Lock()
			defer b.mu.Unlock()
			if ok {
				b.ftEst = est
			}
		}()
	}
	return minutes, bytes, false
}

// The wikis whose readers built search inside articles are remembered on
// the drive, so a newly downloaded dump of them gets it automatically,
// even if the old copy is deleted before the new one is ready.
func (l *Library) wantPath() string { return filepath.Join(l.Drive.Search, "wanted.json") }

func (l *Library) loadWanted() {
	l.wantMu.Lock()
	defer l.wantMu.Unlock()
	l.ftWant = map[string]bool{}
	if b, err := os.ReadFile(l.wantPath()); err == nil {
		var v struct{ Wikis []string }
		if json.Unmarshal(b, &v) == nil {
			for _, w := range v.Wikis {
				l.ftWant[w] = true
			}
		}
	}
	// Indexes built before this was recorded count too.
	ents, _ := os.ReadDir(l.Drive.Search)
	for _, e := range ents {
		if n := e.Name(); strings.HasSuffix(n, ".nfts") {
			if i := strings.LastIndexByte(n, '-'); i > 0 {
				l.ftWant[n[:i]] = true
			}
		}
	}
}

func (l *Library) setWanted(db string, on bool) {
	l.wantMu.Lock()
	defer l.wantMu.Unlock()
	if l.ftWant[db] == on {
		return
	}
	if on {
		l.ftWant[db] = true
	} else {
		delete(l.ftWant, db)
	}
	var v struct {
		Wikis []string `json:"wikis"`
	}
	for w := range l.ftWant {
		v.Wikis = append(v.Wikis, w)
	}
	sort.Strings(v.Wikis)
	os.MkdirAll(filepath.Dir(l.wantPath()), 0o755)
	if b, err := json.MarshalIndent(v, "", "  "); err == nil {
		drivefile.WriteFile(l.wantPath(), b)
	}
}

// WantsFullText reports whether search inside articles is kept for db.
func (l *Library) WantsFullText(db string) bool {
	l.wantMu.Lock()
	defer l.wantMu.Unlock()
	return l.ftWant[db]
}

// autoFullText queues search inside articles for a newly ready dump when
// its wiki had it before, and only for the newest copy of that wiki.
func (l *Library) autoFullText(b *Book) {
	if !l.WantsFullText(b.Files.DB) || b.Reader() == nil {
		return
	}
	for _, o := range l.Books() {
		if o.Files.DB == b.Files.DB && o.Files.Date > b.Files.Date {
			return
		}
	}
	if st := b.FTStatus().State; st != FTNone {
		return
	}
	l.BuildFullText(b.ID)
}
