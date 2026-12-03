package wikitext

import (
	"regexp"
	"strings"
)

// Templates found unrendered on English Wikipedia (the most used first,
// counted on 9,500 of its articles), that put text in a sentence or a
// table, or a note at the top of an article.

var colorRe = regexp.MustCompile(`^#?[0-9A-Za-z]{1,20}$`)

func init() {
	// Hatnotes: what else a title may mean.
	hatDiv := func(r *renderer, s string) string {
		return r.blockPH(`<div class="hatnote">` + r.inline(s) + "</div>")
	}
	disamb := func(r *renderer) string { return "[[" + r.ctx.Title + " (disambiguation)]]" }
	reg(func(r *renderer, c *call) string {
		// {{Redirect|Foo|use|Page|use2|Page2}}
		if c.arg(0) == "" {
			return ""
		}
		s := `"` + c.arg(0) + `" redirects here.`
		if len(c.pos) <= 1 {
			return hatDiv(r, s+" For other uses, see [["+c.arg(0)+" (disambiguation)]].")
		}
		for i := 1; i < len(c.pos); i += 2 {
			use, page := c.arg(i), c.arg(i+1)
			if use == "" {
				use = "other uses"
			}
			if page == "" {
				page = c.arg(0) + " (disambiguation)"
			}
			s += " For " + use + ", see [[" + page + "]]."
		}
		return hatDiv(r, s)
	}, "redirect", "redirect-distinguish")
	reg(func(r *renderer, c *call) string {
		page := disamb(r)
		if c.arg(0) != "" {
			page = "[[" + c.arg(0) + "]]"
		}
		return hatDiv(r, "For other uses, see "+page+".")
	}, "other uses", "otheruses", "other uses of")
	reg(func(r *renderer, c *call) string {
		// {{For|use|Page1|Page2}}
		use := c.arg(0)
		if use == "" {
			use = "other uses"
		}
		var pages []string
		for _, p := range c.pos[min(1, len(c.pos)):] {
			if p != "" {
				pages = append(pages, "[["+p+"]]")
			}
		}
		if len(pages) == 0 {
			pages = []string{disamb(r)}
		}
		return hatDiv(r, "For "+use+", see "+joinAnd(pages)+".")
	}, "for")
	reg(func(r *renderer, c *call) string { return hatDiv(r, c.arg(0)) }, "hatnote", "rellink")
	reg(func(r *renderer, c *call) string { return c.arg(0) }, "hatnote group")
	reg(func(r *renderer, c *call) string {
		var links []string
		for _, p := range c.pos {
			if p != "" {
				links = append(links, "[["+p+"]]")
			}
		}
		if len(links) == 0 {
			links = []string{"[[List of " + strings.ToLower(r.ctx.Title[:min(1, len(r.ctx.Title))]) + r.ctx.Title[min(1, len(r.ctx.Title)):] + "]]"}
		}
		return hatDiv(r, "Main list: "+joinAnd(links))
	}, "main list")

	// Links with more to them.
	reg(func(r *renderer, c *call) string {
		if c.arg(0) == "" {
			return ""
		}
		if c.arg(1) != "" {
			return "[[" + c.arg(0) + "|" + c.arg(1) + "]]"
		}
		return "[[" + c.arg(0) + "]]"
	}, "annotated link")
	reg(func(r *renderer, c *call) string {
		// {{Section link|Page|Section}}: Page § Section
		page := c.arg(0)
		var out []string
		for _, sec := range c.pos[min(1, len(c.pos)):] {
			if sec == "" {
				continue
			}
			label := "§&nbsp;" + sec
			if page != "" {
				label = page + " " + label
			}
			out = append(out, "[["+page+"#"+sec+"|"+label+"]]")
		}
		if len(out) == 0 {
			if page == "" {
				return ""
			}
			return "[[" + page + "]]"
		}
		return strings.Join(out, ", ")
	}, "section link", "slink", "section-link")
	ship := func(prefix string) handler {
		return func(r *renderer, c *call) string {
			name := c.arg(0)
			if name == "" {
				return prefix
			}
			title := prefix + " " + name
			show := prefix + " ''" + name + "''"
			if id := c.arg(1); id != "" {
				title += " (" + id + ")"
				show += " (" + id + ")"
			}
			return "[[" + title + "|" + show + "]]"
		}
	}
	for _, p := range []string{"USS", "HMS", "HMAS", "HMCS", "HMNZS", "SMS", "USNS", "USCGC", "RMS", "SS", "MV", "HNLMS", "INS", "JS", "ARA"} {
		reg(ship(p), strings.ToLower(p))
	}
	reg(func(r *renderer, c *call) string {
		// {{Ship|HMS|Victory|...}}
		return ship(c.arg(0))(r, &call{pos: c.pos[min(1, len(c.pos)):], named: c.named})
	}, "ship", "warship")
	reg(func(r *renderer, c *call) string {
		// {{Bibleverse|John|3:16|KJV}} or {{Bibleverse|1|John|3:16}}
		book, verse := c.arg(0), c.arg(1)
		if isDigits(book) && c.arg(1) != "" {
			book, verse = book+" "+c.arg(1), c.arg(2)
		}
		return strings.TrimSpace(book + " " + verse)
	}, "bibleverse", "bibleref", "bibleverse-nb", "bibleref2")

	// Words in a sentence.
	reg(func(r *renderer, c *call) string { return "“" + c.arg(0) + "”" }, "gloss")
	reg(func(r *renderer, c *call) string {
		var ws []string
		for _, a := range c.pos {
			if a != "" {
				ws = append(ws, "'"+a+"'")
			}
		}
		return "<abbr title=\"literally\">lit.</abbr> " + strings.Join(ws, " or ")
	}, "lit", "literally", "literal translation")
	reg(func(r *renderer, c *call) string {
		// {{Native name|fr|République française}}
		if c.arg(1) == "" {
			return ""
		}
		return "''" + c.arg(1) + "''"
	}, "native name", "native phrase")
	reg(func(r *renderer, c *call) string {
		// {{wikt-lang|la|aqua|shown}}
		w := firstNonEmpty(c.arg(2), c.arg(1))
		if w == "" {
			return ""
		}
		return "''" + w + "''"
	}, "wikt-lang")
	reg(func(r *renderer, c *call) string {
		var names []string
		for _, code := range c.pos {
			if code != "" {
				names = append(names, wtLangName(strings.ToLower(code)))
			}
		}
		if len(names) == 0 {
			return ""
		}
		return "(in " + joinAnd(names) + ")"
	}, "in lang", "in-lang")
	reg(text("&#39;s"), "'s")
	reg(text("&#39;&quot;"), "'\"")
	reg(text("&quot;&#39;"), "\"'")
	reg(text("&nbsp;– "), "spaced ndash", "spaced en dash", "snd")
	reg(func(r *renderer, c *call) string { return "US$" + c.arg(0) }, "us$", "usd")
	reg(func(r *renderer, c *call) string { return c.arg(0) }, "center", "centre")
	reg(func(r *renderer, c *call) string { return r.inlinePH(chem2(c.arg(0))) }, "chem2", "chem")

	// Tables: awards, changes, legends.
	cell := func(bg, label string) handler {
		return func(r *renderer, c *call) string {
			return `style="background:` + bg + `;text-align:center" | ` + firstNonEmpty(c.arg(0), label)
		}
	}
	reg(cell("#FFE", "Nominated"), "nom", "nominated")
	reg(cell("#FFE", "Pending"), "pending")
	reg(text("▲"), "increasepositive", "increasenegative", "increaseneutral", "increase positive", "increase negative")
	reg(text("▼"), "decreasepositive", "decreasenegative", "decreaseneutral", "decrease positive", "decrease negative")
	reg(text("▬"), "steadyneutral", "steady neutral")
	swatch := func(r *renderer, color string) string {
		if !colorRe.MatchString(color) {
			color = "gray"
		}
		if len(color) >= 3 && color[0] != '#' && isHex(color) {
			color = "#" + color
		}
		return r.inlinePH(`<span style="color:` + color + `" aria-hidden="true">■</span>`)
	}
	reg(func(r *renderer, c *call) string {
		s := swatch(r, c.arg(0)) + " " + c.arg(1)
		if c.block {
			return r.blockPH(`<div class="legend">`+r.inline(s)) + r.blockPH(`</div>`)
		}
		return s
	}, "legend", "legend2", "legend inline")
	reg(func(r *renderer, c *call) string {
		s := swatch(r, c.arg(0))
		if c.arg(1) != "" {
			s += " " + c.arg(1)
		}
		return s
	}, "color box", "colorbox", "colour box", "legend0")
	reg(func(r *renderer, c *call) string {
		// {{Historical populations|1900|1,000|1950|2,000|...}}
		var b strings.Builder
		b.WriteString(`<table class="wikitable"><caption>` + escText(firstNonEmpty(c.get("title"), "Historical population")) +
			`</caption><tr><th>Year</th><th>Pop.</th></tr>`)
		rows := 0
		for i := 0; i+1 < len(c.pos); i += 2 {
			y, p := c.pos[i], c.pos[i+1]
			if y == "" {
				continue
			}
			b.WriteString("<tr><td>" + r.inline(y) + `</td><td style="text-align:right">` + r.inline(p) + "</td></tr>")
			rows++
		}
		if rows == 0 {
			return ""
		}
		b.WriteString("</table>")
		if s := c.get("source", "footnote"); s != "" {
			b.WriteString(`<p class="small">` + r.inline(s) + "</p>")
		}
		return r.blockPH(b.String())
	}, "historical populations", "us census population")
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func isHex(s string) bool {
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// chem2 writes a chemical formula: numbers after an element or a bracket
// lowered (H2O: H₂O), charges raised (SO4^2-), "=" a double bond.
func chem2(f string) string {
	var b strings.Builder
	for i := 0; i < len(f); i++ {
		c := f[i]
		switch {
		case c >= '0' && c <= '9' && i > 0 && (isLetter(f[i-1]) || f[i-1] == ')' || f[i-1] == ']'):
			j := i
			for j < len(f) && f[j] >= '0' && f[j] <= '9' {
				j++
			}
			b.WriteString("<sub>" + f[i:j] + "</sub>")
			i = j - 1
		case c == '^':
			j := i + 1
			for j < len(f) && (f[j] >= '0' && f[j] <= '9' || f[j] == '+' || f[j] == '-') {
				j++
			}
			b.WriteString("<sup>" + strings.ReplaceAll(escText(f[i+1:j]), "-", "−") + "</sup>")
			i = j - 1
		case c == '=':
			b.WriteString("=")
		default:
			b.WriteString(escText(string(c)))
		}
	}
	return b.String()
}

func isLetter(c byte) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

func init() {
	reg(func(r *renderer, c *call) string {
		// {{tlit|ar|text}}: a transliteration
		if t := firstNonEmpty(c.arg(1), c.arg(0)); t != "" {
			return "''" + t + "''"
		}
		return ""
	}, "tlit", "transl", "transliteration", "translit")
	reg(func(r *renderer, c *call) string {
		switch strings.ToLower(c.arg(0)) {
		case "flat", "b":
			return "♭"
		case "sharp", "#":
			return "♯"
		case "natural", "n":
			return "♮"
		case "doubleflat", "bb":
			return "𝄫"
		case "doublesharp", "x":
			return "𝄪"
		}
		return ""
	}, "music")
	reg(text("#cccccc"), "party color", "party colour", "party shading")
	reg(func(r *renderer, c *call) string { return c.arg(0) }, "script/hebrew", "script/arabic", "script/greek", "script/cyrillic",
		"script/devanagari", "script/syriac", "script", "hebrew", "large")
	reg(func(r *renderer, c *call) string {
		// {{sclass|Iowa|battleship}}: Iowa-class battleship
		name, kind := c.arg(0), c.arg(1)
		if name == "" {
			return ""
		}
		title := name + "-class " + kind
		return "[[" + strings.TrimSpace(title) + "|''" + name + "''-class " + kind + "]]"
	}, "sclass", "sclass-", "sclass2")
	reg(text("CO<sub>2</sub>"), "co2")
	reg(text("<br>"), "pb", "paragraph break")
	reg(func(r *renderer, c *call) string {
		return r.addRef("lower-alpha", c.get("name"), r.extractTags(firstNonEmpty(c.arg(0), c.get("text"))), false)
	}, "notetag", "refn-la")
	reg(func(r *renderer, c *call) string {
		if c.arg(0) == "" {
			return ""
		}
		return "U.S. Patent " + formatNum(c.arg(0))
	}, "us patent", "uspatent", "us patent reference")
	reg(text("[[United States]]"), "usa")
	reg(text("(present-day value)"), "inflation", "inflation-fn-nowrap")
	reg(text("today"), "inflation/year", "inflation-year")
	reg(func(r *renderer, c *call) string { return c.arg(0) }, "format price", "formatprice")
	reg(text("&#39; &quot;"), "' \"")
	reg(func(r *renderer, c *call) string {
		// {{etymology|grc|word|meaning}}
		if c.arg(1) == "" {
			return ""
		}
		s := "from " + wtLangName(c.arg(0)) + " ''" + c.arg(1) + "''"
		if c.arg(2) != "" {
			s += " (“" + c.arg(2) + "”)"
		}
		return s
	}, "etymology")
}
