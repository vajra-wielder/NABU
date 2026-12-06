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

type collector struct {
	b        *ftsBuilder
	budget   int
	batch    map[string][]posting
	mem      int
	in       chan []docTerms
	flushing chan error
	err      error
	waited   time.Duration // waiting for its runs to be written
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
		c := &collector{b: b, budget: b.budget / n, batch: map[string][]posting{}, in: make(chan []docTerms, 4)}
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
				list, ok := c.batch[t.term]
				if !ok {
					c.mem += len(t.term) + 64
				}
				tf := t.tf
				if t.title {
					tf |= inTitle
				}
				c.batch[t.term] = append(list, posting{d.doc, tf})
				c.mem += 8
			}
		}
		if c.mem >= c.budget {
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

// flush writes the batch as a run, in the background (one at a time).
func (c *collector) flush() error {
	if err := c.wait(); err != nil {
		return err
	}
	if len(c.batch) == 0 {
		return nil
	}
	batch := c.batch
	name := c.b.newRun()
	c.batch, c.mem = map[string][]posting{}, 0
	done := make(chan error, 1)
	c.flushing = done
	go func() {
		err := writeRun(name, batch)
		if st, e := os.Stat(name); e == nil {
			atomic.AddInt64(&c.b.runBytes, st.Size())
		}
		done <- err
	}()
	return nil
}

func (c *collector) wait() error {
	if c.flushing == nil {
		return nil
	}
	start := time.Now()
	err := <-c.flushing
	c.waited += time.Since(start)
	c.flushing = nil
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
