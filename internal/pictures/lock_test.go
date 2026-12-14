package pictures

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Two NABU programs on one drive: only one keeps pictures at a time, and
// the next one to take over adds after what the first kept, never over it.
func TestOnlyOneProgramKeepsPictures(t *testing.T) {
	defer func(r, s time.Duration) { lockRecheck, lockStale = r, s }(lockRecheck, lockStale)
	lockRecheck = 0
	root := t.TempDir()
	dir := filepath.Join(root, "enwiki")
	jpg, _, _ := testImages(t)
	pic := func(i int) []byte { // a different whole picture each time
		return append(append([]byte(nil), jpg...), []byte(fmt.Sprintf("extra %d", i))...)
	}
	lockA, lockB := NewLock(root), NewLock(root)
	lockB.token += " B" // a second program
	a, err := open(dir, lockA)
	if err != nil {
		t.Fatal(err)
	}
	b, err := open(dir, lockB)
	if err != nil {
		t.Fatal(err)
	}
	early, err := open(dir, lockB) // opened before the first program kept anything
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := a.Put(fmt.Sprintf("A%d.jpg", i), pic(i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := b.Put("B0.jpg", pic(100)); !errors.Is(err, ErrOtherWriter) {
		t.Fatalf("second program kept a picture while the first was: %v", err)
	}
	if b.Writable() {
		t.Fatal("second program may write")
	}
	b.Close() // must not merge or cut the first program's files
	if _, err := os.Stat(filepath.Join(dir, "index.bin")); err == nil {
		t.Fatal("a program that only read merged the index")
	}
	if st, _ := os.Stat(filepath.Join(dir, "recent.bin")); st == nil || st.Size() != 5*entrySize {
		t.Fatal("a program that only read changed the log")
	}

	// The first stops; the second takes over and adds after it.
	a.Close()
	lockA.Release()
	b = early // its view of the files is old: taking the lock, it reads them again
	for i := 0; i < 3; i++ {
		if err := b.Put(fmt.Sprintf("B%d.jpg", i), pic(100+i)); err != nil {
			t.Fatal(err)
		}
	}
	// The first comes back while the second still writes: it reads.
	a, _ = open(dir, lockA)
	if err := a.Put("A9.jpg", pic(9)); !errors.Is(err, ErrOtherWriter) {
		t.Fatalf("first program wrote while the second did: %v", err)
	}
	a.Close()
	b.Close()
	lockB.Release()

	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, c := range []struct {
		name string
		i    int
	}{{"A0.jpg", 0}, {"A4.jpg", 4}, {"B0.jpg", 100}, {"B2.jpg", 102}} {
		d, _, _ := s.Get(c.name)
		if !bytes.Equal(d, pic(c.i)) {
			t.Errorf("%s not kept whole", c.name)
		}
	}
	if res, _ := s.Check(CheckOptions{}); len(res.Broken) != 0 || res.Pictures != 8 {
		t.Fatalf("check: %d of %d damaged", len(res.Broken), res.Pictures)
	}
}

// A lock its program left behind (it crashed) goes stale and is taken.
func TestStaleLock(t *testing.T) {
	defer func(r, s time.Duration) { lockRecheck, lockStale = r, s }(lockRecheck, lockStale)
	lockRecheck, lockStale = 0, time.Hour
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, LockName), []byte("gone 1 1"), 0o644)
	l := NewLock(root)
	if held, _ := l.Held(); held {
		t.Fatal("took a fresh lock of another program")
	}
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(filepath.Join(root, LockName), old, old)
	if held, _ := l.Held(); !held {
		t.Fatal("did not take a stale lock")
	}
	l.Release()
	if _, err := os.Stat(filepath.Join(root, LockName)); !os.IsNotExist(err) {
		t.Fatal("lock left after letting go")
	}
}
