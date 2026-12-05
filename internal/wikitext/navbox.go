package wikitext

import (
	"regexp"
	"strconv"
	"strings"
)

// Navigation boxes: at the end of most articles, the related articles in
// groups ({{Solar System}}, {{Vitamins}}). An article names its box; the
// box itself is a template page, which a slim dump keeps when it is a
// navigation box (dump.KeptBySlim). Shown closed, to open.

var styleAttrRe = regexp.MustCompile(` style="[^"]*"`)

var navboxCallRe = regexp.MustCompile(`(?i)\{\{\s*navbox`)

// IsNavboxTemplate reports whether a template page's text is a
// navigation box: what slimming a dump keeps of the templates.
func IsNavboxTemplate(text string) bool {
	head := text
	if len(head) > 2000 {
		head = head[:2000]
	}
	return navboxCallRe.MatchString(stripNoinclude(head))
}

var noincludeRe = regexp.MustCompile(`(?is)<noinclude>.*?(</noinclude>|$)`)
var includeonlyRe = regexp.MustCompile(`(?i)</?includeonly>|</?onlyinclude>`)

func stripNoinclude(s string) string {
	return includeonlyRe.ReplaceAllString(noincludeRe.ReplaceAllString(s, ""), "")
}

// fromTemplatePage shows a navigation box an article names, from its
// template page.
func (r *renderer) fromTemplatePage(c *call) (string, bool) {
	if r.ctx == nil || r.ctx.Template == nil || r.depth > 6 || strings.ContainsAny(c.raw, "{}<>#") {
		return "", false
	}
	text, ok := r.ctx.Template(strings.TrimSpace(c.raw))
	if !ok || !IsNavboxTemplate(text) {
		return "", false
	}
	return substParams(stripNoinclude(text), c), true
}

// substParams fills the template's {{{name|default}}} with what the call
// gives, or the default.
func substParams(s string, c *call) string {
	for k := 0; k < 50; k++ {
		i := strings.LastIndex(s, "{{{") // the innermost first
		if i < 0 {
			return s
		}
		e := strings.Index(s[i:], "}}}")
		if e < 0 {
			return s
		}
		inner := s[i+3 : i+e]
		name, def := inner, ""
		if b := strings.IndexByte(inner, '|'); b >= 0 {
			name, def = inner[:b], inner[b+1:]
		}
		name = strings.ToLower(strings.TrimSpace(name))
		v, ok := c.named[name]
		if !ok {
			if n, err := strconv.Atoi(name); err == nil && n >= 1 && n <= len(c.pos) {
				v, ok = c.pos[n-1], true
			}
		}
		if !ok {
			v = def
		}
		s = s[:i] + v + s[i+e+3:]
	}
	return s
}

func init() {
	reg(navbox, "navbox", "navbox with collapsible groups", "navbox with columns", "navbox musician", "navbox subgroup",
		"navbox with collapsible sections", "navbox decade list", "navbox years", "navbox lists")
	reg(func(r *renderer, c *call) string {
		// {{Navboxes|title=...|list=...}}: several boxes under one heading
		inner := firstNonEmpty(c.get("list", "list1"), c.arg(0))
		if strings.TrimSpace(inner) == "" {
			return ""
		}
		title := firstNonEmpty(c.get("title"), "Related articles")
		return r.blockPH(`<details class="navbox"><summary>`+r.inline(title)+`</summary><div class="navbox-inner">`) +
			"\n" + inner + "\n" + r.blockPH(`</div></details>`)
	}, "navboxes", "navboxes top")
}

// navbox shows a box's groups of links in a closed <details>.
func navbox(r *renderer, c *call) string {
	child := c.arg(0) == "child" || c.arg(0) == "subgroup" || c.name == "navbox subgroup"
	var rows strings.Builder
	row := func(group, list string) {
		list = strings.TrimSpace(list)
		if list == "" {
			return
		}
		rows.WriteString("<tr>")
		if g := strings.TrimSpace(group); g != "" {
			rows.WriteString(`<th scope="row">` + r.inline(g) + "</th><td>")
		} else {
			rows.WriteString(`<td colspan="2">`)
		}
		rows.WriteString(navList(r, list) + "</td></tr>")
	}
	if a := c.get("above"); a != "" {
		row("", a)
	}
	for n := 1; n <= 60; n++ {
		k := strconv.Itoa(n)
		list := c.get("list"+k, "col"+k, "content"+k)
		group := c.get("group"+k, "col"+k+"header", "sect"+k, "section"+k)
		if list == "" && group == "" && n > 20 {
			break
		}
		row(group, list)
	}
	if b := c.get("below"); b != "" {
		row("", b)
	}
	if rows.Len() == 0 {
		return ""
	}
	table := `<table class="navbox-table">` + rows.String() + "</table>"
	if child {
		return r.blockPH(table)
	}
	title := firstNonEmpty(c.get("title"), c.get("name"), "Related articles")
	// The title's colours were for a coloured bar NABU does not draw.
	sum := styleAttrRe.ReplaceAllString(r.inline(title), "")
	return r.blockPH(`<details class="navbox"><summary>` + sum + "</summary>" + table + "</details>")
}

// navList turns a box's list (bulleted lines, or links with separators)
// into one line of links.
func navList(r *renderer, list string) string {
	if strings.Contains(list, "\x01b") || navboxCallRe.MatchString(list) {
		// a box inside: rendered as blocks
		return r.blocks(list)
	}
	var items []string
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "*#:;"))
		if line != "" {
			items = append(items, line)
		}
	}
	return r.inline(strings.Join(items, " · "))
}
