package fulltext

import (
	"bufio"
	"container/heap"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/sysutil"
	"github.com/vajra-wielder/nabu/internal/wikitext"
)

// File layout of a full-text index (".nfts"):
//
//	"NABUFTS1"
//	postings    per term, its articles with the term's weight in each
//	            (tfBucket); format 3: see postings.go (format 2: one uvarint
//	            per article, the doc-number delta shifted left 2, with the
//	            weight in the low 2 bits)
//	dictionary  terms in byte order, 128 per block; a block starts with
//	            the postings offset of its first term, then each term
//	            front-coded with its document count and postings length
//	            (postings follow one another, so offsets need not be kept)
//	docs        per article: stream and page id (as differences from the
//	            previous article, absolute at the start of each block of
//	            128), title
//	geo         articles with coordinates: doc, latitude, longitude
//	lengths     format 3: per article a byte, 8·log2(1+words), so long
//	            articles do not win on length alone
//	meta        JSON
//	trailer     section offsets, "NABUEND2"
const (
	ftsMagic      = "NABUFTS1"
	ftsEnd        = "NABUEND2"
	dictBlock     = 128
	docBlock      = 128
	ftsTrailer    = 7*8 + 8
	FormatVersion = 4
)

// WordRules counts the changes to which words are indexed (vocab.go): an
// index built with older rules works, and is built again when asked.
// 1: general words, pairs; 2: titles make the vocabulary, titles of 2-4
// words; 3: every article's links and categories kept; 4: the words of
// redirects' titles count for their articles.
const WordRules = 4

// buildVersion is the format Build writes: FormatVersion, or 2 in tests
// that check older indexes still work.
var buildVersion = FormatVersion

// Meta describes a full-text index.
type Meta struct {
	Version   int           `json:"version"`
	Docs      int           `json:"docs"`
	Terms     int           `json:"terms"`
	Geo       int           `json:"geo"`
	Lang      string        `json:"lang"`
	Stopwords []string      `json:"stopwords"`            // the language's little words, and any word in over 40% of articles: not indexed
	Capital   []string      `json:"capital"`              // little words still indexed when capitalised ("May")
	Common    []string      `json:"common"`               // the words dropped for being in over 40% of articles
	General   []string      `json:"general"`              // common words that name nothing, not indexed (vocab.go)
	Phrases   int           `json:"phrases"`              // titles of 2 to 4 words indexed as one term
	Noise     int           `json:"noise"`                // rare words of no use to search, not indexed (vocab.go)
	TitleDict []byte        `json:"title_dict,omitempty"` // format 4: the dictionary of the compressed titles
	Rules     int           `json:"rules,omitempty"`      // the word rules it was built with (WordRules)
	Postings  int64         `json:"postings"`
	AvgLen    float64       `json:"avg_len,omitempty"`  // words in an average article (format 3)
	LensOff   int64         `json:"lens_off,omitempty"` // where the lengths are (format 3)
	Sources   []dump.Source `json:"sources"`
	Built     time.Time     `json:"built"`
	Seconds   float64       `json:"seconds"`
	// Phases: the seconds of each part of the build (titles: reading the
	// titles; reading: the articles; merging: the runs into the lists;
	// writing: the rest), and Runs: how many runs were merged.
	Phases map[string]float64 `json:"phases,omitempty"`
	Runs   int                `json:"runs,omitempty"`
	// RunBytes: the size of the runs written to the disk and read back.
	RunBytes int64 `json:"run_bytes,omitempty"`
	// HasLinks: built with every article's links and categories (Links:
	// how many links, InCategories: how many places in categories).
	HasLinks     bool  `json:"has_links,omitempty"`
	Links        int64 `json:"links,omitempty"`
	InCategories int64 `json:"in_categories,omitempty"`
}

// Older reports an index built by an older NABU: it works, and built
// again it takes less room, finds better or does more.
func (m Meta) Older() bool { return m.Version < FormatVersion || m.Rules < WordRules }

// isMarked reports a term that is not a word: a title of several words,
// a link or a category.
func isMarked(t string) bool { return t != "" && t[0] >= linkMark[0] }

// Progress reports streams processed out of the total.
type Progress func(done, total int64)

// Options tune a build.
type Options struct {
	Workers   int // parallel decompression; default: every CPU
	MemBudget int // bytes for postings before spilling to disk
	Progress  Progress
	Stop      <-chan struct{} // closed to abandon the build
	Every     int             // studies: read only every Every-th bundle (0: all)
	Titles    *Titles         // the titles, if read already (ReadTitles)
}

type docOut struct {
	stream  uint32
	pageID  uint64
	title   string
	length  uint32 // words indexed, title words counted thrice
	oneWord string // the title, when it is one word and not a disambiguation page
	terms   []termTF
	parts   [][]termTF // terms, shared out among the collectors
	coord   *wikitext.Coord
}

type termTF struct {
	term  string
	tf    uint8 // up to 127
	title bool  // in the article's title
}

// In the runs, a posting's weight byte carries in its top bit whether
// the term is in the article's title.
const inTitle = 0x80

type posting struct {
	doc uint32
	tf  uint8
}

// ErrStopped is returned when a build is cancelled.
var ErrStopped = errors.New("fulltext: build stopped")

// Build scans every article of rd's dump and writes the index to out.
func Build(rd *dump.Reader, out, tmpDir string, opt Options) error {
	start := time.Now()
	if opt.Workers <= 0 {
		// Every processor: the one collecting the results is mostly idle.
		opt.Workers = runtime.NumCPU()
	}
	if opt.MemBudget <= 0 {
		opt.MemBudget = 128 << 20
		// A small computer (a Raspberry Pi with 1 GB): fewer word lists
		// held before they are written out, slower but within its memory.
		if m := sysutil.TotalMemory(); m > 0 && m < 2<<30 {
			opt.MemBudget = 32 << 20
		}
	}
	prev := debug.SetMemoryLimit(math.MaxInt64)
	defer debug.SetMemoryLimit(prev)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return err
	}
	b := &ftsBuilder{tmp: tmpDir, budget: opt.MemBudget, batch: map[string][]posting{}, oneWord: map[string]bool{}, tw: titleWords{}}
	defer b.cleanup()
	docsTmp, err := os.Create(filepath.Join(tmpDir, "docs"))
	if err != nil {
		return err
	}
	defer docsTmp.Close()
	b.docs = bufio.NewWriterSize(docsTmp, 1<<20)
	redirTmp, err := os.Create(filepath.Join(tmpDir, "redirects"))
	if err != nil {
		return err
	}
	defer redirTmp.Close()
	b.redirects = bufio.NewWriterSize(redirTmp, 1<<20)

	site := rd.Site()
	lang := Lang(rd.Files.DB, site)
	rules := NewRules(Stopwords(lang), CapitalNames(lang))
	var titles *titleSets
	if opt.Titles != nil {
		titles = opt.Titles.sets
	} else {
		titles = newTitleSets(rd.Index, rules)
	}
	setMemoryCeiling(opt.MemBudget)
	b.phases = map[string]float64{"titles": time.Since(start).Seconds()}
	readStart := time.Now()
	total := rd.Index.StreamCount()
	nCols := collectors()
	colsDone := b.startCollectors(nCols)
	var closeOnce sync.Once
	// closeCols ends the collectors (every way out of the reading) and
	// reports the first error one of them met.
	closeCols := func() error {
		var err error
		closeOnce.Do(func() {
			for _, c := range b.cols {
				close(c.in)
			}
			colsDone.Wait()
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
	defer closeCols()
	jobs := make(chan uint32, opt.Workers*2)
	results := make(chan streamResult, opt.Workers*2)
	var wg sync.WaitGroup
	for w := 0; w < opt.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			wr := rd
			if w, err := rd.Worker(); err == nil {
				wr = w
				defer w.Close()
			}
			admitted := map[string]bool{}
			for s := range jobs {
				res := scanStream(wr, site, s, rules, lang, titles, admitted)
				for i := range res.docs {
					res.docs[i].parts = split(res.docs[i].terms, nCols)
					res.docs[i].terms = nil
				}
				results <- res
			}
		}()
	}
	go func() {
		defer close(jobs)
		for s := 0; s < total; s++ {
			if opt.Every > 1 && s%opt.Every != 0 {
				continue
			}
			select {
			case jobs <- uint32(s):
			case <-opt.Stop:
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	// Streams finish out of order; take them in order so article numbers
	// follow the dump.
	pending := map[uint32]streamResult{}
	next := uint32(0)
	step := uint32(1)
	if opt.Every > 1 {
		step = uint32(opt.Every)
	}
	var firstErr error
	for res := range results {
		pending[res.stream] = res
		for {
			r, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			next += step
			if r.err != nil && firstErr == nil {
				firstErr = fmt.Errorf("stream %d: %w", r.stream, r.err)
			}
			if firstErr == nil {
				if err := b.addStream(r.docs); err != nil {
					firstErr = err
				}
				b.keepRedirects(r.redirects)
			}
			if opt.Progress != nil {
				opt.Progress(int64(next), int64(total))
			}
		}
	}
	select {
	case <-opt.Stop:
		return ErrStopped
	default:
	}
	if firstErr != nil {
		return firstErr
	}
	if int(next) < total {
		return errors.New("fulltext: not every stream was read")
	}
	if err := closeCols(); err != nil {
		return err
	}
	if err := b.docs.Flush(); err != nil {
		return err
	}
	b.phases["reading"] = time.Since(readStart).Seconds()
	redirStart := time.Now()
	if err := b.addRedirects(redirTmp, rules, titles, lang); err != nil {
		return err
	}
	b.phases["redirects"] = time.Since(redirStart).Seconds()
	b.lang = lang
	meta := &Meta{Rules: WordRules, Version: buildVersion, Lang: lang, Stopwords: Stopwords(lang), Capital: CapitalNames(lang), Docs: int(b.ndocs), Geo: len(b.geo), Sources: dump.SourcesOf(rd.Files), Built: time.Now().UTC(), HasLinks: true}
	tmpOut := out + ".tmp"
	if err := b.write(tmpOut, docsTmp, meta, start); err != nil {
		os.Remove(tmpOut)
		return err
	}
	return os.Rename(tmpOut, out)
}

type streamResult struct {
	stream    uint32
	docs      []docOut
	redirects [][2]string // a redirect's title and the title it leads to
	err       error
}

// Lang is the language of a wiki, for its list of little words.
func Lang(db string, site *dump.Siteinfo) string {
	if site != nil && site.Lang != "" && !strings.HasPrefix(db, "simple") {
		return site.Lang
	}
	return dump.LangOf(db)
}

func scanStream(rd *dump.Reader, site *dump.Siteinfo, s uint32, rules Rules, lang string, titles *titleSets, admitted map[string]bool) streamResult {
	pages, err := rd.StreamPages(s)
	if err != nil {
		return streamResult{stream: s, err: err}
	}
	res := streamResult{stream: s}
	// admitted: the words a worker has met, indexed or not (a name aside),
	// kept from bundle to bundle (looking a word up in the titles' tables
	// misses the processor's cache on English); emptied now and then.
	if admitted == nil || len(admitted) > 1<<19 {
		for k := range admitted {
			delete(admitted, k)
		}
		if admitted == nil {
			admitted = map[string]bool{}
		}
	}
	for _, p := range pages {
		if !dump.ContentNS(rd.Files.DB, p.NS) {
			continue
		}
		if p.Redirect != "" {
			// Its name is another name of the article: searched for too.
			if t := strings.TrimSpace(strings.SplitN(p.Redirect, "#", 2)[0]); t != "" && t != p.Title {
				res.redirects = append(res.redirects, [2]string{p.Title, t})
			}
			continue
		}
		counts := map[string]int{}
		titled := map[string]bool{}
		add := func(w int) func(string, Case, bool) {
			return adder(counts, titled, w, rules, titles, admitted, lang)
		}
		TokenizeBreaks(p.Title, add(3)) // title words weigh more
		TokenizeBreaks(wikitext.PlainText(withoutBoilerplate(p.Text, lang), site), add(1))
		// Its links and categories, for "What links here" and the
		// members of a category: once each, as terms no word can be.
		if keepLinks {
			wikitext.EachLink(p.Text, site, func(t string, cat bool) {
				if cat {
					counts[catMark+t] = 1
				} else if t != p.Title && (!titles.known || titles.pages.hasHash(wordHash(t))) {
					counts[linkMark+t] = 1
				}
			})
		}
		d := docOut{stream: s, pageID: p.ID, title: p.Title, terms: make([]termTF, 0, len(counts))}
		var tw []string
		Tokenize(p.Title, func(w string) { tw = append(tw, w) })
		if len(tw) == 1 && !isDisambiguation(p.Text) {
			d.oneWord = tw[0]
		}
		for t, c := range counts {
			if !isMarked(t) {
				d.length += uint32(c)
			}
			if c > 127 {
				c = 127
			}
			d.terms = append(d.terms, termTF{t, uint8(c), titled[t]})
		}
		if c, ok := wikitext.PrimaryCoord(p.Text); ok {
			d.coord = &c
		}
		res.docs = append(res.docs, d)
	}
	return res
}

// adder returns the function that counts each word met (TokenizeBreaks)
// into counts, w times: titles (w > 1) with all their words, the text
// only with the words of the vocabulary; and titles of several words
// met in it as one term.
func adder(counts map[string]int, titled map[string]bool, w int, rules Rules, titles *titleSets, admitted map[string]bool, lang string) func(string, Case, bool) {
	var win []string  // the last words, for titles of several words
	var winH []uint64 // their hashes
	first := true
	return func(t string, c Case, brk bool) {
		if brk {
			win, winH = win[:0], winH[:0] // none across the end of a sentence or line
		}
		afterBreak := brk || first
		first = false
		if !rules.Keep(t, c) {
			return // little words do not part a title: "bank of England"
		}
		if junk(t) {
			win, winH = win[:0], winH[:0]
			return
		}
		win, winH = append(win, t), append(winH, wordHash(t))
		if len(win) > maxGram {
			win, winH = win[1:], winH[1:]
		}
		for n := 2; n <= len(win); n++ {
			g := win[len(win)-n:]
			if g[0] != g[1] && titles.grams[n].hasHash(gramOf(winH[len(winH)-n:])) {
				counts[gramKey(g)] += w
			}
		}
		if w == 1 && !(c != Lower && !afterBreak) {
			ok, seen := admitted[t]
			if !seen {
				ok = titles.admit(t, Lower, true, lang)
				admitted[t] = ok
			}
			if !ok {
				return
			}
		}
		counts[t] += w
		if w > 1 {
			titled[t] = true
		}
	}
}

type geoRec struct {
	doc      uint32
	lat, lon float32
}

type ftsBuilder struct {
	tmp     string
	budget  int
	batch   map[string][]posting
	mem     int
	runs    []string
	docs    *bufio.Writer
	ndocs   uint32
	docOffs []uint64 // offset in docs temp file of every docBlock-th doc
	docPos  uint64
	geo     []geoRec
	lens    []byte
	words   int64
	tw      titleWords // title words, for the dictionary of the titles

	lastStream uint32 // previous article in the block
	lastID     uint64

	lang string

	flushing chan error // the run being written, if any
	phases   map[string]float64

	oneWord map[string]bool // one-word titles of articles that are not disambiguation pages

	// articles: the hash of every article's title (wordHash): links to
	// anything else (an article not written, a redirect) are not kept.
	runBytes       int64 // written to runs (atomic)
	articles       []titleDoc
	articlesSorted bool

	redirects *bufio.Writer // the redirects met, to add when every article is known
	nredir    int

	cols   []*collector // the words' lists, collected in parallel (collect.go)
	runsMu sync.Mutex
}

// titleDoc: an article's number by the hash of its title.
type titleDoc struct {
	h   uint64
	doc uint32
}

func (b *ftsBuilder) addStream(docs []docOut) error {
	var tmp [binary.MaxVarintLen64]byte
	out := make([][]docTerms, len(b.cols))
	for _, d := range docs {
		doc := b.ndocs
		b.ndocs++
		if doc%docBlock == 0 {
			b.docOffs = append(b.docOffs, b.docPos)
			b.lastStream, b.lastID = 0, 0
		}
		n := binary.PutUvarint(tmp[:], uint64(d.stream-b.lastStream))
		b.docs.Write(tmp[:n])
		b.docPos += uint64(n)
		n = binary.PutVarint(tmp[:], int64(d.pageID-b.lastID))
		b.lastStream, b.lastID = d.stream, d.pageID
		b.docs.Write(tmp[:n])
		b.docPos += uint64(n)
		b.articles = append(b.articles, titleDoc{wordHash(d.title), doc})
		n = binary.PutUvarint(tmp[:], uint64(len(d.title)))
		b.docs.Write(tmp[:n])
		b.docs.WriteString(d.title)
		b.docPos += uint64(n + len(d.title))
		if d.oneWord != "" {
			b.oneWord[d.oneWord] = true
		}
		b.tw.add(doc, d.title)
		b.lens = append(b.lens, lenByte(d.length))
		b.words += int64(d.length)
		if d.coord != nil {
			b.geo = append(b.geo, geoRec{doc, float32(d.coord.Lat), float32(d.coord.Lon)})
		}
		for k, part := range d.parts {
			if len(part) > 0 {
				out[k] = append(out[k], docTerms{doc, part})
			}
		}
	}
	for k, c := range b.cols {
		if len(out[k]) > 0 {
			c.in <- out[k]
		}
	}
	return nil
}

// flush hands the batch to be sorted and written as a run file, in the
// background: the workers go on reading meanwhile (they used to wait, 90
// times in a build of English). One run is written at a time.
func (b *ftsBuilder) flush() error {
	w := time.Now()
	err := b.waitFlush()
	if b.phases != nil {
		b.phases["waiting for runs"] += time.Since(w).Seconds()
	}
	if err != nil {
		return err
	}
	if len(b.batch) == 0 {
		return nil
	}
	batch := b.batch
	name := b.newRun()
	b.batch = map[string][]posting{}
	b.mem = 0
	done := make(chan error, 1)
	b.flushing = done
	go func() {
		err := writeRun(name, batch)
		if st, e := os.Stat(name); e == nil {
			atomic.AddInt64(&b.runBytes, st.Size())
		}
		done <- err
	}()
	return nil
}

// waitFlush waits for the run being written, if any.
func (b *ftsBuilder) waitFlush() error {
	if b.flushing == nil {
		return nil
	}
	err := <-b.flushing
	b.flushing = nil
	return err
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

func (b *ftsBuilder) cleanup() {
	b.waitFlush()
	for _, r := range b.runs {
		os.Remove(r)
	}
	os.Remove(filepath.Join(b.tmp, "docs"))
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

func (b *ftsBuilder) write(path string, docsTmp *os.File, meta *Meta, start time.Time) error {
	if err := b.flush(); err != nil {
		return err
	}
	if err := b.waitFlush(); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	var pos int64
	write := func(p []byte) { w.Write(p); pos += int64(len(p)) }
	var tmp [binary.MaxVarintLen64]byte
	uv := func(v uint64) { write(tmp[:binary.PutUvarint(tmp[:], v)]) }
	write([]byte(ftsMagic))

	mergeStart := time.Now()
	// Merge the runs term by term, writing postings as we go.
	var h cursorHeap
	for _, name := range b.runs {
		rf, err := os.Open(name)
		if err != nil {
			return err
		}
		defer rf.Close()
		c := &runCursor{f: rf, r: bufio.NewReaderSize(rf, 256<<10)}
		if err := c.advance(); err != nil {
			return err
		}
		if c.ok {
			h = append(h, c)
		}
	}
	heap.Init(&h)
	type dictEntry struct {
		term      string
		df        uint32
		off, size uint64
	}
	var dict []dictEntry
	common := uint32(meta.Docs * 2 / 5)
	many := minCommonDocs(meta.Docs)
	words := newVocab(b.lang, b.oneWord) // the common words, for the pairs
	var docs []posting
	var list []byte
	isArticle := func(title string) bool { _, ok := b.docOfTitle(title); return ok }
	for h.Len() > 0 {
		term := h[0].term
		docs = docs[:0]
		for h.Len() > 0 && h[0].term == term {
			c := h[0]
			for i := uint64(0); i < c.n; i++ {
				d, err := binary.ReadUvarint(c.r)
				if err != nil {
					return err
				}
				tf, err := c.r.ReadByte()
				if err != nil {
					return err
				}
				docs = append(docs, posting{uint32(d), tf})
			}
			if err := c.advance(); err != nil {
				return err
			}
			if c.ok {
				heap.Fix(&h, 0)
			} else {
				heap.Pop(&h)
			}
		}
		docs = inOrder(docs)
		df := uint32(len(docs))
		titleDocs := uint32(0)
		for i := range docs {
			if docs[i].tf&inTitle != 0 {
				titleDocs++
				docs[i].tf &^= inTitle
			}
		}
		switch {
		case strings.HasPrefix(term, linkMark):
			if !isArticle(term[len(linkMark):]) {
				continue
			}
			meta.Links += int64(df)
		case strings.HasPrefix(term, catMark):
			meta.InCategories += int64(df)
		case rareNoise(term, b.lang, df):
			meta.Noise++
			continue
		case strings.HasPrefix(term, phraseMark):
			// A title of several common words, narrowing them down.
			ws := strings.Split(term[len(phraseMark):], " ")
			if len(ws) < 2 || !words.gram(ws, df) {
				continue
			}
			meta.Phrases++
		default:
			if meta.Docs >= 1000 && df > common {
				meta.Common = append(meta.Common, term)
				continue
			}
			if df >= many {
				if words.word(term, df, titleDocs) == general {
					meta.General = append(meta.General, term)
					continue
				}
			}
		}
		off := pos
		if buildVersion == 2 {
			last := uint32(0)
			for _, p := range docs {
				uv(uint64(p.doc-last)<<2 | uint64(tfBucket(p.tf)))
				last = p.doc
			}
		} else {
			list = appendList(list[:0], docs)
			write(list)
		}
		if !strings.HasPrefix(term, linkMark) && !strings.HasPrefix(term, catMark) {
			meta.Postings += int64(len(docs))
		}
		dict = append(dict, dictEntry{term, uint32(len(docs)), uint64(off), uint64(pos - off)})
	}
	meta.Terms = len(dict)

	b.phases["merging"] = time.Since(mergeStart).Seconds()
	restStart := time.Now()
	// Dictionary blocks and their directory.
	dictOff := pos
	var blockOffs []int64
	var blockFirst []string
	prev := ""
	for i, e := range dict {
		if i%dictBlock == 0 {
			blockOffs = append(blockOffs, pos)
			blockFirst = append(blockFirst, e.term)
			prev = ""
			uv(e.off)
		}
		shared := commonPrefix(prev, e.term)
		uv(uint64(shared))
		uv(uint64(len(e.term) - shared))
		write([]byte(e.term[shared:]))
		uv(uint64(e.df))
		uv(e.size)
		prev = e.term
	}
	dirOff := pos
	uv(uint64(len(blockOffs)))
	for i, o := range blockOffs {
		uv(uint64(o))
		uv(uint64(len(blockFirst[i])))
		write([]byte(blockFirst[i]))
	}

	// Documents: the temporary table and its block offsets, as it is
	// (formats 2 and 3) or with the titles compressed (format 4).
	docsOff := pos
	if _, err := docsTmp.Seek(0, io.SeekStart); err != nil {
		return err
	}
	offs := b.docOffs
	if buildVersion >= 4 {
		meta.TitleDict = b.tw.dict()
		offs = offs[:0:0]
		r := bufio.NewReaderSize(docsTmp, 1<<20)
		var blk []byte
		docs := make([]Doc, 0, docBlock)
		for n := 0; n < meta.Docs; n += docBlock {
			k := meta.Docs - n
			if k > docBlock {
				k = docBlock
			}
			docs = docs[:0]
			var stream, id uint64
			for i := 0; i < k; i++ {
				ds, e1 := binary.ReadUvarint(r)
				did, e2 := binary.ReadVarint(r)
				l, e3 := binary.ReadUvarint(r)
				if e1 != nil || e2 != nil || e3 != nil {
					return errors.New("fulltext: article table cut short")
				}
				t := make([]byte, l)
				if _, err := io.ReadFull(r, t); err != nil {
					return err
				}
				stream += ds
				id = uint64(int64(id) + did)
				docs = append(docs, Doc{Stream: uint32(stream), PageID: id, Title: string(t)})
			}
			var err error
			if blk, err = encodeDocBlock(blk[:0], docs, meta.TitleDict); err != nil {
				return err
			}
			offs = append(offs, uint64(pos-docsOff))
			write(blk)
		}
	} else {
		if err := w.Flush(); err != nil {
			return friendly(err)
		}
		n, err := io.Copy(f, docsTmp)
		if err != nil {
			return friendly(err)
		}
		pos += n
	}
	docDirOff := pos
	uv(uint64(len(offs)))
	for _, o := range offs {
		uv(o)
	}

	// Places.
	geoOff := pos
	uv(uint64(len(b.geo)))
	var g [12]byte
	for _, r := range b.geo {
		binary.LittleEndian.PutUint32(g[0:], r.doc)
		binary.LittleEndian.PutUint32(g[4:], math.Float32bits(r.lat))
		binary.LittleEndian.PutUint32(g[8:], math.Float32bits(r.lon))
		write(g[:])
	}

	// Lengths.
	if buildVersion >= 3 {
		meta.LensOff = pos
		write(b.lens)
		if meta.Docs > 0 {
			meta.AvgLen = float64(b.words) / float64(meta.Docs)
		}
	}

	metaOff := pos
	b.phases["writing"] = time.Since(restStart).Seconds()
	meta.Phases, meta.Runs, meta.RunBytes = b.phases, len(b.runs), atomic.LoadInt64(&b.runBytes)
	meta.Seconds = time.Since(start).Seconds()
	mj, _ := json.Marshal(meta)
	write(mj)
	var tr [ftsTrailer]byte
	for i, v := range []int64{dictOff, dirOff, docsOff, docDirOff, geoOff, metaOff, int64(buildVersion)} {
		binary.LittleEndian.PutUint64(tr[i*8:], uint64(v))
	}
	copy(tr[56:], ftsEnd)
	write(tr[:])
	if err := w.Flush(); err != nil {
		return friendly(err)
	}
	return f.Sync()
}

// A term's count in an article is kept as one of four weights: once,
// twice, a few times (or in the title), often. Ranking hardly changes,
// and each article in a term's list takes one byte instead of two.
func tfBucket(tf uint8) uint8 {
	switch {
	case tf <= 1:
		return 0
	case tf == 2:
		return 1
	case tf <= 5:
		return 2
	default:
		return 3
	}
}

var bucketTF = [4]uint8{1, 2, 4, 8}

// lenByte keeps an article's length in a byte: 8·log2(1+words), within
// 9% of it.
func lenByte(words uint32) byte {
	v := math.Round(8 * math.Log2(1+float64(words)))
	if v > 255 {
		v = 255
	}
	return byte(v)
}

func byteLen(b byte) float64 { return math.Exp2(float64(b)/8) - 1 }

func commonPrefix(a, b string) int {
	n := len(a)
	if len(b) < n {
		n = len(b)
	}
	if n > 255 {
		n = 255
	}
	i := 0
	for i < n && a[i] == b[i] {
		i++
	}
	return i
}

func friendly(err error) error {
	if err != nil && (errors.Is(err, os.ErrClosed) || containsNoSpace(err.Error())) {
		return errors.New("the drive is full")
	}
	return err
}

func containsNoSpace(s string) bool {
	for i := 0; i+8 <= len(s); i++ {
		if s[i:i+8] == "no space" {
			return true
		}
	}
	return false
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
	sets := newTitleSets(rd.Index, NewRules(Stopwords(lang), CapitalNames(lang)))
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
	var t *Titles
	if len(titles) > 0 && titles[0] != nil {
		t = titles[0]
	} else {
		t = ReadTitles(rd)
	}
	reading, ok := MeasureBuild(rd.Index, buildSample(rd, t.sets), 0, d)
	if !ok {
		return 0, false
	}
	took := time.Duration(0)
	if len(titles) == 0 || titles[0] == nil {
		took = t.took // read for this estimate: the build will read them again
	} else {
		took = 0 // already read, before the estimate
	}
	// Merging the lists and writing the index come after: about a fifth
	// more (English, measured by the build's phases).
	return took + time.Duration(float64(reading)*1.2), true
}

// buildSample is a build's work on one bundle, for timing it: the
// articles read, and their words filed into lists as the collectors do
// (timing the reading alone said 15 minutes for English, which took 50
// when one collector did the filing).
func buildSample(rd *dump.Reader, sets *titleSets) func() (func(uint32), func()) {
	site := rd.Site()
	lang := Lang(rd.Files.DB, site)
	rules := NewRules(Stopwords(lang), CapitalNames(lang))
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

// testMemLimit, when set (studies), is the memory ceiling of a build.
var testMemLimit int64

// keepLinks: links and categories are kept (studies turn it off to
// compare).
var keepLinks = true

// redirectTF is the weight of a word of a redirect's title.
const redirectTF = 8

// keepRedirects writes the redirects of a bundle to the redirects file:
// their articles may not have been read yet.
func (b *ftsBuilder) keepRedirects(rs [][2]string) {
	var tmp [binary.MaxVarintLen64]byte
	for _, r := range rs {
		for _, t := range r {
			b.redirects.Write(tmp[:binary.PutUvarint(tmp[:], uint64(len(t)))])
			b.redirects.WriteString(t)
		}
		b.nredir++
	}
}

// docOfTitle is the number of the article titled t.
func (b *ftsBuilder) docOfTitle(t string) (uint32, bool) {
	if !b.articlesSorted {
		sort.Slice(b.articles, func(i, j int) bool { return b.articles[i].h < b.articles[j].h })
		b.articlesSorted = true
	}
	h := wordHash(t)
	i := sort.Search(len(b.articles), func(i int) bool { return b.articles[i].h >= h })
	if i < len(b.articles) && b.articles[i].h == h {
		return b.articles[i].doc, true
	}
	return 0, false
}

// addRedirects gives each article the words of its redirects' titles,
// as words of its title: "heart attack" finds Myocardial infarction.
func (b *ftsBuilder) addRedirects(f *os.File, rules Rules, titles *titleSets, lang string) error {
	if err := b.redirects.Flush(); err != nil {
		return friendly(err)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	read := func() (string, error) {
		n, err := binary.ReadUvarint(r)
		if err != nil {
			return "", err
		}
		buf := make([]byte, n)
		_, err = io.ReadFull(r, buf)
		return string(buf), err
	}
	counts, titled := map[string]int{}, map[string]bool{}
	for i := 0; i < b.nredir; i++ {
		title, err := read()
		if err != nil {
			return err
		}
		target, err := read()
		if err != nil {
			return err
		}
		doc, ok := b.docOfTitle(target)
		if !ok {
			continue // to a redirect, or to nothing
		}
		for k := range counts {
			delete(counts, k)
		}
		for k := range titled {
			delete(titled, k)
		}
		TokenizeBreaks(title, adder(counts, titled, 3, rules, titles, nil, lang))
		for t := range counts {
			list, ok := b.batch[t]
			if !ok {
				b.mem += len(t) + 64
			}
			// The highest weight: another name of the article counts as
			// much as a word it is full of (the bonus for words in the
			// title itself is given when searching, from the title alone).
			b.batch[t] = append(list, posting{doc, redirectTF | inTitle})
			b.mem += 8
		}
		if b.mem >= b.budget {
			if err := b.flush(); err != nil {
				return err
			}
		}
	}
	return nil
}

// inOrder sorts a word's articles when the redirects added some out of
// order, an article met twice counted once (its weights added).
func inOrder(ps []posting) []posting {
	// The articles' own come first, in order; the redirects' after them.
	k := 1
	for k < len(ps) && ps[k].doc > ps[k-1].doc {
		k++
	}
	if k >= len(ps) {
		return ps
	}
	// Sort only the tail, then merge it in: a list of millions with a few
	// thousand added (English) is not sorted again whole.
	tail := append([]posting(nil), ps[k:]...)
	sort.Slice(tail, func(i, j int) bool { return tail[i].doc < tail[j].doc })
	head := ps[:k]
	out := make([]posting, 0, len(ps))
	add := func(p posting) {
		if n := len(out); n > 0 && out[n-1].doc == p.doc {
			last := &out[n-1]
			tf := int(last.tf&^inTitle) + int(p.tf&^inTitle)
			if tf > 127 {
				tf = 127
			}
			last.tf = uint8(tf) | (last.tf|p.tf)&inTitle
			return
		}
		out = append(out, p)
	}
	i, j := 0, 0
	for i < len(head) || j < len(tail) {
		if j >= len(tail) || i < len(head) && head[i].doc <= tail[j].doc {
			add(head[i])
			i++
		} else {
			add(tail[j])
			j++
		}
	}
	return out
}

// setMemoryCeiling sets the memory a build keeps under: what it holds
// now (the titles' tables, read first), plus the word lists held before
// they are written out (about twice their budget in Go's memory, maps
// and slices growing) and the workers' articles. A ceiling below what a
// build needs keeps Go's garbage collector running all the time: English
// took twice as long when its tables outgrew a fixed ceiling (1.5 GB
// needed, 1.15 GB allowed; 1,047 collections in a 3-minute sample), and
// Simple English took 54 s instead of 27 under too low a one. It is a
// ceiling for the rare peaks, not a target, and stays under 85% of the
// computer's memory where that is known.
func setMemoryCeiling(budget int) {
	if testMemLimit > 0 {
		debug.SetMemoryLimit(testMemLimit)
		return
	}
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	limit := int64(m.HeapAlloc) + int64(budget)*5 + 512<<20
	if total := sysutil.TotalMemory(); total > 0 && limit > total*85/100 {
		limit = total * 85 / 100
	}
	debug.SetMemoryLimit(limit)
}
