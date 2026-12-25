package pictures

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Both download slots stay busy from one batch to the next: the next
// batch is looked up while this one downloads, and no slot waits for the
// rest of its batch. Never more than 2 downloads at a time, nor more than
// one lookup.
func TestPipeLeavesNoGaps(t *testing.T) {
	const pics, took = 150, 30 * time.Millisecond
	var mu sync.Mutex
	inFlight, most, finished, apiAtOnce := 0, 0, 0, 0
	var finishedAt []int // downloads finished when each lookup came
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/w/api.php" {
			mu.Lock()
			finishedAt = append(finishedAt, finished)
			apiAtOnce++
			if apiAtOnce > 1 {
				t.Error("two lookups at once")
			}
			mu.Unlock()
			var pages []string
			for _, title := range strings.Split(r.URL.Query().Get("titles"), "|") {
				pages = append(pages, fmt.Sprintf(`{"title":%q,"imageinfo":[{"mime":"image/jpeg","thumburl":"%s/thumb/%s"}]}`,
					title, srv.URL, strings.TrimPrefix(title, "File:")))
			}
			time.Sleep(took)
			w.Write([]byte(`{"query":{"pages":[` + strings.Join(pages, ",") + `]}}`))
			mu.Lock()
			apiAtOnce--
			mu.Unlock()
			return
		}
		mu.Lock()
		inFlight++
		if inFlight > most {
			most = inFlight
		}
		mu.Unlock()
		time.Sleep(took)
		w.Write([]byte("picture " + r.URL.Path))
		mu.Lock()
		inFlight--
		finished++
		mu.Unlock()
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, _ := Open(filepath.Join(dir, "testwiki"))
	defer st.Close()
	var names []string
	for i := 0; i < pics; i++ {
		names = append(names, fmt.Sprintf("P%d.jpg", i))
	}
	j := &Job{}
	start := time.Now()
	if err := fetchAll(context.Background(), names, Stores{Wiki: st}, NewFetcher(srv.Client(), "NABU/test"),
		strings.TrimPrefix(srv.URL, "https://"), nil, nil, j); err != nil {
		t.Fatal(err)
	}
	spent := time.Since(start)
	if j.Fetched != pics || st.Stats().Pictures != pics {
		t.Fatalf("kept %d (store %d) of %d", j.Fetched, st.Stats().Pictures, pics)
	}
	if most > maxDownloads {
		t.Fatalf("%d downloads at once", most)
	}
	// Each batch is looked up before the ones ahead of it are all
	// downloaded: waiting for them would leave a slot idle.
	if len(finishedAt) != 3 {
		t.Fatalf("%d lookups for %d pictures", len(finishedAt), pics)
	}
	for k, done := range finishedAt[1:] {
		if done >= (k+1)*apiBatch {
			t.Fatalf("lookup %d waited for %d downloads (%v): a gap between batches", k+2, done, finishedAt)
		}
	}
	t.Logf("%d pictures in %v (%v each, 2 at a time)", pics, spent.Round(time.Millisecond), took)
}

// A stopped pipe keeps nothing more and says why it stopped.
func TestPipeStops(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(20 * time.Millisecond)
		w.Write([]byte(`{"query":{"pages":[]}}`))
	}))
	defer srv.Close()
	st, _ := Open(filepath.Join(t.TempDir(), "testwiki"))
	defer st.Close()
	ctx, cancel := context.WithCancel(context.Background())
	marks := []int{}
	p := newPipe(ctx, &Job{}, Stores{Wiki: st}, NewFetcher(srv.Client(), "NABU/test"),
		strings.TrimPrefix(srv.URL, "https://"), nil, nil, func(m int) { marks = append(marks, m) })
	p.submit([]string{"A.jpg"}, 1)
	p.submit(nil, 2)
	cancel()
	p.stop()
	if err := p.finish(); err == nil {
		t.Fatal("no error from a stopped pipe")
	}
	for i, m := range marks {
		if m != i+1 {
			t.Fatalf("marks out of order: %v", marks)
		}
	}
}

// One picture whose connection always breaks, while Wikimedia answers
// the rest, does not hold a slot: it is tried a few times and left for
// next time (not marked missing), and the others are kept.
func TestPipeLeavesABrokenPicture(t *testing.T) {
	defer func(d time.Duration) { retrySoon = d }(retrySoon)
	retrySoon = 10 * time.Millisecond
	tries := 0
	var mu sync.Mutex
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/w/api.php" {
			var pages []string
			for _, title := range strings.Split(r.URL.Query().Get("titles"), "|") {
				pages = append(pages, fmt.Sprintf(`{"title":%q,"imageinfo":[{"mime":"image/jpeg","thumburl":"%s/thumb/%s"}]}`,
					title, srv.URL, strings.TrimPrefix(title, "File:")))
			}
			w.Write([]byte(`{"query":{"pages":[` + strings.Join(pages, ",") + `]}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/Broken.jpg") {
			mu.Lock()
			tries++
			mu.Unlock()
			panic(http.ErrAbortHandler) // the connection breaks
		}
		time.Sleep(5 * time.Millisecond)
		w.Write([]byte("picture " + r.URL.Path))
	}))
	defer srv.Close()
	srv.Config.ErrorLog = nil
	st, _ := Open(filepath.Join(t.TempDir(), "testwiki"))
	defer st.Close()
	names := []string{"Broken.jpg"}
	for i := 0; i < 20; i++ {
		names = append(names, fmt.Sprintf("P%d.jpg", i))
	}
	j := &Job{}
	done := make(chan error)
	go func() {
		done <- fetchAll(context.Background(), names, Stores{Wiki: st}, NewFetcher(srv.Client(), "NABU/test"),
			strings.TrimPrefix(srv.URL, "https://"), nil, nil, j)
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a broken picture held the download")
	}
	if j.Fetched != 20 || j.Missing != 0 || tries < giveUp { // the transport may retry a broken connection itself
		t.Fatalf("kept %d, missing %d, broken one tried %d times", j.Fetched, j.Missing, tries)
	}
	if st.Has("Broken.jpg") {
		t.Fatal("the broken picture was marked missing; it should be tried next time")
	}
}
