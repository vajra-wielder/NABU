package pictures

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"sort"

	"github.com/vajra-wielder/nabu/internal/drivefile"
)

// The packs hold no checksums, so a check reads each picture and asks
// whether it is a whole picture: one that starts the way its kind does,
// whose size and shape can be read, and which ends where that kind of
// file ends. A write cut short, or a stretch of a file a rough unplugging
// left as zeros, fails that.

// forgotten marks a picture taken back out of the store (a damaged one):
// pack 255, which never exists (Put stops at 255 packs).
const forgotten = uint64(0xff) << 56

// ErrCheckStopped is returned when a check is stopped.
var ErrCheckStopped = errors.New("pictures: check stopped")

// CheckResult is what a check of a store found.
type CheckResult struct {
	Pictures int      // read
	Bytes    int64    // their size
	Broken   []uint64 // keys of the damaged ones
}

// Whole reports whether data is a whole picture of a kind NABU keeps.
func Whole(data []byte) bool {
	r := bytes.NewReader(data)
	n := len(data)
	switch {
	case n > 4 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		// JPEG: ends with its end marker (some cameras add a few bytes after)
		if _, err := jpeg.DecodeConfig(r); err != nil {
			return false
		}
		tail := data[n-minInt(n, 64):]
		return bytes.Contains(tail, []byte{0xFF, 0xD9})
	case n > 20 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		if _, err := png.DecodeConfig(r); err != nil {
			return false
		}
		return bytes.Contains(data[n-minInt(n, 16):], []byte("IEND"))
	case n > 10 && string(data[:3]) == "GIF":
		if _, err := gif.DecodeConfig(r); err != nil {
			return false
		}
		return data[n-1] == 0x3B
	case n > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		return int(binary.LittleEndian.Uint32(data[4:]))+8 <= n
	}
	return false
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// CheckOptions: Stop ends the check early; Progress hears bytes read of
// the total.
type CheckOptions struct {
	Stop     <-chan struct{}
	Progress func(done, total int64)
}

// Check reads every picture of the store, in the order they lie in the
// packs (quickest on a drive), and lists the damaged ones. Reading and
// keeping pictures goes on meanwhile.
func (s *Store) Check(o CheckOptions) (CheckResult, error) {
	var res CheckResult
	es, packs, err := s.entries()
	if err != nil {
		return res, err
	}
	sort.Slice(es, func(i, j int) bool { return es[i].loc < es[j].loc })
	var total, done int64
	for _, e := range es {
		total += int64(e.length())
	}
	sizes := make([]int64, len(packs))
	for i, f := range packs {
		if st, err := f.Stat(); err == nil {
			sizes[i] = st.Size()
		}
	}
	buf := make([]byte, 0, 1<<20)
	for i, e := range es {
		if i%256 == 0 {
			select {
			case <-o.Stop:
				return res, ErrCheckStopped
			default:
			}
			if o.Progress != nil {
				o.Progress(done, total)
			}
		}
		n := e.length()
		done += int64(n)
		res.Pictures++
		res.Bytes += int64(n)
		p := e.pack()
		if p >= len(packs) || e.offset()+int64(n) > sizes[p] {
			res.Broken = append(res.Broken, e.key) // the pack is shorter than the index says
			continue
		}
		if cap(buf) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		if _, err := packs[p].ReadAt(buf, e.offset()); err != nil || !Whole(buf) {
			res.Broken = append(res.Broken, e.key)
		}
	}
	if o.Progress != nil {
		o.Progress(total, total)
	}
	return res, nil
}

// entries lists the pictures the store holds (not the known-missing).
func (s *Store) entries() ([]entry, []*drivefile.File, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var es []entry
	if s.index != nil && s.n > 0 {
		r := bufio.NewReaderSize(io.NewSectionReader(s.index, 0, s.n*entrySize), 1<<20)
		var b [entrySize]byte
		for {
			if _, err := io.ReadFull(r, b[:]); err != nil {
				if err == io.EOF {
					break
				}
				return nil, nil, err
			}
			k, loc := binary.LittleEndian.Uint64(b[:]), binary.LittleEndian.Uint64(b[8:])
			if _, newer := s.recent[k]; !newer && loc&0xffffff != 0 && loc != forgotten {
				es = append(es, entry{k, loc})
			}
		}
	}
	for k, loc := range s.recent {
		if loc&0xffffff != 0 && loc != forgotten {
			es = append(es, entry{k, loc})
		}
	}
	return es, append([]*drivefile.File(nil), s.packs...), nil
}

// Forget takes pictures back out of the store, so they count as not
// kept and are fetched again: what a check found damaged.
func (s *Store) Forget(keys []uint64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.log == nil {
		return errors.New("pictures: store closed")
	}
	for _, k := range keys {
		e, ok := s.lookup(k)
		if !ok {
			continue
		}
		var b [entrySize]byte
		binary.LittleEndian.PutUint64(b[:], k)
		binary.LittleEndian.PutUint64(b[8:], forgotten)
		if _, err := s.log.WriteAt(b[:], s.logLen); err != nil {
			return err
		}
		s.logLen += entrySize
		s.recent[k] = forgotten
		if e.length() > 0 {
			s.count--
		}
	}
	return s.log.Sync()
}

// Release closes the store's files without merging its index: for a
// look from another program while NABU may be keeping pictures.
func (s *Store) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range s.packs {
		f.Close()
	}
	s.packs = nil
	if s.index != nil {
		s.index.Close()
		s.index = nil
	}
	if s.log != nil {
		s.log.Close()
		s.log = nil
	}
}
