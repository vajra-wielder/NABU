package pictures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/vajra-wielder/nabu/internal/bzip2w"
	"github.com/vajra-wielder/nabu/internal/dump"
)

func testReader(t *testing.T) *dump.Reader {
	t.Helper()
	eds, _ := dump.Scan("../../testdata")
	for _, f := range eds {
		if f.DB != "testwiki" {
			continue
		}
		out := filepath.Join(t.TempDir(), "t.nidx")
		if err := dump.Build(f, out, t.TempDir(), 0, nil); err != nil {
			t.Fatal(err)
		}
		ix, err := dump.OpenIndex(out, f)
		if err != nil {
			t.Fatal(err)
		}
		rd, err := dump.NewReader(f, ix)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { rd.Close() })
		return rd
	}
	t.Fatal("no testwiki")
	return nil
}

// spreadReader is a dump of 40 streams with one picture each, as in a
// pass over long articles where most streams hold one or two.
func spreadReader(t *testing.T) *dump.Reader {
	t.Helper()
	dir := t.TempDir()
	var data, index bytes.Buffer
	data.Write(bzip2w.Compress([]byte(`<mediawiki xml:lang="en"><siteinfo><sitename>Wikipedia</sitename><dbname>testwiki</dbname>` +
		`<base>https://en.wikipedia.org/wiki/Main_Page</base><case>first-letter</case><namespaces>` +
		`<namespace key="0" case="first-letter" /><namespace key="6" case="first-letter">File</namespace></namespaces></siteinfo>` + "\n")))
	for s := 0; s < 40; s++ {
		off := data.Len()
		var xml strings.Builder
		for p := 0; p < 3; p++ {
			id := s*3 + p + 1
			text := "Some article text."
			if p == 0 {
				text = fmt.Sprintf("[[File:Picture %d.jpg|thumb|A picture]] Text.", s)
			}
			if id == 1 {
				text += " See [[Article 7]]." // which has Picture 2
			}
			fmt.Fprintf(&xml, "<page><title>Article %d</title><ns>0</ns><id>%d</id><revision><text>%s</text></revision></page>\n", id, id, text)
			fmt.Fprintf(&index, "%d:%d:Article %d\n", off, id, id)
		}
		data.Write(bzip2w.Compress([]byte(xml.String())))
	}
	data.Write(bzip2w.Compress([]byte("</mediawiki>\n")))
	name := filepath.Join(dir, "testwiki-20261101-pages-articles-multistream")
	os.WriteFile(name+".xml.bz2", data.Bytes(), 0o644)
	os.WriteFile(name+"-index.txt.bz2", bzip2w.Compress(index.Bytes()), 0o644)
	eds, problems := dump.Scan(dir)
	if len(eds) != 1 {
		t.Fatalf("scan: %v %d", problems, len(eds))
	}
	out := filepath.Join(t.TempDir(), "t.nidx")
	if err := dump.Build(eds[0], out, t.TempDir(), 0, nil); err != nil {
		t.Fatal(err)
	}
	ix, err := dump.OpenIndex(out, eds[0])
	if err != nil {
		t.Fatal(err)
	}
	rd, err := dump.NewReader(eds[0], ix)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rd.Close() })
	return rd
}

// A job stops at the space limit, saving its place, before asking
// Wikimedia for anything.
func TestRunStopsAtTheLimit(t *testing.T) {
	rd := testReader(t)
	dir := t.TempDir()
	w, _ := Open(filepath.Join(dir, "testwiki"))
	c, _ := Open(filepath.Join(dir, Commons))
	defer w.Close()
	defer c.Close()
	j := &Job{Mode: All, Dump: rd.Files.Key()}
	err := Run(context.Background(), j, rd, Stores{Wiki: w, Shared: c}, nil, "test.wikipedia.org", nil,
		func() bool { return true }, func(Progress) {})
	if !errors.Is(err, ErrFull) || j.Done {
		t.Fatalf("got %v, done %v", err, j.Done)
	}
	saved, err := LoadJob(w.Dir)
	if err != nil || saved.Done || saved.Pass >= len(Tiers) {
		t.Fatalf("saved job %+v %v", saved, err)
	}
}

// Names from many streams share API requests: every request but the last
// of a pass asks about a full batch. (One request per stream made
// English Wikipedia's pictures take weeks.)
func TestRunBatchesAcrossStreams(t *testing.T) {
	rd := spreadReader(t)
	var mu sync.Mutex
	var sizes []int
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/w/api.php" {
			t.Errorf("downloaded %s", r.URL.Path)
			return
		}
		mu.Lock()
		sizes = append(sizes, len(strings.Split(r.URL.Query().Get("titles"), "|")))
		mu.Unlock()
		w.Write([]byte(`{"query":{"pages":[]}}`)) // every picture missing
	}))
	defer srv.Close()
	f := NewFetcher(srv.Client(), "NABU/test")
	dir := t.TempDir()
	w, _ := Open(filepath.Join(dir, "testwiki"))
	c, _ := Open(filepath.Join(dir, Commons))
	defer w.Close()
	defer c.Close()
	j := &Job{Mode: All, Dump: rd.Files.Key()}
	host := strings.TrimPrefix(srv.URL, "https://")
	if err := Run(context.Background(), j, rd, Stores{Wiki: w, Shared: c}, f, host, nil, nil, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if !j.Done || j.Missing != 40 {
		t.Fatalf("job %+v", j)
	}
	small := 0
	for _, n := range sizes {
		if n < apiBatch {
			small++
		}
	}
	if small > len(Tiers) {
		t.Fatalf("%d requests for %d pictures, %d of them not full: %v", len(sizes), j.Missing, small, sizes)
	}
	t.Logf("%d pictures, %d streams, %d requests %v", j.Missing, j.Streams, len(sizes), sizes)
}

// A job stopped midway (the computer asleep, NABU closed, the drive
// pulled) and started again later downloads no kept picture again: it
// goes on from where it saved its place, and a picture already kept is
// not asked for even if the place saved is earlier. Only a picture being
// downloaded at the moment it stopped (not kept yet) is asked for again.
func TestRunResumesWithoutRefetching(t *testing.T) {
	rd := spreadReader(t)
	var mu sync.Mutex
	got := map[string]int{}
	ctx, stop := context.WithCancel(context.Background())
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/w/api.php":
			var pages []string
			for _, title := range strings.Split(r.URL.Query().Get("titles"), "|") {
				name := strings.TrimPrefix(strings.ReplaceAll(title, "_", " "), "File:")
				pages = append(pages, fmt.Sprintf(`{"title":"File:%s","imageinfo":[{"mime":"image/jpeg","thumburl":"%s/thumb/%s"}]}`,
					name, srv.URL, strings.ReplaceAll(name, " ", "_")))
			}
			fmt.Fprintf(w, `{"query":{"pages":[%s]}}`, strings.Join(pages, ","))
		case strings.HasPrefix(r.URL.Path, "/thumb/"):
			mu.Lock()
			got[r.URL.Path]++
			n := 0
			for _, c := range got {
				n += c
			}
			mu.Unlock()
			if n == 15 {
				stop() // the computer goes to sleep
			}
			w.Write([]byte("JPEG:" + r.URL.Path))
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "https://")
	dir := t.TempDir()
	open := func() Stores {
		w, _ := Open(filepath.Join(dir, "testwiki"))
		c, _ := Open(filepath.Join(dir, Commons))
		return Stores{Wiki: w, Shared: c}
	}
	st := open()
	j := &Job{Mode: All, Dump: rd.Files.Key()}
	err := Run(ctx, j, rd, st, NewFetcher(srv.Client(), "NABU/test"), host, nil, nil, func(Progress) {})
	if err == nil {
		t.Fatal("not stopped")
	}
	kept := map[string]bool{}
	for i := 0; i < 40; i++ {
		if name := fmt.Sprintf("Picture %d.jpg", i); st.Has(name) {
			kept["/thumb/"+strings.ReplaceAll(name, " ", "_")] = true
		}
	}
	if len(kept) < 10 {
		t.Fatalf("only %d kept before stopping", len(kept))
	}
	st.Wiki.Close()
	st.Shared.Close()
	mu.Lock()
	before := map[string]int{}
	for p, n := range got {
		before[p] = n
	}
	mu.Unlock()

	// Later: NABU starts again with what was saved.
	st = open()
	defer st.Wiki.Close()
	defer st.Shared.Close()
	saved, err := LoadJob(st.Wiki.Dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), saved, rd, st, NewFetcher(srv.Client(), "NABU/test"), host, nil, nil, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 40 {
		t.Fatalf("%d of 40 pictures downloaded", len(got))
	}
	again := 0
	for p, n := range got {
		if n > before[p] && kept[p] {
			t.Errorf("%s was kept, and downloaded again", p)
		}
		if n > 1 {
			again++
		}
	}
	if again > 4 { // at most the pictures in flight when it stopped
		t.Errorf("%d pictures downloaded twice", again)
	}
	for i := 0; i < 40; i++ {
		if !st.Has(fmt.Sprintf("Picture %d.jpg", i)) {
			t.Errorf("picture %d not kept", i)
		}
	}
}

// The Essentials' pictures come first, then those of the articles they
// link to, then the rest, none asked for twice.
func TestRunFirst(t *testing.T) {
	rd := spreadReader(t)
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Query().Get("titles"))
		mu.Unlock()
		w.Write([]byte(`{"query":{"pages":[]}}`))
	}))
	defer srv.Close()
	f := NewFetcher(srv.Client(), "NABU/test")
	dir := t.TempDir()
	w, _ := Open(filepath.Join(dir, "testwiki"))
	c, _ := Open(filepath.Join(dir, Commons))
	defer w.Close()
	defer c.Close()
	j := &Job{Mode: All, Dump: rd.Files.Key(), First: []string{"Article 1"}}
	host := strings.TrimPrefix(srv.URL, "https://")
	if err := Run(context.Background(), j, rd, Stores{Wiki: w, Shared: c}, f, host, nil, nil, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if !j.Done || !j.FirstDone || j.Missing != 40 {
		t.Fatalf("job %+v", j)
	}
	if len(asked) < 3 || !strings.Contains(asked[0], "Picture_0.jpg") || strings.Contains(asked[0], "|") ||
		!strings.Contains(asked[1], "Picture_2.jpg") || strings.Contains(asked[1], "|") {
		t.Fatalf("asked %q", asked)
	}
	for _, a := range asked[2:] {
		if strings.Contains(a, "Picture_0.jpg") || strings.Contains(a, "Picture_2.jpg") {
			t.Fatalf("asked again: %q", asked)
		}
	}
}
