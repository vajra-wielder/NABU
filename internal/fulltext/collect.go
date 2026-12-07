package fulltext

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// The words' lists of articles are collected in parallel: each word goes
// to one of several collectors (by a hash of it, worked out by the
// workers that read the articles), which keeps its lists and writes its
// own runs. With one collector, English's 1.1 billion postings were the
// build's bottleneck: reading took 13 minutes on 8 processors, the build
// 50, the processors mostly waiting for the one collector.

// collectors is how many: half the processors, 2 to 8.
func collectors() int {
	n := runtime.NumCPU() / 2
	if n < 2 {
		n = 2
	}
	if n > 8 {
		n = 8
	}
	return n
}

// docTerms are an article's words for one collector.
type docTerms struct {
	doc   uint32
	terms []termTF
}

// runBatch is word lists held in memory, written out as a run when they
// outgrow their budget.
type runBatch struct {
	b        *ftsBuilder
	budget   int
	lists    map[string][]posting
	mem      int
	flushing chan error    // the run being written, if any
	waited   time.Duration // waiting for its runs to be written
}

func newRunBatch(b *ftsBuilder, budget int) runBatch {
	return runBatch{b: b, budget: budget, lists: map[string][]posting{}}
}

// add files an article under a word.
func (r *runBatch) add(term string, p posting) {
	list, ok := r.lists[term]
	if !ok {
		r.mem += len(term) + 64
	}
	r.lists[term] = append(list, p)
	r.mem += 8
}

// full reports the lists have outgrown their budget.
func (r *runBatch) full() bool { return r.mem >= r.budget }

type collector struct {
	runBatch
	in  chan []docTerms
	err error
}

// split shares out an article's words among n collectors.
func split(terms []termTF, n int) [][]termTF {
	parts := make([][]termTF, n)
	for _, t := range terms {
		k := int(wordHash(t.term) % uint64(n))
		parts[k] = append(parts[k], t)
	}
	return parts
}

// startCollectors starts n collectors sharing the memory budget.
func (b *ftsBuilder) startCollectors(n int) *sync.WaitGroup {
	var wg sync.WaitGroup
	b.cols = make([]*collector, n)
	for i := range b.cols {
		c := &collector{runBatch: newRunBatch(b, b.budget/n), in: make(chan []docTerms, 4)}
		b.cols[i] = c
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.run()
		}()
	}
	return &wg
}

func (c *collector) run() {
	for docs := range c.in {
		if c.err != nil {
			continue // drained; the error is reported at the end
		}
		for _, d := range docs {
			for _, t := range d.terms {
				tf := t.tf
				if t.title {
					tf |= inTitle
				}
				c.add(t.term, posting{d.doc, tf})
			}
		}
		if c.full() {
			c.err = c.flush()
		}
	}
	if c.err == nil {
		c.err = c.flush()
	}
	if c.err == nil {
		c.err = c.wait()
	}
}

// flush writes the lists as a run, in the background: the workers go on
// reading meanwhile (they used to wait, 90 times in a build of English).
// One run is written at a time.
func (r *runBatch) flush() error {
	if err := r.wait(); err != nil {
		return err
	}
	if len(r.lists) == 0 {
		return nil
	}
	lists := r.lists
	name := r.b.newRun()
	r.lists, r.mem = map[string][]posting{}, 0
	done := make(chan error, 1)
	r.flushing = done
	go func() {
		err := writeRun(name, lists)
		if st, e := os.Stat(name); e == nil {
			atomic.AddInt64(&r.b.runBytes, st.Size())
		}
		done <- err
	}()
	return nil
}

// wait waits for the run being written, if any.
func (r *runBatch) wait() error {
	if r.flushing == nil {
		return nil
	}
	start := time.Now()
	err := <-r.flushing
	r.waited += time.Since(start)
	r.flushing = nil
	return err
}

// newRun names the next run. Runs are merged in the order of their
// names, and a collector's runs hold its words' articles in order.
func (b *ftsBuilder) newRun() string {
	b.runsMu.Lock()
	defer b.runsMu.Unlock()
	name := filepath.Join(b.tmp, fmt.Sprintf("run-%05d", len(b.runs)))
	b.runs = append(b.runs, name)
	return name
}
