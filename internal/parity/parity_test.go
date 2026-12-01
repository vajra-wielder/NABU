package parity

import (
	"bytes"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

func setup(t *testing.T, sizes ...int) ([]string, [][]byte) {
	t.Helper()
	dir := t.TempDir()
	rng := rand.New(rand.NewSource(1))
	var paths []string
	var datas [][]byte
	for i, n := range sizes {
		b := make([]byte, n)
		rng.Read(b)
		p := filepath.Join(dir, string(rune('a'+i))+".bin")
		os.WriteFile(p, b, 0o644)
		paths = append(paths, p)
		datas = append(datas, b)
	}
	return paths, datas
}

func damage(t *testing.T, path string, off, n int) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	junk := bytes.Repeat([]byte{0x5a}, n)
	if _, err := f.WriteAt(junk, int64(off)); err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, paths []string, datas [][]byte) {
	t.Helper()
	for i, p := range paths {
		b, _ := os.ReadFile(p)
		if !bytes.Equal(b, datas[i]) {
			t.Fatalf("%s not mended", p)
		}
	}
}

var small = Options{Shard: 1000, K: 10, M: 3, Workers: 3}

func TestMendScatteredAndStretch(t *testing.T) {
	// Two files read as one (a dump's data and its index), the last piece short.
	paths, datas := setup(t, 73_500, 9_321)
	rf := filepath.Join(filepath.Dir(paths[0]), "repair")
	if err := Create(paths, rf, small); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(rf)
	if want := Size(73_500+9_321, small); st.Size() > want {
		t.Fatalf("repair file %d bytes, said %d", st.Size(), want)
	}
	rep, err := Check(paths, rf, small)
	if err != nil || len(rep.Damaged) != 0 || rep.RepairBad != 0 || !rep.Mendable {
		t.Fatalf("sound files: %+v %v", rep, err)
	}

	// One long damaged stretch (9 KB: one piece in each of 9 groups) plus
	// damage at the very end of the second file (the short last piece).
	damage(t, paths[0], 20_100, 9_000)
	damage(t, paths[1], 9_300, 21)
	rep, err = Check(paths, rf, small)
	if err != nil || len(rep.Damaged) != 11 || !rep.Mendable {
		t.Fatalf("damage: %+v %v", rep, err)
	}
	n, err := Mend(paths, rf, rep, small)
	if err != nil || n != 11 {
		t.Fatalf("mended %d: %v", n, err)
	}
	same(t, paths, datas)
	if rep, _ := Check(paths, rf, small); len(rep.Damaged) != 0 {
		t.Fatalf("still damaged: %+v", rep)
	}
}

func TestMendWithDamagedRepairData(t *testing.T) {
	paths, datas := setup(t, 50_000)
	rf := filepath.Join(filepath.Dir(paths[0]), "repair")
	Create(paths, rf, small)
	// Group 0 is pieces 0, 5, 10, ... (5 groups): damage pieces 0 and 5,
	// and one of its repair pieces: two left, two lost, mendable.
	damage(t, paths[0], 0, 10)
	damage(t, paths[0], 5_000, 10)
	l := newLayout(readMeta(t, rf))
	damage(t, rf, int(l.repair(0, 0)), 10)
	rep, err := Check(paths, rf, small)
	if err != nil || len(rep.Damaged) != 2 || rep.RepairBad != 1 || !rep.Mendable {
		t.Fatalf("%+v %v", rep, err)
	}
	if n, err := Mend(paths, rf, rep, small); err != nil || n != 2 {
		t.Fatalf("mended %d: %v", n, err)
	}
	same(t, paths, datas)
}

func TestTooMuchDamage(t *testing.T) {
	paths, _ := setup(t, 50_000)
	rf := filepath.Join(filepath.Dir(paths[0]), "repair")
	Create(paths, rf, small)
	for _, piece := range []int{0, 5, 10, 15} { // four of group 0, three repair pieces
		damage(t, paths[0], piece*1000, 1)
	}
	rep, err := Check(paths, rf, small)
	if err != nil || rep.Mendable || len(rep.Unmendable) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	if _, err := Mend(paths, rf, rep, small); err == nil {
		t.Fatal("mended what cannot be")
	}
}

func TestOtherFiles(t *testing.T) {
	paths, _ := setup(t, 5_000)
	rf := filepath.Join(filepath.Dir(paths[0]), "repair")
	Create(paths, rf, small)
	os.WriteFile(paths[0], make([]byte, 5_001), 0o644)
	if _, err := Check(paths, rf, small); err != ErrOtherFiles {
		t.Fatalf("got %v", err)
	}
}

func TestInvert(t *testing.T) {
	a := [][]byte{{cauchy(0, 1, 3), cauchy(0, 4, 3)}, {cauchy(2, 1, 3), cauchy(2, 4, 3)}}
	inv, ok := invert(a)
	if !ok {
		t.Fatal("not invertible")
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			var v byte
			for k := 0; k < 2; k++ {
				v ^= gfMul(a[i][k], inv[k][j])
			}
			if (i == j) != (v == 1) || (i != j && v != 0) {
				t.Fatalf("a·inv[%d][%d] = %d", i, j, v)
			}
		}
	}
}

func readMeta(t *testing.T, rf string) Meta {
	t.Helper()
	b, _ := os.ReadFile(rf)
	l := int(b[8]) | int(b[9])<<8 | int(b[10])<<16 | int(b[11])<<24
	var m Meta
	if err := jsonUnmarshal(b[12:12+l], &m); err != nil {
		t.Fatal(err)
	}
	return m
}
