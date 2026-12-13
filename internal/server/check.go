package server

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/vajra-wielder/nabu/internal/drive"
	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/library"
	"github.com/vajra-wielder/nabu/internal/parity"
	"github.com/vajra-wielder/nabu/internal/pictures"
	"github.com/vajra-wielder/nabu/internal/sysutil"
	"github.com/vajra-wielder/nabu/internal/timer"
)

// driveCheck reads every bundle of every Wikipedia on the drive, to find
// what a rough unplugging or a loose connection damaged; damaged bundles
// can be copied back from another NABU drive with the same dump.
type driveCheck struct {
	mu       sync.Mutex
	running  bool
	stop     chan struct{}
	book     string // being checked
	bookAt   time.Time
	done     int64
	total    int64
	started  time.Time
	finished time.Time
	results  []*bookCheck
	pics     []*picCheck
	unit     string // of done and total: "" bundles, or "MB"
	err      string
}

// picCheck is what the check found in one picture store.
type picCheck struct {
	Store    string // pictures/<Store>: a wiki, or "commons"
	Name     string
	Pictures int
	MB       int64
	Broken   []uint64 // damaged pictures, until taken out
	Damaged  int
	Faults   string // what was wrong with them
	Note     string
}

type bookCheck struct {
	ID, Name string
	Streams  int
	Damaged  []dump.Damage
	Index    string
	Copies   []string // folders of other drives with the same dump
	Fixed    int
	Mended   int    // pieces mended from the repair data on the drive
	Repair   string // the repair data: "" none, "ok", or what is wrong with it
	RepairMB int64  // room repair data would take, when there is none
	Note     string
	Articles []string // the first articles in the damaged bundles
	More     int      // how many more
}

func (bc *bookCheck) list() {
	bc.Articles, bc.More = nil, 0
	for _, d := range bc.Damaged {
		for _, t := range d.Titles {
			if len(bc.Articles) < 30 {
				bc.Articles = append(bc.Articles, t)
			} else {
				bc.More++
			}
		}
	}
}

type checkView struct {
	Running        bool
	Book           string
	Done, Total    int64
	Started        time.Time
	Finished       time.Time
	Results        []*bookCheck
	Pictures       []*picCheck
	Unit           string
	Err            string
	DamagedReaders int
	Timer          string // for the Wikipedia being checked
	Took           string // the whole check, once done
}

func (c *driveCheck) view() checkView {
	c.mu.Lock()
	defer c.mu.Unlock()
	v := checkView{Running: c.running, Book: c.book, Done: c.done, Total: c.total, Started: c.started,
		Finished: c.finished, Results: c.results, Pictures: c.pics, Unit: c.unit, Err: c.err}
	for _, r := range c.results {
		v.DamagedReaders += len(r.Damaged)
	}
	if c.running && !c.bookAt.IsZero() {
		v.Timer = timer.Line(time.Since(c.bookAt), c.done, c.total)
	}
	if !c.finished.IsZero() {
		v.Took = timer.Elapsed(c.finished.Sub(c.started))
	}
	return v
}

// startCheck checks the books one after the other in the background.
func (s *Server) startCheck() error {
	c := &s.check
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return nil
	}
	c.running, c.stop, c.results, c.pics, c.unit, c.err = true, make(chan struct{}), nil, nil, "", ""
	c.started, c.finished = time.Now(), time.Time{}
	stop := c.stop
	go func() {
		defer sysutil.KeepAwake()()
		var results []*bookCheck
		var err error
		for _, b := range s.Lib.Books() {
			rd := b.Reader()
			if rd == nil {
				continue
			}
			bc := &bookCheck{ID: b.ID, Name: wikiName(b.Files.DB)}
			// The repair data first: it finds damage anywhere in the files
			// and mends it on the spot.
			paths, rf := drive.RepairPaths(b.Files), s.Lib.Drive.RepairData(b.Files.Key())
			if parity.For(paths, rf) {
				c.mu.Lock()
				c.book, c.done, c.total, c.bookAt = wikiName(b.Files.DB)+" against its repair data", 0, 0, time.Now()
				c.mu.Unlock()
				bc.Repair = "ok"
				rep, e := parity.Check(paths, rf, parity.Options{Stop: stop, Progress: func(d, t int64) {
					c.mu.Lock()
					c.done, c.total = d, t
					c.mu.Unlock()
				}})
				switch {
				case errors.Is(e, parity.ErrStopped):
					err = dump.ErrCheckStopped
				case e != nil:
					bc.Repair = "could not be read: " + e.Error()
				case len(rep.Damaged) > 0 && rep.Mendable:
					n, e := parity.Mend(paths, rf, rep, parity.Options{})
					bc.Mended = n
					if e != nil {
						bc.Repair = "mending stopped: " + e.Error()
					}
					rd.ForgetCache()
				case len(rep.Damaged) > 0:
					bc.Repair = fmt.Sprintf("damage in %d places is more than it can mend", len(rep.Unmendable))
				}
				if err != nil {
					break
				}
			} else {
				var total int64
				for _, p := range paths {
					if st, e := os.Stat(p); e == nil {
						total += st.Size()
					}
				}
				bc.RepairMB = parity.Size(total, parity.Options{}) >> 20
			}
			c.mu.Lock()
			c.book, c.done, c.total, c.bookAt = wikiName(b.Files.DB), 0, 0, time.Now()
			c.mu.Unlock()
			res, e := rd.Check(dump.CheckOptions{Stop: stop, Progress: func(d, t int64) {
				c.mu.Lock()
				c.done, c.total = d, t
				c.mu.Unlock()
			}})
			if e != nil {
				err = e
				break
			}
			bc.Streams, bc.Damaged, bc.Index = res.Streams, res.Damaged, res.Index
			if len(res.Damaged) > 0 {
				for _, o := range drive.OtherCopies(b.Files, s.Lib.Dir) {
					bc.Copies = append(bc.Copies, filepath.Dir(filepath.Dir(o.Pairs[0].Index)))
				}
			}
			bc.list()
			results = append(results, bc)
			c.mu.Lock()
			c.results = append([]*bookCheck(nil), results...)
			c.mu.Unlock()
		}
		if err == nil {
			err = s.checkPictures(stop)
		}
		c.mu.Lock()
		c.running, c.book, c.unit, c.finished = false, "", "", time.Now()
		if err != nil && !errors.Is(err, dump.ErrCheckStopped) && !errors.Is(err, pictures.ErrCheckStopped) {
			c.err = err.Error()
		}
		c.mu.Unlock()
	}()
	return nil
}

func (s *Server) stopCheck() {
	c := &s.check
	c.mu.Lock()
	if c.running && c.stop != nil {
		close(c.stop)
		c.stop = nil
	}
	c.mu.Unlock()
}

// repairBook copies a book's damaged bundles from another NABU drive.
func (s *Server) repairBook(id string) error {
	c := &s.check
	c.mu.Lock()
	var bc *bookCheck
	for _, r := range c.results {
		if r.ID == id {
			bc = r
		}
	}
	c.mu.Unlock()
	b := s.Lib.Get(id)
	if bc == nil || b == nil {
		return errors.New("check the drive first")
	}
	copies := drive.OtherCopies(b.Files, s.Lib.Dir)
	if len(copies) == 0 {
		return errors.New("plug in another NABU drive with the same dump of " + bc.Name + " first")
	}
	n, err := dump.Repair(b.Files, bc.Damaged, copies[0])
	if err != nil {
		return err
	}
	c.mu.Lock()
	bc.Fixed = n
	if n == len(bc.Damaged) {
		bc.Note = "All repaired."
		bc.Damaged = nil
	} else {
		bc.Note = "Some bundles are damaged on the other drive too; check again to see which."
	}
	bc.list()
	c.mu.Unlock()
	if rd := b.Reader(); rd != nil {
		rd.ForgetCache()
	}
	return nil
}

// serveCheck shows the "Check the drive" page; while a check runs it
// reloads itself.
func (s *Server) serveCheck(w http.ResponseWriter, r *http.Request) {
	v := s.check.view()
	if v.Running {
		w.Header().Set("Refresh", "2")
	}
	var books []*library.Book
	for _, b := range s.Lib.Books() {
		if b.Reader() != nil {
			books = append(books, b)
		}
	}
	s.render(w, r, "check.html", map[string]interface{}{"PageTitle": "Check the drive", "Check": v, "Ready": books})
}

// protectBook makes repair data for a book, in the background, shown as
// the check is.
func (s *Server) protectBook(id string) error {
	b := s.Lib.Get(id)
	if b == nil || b.Reader() == nil {
		return errors.New("no such Wikipedia")
	}
	c := &s.check
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running {
		return errors.New("the drive is being checked; wait for it to finish")
	}
	c.running, c.stop, c.err = true, make(chan struct{}), ""
	c.book, c.done, c.total, c.bookAt = "Making repair data for "+wikiName(b.Files.DB), 0, 0, time.Now()
	stop := c.stop
	go func() {
		defer sysutil.KeepAwake()()
		os.MkdirAll(s.Lib.Drive.RepairDir, 0o755)
		err := parity.Create(drive.RepairPaths(b.Files), s.Lib.Drive.RepairData(b.Files.Key()), parity.Options{Stop: stop, Progress: func(d, t int64) {
			c.mu.Lock()
			c.done, c.total = d, t
			c.mu.Unlock()
		}})
		c.mu.Lock()
		c.running, c.book = false, ""
		if err != nil && !errors.Is(err, parity.ErrStopped) {
			c.err = "making the repair data: " + err.Error()
		}
		for _, r := range c.results {
			if r.ID == id && err == nil {
				r.Repair, r.RepairMB = "ok", 0
			}
		}
		c.mu.Unlock()
	}()
	return nil
}

// checkPictures reads every picture kept on the drive. The packs carry no
// checksums: each picture is checked to be a whole one (Whole).
func (s *Server) checkPictures(stop <-chan struct{}) error {
	ps := s.Lib.Pictures()
	if ps == nil {
		return nil
	}
	c := &s.check
	es, _ := os.ReadDir(ps.Dir)
	for _, e := range es {
		if !e.IsDir() {
			continue
		}
		st, err := ps.Store(e.Name(), false)
		if err != nil || st == nil {
			continue
		}
		pc := &picCheck{Store: e.Name(), Name: picStoreName(e.Name())}
		c.mu.Lock()
		c.book, c.unit, c.done, c.total, c.bookAt = pc.Name, "MB", 0, 0, time.Now()
		c.mu.Unlock()
		res, err := st.Check(pictures.CheckOptions{Stop: stop, Progress: func(d, t int64) {
			c.mu.Lock()
			c.done, c.total = d>>20, t>>20
			c.mu.Unlock()
		}})
		if err != nil {
			return err
		}
		pc.Pictures, pc.MB, pc.Broken, pc.Damaged = res.Pictures, res.Bytes>>20, res.Broken, len(res.Broken)
		pc.Faults = pictures.FaultList(res.Faults)
		if pc.Pictures == 0 {
			continue
		}
		c.mu.Lock()
		c.pics = append(c.pics, pc)
		c.mu.Unlock()
	}
	return nil
}

func picStoreName(store string) string {
	if store == pictures.Commons {
		return "Pictures shared by every language"
	}
	return "Pictures of " + wikiName(store)
}

// refetchPictures takes the damaged pictures the check found out of the
// drive, and sends the picture downloads back over their articles to
// fetch them again (skipping those still kept).
func (s *Server) refetchPictures() error {
	ps := s.Lib.Pictures()
	if ps == nil {
		return errors.New("pictures are not available")
	}
	c := &s.check
	c.mu.Lock()
	if c.running {
		c.mu.Unlock()
		return errors.New("the drive is being checked; wait for it to finish")
	}
	pcs := append([]*picCheck(nil), c.pics...)
	c.mu.Unlock()
	redo := map[string]bool{}
	for _, pc := range pcs {
		if len(pc.Broken) == 0 {
			continue
		}
		st, err := ps.Store(pc.Store, false)
		if err != nil || st == nil {
			return fmt.Errorf("%s: %v", pc.Name, err)
		}
		if err := st.Forget(pc.Broken); err != nil {
			return err
		}
		if pc.Store == pictures.Commons { // used by every language
			for _, db := range s.Lib.PictureJobs() {
				redo[db] = true
			}
		} else {
			redo[pc.Store] = true
		}
		c.mu.Lock()
		pc.Broken = nil
		c.mu.Unlock()
	}
	again := false
	for db := range redo {
		has, err := s.Lib.RefetchPictures(db)
		if err != nil {
			return err
		}
		again = again || has
	}
	note := "Taken out of the drive. They are downloaded again when the computer is online: the picture download goes back over the articles, skipping the pictures still kept."
	if !again {
		note = "Taken out of the drive. They are downloaded again when their articles are read with the computer online."
	}
	c.mu.Lock()
	for _, pc := range pcs {
		if pc.Damaged > 0 && pc.Broken == nil {
			pc.Note = note
		}
	}
	c.mu.Unlock()
	return nil
}
