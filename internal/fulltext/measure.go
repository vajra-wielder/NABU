package fulltext

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vajra-wielder/nabu/internal/dump"
)

// MeasureBuild times the work of building on a sample of rd's bundles,
// spread through the whole dump, on this computer with the workers a
// build uses, for about d: what a build of all of it would take.
//
// Build time is mostly decompressing and turning wikitext into text, and
// how fast that goes depends on the wiki (English articles carry far more
// templates and references per byte than Simple English ones) and on the
// computer (its real cores, its memory, whether it is on battery): no
// rate measured elsewhere predicts it well. A few seconds of the real
// work here does.
func MeasureBuild(rd interface {
	StreamCount() int
	StreamBytes(s uint32) int64
}, newScan func() (scan func(s uint32), done func()), workers int, d time.Duration) (total time.Duration, ok bool) {
	n := rd.StreamCount()
	if n == 0 {
		return 0, false
	}
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	// Every k-th bundle from a few starting points, so the sample covers
	// the whole dump (its early and late parts differ).
	order := make(chan uint32, workers)
	stopAt := time.Now().Add(d)
	go func() {
		defer close(order)
		step := n / 97
		if step < 1 {
			step = 1
		}
		for off := 0; off < step; off += 1 + step/7 {
			for s := off; s < n; s += step {
				if time.Now().After(stopAt) {
					return
				}
				order <- uint32(s)
			}
		}
	}()
	var bytes int64
	var wg sync.WaitGroup
	start := time.Now()
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			scan, done := newScan()
			defer done()
			for s := range order {
				scan(s)
				atomic.AddInt64(&bytes, rd.StreamBytes(s))
			}
		}()
	}
	wg.Wait()
	took := time.Since(start)
	if bytes == 0 || took <= 0 {
		return 0, false
	}
	var all int64
	for s := 0; s < n; s++ {
		all += rd.StreamBytes(uint32(s))
	}
	return time.Duration(float64(took) * float64(all) / float64(bytes)), true
}

// Titles are what titles name, read from a dump's title index: the
// vocabulary of a build (ReadTitles), to be read once for an estimate
// and the build after it.
type Titles struct {
	sets *titleSets
	took time.Duration
}

// ReadTitles reads the titles of rd's dump (English: 19 million, about
// two minutes).
func ReadTitles(rd *dump.Reader) *Titles {
	start := time.Now()
	lang := Lang(rd.Files.DB, rd.Site())
	sets := newTitleSets(rd.Index, rulesFor(lang))
	return &Titles{sets: sets, took: time.Since(start)}
}

// Estimate measures how long building the index of rd's dump would take
// on this computer, sampling for about d: the titles are read (or given:
// a build given the same does not read them again), then the articles of
// a sample are read with them, as a build does, and the rest of a build
// added. Measured on English: merging and writing took a tenth of the
// time of reading; and without the titles a sample ran 1.6 times faster
// than the build (its tables of words fit in the processor's cache).
func Estimate(rd *dump.Reader, d time.Duration, titles ...*Titles) (time.Duration, bool) {
	// The titles' time counts when they are read for this estimate (the
	// build will read them again), not when they were read before it.
	var t *Titles
	took := time.Duration(0)
	if len(titles) > 0 && titles[0] != nil {
		t = titles[0]
	} else {
		t = ReadTitles(rd)
		took = t.took
	}
	reading, ok := MeasureBuild(rd.Index, buildSample(rd, t.sets), 0, d)
	if !ok {
		return 0, false
	}
	return took + time.Duration(float64(reading)*estimateFactor(reading)), true
}

// estimateFactor turns the time measured on a few seconds of reading and
// filing into a build's: merging the lists and writing the index come
// after, and half an hour of work runs slower than a few seconds (a
// laptop warms up). English: 16 minutes measured, 29 built (24 reading
// and filing, 4 merging), so 1.7 times; Simple English: 25 seconds
// measured, 29 built, so 1.2. In between, it grows with the time measured.
func estimateFactor(measured time.Duration) float64 {
	share := measured.Minutes() / 10
	if share > 1 {
		share = 1
	}
	return 1.2 + 0.5*share
}

// buildSample is a build's work on one bundle, for timing it: the
// articles read, and their words filed into lists as the collectors do
// (timing the reading alone said 15 minutes for English, which took 50
// when one collector did the filing).
func buildSample(rd *dump.Reader, sets *titleSets) func() (func(uint32), func()) {
	site := rd.Site()
	lang := Lang(rd.Files.DB, site)
	rules := rulesFor(lang)
	n := collectors()
	return func() (func(uint32), func()) {
		wr := rd
		closeIt := func() {}
		if w, err := rd.Worker(); err == nil {
			wr, closeIt = w, func() { w.Close() }
		}
		admitted := map[string]bool{}
		lists := map[string][]posting{}
		filed := 0
		return func(s uint32) {
			res := scanStream(wr, site, s, rules, lang, sets, admitted)
			for i, d := range res.docs {
				for _, part := range split(d.terms, n) {
					for _, t := range part {
						lists[t.term] = append(lists[t.term], posting{uint32(i), t.tf})
						filed++
					}
				}
			}
			if filed > 1<<22 { // as a collector writes its lists out
				lists, filed = map[string][]posting{}, 0
			}
		}, closeIt
	}
}
