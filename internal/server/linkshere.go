package server

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/vajra-wielder/nabu/internal/dump"
	"github.com/vajra-wielder/nabu/internal/fulltext"
	"github.com/vajra-wielder/nabu/internal/library"
)

// listPage is how many articles a list shows at a time.
const listPage = 200

// linksReady returns the book's search inside articles when it knows the
// articles' links and categories.
func linksReady(b *library.Book) *fulltext.Index {
	if ix := b.FullText(); ix != nil && ix.HasLinks() {
		return ix
	}
	return nil
}

// serveList shows the articles linking to a title (/enwiki/links/Water)
// or the articles in a category (/enwiki/members/Water_treatment).
func (s *Server) serveList(w http.ResponseWriter, r *http.Request, b *library.Book, path string, members bool) {
	site := b.Site()
	name := site.Normalize(titleFromPath(path))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}
	data := map[string]interface{}{"Book": b, "Site": site, "Name": name, "Members": members}
	catTitle := site.NamespaceName(dump.NSCategory) + ":" + name
	if members {
		data["PageTitle"] = catTitle
		data["Subject"] = linkView{Title: catTitle, URL: articleURL(b, catTitle)}
	} else {
		data["PageTitle"] = "What links here: " + name
		data["Subject"] = linkView{Title: name, URL: articleURL(b, name)}
	}
	ix := linksReady(b)
	if ix == nil {
		data["NotReady"] = true
		s.render(w, r, "list.html", data)
		return
	}
	get := ix.LinksTo
	if members {
		get = ix.Members
	}
	docs, total, err := get(name, offset, listPage)
	if err != nil {
		s.errorPage(w, r, http.StatusInternalServerError, "This list could not be read", err.Error())
		return
	}
	items := docLinks(b, docs)
	page := func(o int) string {
		return "?" + url.Values{"offset": {strconv.Itoa(o)}}.Encode()
	}
	data["Items"], data["Total"], data["From"] = items, total, offset+1
	data["To"] = offset + len(items)
	if offset > 0 {
		p := offset - listPage
		if p < 0 {
			p = 0
		}
		data["Prev"] = page(p)
	}
	if offset+len(items) < total {
		data["Next"] = page(offset + len(items))
	}
	s.render(w, r, "list.html", data)
}

// categoryMembers is the start of a category's list, for its own page.
func categoryMembers(b *library.Book, name string) map[string]interface{} {
	ix := linksReady(b)
	if ix == nil {
		return nil
	}
	docs, total, err := ix.Members(name, 0, listPage)
	if err != nil || total == 0 {
		return nil
	}
	items := docLinks(b, docs)
	return map[string]interface{}{"Items": items, "Total": total, "More": total > len(items),
		"All": membersURL(b, name)}
}

// docLinks are links to the articles of a list.
func docLinks(b *library.Book, docs []fulltext.Doc) []linkView {
	items := make([]linkView, 0, len(docs))
	for _, d := range docs {
		items = append(items, linkView{Title: d.Title, URL: articleURL(b, d.Title)})
	}
	return items
}

// membersURL is the page listing the articles of category name.
func membersURL(b *library.Book, name string) string {
	return "/" + b.ID + "/members/" + wikiPath(name)
}
