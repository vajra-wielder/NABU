package pictures

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"sort"
	"strings"

	"github.com/vajra-wielder/nabu/internal/drivefile"
)

// The packs hold no checksums, so a check reads each picture and looks
// for the marks damage leaves:
//   - a start that is not a picture's (zeros where a write was lost);
//   - an end cut short: no end marker after the picture data;
//   - a stretch of zeros inside (a lost write of the 4 KB the computer
//     writes at a time): compressed pictures never hold one.
// Bytes after the end marker are fine: small pictures come from
// Wikimedia as their original files, some of which carry extra data at
// the end that browsers ignore.

// forgotten marks a picture taken back out of the store (a damaged one):
// pack 255, which never exists (Put stops at 255 packs).
const forgotten = uint64(0xff) << 56

// ErrCheckStopped is returned when a check is stopped.
var ErrCheckStopped = errors.New("pictures: check stopped")

// CheckResult is what a check of a store found.
type CheckResult struct {
	Pictures int            // read
	Bytes    int64          // their size
	Broken   []uint64       // keys of the damaged ones
	Faults   map[string]int // what was wrong with them, and how often
	Samples  []string       // a few of them, byte by byte (for a report)
}

// lostWrite is what the computer writes at a time: a stretch of zeros
// this long is a write that never reached the drive.
const lostWrite = 4096

// Fault says what is wrong with a picture: "" when it is whole.
func Fault(data []byte) string {
	n := len(data)
	r := bytes.NewReader(data)
	head := data[:minInt(n, lostWrite)]
	switch {
	case n == 0:
		return "empty"
	case n > 4 && data[0] == 0xFF && data[1] == 0xD8 && data[2] == 0xFF:
		if _, err := jpeg.DecodeConfig(r); err != nil {
			if _, odd := err.(jpeg.UnsupportedError); !odd { // a rare kind of JPEG is still one
				return "JPEG start damaged"
			}
		}
		sos := bytes.Index(data, []byte{0xFF, 0xDA})
		if sos < 0 {
			return "JPEG without picture data"
		}
		if !bytes.Contains(data[sos:], []byte{0xFF, 0xD9}) {
			return "JPEG cut short"
		}
	case n > 20 && string(data[:8]) == "\x89PNG\r\n\x1a\n":
		if _, err := png.DecodeConfig(r); err != nil {
			return "PNG start damaged"
		}
		if !bytes.Contains(data[33:], []byte("IEND")) {
			return "PNG cut short"
		}
	case n > 10 && string(data[:3]) == "GIF":
		if _, err := gif.DecodeConfig(r); err != nil {
			return "GIF start damaged"
		}
		if _, err := gif.DecodeAll(bytes.NewReader(data)); err != nil && strings.Contains(err.Error(), "EOF") {
			return "GIF cut short"
		}
	case n > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		if int(binary.LittleEndian.Uint32(data[4:]))+8 > n {
			return "WebP cut short"
		}
	case bytes.Count(head, []byte{0}) == len(head):
		return "zeros, not a picture"
	case data[0] == '<':
		return "a web page, not a picture"
	default:
		return "not a picture of a known kind"
	}
	if zeroRun(data) >= lostWrite {
		// A PNG may hold long runs of zeros (stored without compression);
		// unlike other kinds it carries checksums, which settle it.
		if data[0] == 0x89 {
			if _, err := png.Decode(bytes.NewReader(data)); err == nil {
				return ""
			}
		}
		return "zeros inside (a lost write)"
	}
	return ""
}

// FaultList writes what was wrong with damaged pictures, most often
// first: "JPEG cut short: 3, PNG cut short: 1".
func FaultList(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return m[keys[i]] > m[keys[j]] || m[keys[i]] == m[keys[j]] && keys[i] < keys[j] })
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s: %d", k, m[k])
	}
	return strings.Join(parts, ", ")
}

// zeroRun is the longest run of zero bytes in data.
func zeroRun(data []byte) int {
	best, run := 0, 0
	for _, c := range data {
		if c == 0 {
			run++
			if run > best {
				best = run
			}
		} else {
			run = 0
		}
	}
	return best
}

// sample shows a damaged picture's size, start and end, for a report.
func sample(fault string, data []byte) string {
	n := len(data)
	return fmt.Sprintf("%s: %d bytes, starts %s, ends %s", fault, n, hex.EncodeToString(data[:minInt(n, 16)]), hex.EncodeToString(data[n-minInt(n, 16):]))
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
	res := CheckResult{Faults: map[string]int{}}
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
		broken := func(fault string, data []byte) {
			res.Broken = append(res.Broken, e.key)
			res.Faults[fault]++
			if len(res.Samples) < 30 {
				res.Samples = append(res.Samples, sample(fault, data))
			}
		}
		if p >= len(packs) || e.offset()+int64(n) > sizes[p] {
			broken("beyond the end of its file", nil)
			continue
		}
		if cap(buf) < n {
			buf = make([]byte, n)
		}
		buf = buf[:n]
		if _, err := packs[p].ReadAt(buf, e.offset()); err != nil {
			broken("could not be read", nil)
		} else if f := Fault(buf); f != "" {
			broken(f, buf)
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
			if _, newer := s.recent[k]; !newer && holds(loc) {
				es = append(es, entry{k, loc})
			}
		}
	}
	for k, loc := range s.recent {
		if holds(loc) {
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
	if s.closed {
		return errors.New("pictures: store closed")
	}
	if !s.writable() {
		return ErrOtherWriter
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

// Release closes the store's files without merging its index.
func (s *Store) Release() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.shut()
}
