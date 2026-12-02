package wikitext

import (
	"strings"

	"github.com/vajra-wielder/nabu/internal/dump"
)

// EachLink calls fn with each [[link]] of text to an article (cat false:
// the article's title) or a category (cat true: the category's name,
// without "Category:"), spelt the way the wiki spells titles. Links to
// files, other namespaces, other wikis and places on the same page are
// left out; so are links that templates make, which only show once the
// templates are expanded. Quick and without allocating for most links:
// it runs on every article while search inside articles is built.
func EachLink(text string, site *dump.Siteinfo, fn func(target string, cat bool)) {
	for {
		i := strings.Index(text, "[[")
		if i < 0 {
			return
		}
		text = text[i+2:]
		e := strings.IndexAny(text, "|]\n[{}<>")
		if e < 0 {
			return
		}
		if text[e] != '|' && !(text[e] == ']' && e+1 < len(text) && text[e+1] == ']') {
			continue
		}
		t := text[:e]
		if len(t) > 255 {
			continue
		}
		colon := false
		if strings.HasPrefix(t, ":") {
			colon, t = true, t[1:]
		}
		cat := false
		if c := strings.IndexByte(t, ':'); c > 0 && site != nil {
			if ns, ok := site.NamespaceKey(t[:c]); ok {
				switch {
				case ns == dump.NSCategory && !colon:
					cat, t = true, t[c+1:]
				case dump.ContentNS(site.DBName, ns):
					// Cookbook:Bread, Thesaurus:water: articles too
				default:
					continue
				}
			} else if _, iw := interwiki[strings.ToLower(t[:c])]; iw || langCodeRe.MatchString(strings.ToLower(t[:c])) {
				continue
			}
		}
		if h := strings.IndexByte(t, '#'); h >= 0 {
			t = t[:h]
		}
		t = quickNormalize(t, site)
		if t != "" {
			fn(t, cat)
		}
	}
}

// quickNormalize is site.Normalize for a title without a namespace,
// without allocating when the title is already as the wiki spells it.
func quickNormalize(t string, site *dump.Siteinfo) string {
	plain := true
	for i := 0; i < len(t); i++ {
		switch c := t[i]; {
		case c == '_', c == '\t', c == '\r', c == ':', c == '&':
			plain = false
		case c == ' ' && (i == 0 || i == len(t)-1 || t[i+1] == ' '):
			plain = false
		}
	}
	if !plain || site == nil {
		if site == nil {
			return strings.TrimSpace(strings.ReplaceAll(t, "_", " "))
		}
		t = strings.ReplaceAll(t, "&amp;", "&")
		t = strings.ReplaceAll(t, "&nbsp;", " ")
		return site.Normalize(t)
	}
	if t == "" || site.Case == "case-sensitive" {
		return t
	}
	return dump.UpperFirst(t)
}
