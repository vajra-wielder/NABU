package collect

import (
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// PrintCSS lays articles out for paper: each one on a new page, pictures,
// tables and infoboxes not split across pages, and what paper cannot use
// left out (reference lists and their numbers, contents boxes, frames of
// pictures not kept) to save paper and ink.
const PrintCSS = `@media print{
body{background:#fff!important;color:#000!important;font-size:11pt}
.chapter{break-before:page}.book-toc{break-after:page}
h1,h2,h3,h4{break-after:avoid}
img,figure,table,.thumb,.infobox,.gallery-item{break-inside:avoid}
ol.references,sup.reference,.toc,.side-toc,.pic-ph,.tagline,#nabu-bar,.side,.panel,
[id="References"],[id="Notes"],[id="Footnotes"],[id="Citations"],[id="Sources"],[id="External_links"],[id="Further_reading"]{display:none!important}
a{color:#000!important;text-decoration:none!important}a.external::after{content:""!important}
@page{margin:16mm 14mm}}`

var (
	articleBodyRe = regexp.MustCompile(`(?s)<article class="mw-body">(.*)</article>`)
	styleRe       = regexp.MustCompile(`(?s)<style>(.*?)</style>`)
)

// BookFile is the printable book written in every collection's folder.
const BookFile = "book.html"

// writeBook writes the collections' saved pages one after another, with
// contents, as one page that prints well: readable and printable in any
// browser, without NABU. Pictures are the saved copies' own (paths
// relative to dir's collection folders).
func writeBook(path, title string, parts []bookPart) error {
	return writeAtomic(path, []byte(bookHTML(title, parts)))
}

func bookHTML(title string, parts []bookPart) string {
	var b strings.Builder
	esc := html.EscapeString
	css := ""
	var chapters []string
	var toc []string
	n := 0
	for _, p := range parts {
		for _, it := range p.c.Items {
			page, err := os.ReadFile(filepath.Join(p.dir, it.File))
			if err != nil {
				continue
			}
			if css == "" {
				if m := styleRe.FindSubmatch(page); m != nil {
					css = string(m[1])
				}
			}
			m := articleBodyRe.FindSubmatch(page)
			if m == nil {
				continue
			}
			n++
			body := string(m[1])
			if p.prefix != "" { // pictures in another folder: point there
				body = strings.ReplaceAll(body, `src="`+urlPath(filesDir(it.File))+`/`, `src="`+p.prefix+urlPath(filesDir(it.File))+`/`)
			}
			id := "ch" + itoa(n)
			toc = append(toc, `<li><a href="#`+id+`" dir="auto">`+esc(it.Title)+`</a></li>`)
			chapters = append(chapters, `<section class="chapter" id="`+id+`"><h1 class="firstHeading" dir="auto">`+esc(it.Title)+
				`</h1><article class="mw-body">`+body+`</article></section>`)
		}
	}
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>` +
		esc(title) + `</title><style>` + css + bookCSS + PrintCSS + `</style></head><body class="wiki"><main class="page book">`)
	b.WriteString(`<p class="tagline"><button type="button" onclick="window.print()">Print or save as PDF</button></p>`)
	b.WriteString(`<h1 class="firstHeading">` + esc(title) + `</h1>`)
	b.WriteString(`<nav class="book-toc"><b>Contents</b><ol>` + strings.Join(toc, "") + `</ol></nav>`)
	b.WriteString(strings.Join(chapters, ""))
	b.WriteString(`<footer><p>Text from Wikipedia by its contributors, under the CC BY-SA 4.0 licence. Collected with NABU.</p></footer></main></body></html>`)
	return b.String()
}

const bookCSS = `main.book{max-width:50rem;margin:0 auto;padding:24px 20px}.book-toc ol{columns:2;column-gap:2em}.book-toc li{margin:.2em 0}
.chapter{border-top:2px solid #b5653a;margin-top:2.5em;padding-top:.5em}`

type bookPart struct {
	c      *Collection
	dir    string // the collection's folder
	prefix string // from the book's folder to the collection's ("" when the same)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

// WriteBookOf writes one printable book of several collections into the
// collections' folder, as name (for example all the Essentials), and
// returns it as served from base (the collections' folder's address).
func (s *Store) WriteBookOf(name, title string, cs []*Collection, base string) ([]byte, error) {
	parts := func(prefix string) ([]bookPart, error) {
		var out []bookPart
		for _, c := range cs {
			dir, err := s.path(c.Slug)
			if err != nil {
				return nil, err
			}
			out = append(out, bookPart{c: c, dir: dir, prefix: prefix + urlPath(c.Slug) + "/"})
		}
		return out, nil
	}
	file, err := parts("")
	if err != nil {
		return nil, err
	}
	if err := writeBook(filepath.Join(s.Dir, name), title, file); err != nil {
		return nil, err
	}
	served, _ := parts(base)
	return []byte(bookHTML(title, served)), nil
}
