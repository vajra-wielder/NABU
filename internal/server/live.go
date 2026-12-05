package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/library"
	"github.com/vajra-wielder/nabu/internal/update"
)

// Small updates: the articles of a collection (the Essentials are
// collections) fetched one by one from the wiki on the web, a few
// hundred kilobytes, instead of a new dump of the whole Wikipedia. The
// rest of the library keeps its dump. (Wikimedia's daily change dumps
// were measured for this: English's are 0.9 to 1.4 GB a day, every edit
// of every page, talk pages too, and kept for six weeks: a month of them
// is bigger than the whole dump.)

// liveBatch is how many articles one request to the wiki asks for.
const liveBatch = 20

// liveAPI is the address of a wiki's API (tests point it elsewhere).
var liveAPI = func(host string) string { return "https://" + host + "/w/api.php" }

// fetchLive reads the newest text of titles from the wiki on the web,
// following redirects; titles it does not have are left out.
func (s *Server) fetchLive(ctx context.Context, b *library.Book, titles []string) (map[string]*dump.Page, error) {
	out := map[string]*dump.Page{}
	client := http.DefaultClient
	if s.Checker != nil && s.Checker.Client != nil {
		client = s.Checker.Client
	}
	for i := 0; i < len(titles); i += liveBatch {
		end := i + liveBatch
		if end > len(titles) {
			end = len(titles)
		}
		q := url.Values{"action": {"query"}, "format": {"json"}, "formatversion": {"2"}, "prop": {"revisions"},
			"rvprop": {"content|timestamp"}, "rvslots": {"main"}, "redirects": {"1"}, "maxlag": {"5"},
			"titles": {strings.Join(titles[i:end], "|")}}
		var body []byte
		for try := 0; ; try++ {
			req, err := http.NewRequestWithContext(ctx, "GET", liveAPI(b.Site().Host())+"?"+q.Encode(), nil)
			if err != nil {
				return nil, err
			}
			req.Header.Set("User-Agent", update.UserAgent)
			req.Header.Set("Api-User-Agent", update.UserAgent)
			resp, err := client.Do(req)
			if err != nil {
				return nil, err
			}
			body, err = io.ReadAll(io.LimitReader(resp.Body, 64<<20))
			resp.Body.Close()
			if err != nil {
				return nil, err
			}
			if resp.StatusCode == 200 {
				break
			}
			// Busy, or too many requests: wait as long as asked, a few times.
			if (resp.StatusCode == 429 || resp.StatusCode == 503) && try < 3 {
				wait := time.Duration(5*(try+1)) * time.Second
				if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 && secs <= 60 {
					wait = time.Duration(secs) * time.Second
				}
				select {
				case <-ctx.Done():
					return nil, ctx.Err()
				case <-time.After(wait):
				}
				continue
			}
			return nil, fmt.Errorf("%s answered %s", b.Site().Host(), resp.Status)
		}
		var r struct {
			Query struct {
				Normalized []struct{ From, To string } `json:"normalized"`
				Redirects  []struct{ From, To string } `json:"redirects"`
				Pages      []struct {
					Title     string `json:"title"`
					NS        int    `json:"ns"`
					Missing   bool   `json:"missing"`
					Revisions []struct {
						Timestamp string `json:"timestamp"`
						Slots     struct {
							Main struct {
								Content string `json:"content"`
							} `json:"main"`
						} `json:"slots"`
					} `json:"revisions"`
				} `json:"pages"`
			} `json:"query"`
			Error *struct{ Code, Info string } `json:"error"`
		}
		if err := json.Unmarshal(body, &r); err != nil {
			return nil, fmt.Errorf("%s: an answer NABU could not read", b.Site().Host())
		}
		if r.Error != nil {
			return nil, fmt.Errorf("%s: %s", b.Site().Host(), r.Error.Info)
		}
		pages := map[string]*dump.Page{}
		for _, p := range r.Query.Pages {
			if p.Missing || len(p.Revisions) == 0 {
				continue
			}
			pages[p.Title] = &dump.Page{Title: p.Title, NS: p.NS, Text: p.Revisions[0].Slots.Main.Content, Timestamp: p.Revisions[0].Timestamp}
		}
		for _, t := range titles[i:end] {
			final := t
			for _, n := range r.Query.Normalized {
				if n.From == final {
					final = n.To
				}
			}
			for _, rd := range r.Query.Redirects {
				if rd.From == final {
					final = rd.To
				}
			}
			if p, ok := pages[final]; ok {
				out[t] = p
			}
		}
		if end < len(titles) {
			select { // a pause between requests, as Wikimedia asks of programs
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(300 * time.Millisecond):
			}
		}
	}
	return out, nil
}

// refreshFromWeb saves every article of a collection again from the wiki
// on the web: how many were, and how many could not be.
func (s *Server) refreshFromWeb(slug string) (int, int, error) {
	if s.Offline {
		return 0, 0, errors.New("NABU was started in offline mode")
	}
	c, err := s.collections.Get(slug)
	if err != nil {
		return 0, 0, err
	}
	byBook := map[string][]string{}
	var order []string
	for _, it := range c.Items {
		if _, ok := byBook[it.Book]; !ok {
			order = append(order, it.Book)
		}
		byBook[it.Book] = append(byBook[it.Book], it.Title)
	}
	done, failed := 0, 0
	var firstErr error
	for _, id := range order {
		b := s.Lib.Get(id)
		if b == nil || b.Reader() == nil {
			failed += len(byBook[id])
			continue
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		pages, err := s.fetchLive(ctx, b, byBook[id])
		cancel()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			failed += len(byBook[id])
			continue
		}
		for _, t := range byBook[id] {
			p, ok := pages[t]
			if !ok {
				failed++
				continue
			}
			if err := s.saveLive(slug, c.Name, b, t, p); err != nil {
				failed++
				continue
			}
			done++
		}
	}
	if done == 0 && firstErr != nil {
		return 0, failed, fmt.Errorf("nothing could be fetched: %v", firstErr)
	}
	return done, failed, nil
}

// saveLive saves page p, fetched from the web, into collection slug
// (named name), under the title it was collected as.
func (s *Server) saveLive(slug, name string, b *library.Book, title string, p *dump.Page) error {
	html, it, files, err := s.savedCopy(b, p, name, true)
	if err != nil {
		return err
	}
	it.Title = title
	_, err = s.collections.Add(slug, it, html, []byte(p.Text), files)
	return err
}
