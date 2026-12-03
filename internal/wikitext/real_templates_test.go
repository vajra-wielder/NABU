package wikitext

import (
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/testfolder"
)

// TestTemplatesOnReal renders articles spread over the real dumps and
// lists the templates NABU has no handler for, on the most articles
// first: what to implement next (scripts/test-all runs it). Banners and
// notes dropped on purpose, and the kinds handled by their names
// (infoboxes, citations), are left out of the list.
func TestTemplatesOnReal(t *testing.T) {
	dir := os.Getenv("NABU_REAL_DUMPS")
	if dir == "" && testfolder.Asked("TemplatesOnReal") {
		if f := testfolder.ForTests(); f != "" {
			dir = filepath.Join(f, "wikipedia")
		}
	}
	if dir == "" {
		t.Skip("run with -run TemplatesOnReal (uses the NABU-test folder), or set NABU_REAL_DUMPS")
	}
	eds, _ := dump.Scan(dir)
	for _, f := range eds {
		ix, err := dump.OpenIndex(filepath.Join(filepath.Dir(dir), "indexes", f.Key()+".nidx"), f)
		if err != nil {
			t.Skip(err)
		}
		rd, err := dump.NewReader(f, ix)
		if err != nil {
			t.Fatal(err)
		}
		site := rd.Site()
		type stat struct{ pages, uses int }
		stats := map[string]*stat{}
		onPage := map[string]bool{}
		UnknownTemplate = func(name string, block bool, params int) {
			if block || isInfobox(name) || strings.HasPrefix(name, "cite") || strings.HasPrefix(name, "lang-") {
				return // banners and the kinds handled by their names
			}
			s := stats[name]
			if s == nil {
				s = &stat{}
				stats[name] = s
			}
			s.uses++
			if !onPage[name] {
				onPage[name] = true
				s.pages++
			}
		}
		articles := 0
		total := ix.StreamCount()
		for i := 0; i < 400; i++ {
			ps, err := rd.StreamPages(uint32(i * total / 400))
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range ps {
				if p.NS != dump.NSMain || p.Redirect != "" {
					continue
				}
				for k := range onPage {
					delete(onPage, k)
				}
				Render(p.Text, &Context{Title: p.Title, Site: site,
					PageURL:  func(s string) string { return "/w/" + url.PathEscape(s) },
					ImageURL: func(string, int) string { return "" }})
				articles++
			}
		}
		UnknownTemplate = nil
		rd.Close()
		names := make([]string, 0, len(stats))
		for n := range stats {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool { return stats[names[i]].pages > stats[names[j]].pages })
		t.Logf("%s: %d articles; %d templates in sentences that NABU has no handler for; on the most articles:", f.Key(), articles, len(names))
		for i, n := range names {
			if i == 60 {
				break
			}
			t.Logf("  %5d articles %6d uses  %s", stats[n].pages, stats[n].uses, n)
		}
	}
}
