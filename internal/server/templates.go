package server

import (
	"sync"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/library"
)

// templatePages gives the renderer the template pages a dump keeps (its
// navigation boxes), remembered: an article names several, and most
// names it uses are banners no dump keeps.
type templatePages struct {
	mu    sync.Mutex
	pages map[string]tplPage
}

type tplPage struct {
	text string
	ok   bool
}

func (s *Server) templateFunc(b *library.Book) func(string) (string, bool) {
	rd := b.Reader()
	if rd == nil {
		return nil
	}
	site := rd.Site()
	return func(name string) (string, bool) {
		title := site.Normalize(site.NamespaceName(dump.NSTemplate) + ":" + name)
		key := b.ID + "\x00" + title
		tp := &s.tpl
		tp.mu.Lock()
		if p, ok := tp.pages[key]; ok {
			tp.mu.Unlock()
			return p.text, p.ok
		}
		tp.mu.Unlock()
		p := tplPage{}
		for hop := 0; hop < 2; hop++ {
			e, exact, err := rd.Index.Find(title)
			if err != nil || !exact {
				break
			}
			pg, err := rd.Load(e)
			if err != nil {
				break
			}
			if pg.Redirect != "" {
				title = pg.Redirect
				continue
			}
			if pg.NS == dump.NSTemplate {
				p = tplPage{pg.Text, true}
			}
			break
		}
		tp.mu.Lock()
		if tp.pages == nil || len(tp.pages) > 20000 {
			tp.pages = map[string]tplPage{}
		}
		tp.pages[key] = p
		tp.mu.Unlock()
		return p.text, p.ok
	}
}
