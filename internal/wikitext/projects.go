package wikitext

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/vajra-wielder/nabu/internal/dump"
)

// Templates of Wikimedia's other projects, which Wikipedia's renderer
// does not know: Wiktionary builds nearly every line of an entry with
// them ({{l|en|water}}, {{lb|en|countable}}, {{t+|fr|eau|f}}), and
// Wikivoyage keeps its listings (places to see, eat, sleep) in them.
// They apply only on their project, as their short names ({{l}}, {{m}},
// {{t}}, {{see}}) mean other things elsewhere. Wiktionary's are the
// English Wiktionary's; other languages' Wiktionaries have their own.
var projectHandlers = map[string]map[string]handler{
	"wiktionary": {},
	"wikivoyage": {},
}

func preg(project string, h handler, names ...string) {
	for _, n := range names {
		projectHandlers[project][n] = h
	}
}

// projectHandler is the handler of a template of the wiki being rendered.
func (r *renderer) projectHandler(name string) (handler, bool) {
	if r.ctx == nil || r.ctx.Site == nil {
		return nil, false
	}
	p := dump.Project(r.ctx.Site.DBName)
	hs := projectHandlers[p]
	if hs == nil {
		return nil, false
	}
	if h, ok := hs[name]; ok {
		if p == "wiktionary" {
			return wtWithCode(name, h), true
		}
		return h, true
	}
	if p == "wiktionary" {
		switch {
		case wtHeadRe.MatchString(name):
			return wtHead, true
		case strings.HasSuffix(name, " of") && !strings.Contains(name, "|"):
			return wtWithCode(name, wtFormOf), true
		case strings.HasPrefix(name, "rq:"):
			return wtQuote, true // a quotation from a much-quoted work
		case strings.HasPrefix(name, "r:") || strings.HasPrefix(name, "rf"):
			return drop, true
		}
		// The Simple English Wiktionary writes its labels as templates of
		// their own: {{countable}}, {{chemistry}}, {{informal}}.
		if _, known := handlers[name]; !known && !strings.Contains(name, ":") {
			return func(r *renderer, c *call) string {
				if c.block || len(c.pos) > 0 || len(c.named) > 0 {
					return r.fallback(c)
				}
				return wtLabel(r, c)
			}, true
		}
	}
	return nil, false
}

// wtNoCode: Wiktionary templates whose first argument is not a language.
var wtNoCode = map[string]bool{"q": true, "qual": true, "qualifier": true, "i": true, "qf": true, "qualifier-lite": true,
	"gloss": true, "gl": true, "sense": true, "s": true, "n-g": true, "ng": true, "non-gloss": true,
	"non-gloss definition": true, "taxfmt": true, "taxlink": true, "vern": true, "pedlink": true, "ipachar": true,
	"ipafont": true, "enpr": true, "...": true, "nb...": true, "…": true, "trans-top": true, "checktrans-top": true,
	"trans-top-also": true, "checktrans": true, "trans-see": true, "trans-top-see": true, "ja-r": true, "ja-ruby": true,
	"ruby": true, "zh-x": true, "ja-x": true, "ko-x": true, "zh-m": true, "t-needed": true, "context": true, "cx": true,
	"uk": true, "us": true, "ca": true, "au": true, "nz": true, "ie": true, "subst:pagename": true, "pagename": true}

// wtWithCode makes sure a template's first argument is a language code,
// as on the English Wiktionary ({{syn|en|big}}): the Simple English one
// leaves it out ({{syn|big}}), and English is meant.
func wtWithCode(name string, h handler) handler {
	if wtNoCode[name] {
		return h
	}
	return func(r *renderer, c *call) string {
		if _, ok := wtLangs[c.arg(0)]; !ok && !strings.HasSuffix(c.arg(0), "-pro") {
			c.pos = append([]string{"en"}, c.pos...)
		}
		return h(r, c)
	}
}

// wtLabel shows labels: {{countable}} → (countable), {{context|US}} → (US).
func wtLabel(r *renderer, c *call) string {
	var ls []string
	for _, a := range c.pos {
		if a = strings.TrimSpace(a); a != "" && a != "en" {
			ls = append(ls, a)
		}
	}
	if len(ls) == 0 {
		ls = []string{strings.TrimSpace(strings.ReplaceAll(c.raw, "_", " "))}
	}
	return "(''" + strings.Join(ls, ", ") + "'')"
}

// wtHeadRe: headword templates, {{en-noun}}, {{fr-verb}}, {{de-adj}}...
var wtHeadRe = regexp.MustCompile(`^[a-z]{2,3}(-[a-z]{2,4})?-(noun|proper noun|propn|verb|adj|adjective|adv|adverb|pron|pronoun|prep|preposition|conj|intj|interj|num|numeral|det|particle|phrase|prop|pos|suffix|prefix|letter|abbr|contraction|cont|con|art|postp|onomatopoeia|symbol|root|pos n|pos v|pos a)$`)

// wtArgs are the positional arguments after the language code.
func wtArgs(c *call, from int) []string {
	var out []string
	for i := from; i < len(c.pos); i++ {
		if a := strings.TrimSpace(c.pos[i]); a != "" && !strings.HasPrefix(a, "<") {
			out = append(out, a)
		}
	}
	return out
}

// wtLink links term in language code to its entry, as Wiktionary does:
// [[water#English|water]].
func wtLink(code, term, alt string) string {
	term = strings.TrimSpace(term)
	if term == "" || term == "-" {
		return alt
	}
	if alt == "" {
		alt = term
	}
	if strings.Contains(term, "[[") {
		return term // already linked
	}
	target := strings.TrimPrefix(term, "*") // reconstructed: Reconstruction:...
	if target != term {
		return alt
	}
	if name, ok := wtLangs[code]; ok {
		return "[[" + target + "#" + name + "|" + alt + "]]"
	}
	return "[[" + target + "|" + alt + "]]"
}

// wtGloss is a term's meaning and transliteration: (“water”).
func wtGloss(c *call, glossAt int) string {
	var parts []string
	if tr := c.get("tr"); tr != "" {
		parts = append(parts, "''"+tr+"''")
	}
	g := c.get("t", "gloss")
	if g == "" && glossAt >= 0 {
		g = c.arg(glossAt)
	}
	if g != "" {
		parts = append(parts, "“"+g+"”")
	}
	if len(parts) == 0 {
		return ""
	}
	return " (" + strings.Join(parts, ", ") + ")"
}

func wtLangName(code string) string {
	if n, ok := wtLangs[code]; ok {
		return n
	}
	return code
}

// wtHead shows the headword line: the page's title in bold.
func wtHead(r *renderer, c *call) string {
	h := c.get("head")
	if h == "" {
		h = r.ctx.Title
	}
	return "'''" + h + "'''"
}

// wtFormOf: {{plural of|en|cat}} → plural of cat.
func wtFormOf(r *renderer, c *call) string {
	what := c.name
	if c.name == "inflection of" || c.name == "infl of" {
		what = "inflection of"
	}
	return "''" + what + "'' '''" + wtLink(c.arg(0), c.arg(1), c.arg(2)) + "'''" + wtGloss(c, 3)
}

// wtList joins terms, linked: {{syn|en|big|large}} → big, large.
func wtList(c *call, from int) string {
	var out []string
	for _, a := range wtArgs(c, from) {
		if a == ";" {
			continue
		}
		out = append(out, wtLink(c.arg(0), strings.TrimPrefix(a, "w:"), ""))
	}
	return strings.Join(out, ", ")
}

func wtEtym(word string) handler {
	return func(r *renderer, c *call) string {
		// {{inh|en|enm|water}}: language code, source language, term
		s := wtLangName(c.arg(1))
		if t := c.arg(2); t != "" && t != "-" {
			s += " " + "''" + wtLink(c.arg(1), t, c.arg(3)) + "''" + wtGloss(c, 4)
		}
		if word != "" && c.get("notext") == "" {
			s = word + " " + s
		}
		return s
	}
}

func init() {
	wt := func(h handler, names ...string) { preg("wiktionary", h, names...) }
	// Links and mentions of words.
	wt(func(r *renderer, c *call) string { return wtLink(c.arg(0), c.arg(1), c.arg(2)) + wtGloss(c, 3) },
		"l", "ll", "link", "l-self", "l-lite", "zh-l", "ja-l", "ko-l", "vi-l", "och-l", "ltc-l")
	wt(func(r *renderer, c *call) string {
		return "''" + wtLink(c.arg(0), c.arg(1), c.arg(2)) + "''" + wtGloss(c, 3)
	}, "m", "mention", "m-self", "m-lite", "langname-mention")
	// Translations: {{t+|fr|eau|f}} → eau f.
	wt(func(r *renderer, c *call) string {
		s := wtLink(c.arg(0), c.arg(1), c.get("alt"))
		for _, g := range wtArgs(c, 2) {
			s += " ''" + g + "''"
		}
		return s + wtGloss(c, -1)
	}, "t", "t+", "tt", "tt+", "t-check", "t+check", "t-simple")
	wt(text("(please add)"), "t-needed")
	wt(func(r *renderer, c *call) string {
		g := c.arg(0)
		if g == "" {
			g = "Translations"
		}
		return r.blockPH(`<p class="wt-trans"><b>` + escapeText(g) + `</b></p>`)
	}, "trans-top", "checktrans-top", "trans-top-also", "checktrans")
	wt(func(r *renderer, c *call) string {
		return "See the translations at " + wtLink("en", c.arg(0), "") + "."
	}, "trans-see", "trans-top-see")
	wt(drop, "trans-mid", "trans-bottom", "top2", "top3", "top4", "mid2", "mid3", "mid4", "bottom", "der-top", "der-bottom",
		"rel-top", "rel-bottom", "col-top", "col-bottom", "der-mid", "rel-mid")
	// Labels, qualifiers and glosses.
	wt(func(r *renderer, c *call) string {
		ls := wtArgs(c, 1)
		for i, l := range ls {
			if l == "_" {
				ls[i] = ""
			}
		}
		return "(''" + strings.ReplaceAll(strings.Join(ls, ", "), ", , ", " ") + "'')"
	}, "lb", "lbl", "label", "tlb", "term-label")
	wt(func(r *renderer, c *call) string { return "(''" + strings.Join(wtArgs(c, 0), ", ") + "'')" },
		"q", "qual", "qualifier", "i", "qf", "qualifier-lite", "gloss", "gl")
	wt(func(r *renderer, c *call) string { return "(''" + strings.Join(wtArgs(c, 0), ", ") + "''):" }, "sense", "s")
	wt(func(r *renderer, c *call) string { return "''" + c.arg(0) + "''" }, "n-g", "ng", "non-gloss", "non-gloss definition", "taxfmt", "taxlink", "vern", "pedlink")
	wt(func(r *renderer, c *call) string { return c.arg(1) }, "lang")
	wt(text("[…]"), "...", "nb...", "…")
	// Pronunciation.
	wt(func(r *renderer, c *call) string { return "IPA: " + strings.Join(wtArgs(c, 1), ", ") }, "ipa")
	wt(func(r *renderer, c *call) string { return strings.Join(wtArgs(c, 0), ", ") }, "ipachar", "ipafont")
	wt(func(r *renderer, c *call) string { return "enPR: " + strings.Join(wtArgs(c, 0), ", ") }, "enpr")
	wt(func(r *renderer, c *call) string { return "Rhymes: -" + strings.Join(wtArgs(c, 1), ", -") }, "rhymes", "rhyme")
	wt(func(r *renderer, c *call) string { return "Hyphenation: " + strings.Join(wtArgs(c, 1), "‧") }, "hyphenation", "hyph")
	wt(func(r *renderer, c *call) string { return "Homophones: " + wtList(c, 1) }, "homophones", "homophone", "hmp")
	wt(drop, "audio", "audio-ipa", "a", "accent", "rfp", "rfap", "audio-pron", "pron-audio")
	// Etymology.
	wt(wtEtym(""), "inh", "der", "bor", "uder", "ubor", "lbor", "slbor", "obor", "lder", "inh-lite", "der-lite", "bor-lite")
	wt(wtEtym("Inherited from"), "inh+")
	wt(wtEtym("Borrowed from"), "bor+")
	wt(wtEtym("Derived from"), "der+")
	wt(wtEtym("Learned borrowing from"), "lbor+", "learned borrowing")
	wt(wtEtym("Calque of"), "calque", "cal", "cal+")
	wt(wtEtym("Semantic loan from"), "semantic loan", "sl")
	wt(func(r *renderer, c *call) string {
		return wtLangName(c.arg(0)) + " ''" + wtLink(c.arg(0), c.arg(1), c.arg(2)) + "''" + wtGloss(c, 3)
	}, "cog", "cognate", "noncog", "ncog", "nc")
	wt(func(r *renderer, c *call) string {
		return wtLangName(c.arg(0)) + ": " + wtLink(c.arg(0), c.arg(1), c.get("alt")) + wtGloss(c, -1)
	}, "desc", "descendant", "desctree")
	wt(func(r *renderer, c *call) string {
		var ps []string
		for _, a := range wtArgs(c, 1) {
			ps = append(ps, wtLink(c.arg(0), a, ""))
		}
		return strings.Join(ps, " + ")
	}, "af", "affix", "compound", "com", "prefix", "pre", "suffix", "suf", "confix", "con", "blend", "univerbation")
	wt(func(r *renderer, c *call) string { return "Doublet of " + wtList(c, 1) }, "doublet", "dbt")
	wt(func(r *renderer, c *call) string { return "Clipping of " + wtList(c, 1) }, "clipping", "clip")
	wt(func(r *renderer, c *call) string { return "Back-formation from " + wtList(c, 1) }, "back-formation", "bf")
	wt(func(r *renderer, c *call) string { return "Onomatopoeic" }, "onomatopoeic", "onom")
	wt(drop, "etymon", "ety", "root", "etydate", "defdate", "senseid", "sid", "cln", "c", "top", "topics", "catlangname",
		"rfdef", "rfe", "rfquote", "rfex", "rfv", "rfd", "rfc", "attention", "checksense", "character info", "charlist",
		"han ref", "han char", "han etym", "zh-forms", "zh-pron", "ja-kanjitab", "ja-readings", "ja-kanji", "ja-pron",
		"ko-hanja", "vi-readings", "zh-see", "zh-ref", "ja-see", "anagrams", "wikipedia", "wp", "wikispecies", "commons",
		"pedia", "elements", "number box", "was wotd", "also", "redirect", "multiple images", "img", "picdic", "picdiclabel",
		"ja-pos", "ja-r/args", "zh-co", "dial syn", "slim-wikipedia", "projectlink", "wikiquote", "wikisource", "rfi")
	wt(func(r *renderer, c *call) string { return c.arg(0) + wtFirst(c, 1, " (", ")") }, "ja-r", "ja-ruby", "ruby")
	wt(func(r *renderer, c *call) string { return c.arg(0) }, "zh-x", "ja-x", "ko-x", "zh-m")
	// Relations and word lists.
	wt(func(r *renderer, c *call) string { return "Synonyms: " + wtList(c, 1) }, "syn", "synonyms", "syn-lite")
	wt(func(r *renderer, c *call) string { return "Antonyms: " + wtList(c, 1) }, "ant", "antonyms")
	wt(func(r *renderer, c *call) string { return "Hypernyms: " + wtList(c, 1) }, "hyper", "hypernyms")
	wt(func(r *renderer, c *call) string { return "Hyponyms: " + wtList(c, 1) }, "hypo", "hyponyms")
	wt(func(r *renderer, c *call) string { return "Coordinate terms: " + wtList(c, 1) }, "coord", "cot")
	wt(func(r *renderer, c *call) string { return wtList(c, 1) }, "alt", "alter", "alternative forms")
	wt(func(r *renderer, c *call) string {
		// A list of words, as wikitext: the passes that follow link them.
		var b strings.Builder
		for _, a := range wtArgs(c, 1) {
			b.WriteString("\n* " + wtLink(c.arg(0), a, ""))
		}
		if b.Len() == 0 {
			return ""
		}
		return b.String() + "\n"
	}, "col", "col1", "col2", "col3", "col4", "col5", "col-auto", "col-u", "der2", "der3", "der4", "der5", "rel2", "rel3",
		"rel4", "rel5", "der3-u", "der4-u", "der2-u", "rel3-u", "hyp2", "hyp3", "desc-top")
	// Examples and quotations.
	wt(func(r *renderer, c *call) string {
		s := "''" + c.arg(1) + "''"
		if t := c.get("t", "translation"); t != "" || c.arg(2) != "" {
			if t == "" {
				t = c.arg(2)
			}
			s += " ― " + t
		}
		return s
	}, "ux", "uxi", "usex", "eg", "ja-usex", "zh-usex", "ko-usex", "quote")
	wt(wtQuote, "quote-book", "quote-journal", "quote-web", "quote-text", "quote-song", "quote-av", "quote-newsgroup",
		"quote-hansard", "quote-video game", "quote-wikipedia", "quote-us-patent", "quote-mailing list", "quote-lite")
	// Definitions of names and places.
	wt(func(r *renderer, c *call) string {
		kind := strings.Join(wtArgs(c, 1), ", ")
		if i := strings.IndexByte(kind, ','); i > 0 {
			kind = kind[:i]
		}
		if kind == "" {
			kind = "place"
		}
		s := "A " + strings.Split(kind, "/")[0]
		var in []string
		for _, a := range wtArgs(c, 2) {
			if j := strings.LastIndexByte(a, '/'); j >= 0 {
				a = a[j+1:]
			}
			in = append(in, a)
		}
		if len(in) > 0 {
			s += " in " + strings.Join(in, ", ")
		}
		if t := c.get("t", "t1"); t != "" {
			s += ": " + t
		}
		return s
	}, "place")
	wt(func(r *renderer, c *call) string { return "A surname" + wtFirst(c, -1, ", from ", "") + "." }, "surname")
	wt(func(r *renderer, c *call) string { return "A given name." }, "given name")
	wt(func(r *renderer, c *call) string { return "'''" + r.ctx.Title + "'''" }, "head", "head-lite")
	// The Simple English Wiktionary's own.
	wt(wtHead, "noun", "noun2", "noun3", "noun4", "cu noun", "verb", "verb2", "verb3", "ti verb", "t verb", "i verb",
		"adj", "adjective", "adverb", "adv", "proper noun", "preposition", "pronoun", "conjunction", "interjection",
		"determiner", "abbreviation", "expression", "phrase", "contraction")
	wt(wtLabel, "uk", "us", "ca", "au", "nz", "ie", "context", "cx", "a", "accent")
	wt(func(r *renderer, c *call) string { return r.ctx.Title }, "subst:pagename", "pagename")
	wt(func(r *renderer, c *call) string {
		return wtLink(c.arg(0), c.arg(1), "") + " + " + wtLink(c.arg(0), "-"+strings.TrimPrefix(c.arg(2), "-"), "")
	}, "ety-suffix")
	wt(func(r *renderer, c *call) string {
		return wtLink(c.arg(0), strings.TrimSuffix(c.arg(1), "-")+"-", "") + " + " + wtLink(c.arg(0), c.arg(2), "")
	}, "ety-prefix")
	wt(func(r *renderer, c *call) string {
		t := c.arg(0)
		if t == "" {
			t = r.ctx.Title
		}
		alt := c.arg(1)
		if alt == "" {
			alt = t
		}
		return "[[w:" + t + "|" + alt + "]]"
	}, "w", "wp", "pedia")
	wtNoCode["w"], wtNoCode["wp"], wtNoCode["pedia"] = true, true, true
	wt(drop, "sampa", "x-sampa", "stub", "exstub", "be850", "awl", "avl", "bnc1000hw", "bnc1hw", "commonscat", "r", "lc")
}

func init() {
	wv := func(h handler, names ...string) { preg("wikivoyage", h, names...) }
	// Listings: a place to see, eat, sleep... with how to reach it, when it
	// is open and what it costs, all in named parameters.
	wv(wvListing, "listing", "see", "do", "buy", "eat", "drink", "sleep", "go", "vcard")
	wv(func(r *renderer, c *call) string {
		name := c.get("name")
		if name == "" {
			return ""
		}
		if u := c.get("url"); u != "" {
			name = "[" + u + " " + name + "]"
		}
		return "'''" + name + "'''"
	}, "marker")
	wv(func(r *renderer, c *call) string {
		var b strings.Builder
		for i := 1; i <= 20; i++ {
			n := strconv.Itoa(i)
			name := c.get("region" + n + "name")
			if name == "" {
				continue
			}
			b.WriteString("\n* '''" + name + "'''")
			if d := c.get("region" + n + "description"); d != "" {
				b.WriteString(" — " + d)
			}
			if items := c.get("region" + n + "items"); items != "" {
				b.WriteString(" (" + items + ")")
			}
		}
		if b.Len() == 0 {
			return ""
		}
		return b.String() + "\n"
	}, "regionlist")
	wv(drop, "pagebanner", "geo", "ispartof", "usablecity", "usableregion", "usablecountry", "usableitinerary",
		"usabletopic", "usablepark", "guidecity", "guideregion", "guidecountry", "outlinecity", "outlineregion",
		"outlinecountry", "outlineitinerary", "outlinetopic", "starcity", "stararticle", "quickbar", "routebox",
		"mapframe", "mapshapes", "mapshape", "maplink", "regionlistmap", "dotm", "otbp", "ftt", "related", "translink",
		"disamb", "dab", "stub", "extra", "commonscat", "printdisabled")
	wv(func(r *renderer, c *call) string {
		t := c.arg(0)
		if t == "" {
			return ""
		}
		kind := "Warning"
		if c.name == "cautionbox" {
			kind = "Caution"
		}
		return "'''" + kind + ":''' " + t
	}, "warningbox", "cautionbox")
}

// wvListing renders a Wikivoyage listing on one line: the name (linked to
// its website), what else it is called, where, how to get there, phone,
// hours, price, then the description.
func wvListing(r *renderer, c *call) string {
	name := c.get("name")
	if name == "" {
		name = c.arg(0)
	}
	s := "'''" + name + "'''"
	if u := c.get("url"); u != "" && name != "" {
		s = "'''[" + u + " " + name + "]'''"
	}
	if a := c.get("alt"); a != "" {
		s += " (" + a + ")"
	}
	var parts []string
	if v := c.get("address"); v != "" {
		parts = append(parts, v)
	}
	if v := c.get("directions"); v != "" {
		parts = append(parts, "''"+v+"''")
	}
	for _, f := range []struct{ k, label string }{{"phone", "☎ "}, {"tollfree", "toll-free: "}, {"email", "✉ "},
		{"hours", ""}, {"checkin", "Check-in: "}, {"checkout", "check-out: "}, {"price", ""}} {
		if v := c.get(f.k); v != "" {
			parts = append(parts, f.label+v)
		}
	}
	if len(parts) > 0 {
		s += ", " + strings.Join(parts, ". ")
	}
	s += "."
	if d := c.get("content", "description"); d != "" {
		s += " " + d
	}
	return s
}

// wtFirst is the argument at i (or from=), between before and after.
func wtFirst(c *call, i int, before, after string) string {
	v := c.get("from")
	if i >= 0 {
		v = c.arg(i)
	}
	if v == "" {
		return ""
	}
	return before + v + after
}

// wtQuote: a dated quotation, the passage in italics and where it is from.
func wtQuote(r *renderer, c *call) string {
	passage := c.get("passage", "text")
	if passage == "" {
		passage = c.arg(6)
	}
	var src []string
	for _, k := range []string{"year", "date"} {
		if v := c.get(k); v != "" {
			src = append(src, "'''"+v+"'''")
			break
		}
	}
	for _, k := range []string{"author", "title", "work", "journal", "site"} {
		if v := c.get(k); v != "" {
			// "w:Stephen Crane", "s:Twelve O'Clock": where it is on
			// Wikipedia or Wikisource
			if len(v) > 2 && (v[:2] == "w:" || v[:2] == "s:") {
				v = v[2:]
			}
			if k == "title" || k == "work" || k == "journal" {
				v = "''" + v + "''"
			}
			src = append(src, v)
		}
	}
	s := strings.Join(src, ", ")
	if passage != "" {
		if s != "" {
			s += ": "
		}
		s += "“" + passage + "”"
	}
	return s
}

func escapeText(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

// wtLangs: the English names of Wiktionary's language codes most often
// met in entries (the language headings, "==English==", are linked by
// them).
var wtLangs = map[string]string{
	"en": "English", "enm": "Middle English", "ang": "Old English", "sco": "Scots", "fr": "French", "frm": "Middle French",
	"fro": "Old French", "xno": "Anglo-Norman", "de": "German", "gmh": "Middle High German", "goh": "Old High German",
	"nl": "Dutch", "dum": "Middle Dutch", "odt": "Old Dutch", "la": "Latin", "la-lat": "Late Latin", "la-med": "Medieval Latin",
	"la-new": "New Latin", "la-vul": "Vulgar Latin", "grc": "Ancient Greek", "el": "Greek", "gkm": "Byzantine Greek",
	"es": "Spanish", "osp": "Old Spanish", "pt": "Portuguese", "it": "Italian", "ca": "Catalan", "ro": "Romanian",
	"gl": "Galician", "oc": "Occitan", "pro": "Old Occitan", "ru": "Russian", "uk": "Ukrainian", "be": "Belarusian",
	"pl": "Polish", "cs": "Czech", "sk": "Slovak", "sl": "Slovene", "hr": "Serbo-Croatian", "sh": "Serbo-Croatian",
	"sr": "Serbo-Croatian", "bg": "Bulgarian", "mk": "Macedonian", "cu": "Old Church Slavonic", "orv": "Old East Slavic",
	"sv": "Swedish", "da": "Danish", "nb": "Norwegian Bokmål", "nn": "Norwegian Nynorsk", "no": "Norwegian",
	"is": "Icelandic", "fo": "Faroese", "non": "Old Norse", "got": "Gothic", "fi": "Finnish", "et": "Estonian",
	"hu": "Hungarian", "lv": "Latvian", "lt": "Lithuanian", "ga": "Irish", "sga": "Old Irish", "gd": "Scottish Gaelic",
	"cy": "Welsh", "br": "Breton", "kw": "Cornish", "gv": "Manx", "eu": "Basque", "sq": "Albanian", "hy": "Armenian",
	"ka": "Georgian", "tr": "Turkish", "ota": "Ottoman Turkish", "az": "Azerbaijani", "kk": "Kazakh", "uz": "Uzbek",
	"ar": "Arabic", "he": "Hebrew", "hbo": "Biblical Hebrew", "arc": "Aramaic", "syc": "Classical Syriac", "akk": "Akkadian",
	"fa": "Persian", "pal": "Middle Persian", "ku": "Kurdish", "ps": "Pashto", "ur": "Urdu", "hi": "Hindi",
	"sa": "Sanskrit", "pi": "Pali", "bn": "Bengali", "pa": "Punjabi", "gu": "Gujarati", "mr": "Marathi", "ne": "Nepali",
	"si": "Sinhalese", "ta": "Tamil", "te": "Telugu", "kn": "Kannada", "ml": "Malayalam", "zh": "Chinese",
	"cmn": "Mandarin", "yue": "Cantonese", "nan": "Min Nan", "ltc": "Middle Chinese", "och": "Old Chinese",
	"ja": "Japanese", "ojp": "Old Japanese", "ko": "Korean", "okm": "Middle Korean", "vi": "Vietnamese", "th": "Thai",
	"lo": "Lao", "km": "Khmer", "my": "Burmese", "id": "Indonesian", "ms": "Malay", "tl": "Tagalog", "jv": "Javanese",
	"mi": "Maori", "haw": "Hawaiian", "sm": "Samoan", "to": "Tongan", "fj": "Fijian", "sw": "Swahili", "zu": "Zulu",
	"xh": "Xhosa", "af": "Afrikaans", "yo": "Yoruba", "ig": "Igbo", "ha": "Hausa", "am": "Amharic", "so": "Somali",
	"mg": "Malagasy", "eo": "Esperanto", "io": "Ido", "ia": "Interlingua", "vo": "Volapük", "tok": "Toki Pona",
	"yi": "Yiddish", "lb": "Luxembourgish", "fy": "West Frisian", "ofs": "Old Frisian", "nds": "Low German",
	"gml": "Middle Low German", "osx": "Old Saxon", "mt": "Maltese", "nv": "Navajo", "qu": "Quechua", "gn": "Guaraní",
	"nah": "Nahuatl", "nci": "Classical Nahuatl", "ain": "Ainu", "mn": "Mongolian", "bo": "Tibetan", "dv": "Dhivehi",
	"tt": "Tatar", "ba": "Bashkir", "cv": "Chuvash", "sah": "Yakut", "ug": "Uyghur", "tk": "Turkmen", "ky": "Kyrgyz",
	"tg": "Tajik", "os": "Ossetian", "ce": "Chechen", "ab": "Abkhaz", "egy": "Egyptian", "cop": "Coptic", "sux": "Sumerian",
	"hit": "Hittite", "xcl": "Old Armenian", "peo": "Old Persian", "ae": "Avestan", "txb": "Tocharian B",
	"ine-pro": "Proto-Indo-European", "gem-pro": "Proto-Germanic", "gmw-pro": "Proto-West Germanic",
	"itc-pro": "Proto-Italic", "sla-pro": "Proto-Slavic", "cel-pro": "Proto-Celtic", "grk-pro": "Proto-Hellenic",
	"iir-pro": "Proto-Indo-Iranian", "urj-pro": "Proto-Uralic", "sem-pro": "Proto-Semitic", "trk-pro": "Proto-Turkic",
	"bat-pro": "Proto-Baltic", "ine-bsl-pro": "Proto-Balto-Slavic", "mul": "Translingual",
}
