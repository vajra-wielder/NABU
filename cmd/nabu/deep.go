package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/vajra-wielder/nabu/internal/drive"
	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/fulltext"
	"github.com/vajra-wielder/nabu/internal/library"
	"github.com/vajra-wielder/nabu/internal/parity"
	"github.com/vajra-wielder/nabu/internal/pictures"
	"github.com/vajra-wielder/nabu/internal/plan"
	"github.com/vajra-wielder/nabu/internal/share"
	"github.com/vajra-wielder/nabu/internal/sysutil"
	"github.com/vajra-wielder/nabu/internal/timer"
	"github.com/vajra-wielder/nabu/internal/update"
	"github.com/vajra-wielder/nabu/internal/wikitext"
)

// removeIndexes deletes every index NABU built (like v0.1's
// "run.bat --rebuild" deleting its database) and returns the editions
// that had search inside articles, so it can be rebuilt too.
func removeIndexes(d *drive.Layout) (hadFullText []string) {
	for _, dir := range []string{d.Indexes, d.Search} {
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			name := e.Name()
			switch {
			case strings.HasSuffix(name, ".nfts"):
				hadFullText = append(hadFullText, strings.TrimSuffix(name, ".nfts"))
				os.Remove(filepath.Join(dir, name))
			case strings.HasSuffix(name, ".nidx"), strings.HasSuffix(name, ".tmp"):
				os.Remove(filepath.Join(dir, name))
			}
		}
	}
	os.RemoveAll(filepath.Join(d.Work, "tmp"))
	fmt.Println("  Rebuilding the indexes of every Wikipedia on the drive.")
	return hadFullText
}

// rebuildFullText waits for the rebuilt title indexes, then queues the
// full-text indexes that existed before.
func rebuildFullText(lib *library.Library, keys []string) {
	want := map[string]bool{}
	for _, k := range keys {
		want[k] = true
	}
	for len(want) > 0 {
		for _, b := range lib.Books() {
			if want[b.Files.Key()] && b.Reader() != nil {
				lib.BuildFullText(b.ID)
				delete(want, b.Files.Key())
			}
		}
		time.Sleep(time.Second)
	}
}

func openForScan(d *drive.Layout, f *dump.Files) (*dump.Reader, error) {
	out := d.TitleIndex(f.Key())
	ix, err := dump.OpenIndex(out, f)
	if err != nil {
		os.MkdirAll(filepath.Dir(out), 0o755)
		tmp := d.Temp(f.Key())
		pr := newProgress(f.Key() + ": title index")
		err = dump.Build(f, out, tmp, library.BuildBudget(), pr.update)
		took := pr.done()
		os.RemoveAll(tmp)
		if err == nil {
			fmt.Printf("%s: title index built in %s\n", f.Key(), took)
		}
		if err != nil {
			return nil, err
		}
		if ix, err = dump.OpenIndex(out, f); err != nil {
			return nil, err
		}
	}
	return dump.NewReader(f, ix)
}

func prepareFullText(d *drive.Layout, f *dump.Files, rebuild bool) error {
	out := d.FullText(f.Key())
	os.MkdirAll(d.Search, 0o755)
	if ix, err := fulltext.Open(out, f); err == nil {
		old := ix.Meta.Older()
		fmt.Printf("%s: search inside articles ready (%d articles)\n", f.Key(), ix.Meta.Docs)
		ix.Close()
		if !rebuild {
			if old {
				fmt.Printf("  It was built by an older NABU. It works as it is; built again (nabu prepare --full-text --rebuild)\n" +
					"  it finds better and shows what links to each article and the articles of each category.\n" +
					"  The one there is kept until the new one is ready.\n")
			}
			return nil
		}
		fmt.Printf("%s: building it again, as asked (--rebuild); the one there is used until the new one is ready\n", f.Key())
	}
	rd, err := openForScan(d, f)
	if err != nil {
		return err
	}
	defer rd.Close()
	// An hour of work: the computer kept awake, and (Windows) at full speed.
	defer sysutil.KeepAwake()()
	if sysutil.FullSpeedAsked {
		fmt.Println("  Windows was asked not to slow this down while it runs (power throttling off).")
	}
	fmt.Printf("%s: reading the titles first...\n", f.Key())
	titles := fulltext.ReadTitles(rd)
	if est, ok := fulltext.Estimate(rd, 5*time.Second, titles); ok {
		fmt.Printf("%s: search inside articles will take about %s more on this computer at full speed (timed on a few seconds of the work);\n"+
			"  a laptop slows down as it heats up and can take two or three times that (plugged in, in its best-performance power mode, it slows least)\n", f.Key(), timer.Elapsed(est))
	}
	tmp := d.Temp(f.Key() + "-fts")
	pr := newProgress(f.Key() + ": search inside articles")
	err = fulltext.Build(rd, out, tmp, fulltext.Options{MemBudget: library.BuildBudget(), Progress: pr.update, Titles: titles})
	took := pr.done()
	os.RemoveAll(tmp)
	if err != nil {
		return err
	}
	fmt.Printf("%s: search inside articles built in %s\n", f.Key(), took)
	if ix, err := fulltext.Open(out, f); err == nil {
		ph := ix.Meta.Phases
		ix.Close()
		fmt.Printf("  of which: reading the titles %s, the articles %s (%s waiting for word lists to be written), other names (redirects) %s, merging %d runs %s, writing %s\n",
			timer.Elapsed(secs(ph["titles"])), timer.Elapsed(secs(ph["reading"])), timer.Elapsed(secs(ph["waiting for runs"])),
			timer.Elapsed(secs(ph["redirects"])), ix.Meta.Runs, timer.Elapsed(secs(ph["merging"])), timer.Elapsed(secs(ph["writing"])))
	}
	return nil
}

// exportRecord is one article in `nabu export`: the fields of NABU
// v0.1's eight database tables, one JSON object per line.
type exportRecord struct {
	ID     uint64 `json:"id"`
	Edited string `json:"edited"`
	*wikitext.PageData
	Text string `json:"text,omitempty"`
}

// cmdExport writes the structured data of every article of a wiki.
func cmdExport(args []string) error {
	o, fs, err := parse("export", args)
	if err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: nabu export <wiki> [--out FILE] [--text], e.g. nabu export enwiki")
	}
	want := wikiArg(fs.Arg(0))
	d := findDrive(o)
	dir := d.Wikipedia
	eds, _ := dump.Scan(dir)
	var f *dump.Files
	for _, e := range eds { // newest first
		if e.DB == want {
			f = e
			break
		}
	}
	if f == nil {
		return fmt.Errorf("no %s dump in %s", want, dir)
	}
	rd, err := openForScan(d, f)
	if err != nil {
		return err
	}
	defer rd.Close()
	outPath := o.out
	if outPath == "" {
		outPath = filepath.Join(d.Root, f.Key()+"-pages.jsonl")
	}
	file, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer file.Close()
	w := bufio.NewWriterSize(file, 1<<20)
	site := rd.Site()
	total := rd.Index.StreamCount()
	workers := runtime.NumCPU()

	type result struct {
		s     int
		lines [][]byte
		err   error
	}
	jobs := make(chan int, workers*2)
	results := make(chan result, workers*2)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range jobs {
				pages, err := rd.StreamPages(uint32(s))
				r := result{s: s, err: err}
				for _, p := range pages {
					if !dump.ContentNS(f.DB, p.NS) || p.Redirect != "" {
						continue
					}
					rec := exportRecord{ID: p.ID, Edited: p.Timestamp, PageData: wikitext.Extract(p.Title, p.Text, site)}
					if o.withText {
						rec.Text = strings.Join(strings.Fields(wikitext.PlainText(p.Text, site)), " ")
					}
					b, _ := json.Marshal(rec)
					r.lines = append(r.lines, b)
				}
				results <- r
			}
		}()
	}
	go func() {
		for s := 0; s < total; s++ {
			jobs <- s
		}
		close(jobs)
	}()
	go func() { wg.Wait(); close(results) }()
	pending := map[int]result{}
	next, articles := 0, 0
	start := time.Now()
	for r := range results {
		pending[r.s] = r
		for {
			r, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			next++
			if r.err != nil {
				return fmt.Errorf("stream %d: %w", r.s, r.err)
			}
			for _, l := range r.lines {
				w.Write(l)
				w.WriteByte('\n')
				articles++
			}
			if next%200 == 0 || next == total {
				fmt.Printf("\rExporting %s: %5.1f%%, %d articles", f.Key(), 100*float64(next)/float64(total), articles)
			}
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Printf("\nWrote %d articles to %s in %v\n", articles, outPath, time.Since(start).Round(time.Second))
	return nil
}

// cmdPictures keeps a wiki's pictures on the drive for reading offline.
func cmdPictures(args []string) error {
	o, fs, err := parse("pictures", args)
	if err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: nabu pictures <wiki> [--all], e.g. nabu pictures en")
	}
	db := wikiArg(fs.Arg(0))
	mode := pictures.Lead
	if o.all {
		mode = pictures.All
	}
	d := findDrive(o)
	pics := pictures.NewService(d.Pictures, pictures.NewFetcher(httpClient(), update.UserAgent))
	lib, err := library.OpenDrive(d, library.Config{Pictures: pics, Online: func() bool { return true }})
	if err != nil {
		return err
	}
	defer lib.Close()
	for i := 0; ; i++ {
		var found, ready bool
		for _, b := range lib.Books() {
			if b.Files.DB == db {
				found = true
				ready = ready || b.Reader() != nil
			}
		}
		if !found {
			return fmt.Errorf("no %s dump in %s", db, d.Wikipedia)
		}
		if ready {
			break
		}
		if i == 0 {
			fmt.Printf("%s: preparing the title index first\n", db)
		}
		time.Sleep(time.Second)
	}
	if err := lib.StartPictures(db, mode); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	fmt.Printf("Keeping the pictures of %s on the drive (%s). Ctrl+C pauses; run again to go on.\n", db, map[string]string{
		pictures.Lead: "the main picture of each article", pictures.All: "every picture"}[mode])
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	shown, said := 0, ""
	for {
		select {
		case <-ctx.Done():
			fmt.Println("\nPaused; NABU goes on from here next time.")
			return nil
		case <-tick.C:
		}
		st := lib.PictureStatus(db)
		// A reason to wait goes on a line of its own, once, with the
		// time; the progress line only says that it waits.
		if st.Waiting != said {
			said = st.Waiting
			if said != "" {
				fmt.Printf("\r%-*s\r  %s %s\n", shown, "", time.Now().Format("15:04"), said)
				shown = 0
			}
		}
		line := pictureLine(st)
		if said != "" {
			line += ", waiting"
		}
		// Shorter than the last line: blank out what is left of it.
		fmt.Printf("\r%-*s", shown, line)
		if len(line) > shown {
			shown = len(line)
		}
		switch st.State {
		case library.PicDone:
			fmt.Println("\nDone.")
			return nil
		case library.PicFailed:
			fmt.Println()
			return errors.New(st.Err)
		}
	}
}

// pictureLine is the picture download's progress, short enough for a
// window 80 characters wide.
func pictureLine(st library.PicStatus) string {
	// Most pictures are Commons ones, kept in the shared store.
	have := int64(st.Pictures + st.Shared)
	line := fmt.Sprintf("  %.1f%%  %s pictures", st.Percent(), humanInt(have))
	if st.Want > 0 && !st.English {
		line = fmt.Sprintf("  %.1f%%  %s of ~%.1fM pictures", st.Percent(), humanInt(have), float64(st.Want)/1e6)
	}
	line += ", " + update.HumanBytes(st.Bytes+st.SBytes)
	if passes := len(pictures.Tiers); st.Total > 0 && st.Done < st.Total {
		line += fmt.Sprintf(", pass %d/%d", st.Done/(st.Total/passes)+1, passes)
	}
	if st.ETA > 0 {
		line += ", " + strings.TrimPrefix(timer.Left(st.ETA), "about ") + " left"
	}
	return line
}

// cmdCopy copies NABU (the parts asked for) into another folder.
func cmdCopy(args []string) error {
	o, _, err := parse("copy", args)
	if err != nil {
		return err
	}
	if o.to == "" {
		return errors.New("usage: nabu copy --to <folder> [--wikis en,fr] [--systems windows,mac,linux] [--without pictures,search,indexes,articles] [--with personal]")
	}
	d := findDrive(o)
	list := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, x := range strings.Split(s, ",") {
			if x = strings.TrimSpace(strings.ToLower(x)); x != "" {
				m[x] = true
			}
		}
		return m
	}
	without, with := list(o.without), list(o.with)
	opt := share.Options{Indexes: !without["indexes"], Search: !without["search"], Pictures: !without["pictures"],
		Collections: !without["collections"], Personal: with["personal"], Source: with["source"], NoArticles: without["articles"]}
	for s := range list(o.systems) {
		opt.Systems = append(opt.Systems, s)
	}
	parts, files := share.Inventory(d)
	want := list(o.wikis)
	for _, p := range parts {
		if db := strings.TrimPrefix(p.Key, "wiki:"); db != p.Key && (len(want) == 0 || want[db] || want[strings.TrimSuffix(db, "wiki")]) {
			opt.Wikis = append(opt.Wikis, db)
		}
	}
	if len(opt.Wikis) == 0 {
		return errors.New("no such Wikipedia on this drive")
	}
	sel := share.Select(files, opt)
	fmt.Printf("Copying %s (%s) into %s\n", strings.Join(opt.Wikis, ", "), update.HumanBytes(share.Total(sel)), o.to)
	var c share.Copier
	if err := c.Start(d, o.to, sel); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for {
		select {
		case <-ctx.Done():
			c.Cancel()
		case <-time.After(time.Second):
		}
		st := c.Status()
		fmt.Printf("\r  %5.1f%%  %s of %s   ", 100*float64(st.Done)/float64(max64(st.Total, 1)), update.HumanBytes(st.Done), update.HumanBytes(st.Total))
		switch st.State {
		case "done":
			took := time.Since(st.Started)
			copied := st.Done - st.Skipped
			fmt.Printf("\nDone in %s: %s copied (%s/s), %s already there.", timer.Elapsed(took), update.HumanBytes(copied),
				update.HumanBytes(int64(float64(copied)/max64f(took.Seconds(), 0.001))), update.HumanBytes(st.Skipped))
			if !opt.NoArticles {
				fmt.Print(" The copy starts like this one.")
			}
			fmt.Println()
			return nil
		case "failed":
			fmt.Println()
			return errors.New(st.Err)
		case "cancelled":
			fmt.Println("\nStopped. Run the same command again to go on.")
			return nil
		}
	}
}

func max64f(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func cmdPlan(args []string) error {
	o, fs, err := parse("plan", args)
	if err != nil {
		return err
	}
	second := ""
	if fs.NArg() > 0 {
		w, ok := plan.Find(fs.Arg(0))
		if !ok {
			return fmt.Errorf("unknown Wikipedia %q", fs.Arg(0))
		}
		second = w.DB
	}
	p := plan.Default(second, int64(o.sizeGB)*1e9)
	fmt.Printf("A %d GB drive:\n\n%s\n", o.sizeGB, p)
	fmt.Printf("Room set aside for pictures: %d GB (Updates & settings), longest articles first.\n", p.PictureLimit/1e9)
	fmt.Printf("Free after all that: %.1f GB.\n", float64(int64(o.sizeGB)*1e9-p.Total())/1e9)
	return nil
}

// makeRoom frees room on the drive for a new edition of wiki: when there
// is not enough, older editions of that wiki are removed, oldest first
// (a 125 GB drive keeps no room spare for a second English). The wiki
// cannot be read from then until the new edition is in place.
func makeRoom(lib *library.Library, wiki string, need int64) error {
	free := func() int64 {
		n, err := sysutil.FreeSpace(lib.Dir)
		if err != nil {
			return need // cannot tell: try
		}
		return n
	}
	if free() >= need {
		return nil
	}
	var old []*library.Book
	for _, b := range lib.Books() {
		if b.Files.DB == wiki {
			old = append(old, b)
		}
	}
	sort.Slice(old, func(i, j int) bool { return old[i].Files.Date < old[j].Files.Date })
	for _, b := range old {
		if err := lib.Remove(b.ID); err != nil {
			return fmt.Errorf("making room for the new %s: %w", wiki, err)
		}
		if free() >= need {
			return nil
		}
	}
	return fmt.Errorf("not enough space on the drive: %s needed, %s free", update.HumanBytes(need), update.HumanBytes(free()))
}

// cmdSlim leaves the pages NABU never shows out of the dumps on the drive.
func cmdSlim(args []string) error {
	o, fs, err := parse("slim", args)
	if err != nil {
		return err
	}
	d := findDrive(o)
	want := map[string]bool{}
	for _, a := range fs.Args() {
		want[wikiArg(a)] = true
	}
	eds, _ := dump.Scan(d.Wikipedia)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for _, f := range eds {
		if len(want) > 0 && !want[f.DB] {
			continue
		}
		if err := slimOne(ctx, d, f); err != nil {
			return err
		}
	}
	return nil
}

// slimOne leaves out of one dump on the drive the pages NABU never shows
// (and repacks it in small bundles), if it still needs it.
func slimOne(ctx context.Context, d *drive.Layout, f *dump.Files) error {
	defer sysutil.KeepAwake()()
	need, err := dump.NeedsSlim(f)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Key(), err)
	}
	if !need {
		fmt.Printf("%s: already without the pages NABU never shows\n", f.Key())
		return nil
	}
	// Written next to the original when the drive has room, else on this
	// computer and then copied over the original.
	room := f.Size*9/10 + 64<<20
	dir := d.Wikipedia
	if free, err := sysutil.FreeSpace(dir); err == nil && free < room {
		dir = filepath.Join(update.ComputerIncoming(), "slim-"+f.Key())
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		if free, err := sysutil.FreeSpace(dir); err == nil && free < room {
			return fmt.Errorf("%s: needs %s free on the drive or on this computer", f.Key(), update.HumanBytes(room))
		}
	}
	fmt.Printf("%s: leaving out the pages NABU never shows (%s)…\n", f.Key(), update.HumanBytes(f.Size))
	remove := func() error {
		for _, p := range f.Pairs {
			for _, x := range append(append([]string{}, p.Data...), p.Index) {
				if err := os.Remove(x); err != nil {
					return err
				}
			}
		}
		return nil
	}
	pr := newProgress(f.Key())
	res, err := dump.Slim(f, dir, dump.SlimOptions{PartSize: update.PartSize, Stop: ctx.Done(),
		Progress: pr.update}, func() error {
		if dir == d.Wikipedia {
			return remove()
		}
		return nil
	})
	took := pr.done()
	if err != nil {
		return fmt.Errorf("%s: %w (the dump is unchanged)", f.Key(), err)
	}
	if dir != d.Wikipedia {
		if err := remove(); err != nil {
			return err
		}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if err := update.CopyFile(filepath.Join(dir, e.Name()), filepath.Join(d.Wikipedia, e.Name())); err != nil {
				return fmt.Errorf("copying %s to the drive: %w", e.Name(), err)
			}
		}
	}
	fmt.Printf("%s: %s to %s; %d of %d pages kept, in %s.\n",
		f.Key(), update.HumanBytes(res.Before), update.HumanBytes(res.After), res.Kept, res.Pages, took)
	return nil
}

// cmdCheck reads every bundle of the dumps on the drive and repairs the
// damaged ones from another NABU drive attached with the same dump.
func cmdCheck(args []string) error {
	o, fs, err := parse("check", args)
	if err != nil {
		return err
	}
	d := findDrive(o)
	want := map[string]bool{}
	for _, a := range fs.Args() {
		want[wikiArg(a)] = true
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	eds, _ := dump.Scan(d.Wikipedia)
	damagedAll := 0
	for _, f := range eds {
		if len(want) > 0 && !want[f.DB] {
			continue
		}
		// The repair data first: it finds damage anywhere in the files
		// (the index too) and mends it on the spot.
		if err := mendFromRepairData(d, f, ctx.Done()); err != nil {
			fmt.Printf("%s: the repair data could not be used: %v\n", f.Key(), err)
		}
		rd, err := openForScan(d, f)
		if err != nil {
			return fmt.Errorf("%s: %w", f.Key(), err)
		}
		awake := sysutil.KeepAwake()
		pr := newProgress("checking " + f.Key())
		res, err := rd.Check(dump.CheckOptions{Stop: ctx.Done(), Progress: pr.update})
		rd.Close()
		took := pr.done()
		awake()
		if err != nil {
			return err
		}
		if res.Index != "" {
			fmt.Printf("%s: the title index is damaged (%s); it is built again when NABU next starts.\n", f.Key(), res.Index)
			os.Remove(d.TitleIndex(f.Key()))
		}
		if len(res.Damaged) == 0 {
			fmt.Printf("%s: all %d bundles are intact (checked in %s).\n", f.Key(), res.Streams, took)
			if !parity.For(drive.RepairPaths(f), d.RepairData(f.Key())) {
				fmt.Printf("  It has no repair data yet: nabu protect makes it (about 3%% of its size), so damage can be mended without another drive.\n")
			}
			continue
		}
		fmt.Printf("%s: %d of %d bundles are damaged. Articles in them:\n", f.Key(), len(res.Damaged), res.Streams)
		for _, dm := range res.Damaged {
			fmt.Printf("  %s\n", strings.Join(dm.Titles, ", "))
		}
		copies := drive.OtherCopies(f, d.Wikipedia)
		if len(copies) == 0 {
			fmt.Println("  To repair them, plug in another NABU drive with the same dump and run this again.")
			damagedAll += len(res.Damaged)
			continue
		}
		n, err := dump.Repair(f, res.Damaged, copies[0])
		if err != nil {
			return err
		}
		fmt.Printf("  Repaired %d of them from %s.\n", n, filepath.Dir(copies[0].Pairs[0].Index))
		damagedAll += len(res.Damaged) - n
	}
	if err := checkPictures(d.Pictures, want, ctx.Done()); err != nil {
		return err
	}
	if damagedAll > 0 {
		return fmt.Errorf("%d bundles are still damaged", damagedAll)
	}
	return nil
}

// checkPictures reads the pictures kept on the drive (of the wikis named,
// and those every language shares) and reports damaged ones. Taking them out (so they are downloaded again) is left to the
// Check the drive page: NABU may have the pictures open meanwhile.
func checkPictures(dir string, want map[string]bool, stop <-chan struct{}) error {
	es, _ := os.ReadDir(dir)
	for _, e := range es {
		if len(want) > 0 && !want[e.Name()] && e.Name() != pictures.Commons {
			continue
		}
		sub := filepath.Join(dir, e.Name())
		if !pictures.HasStore(sub) {
			continue
		}
		st, err := pictures.OpenReadOnly(sub) // NABU may be keeping pictures meanwhile
		if err != nil {
			fmt.Printf("pictures/%s: could not be opened: %v\n", e.Name(), err)
			continue
		}
		pr := newProgress("checking pictures/" + e.Name())
		res, err := st.Check(pictures.CheckOptions{Stop: stop, Progress: func(d, t int64) { pr.update(d>>20, t>>20) }})
		took := pr.done()
		st.Release()
		if err != nil {
			return err
		}
		if res.Pictures == 0 {
			continue
		}
		if len(res.Broken) == 0 {
			fmt.Printf("pictures/%s: all %d pictures are whole (checked in %s).\n", e.Name(), res.Pictures, took)
		} else {
			fmt.Printf("pictures/%s: %d of %d pictures are damaged (%s). To download them again, open Check the drive in NABU.\n",
				e.Name(), len(res.Broken), res.Pictures, pictures.FaultList(res.Faults))
			for _, s := range res.Samples {
				fmt.Printf("    %s\n", s)
			}
		}
	}
	return nil
}

func secs(s float64) time.Duration { return time.Duration(s * float64(time.Second)) }

// cmdProtect makes repair data for the dumps.
func cmdProtect(args []string) error {
	o, fs, err := parse("protect", args)
	if err != nil {
		return err
	}
	d := findDrive(o)
	want := map[string]bool{}
	for _, a := range fs.Args() {
		want[wikiArg(a)] = true
	}
	eds, _ := dump.Scan(d.Wikipedia)
	for _, f := range eds {
		if len(want) > 0 && !want[f.DB] {
			continue
		}
		if err := protectOne(d, f, o.rebuild); err != nil {
			return fmt.Errorf("%s: %w", f.Key(), err)
		}
	}
	return nil
}

// protectOne makes a dump's repair data, unless it has some made for
// these very files (or again, if asked).
func protectOne(d *drive.Layout, f *dump.Files, again bool) error {
	paths := drive.RepairPaths(f)
	out := d.RepairData(f.Key())
	if !again && parity.For(paths, out) {
		fmt.Printf("%s: repair data ready\n", f.Key())
		return nil
	}
	var total int64
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil {
			total += st.Size()
		}
	}
	need := parity.Size(total, parity.Options{})
	if free, err := sysutil.FreeSpace(d.Root); err == nil && free < need+64<<20 {
		return fmt.Errorf("not enough room on the drive for the repair data (%s)", update.HumanBytes(need))
	}
	os.MkdirAll(d.RepairDir, 0o755)
	defer sysutil.KeepAwake()()
	pr := newProgress(f.Key() + ": repair data")
	err := parity.Create(paths, out, parity.Options{Progress: pr.update})
	took := pr.done()
	if err != nil {
		return err
	}
	st, _ := os.Stat(out)
	fmt.Printf("%s: repair data made in %s (%s): checking the drive can now mend damage by itself\n", f.Key(), took, update.HumanBytes(st.Size()))
	return nil
}

// mendFromRepairData checks a dump against its repair data and mends
// what is damaged, saying what it did. With no repair data it does
// nothing.
func mendFromRepairData(d *drive.Layout, f *dump.Files, stop <-chan struct{}) error {
	out := d.RepairData(f.Key())
	if _, err := os.Stat(out); err != nil {
		return nil
	}
	paths := drive.RepairPaths(f)
	pr := newProgress(f.Key() + ": checking against the repair data")
	rep, err := parity.Check(paths, out, parity.Options{Progress: pr.update, Stop: stop})
	pr.done()
	if errors.Is(err, parity.ErrOtherFiles) {
		fmt.Printf("%s: the repair data is for other files (from before an update?); nabu protect makes it again\n", f.Key())
		return nil
	}
	if err != nil {
		return err
	}
	if len(rep.Damaged) == 0 {
		fmt.Printf("%s: every piece matches the repair data\n", f.Key())
		return nil
	}
	if !rep.Mendable {
		fmt.Printf("%s: %d damaged pieces, too many in %d places to mend from the repair data\n", f.Key(), len(rep.Damaged), len(rep.Unmendable))
		return nil
	}
	n, err := parity.Mend(paths, out, rep, parity.Options{})
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d damaged pieces (1 MB each) mended from the repair data\n", f.Key(), n)
	return nil
}
