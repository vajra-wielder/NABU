package fulltext

import (
	"bufio"
	"container/heap"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The words' lists of articles are written to the disk in runs, each
// sorted by word, when the memory for them is used up, and merged into
// the index at the end (ftsBuilder.write).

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
			r.b.runBytes.Add(st.Size())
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

func writeRun(name string, batch map[string][]posting) error {
	terms := make([]string, 0, len(batch))
	for t := range batch {
		terms = append(terms, t)
	}
	sort.Strings(terms)
	f, err := os.Create(name)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	var tmp [binary.MaxVarintLen64]byte
	for _, t := range terms {
		list := batch[t]
		w.Write(tmp[:binary.PutUvarint(tmp[:], uint64(len(t)))])
		w.WriteString(t)
		w.Write(tmp[:binary.PutUvarint(tmp[:], uint64(len(list)))])
		for _, p := range list {
			w.Write(tmp[:binary.PutUvarint(tmp[:], uint64(p.doc))])
			w.WriteByte(p.tf)
		}
	}
	if err := w.Flush(); err != nil {
		f.Close()
		return friendly(err)
	}
	return f.Close()
}

type runCursor struct {
	f    *os.File
	r    *bufio.Reader
	term string
	n    uint64
	ok   bool
}

func (c *runCursor) advance() error {
	l, err := binary.ReadUvarint(c.r)
	if err == io.EOF {
		c.ok = false
		return nil
	}
	if err != nil {
		return err
	}
	buf := make([]byte, l)
	if _, err := io.ReadFull(c.r, buf); err != nil {
		return err
	}
	c.term = string(buf)
	c.n, err = binary.ReadUvarint(c.r)
	c.ok = err == nil
	return err
}

type cursorHeap []*runCursor

func (h cursorHeap) Len() int { return len(h) }
func (h cursorHeap) Less(i, j int) bool {
	if h[i].term != h[j].term {
		return h[i].term < h[j].term
	}
	return h[i].f.Name() < h[j].f.Name() // earlier runs hold earlier docs
}
func (h cursorHeap) Swap(i, j int)       { h[i], h[j] = h[j], h[i] }
func (h *cursorHeap) Push(x interface{}) { *h = append(*h, x.(*runCursor)) }
func (h *cursorHeap) Pop() interface{} {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// take appends to docs the articles of term in every run, and moves the
// runs past it.
func (h *cursorHeap) take(term string, docs []posting) ([]posting, error) {
	for h.Len() > 0 && (*h)[0].term == term {
		c := (*h)[0]
		for i := uint64(0); i < c.n; i++ {
			d, err := binary.ReadUvarint(c.r)
			if err != nil {
				return nil, err
			}
			tf, err := c.r.ReadByte()
			if err != nil {
				return nil, err
			}
			docs = append(docs, posting{uint32(d), tf})
		}
		if err := c.advance(); err != nil {
			return nil, err
		}
		if c.ok {
			heap.Fix(h, 0)
		} else {
			heap.Pop(h)
		}
	}
	return docs, nil
}
