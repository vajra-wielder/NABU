package pictures

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
)

// pipe keeps pictures without gaps: it looks up the next batch of names
// while the last one downloads, keeps both download slots busy across
// batches, and shrinks and stores each picture on its own goroutine, so
// a slot never waits on the disk or on the processor. Wikimedia's limits
// are kept by the Fetcher, as before: 2 downloads at a time, one API
// request at a time.
//
// Batches finish in the order they were given: done is told each one's
// mark once it and every batch before it are kept, so a job stopped
// midway goes on from the right place.
type pipe struct {
	parent context.Context
	ctx    context.Context
	cancel context.CancelFunc
	st     Stores
	f      *Fetcher
	host   string
	busy   Busy
	report func(Progress) // told why it waits, with a copy of the job
	done   func(mark int)

	// mu guards the job's counts, the batches and err. Whoever reads the
	// job while the pipe runs (to report or save it) holds it too.
	mu     sync.Mutex
	j      *Job
	order  []*pbatch       // given and not yet done, oldest first
	flight map[string]bool // names given and not yet kept
	err    error
	closed bool   // batches is closed
	said   string // the reason for waiting last reported

	batches chan *pbatch
	dl      chan pitem
	keep    chan pkept
	over    chan struct{} // closed when everything has stopped
}

type pbatch struct {
	names    []string
	mark     int
	left     int // pictures still to keep
	resolved bool
}

type pitem struct {
	info Info
	b    *pbatch
}

type pkept struct {
	pitem
	data []byte
	skip bool // not kept this time, nor marked missing: tried again next time
}

func newPipe(ctx context.Context, j *Job, st Stores, f *Fetcher, host string, busy Busy, report func(Progress), done func(int)) *pipe {
	p := &pipe{st: st, f: f, host: host, busy: busy, report: report, done: done, j: j, flight: map[string]bool{},
		batches: make(chan *pbatch, 1), // the next batch is looked up while this one downloads
		dl:      make(chan pitem, apiBatch),
		keep:    make(chan pkept, 2*maxDownloads),
		over:    make(chan struct{}),
	}
	if p.report == nil {
		p.report = func(Progress) {}
	}
	if p.done == nil {
		p.done = func(int) {}
	}
	p.parent = ctx
	p.ctx, p.cancel = context.WithCancel(ctx)
	var dls sync.WaitGroup
	go p.resolver()
	for w := 0; w < maxDownloads; w++ {
		dls.Add(1)
		go func(w int) { defer dls.Done(); p.downloader(w) }(w)
	}
	go func() { dls.Wait(); close(p.keep) }()
	go func() { p.keeper(); close(p.over) }()
	return p
}

// submit adds a batch of names; mark is passed to done once it is kept.
// It waits while the pipe has enough ahead of it.
func (p *pipe) submit(names []string, mark int) error {
	b := &pbatch{names: names, mark: mark, resolved: len(names) == 0}
	p.mu.Lock()
	if p.err != nil {
		err := p.err
		p.mu.Unlock()
		return err
	}
	p.order = append(p.order, b)
	for _, n := range names {
		p.flight[n] = true
	}
	if b.resolved {
		p.advance()
		p.mu.Unlock()
		return nil
	}
	p.mu.Unlock()
	select {
	case p.batches <- b:
		return nil
	case <-p.ctx.Done():
		return p.failure()
	}
}

// waiting reports why the pipe waits; "" once it goes on.
func (p *pipe) waiting(why string) {
	p.mu.Lock()
	p.said = why
	pr := Progress{Job: *p.j, Waiting: why}
	p.mu.Unlock()
	p.report(pr)
}

// flying tells whether a name was given and is not kept yet.
func (p *pipe) flying(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.flight[name]
}

// finish waits until everything given is kept, or the pipe stopped.
// submit is not called after it (nor after stop); both are called from
// the goroutine that submits.
func (p *pipe) finish() error {
	p.end()
	p.mu.Lock()
	err := p.err
	p.mu.Unlock()
	p.cancel()
	if err == nil {
		err = p.parent.Err()
	}
	return err
}

// stop abandons what is still on its way and waits for the goroutines.
func (p *pipe) stop() {
	p.cancel()
	p.end()
}

func (p *pipe) end() {
	if !p.closed {
		p.closed = true
		close(p.batches)
	}
	<-p.over
}

// locked runs fn while nothing in the pipe changes the job.
func (p *pipe) locked(fn func()) {
	p.mu.Lock()
	defer p.mu.Unlock()
	fn()
}

func (p *pipe) failure() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return p.err
	}
	return p.ctx.Err()
}

func (p *pipe) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.mu.Unlock()
	p.cancel()
}

// advance tells done about the batches finished, in order; mu is held.
func (p *pipe) advance() {
	for len(p.order) > 0 && p.order[0].resolved && p.order[0].left == 0 {
		p.done(p.order[0].mark)
		p.order = p.order[1:]
	}
}

// kept counts one picture of b as dealt with; mu is held.
func (p *pipe) kept(b *pbatch, name string) {
	delete(p.flight, name)
	b.left--
	p.advance()
}

func (p *pipe) resolver() {
	defer close(p.dl)
	for b := range p.batches {
		var infos map[string]Info
		for try, wait := 1, 30*time.Second; ; try, wait = try+1, minDur(wait*2, 10*time.Minute) {
			var err error
			infos, err = p.f.Resolve(p.ctx, p.host, b.names)
			if err == nil {
				break
			}
			if p.ctx.Err() != nil {
				return
			}
			if errors.Is(err, ErrBusy) {
				p.waiting("Wikimedia asked NABU to slow down; waiting")
				continue // the fetcher waits as asked
			}
			if !p.trouble("looking up pictures", err, &wait) {
				return
			}
			if try >= giveUp && p.f.Online() {
				infos = nil // this batch's trouble: on to the next, these come next time
				break
			}
		}
		var todo []Info
		p.mu.Lock()
		if infos == nil {
			for _, name := range b.names {
				delete(p.flight, name)
			}
			b.resolved = true
			p.advance()
			p.mu.Unlock()
			continue
		}
		for _, name := range b.names {
			info, ok := infos[Normalize(name)]
			if !ok || info.Missing || info.Skip {
				if err := p.st.Wiki.Put(name, nil); err != nil {
					p.mu.Unlock()
					p.fail(err)
					return
				}
				p.j.Missing++
				delete(p.flight, name)
				continue
			}
			info.Name = name
			todo = append(todo, info)
		}
		b.left, b.resolved = len(todo), true
		p.advance()
		p.mu.Unlock()
		for _, info := range todo {
			select {
			case p.dl <- pitem{info, b}:
			case <-p.ctx.Done():
				return
			}
		}
	}
}

func (p *pipe) downloader(w int) {
	for it := range p.dl {
		// The second slot steps aside while someone is reading, so their
		// pictures come first.
		for w > 0 && p.busy != nil && p.busy() {
			if !sleep(p.ctx, time.Second) {
				return
			}
		}
		for try, wait := 1, 30*time.Second; ; try, wait = try+1, minDur(wait*2, 10*time.Minute) {
			data, err := p.f.Download(p.ctx, it.info.URL)
			switch {
			case err == nil:
				select {
				case p.keep <- pkept{pitem: it, data: data}:
				case <-p.ctx.Done():
					return
				}
			case errors.Is(err, ErrNotFound), errors.Is(err, ErrSkipped):
				p.keep <- pkept{pitem: it} // the keeper only stops once all downloaders have
			case p.ctx.Err() != nil:
				return
			case errors.Is(err, ErrBusy):
				p.waiting("Wikimedia asked NABU to slow down; waiting")
				continue // the fetcher waits as asked
			case strings.Contains(err.Error(), "pictures: "): // other HTTP answers: skip this one
				p.keep <- pkept{pitem: it, skip: true}
			default:
				if try >= giveUp && p.f.Online() {
					p.keep <- pkept{pitem: it, skip: true} // this picture's trouble
					break
				}
				if !p.trouble("downloading "+it.info.Name, err, &wait) {
					return
				}
				continue
			}
			break
		}
	}
}

// giveUp is how many times a picture (or a batch of lookups) is tried
// while Wikimedia answers other requests: then it is left for next time,
// rather than holding a download slot.
const giveUp = 3

// retrySoon is the wait before trying such a request again.
var retrySoon = 5 * time.Second

// trouble waits after a failed request and tells why. While Wikimedia
// answers other requests the failure is this request's, and it is tried
// again soon; otherwise the connection is gone, and the waits grow. It
// returns false once the pipe is stopped.
func (p *pipe) trouble(what string, err error, wait *time.Duration) bool {
	if p.f.Online() {
		*wait = 30 * time.Second // the connection is fine: no growing waits
		return sleep(p.ctx, retrySoon)
	}
	why := err.Error()
	if len(why) > 80 {
		why = why[len(why)-80:]
	}
	p.waiting("no connection to Wikimedia (" + what + ": " + why + "); trying again in " + wait.Round(time.Second).String())
	return sleepOffline(p.ctx, p.f, *wait)
}

// keeper shrinks and stores the pictures, one at a time.
func (p *pipe) keeper() {
	for k := range p.keep {
		if p.ctx.Err() != nil {
			continue // stopped: drain, keep nothing more
		}
		data := k.data
		if data != nil {
			data = Shrink(data)
		}
		p.mu.Lock()
		var err error
		switch {
		case k.skip:
		case data == nil:
			err = p.st.Wiki.Put(k.info.Name, nil)
		case k.info.Shared && p.st.Shared != nil:
			err = p.st.Shared.Put(k.info.Name, data)
		default:
			err = p.st.Wiki.Put(k.info.Name, data)
		}
		if err == nil {
			switch {
			case k.skip:
			case data == nil:
				p.j.Missing++
			default:
				p.j.Fetched++
			}
			p.kept(k.b, k.info.Name)
		}
		cleared := err == nil && !k.skip && p.said != ""
		p.mu.Unlock()
		if err != nil {
			p.fail(err)
		}
		if cleared {
			p.waiting("") // going again
		}
	}
}

// fetchAll keeps the given pictures, waiting out network trouble.
func fetchAll(ctx context.Context, list []string, st Stores, f *Fetcher, host string, busy Busy, report func(Progress), j *Job) error {
	p := newPipe(ctx, j, st, f, host, busy, report, nil)
	for len(list) > 0 {
		n := len(list)
		if n > apiBatch {
			n = apiBatch
		}
		if err := p.submit(list[:n], 0); err != nil {
			p.stop()
			return err
		}
		list = list[n:]
	}
	return p.finish()
}
