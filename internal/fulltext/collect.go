package fulltext

import (
	"runtime"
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
func (b *ftsBuilder) startCollectors(n int) {
	b.cols = make([]*collector, n)
	for i := range b.cols {
		c := &collector{runBatch: newRunBatch(b, b.budget/n), in: make(chan []docTerms, 4)}
		b.cols[i] = c
		b.colsDone.Add(1)
		go func() {
			defer b.colsDone.Done()
			c.run()
		}()
	}
}

// closeCollectors ends the collectors (every way out of the reading) and
// reports the first error one of them met.
func (b *ftsBuilder) closeCollectors() error {
	var err error
	b.colsClosed.Do(func() {
		for _, c := range b.cols {
			close(c.in)
		}
		b.colsDone.Wait()
		var waited time.Duration
		for _, c := range b.cols {
			if c.waited > waited {
				waited = c.waited
			}
		}
		b.phases["waiting for runs"] += waited.Seconds()
	})
	for _, c := range b.cols {
		if c.err != nil && err == nil {
			err = c.err
		}
	}
	return err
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
