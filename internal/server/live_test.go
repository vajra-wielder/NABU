package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestCollectionFromTheWeb(t *testing.T) {
	var asked []string
	busy := true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if busy { // too many requests: asked again after a second
			busy = false
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
			return
		}
		asked = append(asked, r.URL.Query().Get("titles"))
		if r.Header.Get("User-Agent") == "" {
			t.Error("no User-Agent")
		}
		w.Write([]byte(`{"query":{"redirects":[{"from":"Babylon","to":"Babylon (city)"}],"pages":[
{"title":"Babylon (city)","ns":0,"revisions":[{"timestamp":"2026-12-01T10:00:00Z","slots":{"main":{"content":"'''Babylon''' is NEWER TEXT."}}}]},
{"title":"Nabu","ns":0,"missing":true}]}}`))
	}))
	defer api.Close()
	old := liveAPI
	liveAPI = func(string) string { return api.URL }
	defer func() { liveAPI = old }()

	s := newTestServer(t)
	s.Offline = false
	c, err := s.collections.Create("Ancient Iraq")
	if err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Babylon", "Nabu"} {
		if _, err := s.collectInto(c.Slug, "testwiki", title); err != nil {
			t.Fatal(err)
		}
	}
	code, body := postAction(s, "collection-refresh-web", `{"slug":"`+c.Slug+`"}`)
	if code != 200 || !strings.Contains(body, `"refreshed":1`) || !strings.Contains(body, `"skipped":1`) {
		t.Fatalf("refresh: %d %s", code, body)
	}
	if len(asked) != 1 || asked[0] != "Babylon|Nabu" {
		t.Fatalf("asked %q", asked)
	}
	c, _ = s.collections.Get(c.Slug)
	for _, it := range c.Items {
		p, _ := s.collections.File(c.Slug, it.File)
		b, _ := os.ReadFile(p)
		switch it.Title {
		case "Babylon":
			if !it.Live || !strings.Contains(string(b), "NEWER TEXT") || !strings.Contains(string(b), "testwiki on the web") {
				t.Errorf("Babylon not from the web: %+v %s\n%s", it, p, b)
			}
		case "Nabu":
			if it.Live || !strings.Contains(string(b), "dump of") {
				t.Errorf("Nabu should keep its copy: %+v", it)
			}
		}
	}
	// Offline, it is not offered or done.
	s.Offline = true
	if code, _ := postAction(s, "collection-refresh-web", `{"slug":"`+c.Slug+`"}`); code == 200 {
		t.Error("fetched from the web while offline")
	}
}

func postAction(s *Server, action, body string) (int, string) {
	req := httptest.NewRequest("POST", "/nabu/api/"+action, strings.NewReader(body))
	req.Host, req.RemoteAddr = "localhost:8080", "127.0.0.1:1"
	req.Header.Set("X-Nabu", "1")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}
