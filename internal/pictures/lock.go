package pictures

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Only one NABU program at a time adds to the pictures on a drive. Two
// at once (the app keeping pictures and `nabu pictures` in a terminal,
// say) would each append to the same pack at the end it last knew, and
// write over each other's pictures. The one writing holds writer.lock
// in the pictures folder, touching it while it runs; the others only
// read. A lock left by a program that stopped without letting go (the
// computer crashed, the drive was pulled) goes stale after a while.

// ErrOtherWriter is returned for a write while another NABU program is
// keeping pictures on the drive.
var ErrOtherWriter = errors.New("another NABU program on this computer is keeping pictures")

// LockName is the lock's file in the pictures folder.
const LockName = "writer.lock"

var (
	lockRecheck = 5 * time.Second  // how often a holder makes sure it still holds it
	lockBeat    = 30 * time.Second // how often the holder touches it
	lockStale   = 2 * time.Minute  // untouched this long: its holder stopped
)

// Lock is a program's claim to write a pictures folder.
type Lock struct {
	path, token string

	mu      sync.Mutex
	held    bool
	gen     int // bumped each time it is taken anew
	checked time.Time
	never   bool // a look that never writes
	stop    chan struct{}
}

// NewLock is the lock of the pictures folder dir, for this program.
func NewLock(dir string) *Lock {
	host, _ := os.Hostname()
	return &Lock{path: filepath.Join(dir, LockName), token: fmt.Sprintf("%s %d %d", host, os.Getpid(), time.Now().UnixNano())}
}

// readOnly is the lock of a store opened only to look at.
func readOnly() *Lock { return &Lock{never: true} }

// Held takes the lock when no other program holds it, and reports
// whether this one does, with a number that changes each time it is
// taken anew (the store then reads its files again: another program
// may have added to them).
func (l *Lock) Held() (bool, int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.never {
		return false, 0
	}
	if !l.checked.IsZero() && time.Since(l.checked) < lockRecheck {
		return l.held, l.gen
	}
	l.checked = time.Now()
	was := l.held
	l.held = l.take()
	if l.held && !was {
		l.gen++
		l.stop = make(chan struct{})
		go l.beat(l.stop)
	} else if !l.held && was {
		close(l.stop)
	}
	return l.held, l.gen
}

// mine reports, without taking it, whether this program holds the lock
// (as of generation gen).
func (l *Lock) mine(gen int) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held && l.gen == gen
}

// Others reports whether another program holds the lock now.
func (l *Lock) Others() bool {
	if l.never {
		return true
	}
	b, err := os.ReadFile(l.path)
	if err != nil || string(b) == l.token {
		return false
	}
	st, err := os.Stat(l.path)
	return err == nil && time.Since(st.ModTime()) < lockStale
}

// take claims the lock file, or confirms this program has it.
func (l *Lock) take() bool {
	b, err := os.ReadFile(l.path)
	switch {
	case err == nil && string(b) == l.token:
		now := time.Now()
		os.Chtimes(l.path, now, now)
		return true
	case err == nil:
		if st, err := os.Stat(l.path); err != nil || time.Since(st.ModTime()) < lockStale {
			return false
		}
		os.Remove(l.path) // stale: its program stopped
	case !os.IsNotExist(err):
		return false
	}
	os.MkdirAll(filepath.Dir(l.path), 0o755)
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return false // another program was quicker
	}
	_, werr := f.WriteString(l.token)
	if cerr := f.Close(); werr != nil || cerr != nil {
		os.Remove(l.path)
		return false
	}
	b, err = os.ReadFile(l.path)
	return err == nil && string(b) == l.token
}

// beat touches the lock while this program holds it, so others see it
// is still writing, and notices if it was taken over meanwhile (the
// computer slept longer than lockStale).
func (l *Lock) beat(stop chan struct{}) {
	t := time.NewTicker(lockBeat)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
		}
		l.mu.Lock()
		if b, err := os.ReadFile(l.path); err == nil && string(b) == l.token {
			now := time.Now()
			os.Chtimes(l.path, now, now)
		} else if err == nil { // taken over: write no more until taken back
			l.held = false
			l.checked = time.Time{}
			l.mu.Unlock()
			return
		}
		l.mu.Unlock()
	}
}

// Release lets go of the lock, for another program to take.
func (l *Lock) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held {
		close(l.stop)
		l.held = false
	}
	l.checked = time.Time{}
	if b, err := os.ReadFile(l.path); err == nil && string(b) == l.token {
		os.Remove(l.path)
	}
}
