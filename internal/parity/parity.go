// Package parity keeps repair data for the files of a dump, so that a
// drive with damaged places can be mended without another copy: the
// files are read as one sequence of pieces (1 MB), and for every K of
// them M repair pieces are kept (Reed-Solomon, as on CDs): any M of the
// K+M lost, the others rebuild them.
//
// The K pieces of a group are taken far apart on the drive (piece i is in
// group i mod groups), so one damaged stretch touches each group at most
// once: with K=100 and M=3, a single stretch of up to 3% of the dump, or
// scattered damage of up to 3 pieces in each group, is mended; the repair
// data takes 3% of the room. A checksum (CRC-32C) of every piece, kept
// with them, says which pieces are damaged.
package parity

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vajra-wielder/nabu/internal/drivefile"
)

const magic = "NABUPAR1"

// Options tune making, checking and mending.
type Options struct {
	Shard    int // bytes a piece (default 1 MiB)
	K, M     int // pieces a group, repair pieces a group (default 100, 3)
	Workers  int
	Progress func(done, total int64) // bytes read so far
	Stop     <-chan struct{}
}

func (o *Options) defaults() {
	if o.Shard <= 0 {
		o.Shard = 1 << 20
	}
	if o.K <= 0 {
		o.K = 100
	}
	if o.M <= 0 {
		o.M = 3
	}
	if o.K+o.M > 255 {
		o.K, o.M = 252, 3
	}
	if o.Workers <= 0 {
		o.Workers = runtime.NumCPU()
	}
}

// Meta describes a repair file.
type Meta struct {
	Version int        `json:"version"`
	Files   []FileInfo `json:"files"`
	Shard   int        `json:"shard"`
	K       int        `json:"k"`
	M       int        `json:"m"`
	Groups  int        `json:"groups"`
	Pieces  int        `json:"pieces"` // pieces of the files
	Made    time.Time  `json:"made"`
}

// FileInfo is one of the files protected, by name and size.
type FileInfo struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

// Size is the room repair data takes for files of total bytes.
func Size(total int64, opt Options) int64 {
	opt.defaults()
	pieces := (total + int64(opt.Shard) - 1) / int64(opt.Shard)
	groups := (pieces + int64(opt.K) - 1) / int64(opt.K)
	return groups*int64(opt.M)*int64(opt.Shard) + 4*(pieces+groups*int64(opt.M)) + 4096
}

// ErrStopped: stopped on request.
var ErrStopped = errors.New("parity: stopped")

var castagnoli = crc32.MakeTable(crc32.Castagnoli)

// files is the protected files read and written as one sequence.
type files struct {
	f     []*drivefile.File
	start []int64 // offset of each file in the sequence
	size  int64
}

func openFiles(paths []string, write bool) (*files, []FileInfo, error) {
	fs := &files{}
	var infos []FileInfo
	for _, p := range paths {
		var f *drivefile.File
		var err error
		if write {
			f, err = drivefile.OpenFile(p, os.O_RDWR, 0)
		} else {
			f, err = drivefile.OpenRead(p)
		}
		if err != nil {
			fs.close()
			return nil, nil, err
		}
		st, err := f.Stat()
		if err != nil {
			f.Close()
			fs.close()
			return nil, nil, err
		}
		fs.f = append(fs.f, f)
		fs.start = append(fs.start, fs.size)
		fs.size += st.Size()
		infos = append(infos, FileInfo{Name: filepath.Base(p), Size: st.Size()})
	}
	return fs, infos, nil
}

func (fs *files) close() {
	for _, f := range fs.f {
		f.Close()
	}
}

// at calls fn for each file's part of [off, off+len(b)).
func (fs *files) at(b []byte, off int64, fn func(f *drivefile.File, p []byte, at int64) error) error {
	for i, f := range fs.f {
		end := fs.size
		if i+1 < len(fs.f) {
			end = fs.start[i+1]
		}
		if off >= end || off+int64(len(b)) <= fs.start[i] {
			continue
		}
		from := off
		if from < fs.start[i] {
			from = fs.start[i]
		}
		to := off + int64(len(b))
		if to > end {
			to = end
		}
		if err := fn(f, b[from-off:to-off], from-fs.start[i]); err != nil {
			return err
		}
	}
	return nil
}

func (fs *files) readAt(b []byte, off int64) error {
	for i := range b {
		b[i] = 0
	}
	return fs.at(b, off, func(f *drivefile.File, p []byte, at int64) error {
		_, err := f.ReadAt(p, at)
		return err
	})
}

func (fs *files) writeAt(b []byte, off int64) error {
	return fs.at(b, off, func(f *drivefile.File, p []byte, at int64) error {
		_, err := f.WriteAt(p, at)
		return err
	})
}

// layout of a repair file: magic, the length of the meta and the meta
// (JSON), the checksums of the pieces then of the repair pieces, and the
// repair pieces, group after group.
type layout struct {
	Meta
	sumsAt, repairAt int64
}

func newLayout(m Meta) *layout {
	mj, _ := json.Marshal(m)
	l := &layout{Meta: m}
	l.sumsAt = int64(len(magic)) + 4 + int64(len(mj))
	l.repairAt = l.sumsAt + 4*int64(m.Pieces+m.Groups*m.M)
	return l
}

func (l *layout) pieceSum(i int) int64     { return l.sumsAt + 4*int64(i) }
func (l *layout) repairSum(g, j int) int64 { return l.sumsAt + 4*int64(l.Pieces+g*l.M+j) }
func (l *layout) repair(g, j int) int64 {
	return l.repairAt + int64(g*l.M+j)*int64(l.Shard)
}

// piece is the index of the piece in slot k of group g (-1: none, it
// counts as zeros).
func (l *layout) piece(g, k int) int {
	i := g + k*l.Groups
	if i >= l.Pieces {
		return -1
	}
	return i
}

// Create makes the repair file out for the files at paths.
func Create(paths []string, out string, opt Options) error {
	opt.defaults()
	fs, infos, err := openFiles(paths, false)
	if err != nil {
		return err
	}
	defer fs.close()
	pieces := int((fs.size + int64(opt.Shard) - 1) / int64(opt.Shard))
	groups := (pieces + opt.K - 1) / opt.K
	if groups == 0 {
		groups = 1
	}
	m := Meta{Version: 1, Files: infos, Shard: opt.Shard, K: opt.K, M: opt.M, Groups: groups, Pieces: pieces, Made: time.Now().UTC()}
	l := newLayout(m)
	tmp := out + ".tmp"
	w, err := drivefile.OpenFile(tmp, os.O_CREATE|os.O_RDWR|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		w.Close()
		if !ok {
			os.Remove(tmp)
		}
	}()
	mj, _ := json.Marshal(m)
	head := make([]byte, 0, l.sumsAt)
	head = append(head, magic...)
	head = binary.LittleEndian.AppendUint32(head, uint32(len(mj)))
	head = append(head, mj...)
	if _, err := w.WriteAt(head, 0); err != nil {
		return err
	}
	sums := make([]byte, 4*(pieces+groups*opt.M))
	var done int64
	err = forGroups(groups, opt, func(g int, buf []byte, acc [][]byte) error {
		for _, a := range acc {
			for i := range a {
				a[i] = 0
			}
		}
		for k := 0; k < opt.K; k++ {
			i := l.piece(g, k)
			if i < 0 {
				continue
			}
			if err := fs.readAt(buf, int64(i)*int64(opt.Shard)); err != nil {
				return err
			}
			binary.LittleEndian.PutUint32(sums[4*i:], crc32.Checksum(buf, castagnoli))
			for j := range acc {
				mulAdd(acc[j], buf, cauchy(j, k, opt.M))
			}
			if opt.Progress != nil {
				opt.Progress(atomic.AddInt64(&done, int64(opt.Shard)), int64(pieces)*int64(opt.Shard))
			}
		}
		for j, a := range acc {
			binary.LittleEndian.PutUint32(sums[4*(pieces+g*opt.M+j):], crc32.Checksum(a, castagnoli))
			if _, err := w.WriteAt(a, l.repair(g, j)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	if _, err := w.WriteAt(sums, l.sumsAt); err != nil {
		return err
	}
	if err := w.Sync(); err != nil {
		return err
	}
	w.Close()
	if err := drivefile.Rename(tmp, out); err != nil {
		return err
	}
	ok = true
	return nil
}

// forGroups runs fn for every group on the workers, each with a buffer
// for a piece and M for the repair pieces.
func forGroups(groups int, opt Options, fn func(g int, buf []byte, acc [][]byte) error) error {
	var next int64 = -1
	var firstErr error
	var mu sync.Mutex
	var wg sync.WaitGroup
	for w := 0; w < opt.Workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, opt.Shard)
			acc := make([][]byte, opt.M)
			for j := range acc {
				acc[j] = make([]byte, opt.Shard)
			}
			for {
				g := int(atomic.AddInt64(&next, 1))
				if g >= groups {
					return
				}
				select {
				case <-opt.Stop:
					mu.Lock()
					if firstErr == nil {
						firstErr = ErrStopped
					}
					mu.Unlock()
					return
				default:
				}
				mu.Lock()
				failed := firstErr != nil
				mu.Unlock()
				if failed {
					return
				}
				if err := fn(g, buf, acc); err != nil {
					mu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	return firstErr
}

// readLayout reads a repair file's description and checksums, checking
// they belong to the files at paths.
func readLayout(pf *drivefile.File, infos []FileInfo) (*layout, []byte, error) {
	head := make([]byte, len(magic)+4)
	if _, err := pf.ReadAt(head, 0); err != nil || string(head[:len(magic)]) != magic {
		return nil, nil, errors.New("parity: not a repair file")
	}
	mj := make([]byte, binary.LittleEndian.Uint32(head[len(magic):]))
	if len(mj) > 1<<20 {
		return nil, nil, errors.New("parity: damaged repair file")
	}
	if _, err := pf.ReadAt(mj, int64(len(head))); err != nil {
		return nil, nil, err
	}
	var m Meta
	if err := json.Unmarshal(mj, &m); err != nil || m.Version != 1 {
		return nil, nil, errors.New("parity: damaged repair file")
	}
	if len(m.Files) != len(infos) {
		return nil, nil, ErrOtherFiles
	}
	for i := range infos {
		if m.Files[i] != infos[i] {
			return nil, nil, ErrOtherFiles
		}
	}
	l := newLayout(m)
	sums := make([]byte, 4*(m.Pieces+m.Groups*m.M))
	if _, err := pf.ReadAt(sums, l.sumsAt); err != nil {
		return nil, nil, err
	}
	return l, sums, nil
}

// ErrOtherFiles: the repair file was made for other files (another dump,
// or these files changed since).
var ErrOtherFiles = errors.New("parity: the repair data is for other files")

// Report is what a check found.
type Report struct {
	Pieces     int   // pieces checked
	Damaged    []int // pieces of the files that are damaged
	RepairBad  int   // repair pieces damaged
	Mendable   bool  // every damaged piece can be rebuilt
	Unmendable []int // groups with more damage than repair pieces
}

// Check reads every piece of the files and of the repair data, and says
// which are damaged and whether they can be mended.
func Check(paths []string, repairFile string, opt Options) (*Report, error) {
	opt.defaults()
	fs, infos, err := openFiles(paths, false)
	if err != nil {
		return nil, err
	}
	defer fs.close()
	pf, err := drivefile.OpenRead(repairFile)
	if err != nil {
		return nil, err
	}
	defer pf.Close()
	l, sums, err := readLayout(pf, infos)
	if err != nil {
		return nil, err
	}
	opt.Shard, opt.K, opt.M = l.Shard, l.K, l.M
	rep := &Report{Pieces: l.Pieces}
	var mu sync.Mutex
	badData := map[int]bool{}
	badRepair := map[[2]int]bool{}
	var done int64
	err = forGroups(l.Groups, opt, func(g int, buf []byte, acc [][]byte) error {
		for k := 0; k < l.K; k++ {
			i := l.piece(g, k)
			if i < 0 {
				continue
			}
			err := fs.readAt(buf, int64(i)*int64(l.Shard))
			if err != nil || crc32.Checksum(buf, castagnoli) != binary.LittleEndian.Uint32(sums[4*i:]) {
				mu.Lock()
				badData[i] = true
				mu.Unlock()
			}
			if opt.Progress != nil {
				opt.Progress(atomic.AddInt64(&done, int64(l.Shard)), int64(l.Pieces)*int64(l.Shard))
			}
		}
		for j := 0; j < l.M; j++ {
			_, err := pf.ReadAt(acc[j], l.repair(g, j))
			if err != nil || crc32.Checksum(acc[j], castagnoli) != binary.LittleEndian.Uint32(sums[4*(l.Pieces+g*l.M+j):]) {
				mu.Lock()
				badRepair[[2]int{g, j}] = true
				mu.Unlock()
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for i := range badData {
		rep.Damaged = append(rep.Damaged, i)
	}
	sortInts(rep.Damaged)
	rep.RepairBad = len(badRepair)
	rep.Mendable = true
	for g := 0; g < l.Groups; g++ {
		lost := 0
		for k := 0; k < l.K; k++ {
			if i := l.piece(g, k); i >= 0 && badData[i] {
				lost++
			}
		}
		good := 0
		for j := 0; j < l.M; j++ {
			if !badRepair[[2]int{g, j}] {
				good++
			}
		}
		if lost > good {
			rep.Mendable = false
			rep.Unmendable = append(rep.Unmendable, g)
		}
	}
	return rep, nil
}

func sortInts(a []int) {
	for i := 1; i < len(a); i++ {
		for j := i; j > 0 && a[j] < a[j-1]; j-- {
			a[j], a[j-1] = a[j-1], a[j]
		}
	}
}

// Mend rebuilds the damaged pieces a Check found, writing them back into
// the files, and checks them again. It returns how many were mended.
func Mend(paths []string, repairFile string, rep *Report, opt Options) (int, error) {
	opt.defaults()
	if len(rep.Damaged) == 0 {
		return 0, nil
	}
	fs, infos, err := openFiles(paths, true)
	if err != nil {
		return 0, err
	}
	defer fs.close()
	pf, err := drivefile.OpenRead(repairFile)
	if err != nil {
		return 0, err
	}
	defer pf.Close()
	l, sums, err := readLayout(pf, infos)
	if err != nil {
		return 0, err
	}
	bad := map[int]bool{}
	byGroup := map[int][]int{} // group -> damaged slots
	for _, i := range rep.Damaged {
		bad[i] = true
		g, k := i%l.Groups, i/l.Groups
		byGroup[g] = append(byGroup[g], k)
	}
	mended := 0
	buf := make([]byte, l.Shard)
	for g, slots := range byGroup {
		// The repair pieces of this group still sound.
		var rows [][]byte
		var rowIdx []int
		for j := 0; j < l.M && len(rows) < len(slots); j++ {
			r := make([]byte, l.Shard)
			_, err := pf.ReadAt(r, l.repair(g, j))
			if err == nil && crc32.Checksum(r, castagnoli) == binary.LittleEndian.Uint32(sums[4*(l.Pieces+g*l.M+j):]) {
				rows, rowIdx = append(rows, r), append(rowIdx, j)
			}
		}
		if len(rows) < len(slots) {
			return mended, fmt.Errorf("parity: %d damaged pieces in one group, %d repair pieces sound", len(slots), len(rows))
		}
		// What the sound pieces contribute, taken away.
		for k := 0; k < l.K; k++ {
			i := l.piece(g, k)
			if i < 0 || bad[i] {
				continue
			}
			if err := fs.readAt(buf, int64(i)*int64(l.Shard)); err != nil {
				return mended, err
			}
			for r, j := range rowIdx {
				mulAdd(rows[r], buf, cauchy(j, k, l.M))
			}
		}
		// rows[r] = sum over the lost slots of cauchy(j_r, slot)·piece.
		n := len(slots)
		a := make([][]byte, n)
		for r := 0; r < n; r++ {
			a[r] = make([]byte, n)
			for c, k := range slots {
				a[r][c] = cauchy(rowIdx[r], k, l.M)
			}
		}
		inv, ok := invert(a)
		if !ok {
			return mended, errors.New("parity: cannot solve")
		}
		for c, k := range slots {
			out := make([]byte, l.Shard)
			for r := 0; r < n; r++ {
				mulAdd(out, rows[r], inv[c][r])
			}
			i := l.piece(g, k)
			if crc32.Checksum(out, castagnoli) != binary.LittleEndian.Uint32(sums[4*i:]) {
				return mended, fmt.Errorf("parity: piece %d rebuilt wrong", i)
			}
			off := int64(i) * int64(l.Shard)
			if end := off + int64(l.Shard); end > fs.size {
				out = out[:fs.size-off]
			}
			if err := fs.writeAt(out, off); err != nil {
				return mended, err
			}
			mended++
		}
	}
	for _, f := range fs.f {
		if err := f.Sync(); err != nil {
			return mended, err
		}
	}
	return mended, nil
}

var jsonUnmarshal = json.Unmarshal

// For reports whether repairFile is repair data made for the files at
// paths as they are (by name and size; reading only its description).
func For(paths []string, repairFile string) bool {
	var infos []FileInfo
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			return false
		}
		infos = append(infos, FileInfo{Name: filepath.Base(p), Size: st.Size()})
	}
	pf, err := drivefile.OpenRead(repairFile)
	if err != nil {
		return false
	}
	defer pf.Close()
	_, _, err = readLayout(pf, infos)
	return err == nil
}
