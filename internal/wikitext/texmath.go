package wikitext

import (
	"strings"
	"unicode/utf8"
)

// <math> holds TeX. Wikipedia turns it into pictures on its servers; NABU
// turns the TeX that articles commonly use into MathML, which browsers
// show themselves. A formula with anything not understood keeps showing
// its TeX, as before, rather than showing wrong.

// TexToMathML converts tex, reporting false when it uses something not
// understood.
func TexToMathML(tex string, display bool) (string, bool) {
	tex, body, ok := texBody(tex)
	if !ok {
		return "", false
	}
	return mathElement(tex, "<mrow>"+body+"</mrow>", display), true
}

// texBody converts tex into the MathML inside a formula's outer <mrow>,
// returning the TeX as read (for the formula's alttext).
func texBody(tex string) (string, string, bool) {
	tex = strings.TrimSpace(tex)
	for strings.HasSuffix(tex, `\`) && !strings.HasSuffix(tex, `\\`) {
		tex = strings.TrimSpace(tex[:len(tex)-1]) // a stray backslash at the end
	}
	if strings.HasPrefix(tex, "^") || strings.HasPrefix(tex, "_") {
		tex = "{}" + tex
	}
	p := &texParser{src: tex}
	body, ok := p.row(endNone)
	if !ok || p.pos < len(p.src) {
		return "", "", false
	}
	return tex, body, true
}

// mathElement makes a whole <math> formula of MathML, its source kept as
// its alttext.
func mathElement(src, mathml string, display bool) string {
	mode := "inline"
	if display {
		mode = "block"
	}
	return `<math display="` + mode + `" alttext="` + escAttrMath(src) + `">` + mathml + `</math>`
}

// funcApply follows a function's name (sin x): spaced as TeX spaces it.
const funcApply = `<mo lspace="0" rspace="0.17em">&#x2061;</mo>`

type texParser struct {
	src string
	pos int
}

// What ends a row.
const (
	endNone   = iota // the end of the formula
	endGroup         // }
	endRight         // \right
	endCell          // & or \\ or \end
	endOpt           // ]
	endSwitch        // } or the end, not taken: what \rm and \bf apply to
)

func (p *texParser) skipSpace() {
	for p.pos < len(p.src) && strings.ContainsRune(" \t\n\r", rune(p.src[p.pos])) {
		p.pos++
	}
}

// peekCmd returns the command at pos (without the backslash), if any.
func (p *texParser) peekCmd() string {
	if p.pos >= len(p.src) || p.src[p.pos] != '\\' {
		return ""
	}
	i := p.pos + 1
	if i >= len(p.src) {
		return ""
	}
	if !isLetter(p.src[i]) {
		return p.src[i : i+1]
	}
	j := i
	for j < len(p.src) && isLetter(p.src[j]) {
		j++
	}
	return p.src[i:j]
}

// row reads atoms until what ends it; \over splits it into a fraction.
func (p *texParser) row(end int) (string, bool) {
	var items []string
	over := -1
	overCmd := ""
	for {
		p.skipSpace()
		if p.pos >= len(p.src) {
			if end != endNone && end != endCell && end != endSwitch {
				return "", false
			}
			break
		}
		c := p.src[p.pos]
		if end == endSwitch && (c == '}' || c == '&' || strings.HasPrefix(p.src[p.pos:], `\\`) || p.peekCmd() == "end" || p.peekCmd() == "right") {
			break
		}
		if c == '}' {
			if end == endGroup {
				break
			}
			if end == endCell {
				break // the group around an environment closes
			}
			return "", false
		}
		if c == ']' && end == endOpt {
			break
		}
		if end == endCell && (c == '&' || strings.HasPrefix(p.src[p.pos:], `\\`) || p.peekCmd() == "end") {
			break
		}
		if p.peekCmd() == "right" {
			if end == endRight {
				break
			}
			return "", false
		}
		if cmd := p.peekCmd(); cmd == "over" || cmd == "choose" || cmd == "atop" {
			p.pos += 1 + len(cmd)
			over, overCmd = len(items), cmd
			continue
		}
		a, ok := p.atom()
		if !ok {
			return "", false
		}
		if a != "" {
			items = append(items, a)
		}
	}
	if over >= 0 {
		num := "<mrow>" + strings.Join(items[:over], "") + "</mrow>"
		den := "<mrow>" + strings.Join(items[over:], "") + "</mrow>"
		switch overCmd {
		case "choose":
			return `<mrow><mo>(</mo><mfrac linethickness="0">` + num + den + `</mfrac><mo>)</mo></mrow>`, true
		case "atop":
			return `<mfrac linethickness="0">` + num + den + `</mfrac>`, true
		}
		return "<mfrac>" + num + den + "</mfrac>", true
	}
	return strings.Join(items, ""), true
}

// arg reads one argument: a {group} or a single token.
func (p *texParser) arg() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return "", false
	}
	if c := p.src[p.pos]; c >= '0' && c <= '9' {
		p.pos++ // one digit: \frac12
		return "<mn>" + string(c) + "</mn>", true
	}
	return p.base() // a {group}, a letter, a command
}

// optArg reads an optional [argument] (\sqrt[3], \xrightarrow[below]) as
// an <mrow>: "" when there is none.
func (p *texParser) optArg() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) || p.src[p.pos] != '[' {
		return "", true
	}
	p.pos++
	r, ok := p.row(endOpt)
	if !ok || p.pos >= len(p.src) {
		return "", false
	}
	p.pos++ // ]
	return "<mrow>" + r + "</mrow>", true
}

// rawArg reads a {group} as text (for \text, \operatorname, environments).
func (p *texParser) rawArg() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) || p.src[p.pos] != '{' {
		// one character
		if p.pos < len(p.src) {
			_, n := utf8.DecodeRuneInString(p.src[p.pos:])
			s := p.src[p.pos : p.pos+n]
			p.pos += n
			return s, true
		}
		return "", false
	}
	depth := 0
	for i := p.pos; i < len(p.src); i++ {
		switch p.src[i] {
		case '\\':
			i++
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				s := p.src[p.pos+1 : i]
				p.pos = i + 1
				return s, true
			}
		}
	}
	return "", false
}

// atom reads a base and its sub- and superscripts.
func (p *texParser) atom() (string, bool) {
	base, ok := p.base()
	if !ok {
		return "", false
	}
	large := strings.HasPrefix(base, `<mo largeop="true" movablelimits="true">`)
	var sub, sup string
	for {
		p.skipSpace()
		if cmd := p.peekCmd(); cmd == "limits" || cmd == "nolimits" || cmd == "displaylimits" {
			p.pos += 1 + len(cmd)
			continue
		}
		if p.pos >= len(p.src) {
			break
		}
		c := p.src[p.pos]
		if c == '\'' {
			// primes
			n := 0
			for p.pos < len(p.src) && p.src[p.pos] == '\'' {
				n++
				p.pos++
			}
			sup += "<mo>" + strings.Repeat("′", n) + "</mo>"
			continue
		}
		if c != '_' && c != '^' {
			break
		}
		p.pos++
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		if c == '_' {
			if sub != "" {
				return "", false
			}
			sub = a
		} else {
			if sup != "" && !strings.HasPrefix(sup, "<mo>′") {
				return "", false
			}
			sup += a
		}
	}
	if sup != "" && strings.Count(sup, "<") > 2 {
		sup = "<mrow>" + sup + "</mrow>"
	}
	under, over := "msub", "msup"
	both := "msubsup"
	if large {
		under, over, both = "munder", "mover", "munderover"
	}
	switch {
	case sub != "" && sup != "":
		return "<" + both + ">" + base + sub + sup + "</" + both + ">", true
	case sub != "":
		return "<" + under + ">" + base + sub + "</" + under + ">", true
	case sup != "":
		return "<" + over + ">" + base + sup + "</" + over + ">", true
	}
	return base, true
}

// base reads one thing: a character, a number, a group or a command.
func (p *texParser) base() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return "", false
	}
	c := p.src[p.pos]
	switch {
	case c == '{':
		p.pos++
		r, ok := p.row(endGroup)
		if !ok || p.pos >= len(p.src) {
			return "", false
		}
		p.pos++
		return "<mrow>" + r + "</mrow>", true
	case c == '\\':
		return p.command()
	case c >= '0' && c <= '9' || c == '.' && p.pos+1 < len(p.src) && p.src[p.pos+1] >= '0' && p.src[p.pos+1] <= '9':
		j := p.pos
		for j < len(p.src) && (p.src[j] >= '0' && p.src[j] <= '9' || p.src[j] == '.') {
			j++
		}
		n := p.src[p.pos:j]
		p.pos = j
		return "<mn>" + n + "</mn>", true
	case isLetter(c):
		p.pos++
		return "<mi>" + string(c) + "</mi>", true
	case c == '~':
		p.pos++
		return `<mspace width="0.33em"/>`, true
	case c == '&' || c == '#' || c == '%' || c == '$':
		return "", false
	case c == '}' || c == '^' || c == '_':
		return "", false
	}
	r, n := utf8.DecodeRuneInString(p.src[p.pos:])
	p.pos += n
	s := string(r)
	switch s {
	case "-":
		s = "−"
	case "*":
		s = "∗"
	case "<":
		s = "&lt;"
	case ">":
		s = "&gt;"
	case "'":
		s = "′"
	}
	if r >= 0x80 && (r < 0x2000 || r > 0x2bff) {
		return "<mi>" + s + "</mi>", true // a letter written as itself (é, α)
	}
	if s == "(" || s == ")" || s == "[" || s == "]" || s == "|" || s == "/" {
		return `<mo stretchy="false">` + s + "</mo>", true
	}
	return "<mo>" + s + "</mo>", true
}

// command reads a \command and what it takes.
func (p *texParser) command() (string, bool) {
	cmd := p.peekCmd()
	if cmd == "" {
		return "", false
	}
	p.pos += 1 + len(cmd)
	if v, ok := texIdent[cmd]; ok {
		return "<mi>" + v + "</mi>", true
	}
	if v, ok := texOp[cmd]; ok {
		return "<mo>" + v + "</mo>", true
	}
	if v, ok := texLarge[cmd]; ok {
		return `<mo largeop="true" movablelimits="true">` + v + "</mo>", true
	}
	if texFunc[cmd] {
		if cmd == "lim" || cmd == "max" || cmd == "min" || cmd == "sup" || cmd == "inf" || cmd == "limsup" || cmd == "liminf" || cmd == "det" || cmd == "gcd" || cmd == "Pr" || cmd == "argmax" || cmd == "argmin" {
			return `<mo largeop="true" movablelimits="true" form="prefix" lspace="0" rspace="0.17em">` + cmd + "</mo>", true
		}
		return "<mi>" + cmd + "</mi>" + funcApply, true
	}
	if w, ok := texSpace[cmd]; ok {
		return `<mspace width="` + w + `"/>`, true
	}
	if texIgnore[cmd] {
		return "", true
	}
	switch cmd {
	case "frac", "tfrac", "dfrac", "cfrac":
		a, ok1 := p.arg()
		b, ok2 := p.arg()
		if !ok1 || !ok2 {
			return "", false
		}
		return "<mfrac>" + a + b + "</mfrac>", true
	case "binom", "tbinom", "dbinom":
		a, ok1 := p.arg()
		b, ok2 := p.arg()
		if !ok1 || !ok2 {
			return "", false
		}
		return `<mrow><mo>(</mo><mfrac linethickness="0">` + a + b + `</mfrac><mo>)</mo></mrow>`, true
	case "sqrt":
		n, ok := p.optArg()
		if !ok {
			return "", false
		}
		if n != "" {
			a, ok := p.arg()
			if !ok {
				return "", false
			}
			return "<mroot>" + a + n + "</mroot>", true
		}
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		return "<msqrt>" + a + "</msqrt>", true
	case "left":
		open, ok := p.delim()
		if !ok {
			return "", false
		}
		inner, ok := p.row(endRight)
		if !ok || p.peekCmd() != "right" {
			return "", false
		}
		p.pos += len(`\right`)
		closing, ok := p.delim()
		if !ok {
			return "", false
		}
		return "<mrow>" + stretchy(open) + inner + stretchy(closing) + "</mrow>", true
	case "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr", "Biggl", "Biggr", "bigm", "Bigm", "middle":
		d, ok := p.delim()
		if !ok {
			return "", false
		}
		return `<mo stretchy="false">` + d + "</mo>", true
	case "operatorname", "mathop":
		t, ok := p.rawArg()
		if !ok || strings.ContainsAny(t, `\{}`) {
			return "", false
		}
		return "<mi>" + escText(t) + "</mi>" + funcApply, true
	case "text", "textrm", "mbox", "textnormal", "textup", "hbox":
		t, ok := p.rawArg()
		if !ok || strings.ContainsAny(t, `\$`) {
			return "", false
		}
		t = strings.NewReplacer("{", "", "}", "", "~", " ").Replace(t)
		// spaces at the ends count in TeX (\text{ for }), not in MathML
		lead, trail := strings.HasPrefix(t, " "), strings.HasSuffix(t, " ")
		t = escText(strings.TrimSpace(t))
		if lead {
			t = "&#xa0;" + t
		}
		if trail {
			t += "&#xa0;"
		}
		return "<mtext>" + t + "</mtext>", true
	case "textit", "textbf", "textsf", "texttt", "emph":
		t, ok := p.rawArg()
		if !ok || strings.ContainsAny(t, `\$`) {
			return "", false
		}
		style := map[string]string{"textit": "font-style:italic", "emph": "font-style:italic", "textbf": "font-weight:bold",
			"textsf": "font-family:sans-serif", "texttt": "font-family:monospace"}[cmd]
		return `<mtext style="` + style + `">` + escText(t) + "</mtext>", true
	case "mathrm", "rm", "mathup", "mathit", "mathsf", "mathtt", "mathbf", "bf", "boldsymbol", "bm", "it", "sf":
		if cmd == "rm" || cmd == "bf" || cmd == "it" || cmd == "sf" {
			// a switch for the rest of the group
			rest, ok := p.row(endSwitch)
			if !ok {
				return "", false
			}
			return styled(cmd, rest), true
		}
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		return styled(cmd, a), true
	case "mathbb", "mathcal", "mathfrak", "mathscr", "Bbb":
		t, ok := p.rawArg()
		if !ok {
			return "", false
		}
		var b strings.Builder
		for _, r := range t {
			if r == ' ' {
				continue
			}
			v, ok := alphabet(cmd, r)
			if !ok {
				return "", false
			}
			b.WriteString("<mi>" + v + "</mi>")
		}
		return "<mrow>" + b.String() + "</mrow>", true
	case "hat", "widehat", "bar", "overline", "vec", "dot", "ddot", "tilde", "widetilde", "overrightarrow", "overleftarrow", "check", "breve", "acute", "grave", "mathring":
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		return `<mover accent="true">` + a + "<mo>" + texAccent[cmd] + "</mo></mover>", true
	case "underline":
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		return `<munder accentunder="true">` + a + "<mo>_</mo></munder>", true
	case "overbrace", "underbrace":
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		if cmd == "overbrace" {
			return `<mover accent="true">` + a + "<mo>⏞</mo></mover>", true
		}
		return `<munder accentunder="true">` + a + "<mo>⏟</mo></munder>", true
	case "phantom", "hphantom", "vphantom":
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		return "<mphantom>" + a + "</mphantom>", true
	case "color", "textcolor":
		// the colour is left out
		if _, ok := p.rawArg(); !ok {
			return "", false
		}
		if cmd == "textcolor" {
			return p.arg()
		}
		return "", true
	case "label", "tag":
		if _, ok := p.rawArg(); !ok {
			return "", false
		}
		return "", true
	case "pmod", "bmod", "mod":
		if cmd == "bmod" {
			return `<mo lspace="0.28em" rspace="0.28em">mod</mo>`, true
		}
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		if cmd == "mod" {
			return `<mspace width="0.5em"/><mi>mod</mi><mspace width="0.3em"/>` + a, true
		}
		return `<mrow><mspace width="0.5em"/><mo>(</mo><mi>mod</mi><mspace width="0.3em"/>` + a + `<mo>)</mo></mrow>`, true
	case "not":
		a, ok := p.base()
		if !ok {
			return "", false
		}
		switch a {
		case "<mo>=</mo>":
			return "<mo>≠</mo>", true
		case "<mo>∈</mo>":
			return "<mo>∉</mo>", true
		case "<mo>⊂</mo>":
			return "<mo>⊄</mo>", true
		case "<mo>&lt;</mo>":
			return "<mo>≮</mo>", true
		case "<mo>&gt;</mo>":
			return "<mo>≯</mo>", true
		case "<mo>≤</mo>":
			return "<mo>≰</mo>", true
		case "<mo>≡</mo>":
			return "<mo>≢</mo>", true
		case "<mo>∼</mo>":
			return "<mo>≁</mo>", true
		}
		return "", false
	case "begin":
		return p.environment()
	case "mathbin", "mathrel", "mathord", "mathpunct", "mathopen", "mathclose", "mathinner":
		return p.arg()
	case "xrightarrow", "xleftarrow", "xRightarrow", "xLeftarrow", "xleftrightarrow":
		below, ok := p.optArg()
		if !ok {
			return "", false
		}
		a, ok := p.arg()
		if !ok {
			return "", false
		}
		arrow := map[string]string{"xrightarrow": "→", "xleftarrow": "←", "xRightarrow": "⇒", "xLeftarrow": "⇐", "xleftrightarrow": "↔"}[cmd]
		if below != "" {
			return `<munderover><mo stretchy="true">` + arrow + "</mo>" + below + a + "</munderover>", true
		}
		return `<mover><mo stretchy="true">` + arrow + "</mo>" + a + "</mover>", true
	case "varprojlim", "varinjlim":
		arrow := "←"
		if cmd == "varinjlim" {
			arrow = "→"
		}
		return `<munder><mo movablelimits="true">lim</mo><mo>` + arrow + `</mo></munder>`, true
	case "ce":
		t, ok := p.rawArg()
		if !ok {
			return "", false
		}
		return ceToMathML(t)
	case "hline", "cline", "hdashline":
		if cmd == "cline" {
			p.rawArg()
		}
		return "", true
	case "stackrel", "overset", "underset":
		top, ok1 := p.arg()
		b, ok2 := p.arg()
		if !ok1 || !ok2 {
			return "", false
		}
		if cmd == "underset" {
			return "<munder>" + b + top + "</munder>", true
		}
		return "<mover>" + b + top + "</mover>", true
	}
	return "", false // not understood: the TeX is shown
}

// delim reads the delimiter after \left, \right or \big.
func (p *texParser) delim() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.src) {
		return "", false
	}
	if p.src[p.pos] == '\\' {
		cmd := p.peekCmd()
		p.pos += 1 + len(cmd)
		switch cmd {
		case "{", "lbrace":
			return "{", true
		case "}", "rbrace":
			return "}", true
		case "|", "Vert":
			return "‖", true
		case "vert":
			return "|", true
		}
		if v, ok := texOp[cmd]; ok {
			return v, true
		}
		return "", false
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case '.':
		return "", true
	case '(', ')', '[', ']', '|', '/':
		return string(c), true
	case '<':
		return "⟨", true
	case '>':
		return "⟩", true
	}
	return "", false
}

func stretchy(d string) string {
	if d == "" {
		return ""
	}
	return `<mo stretchy="true">` + escText(d) + "</mo>"
}

func styled(cmd, inner string) string {
	switch cmd {
	case "mathrm", "rm", "mathup":
		return `<mrow class="tex-rm">` + inner + "</mrow>"
	case "mathbf", "bf", "boldsymbol", "bm":
		return `<mrow class="tex-bf">` + inner + "</mrow>"
	case "mathsf", "sf":
		return `<mrow class="tex-sf">` + inner + "</mrow>"
	case "mathtt":
		return `<mrow class="tex-tt">` + inner + "</mrow>"
	}
	return "<mrow>" + inner + "</mrow>"
}

// environment reads \begin{name} ... \end{name}: matrices, cases, aligned.
func (p *texParser) environment() (string, bool) {
	name, ok := p.rawArg()
	if !ok {
		return "", false
	}
	name = strings.TrimSuffix(name, "*")
	open, closing := "", ""
	switch name {
	case "matrix", "smallmatrix", "aligned", "align", "gathered", "gather", "split", "alignat", "eqnarray", "array", "multline", "subarray":
	case "pmatrix":
		open, closing = "(", ")"
	case "bmatrix":
		open, closing = "[", "]"
	case "Bmatrix":
		open, closing = "{", "}"
	case "vmatrix":
		open, closing = "|", "|"
	case "Vmatrix":
		open, closing = "‖", "‖"
	case "cases", "dcases":
		open = "{"
	default:
		return "", false
	}
	if name == "array" || name == "alignat" || name == "subarray" {
		if _, ok := p.rawArg(); !ok { // the columns
			return "", false
		}
	}
	var b strings.Builder
	b.WriteString("<mtable>")
	for {
		b.WriteString("<mtr>")
		for col := 0; ; col++ {
			cell, ok := p.row(endCell)
			if !ok {
				return "", false
			}
			align := ""
			if name == "aligned" || name == "align" || name == "split" || name == "eqnarray" || name == "alignat" {
				if col%2 == 0 {
					align = ` style="text-align:right;padding-right:0"`
				} else {
					align = ` style="text-align:left;padding-left:0"`
				}
			} else if name == "cases" || name == "dcases" {
				align = ` style="text-align:left"`
			}
			b.WriteString("<mtd" + align + ">" + cell + "</mtd>")
			if p.pos < len(p.src) && p.src[p.pos] == '&' {
				p.pos++
				continue
			}
			break
		}
		b.WriteString("</mtr>")
		if strings.HasPrefix(p.src[p.pos:], `\\`) {
			p.pos += 2
			// \\[2pt]
			p.skipSpace()
			if p.pos < len(p.src) && p.src[p.pos] == '[' {
				if e := strings.IndexByte(p.src[p.pos:], ']'); e >= 0 {
					p.pos += e + 1
				}
			}
			continue
		}
		if p.peekCmd() == "end" {
			p.pos += len(`\end`)
			if _, ok := p.rawArg(); !ok {
				return "", false
			}
			break
		}
		return "", false
	}
	b.WriteString("</mtable>")
	return "<mrow>" + stretchy(open) + b.String() + stretchy(closing) + "</mrow>", true
}

var mathAttrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\n", " ")

// escAttrMath escapes a formula's TeX for its alttext: as escAttr, but
// apostrophes (primes) kept and lines joined.
func escAttrMath(s string) string { return mathAttrEscaper.Replace(s) }

// alphabet gives a letter in the blackboard, calligraphic or fraktur
// alphabet (Unicode's mathematical letters).
func alphabet(cmd string, r rune) (string, bool) {
	upper, lower := r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z'
	switch cmd {
	case "mathbb", "Bbb":
		if v, ok := map[rune]string{'C': "ℂ", 'H': "ℍ", 'N': "ℕ", 'P': "ℙ", 'Q': "ℚ", 'R': "ℝ", 'Z': "ℤ"}[r]; ok {
			return v, true
		}
		switch {
		case upper:
			return string(rune(0x1D538 + r - 'A')), true
		case lower:
			return string(rune(0x1D552 + r - 'a')), true
		case r >= '0' && r <= '9':
			return string(rune(0x1D7D8 + r - '0')), true
		}
	case "mathcal", "mathscr":
		if v, ok := map[rune]string{'B': "ℬ", 'E': "ℰ", 'F': "ℱ", 'H': "ℋ", 'I': "ℐ", 'L': "ℒ", 'M': "ℳ", 'R': "ℛ", 'e': "ℯ", 'g': "ℊ", 'o': "ℴ"}[r]; ok {
			return v, true
		}
		switch {
		case upper:
			return string(rune(0x1D49C + r - 'A')), true
		case lower:
			return string(rune(0x1D4B6 + r - 'a')), true
		}
	case "mathfrak":
		if v, ok := map[rune]string{'C': "ℭ", 'H': "ℌ", 'I': "ℑ", 'R': "ℜ", 'Z': "ℨ"}[r]; ok {
			return v, true
		}
		switch {
		case upper:
			return string(rune(0x1D504 + r - 'A')), true
		case lower:
			return string(rune(0x1D51E + r - 'a')), true
		}
	}
	return "", false
}

var texIdent = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ", "eta": "η",
	"theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "omicron": "ο",
	"pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ",
	"phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ",
	"Phi": "Φ", "Psi": "Ψ", "Omega": "Ω", "varGamma": "𝛤", "varDelta": "𝛥", "varOmega": "𝛺",
	"infty": "∞", "partial": "∂", "nabla": "∇", "ell": "ℓ", "hbar": "ℏ", "hslash": "ℏ", "aleph": "ℵ", "beth": "ℶ",
	"emptyset": "∅", "varnothing": "∅", "Re": "ℜ", "Im": "ℑ", "wp": "℘", "imath": "ı", "jmath": "ȷ",
	"R": "ℝ", "N": "ℕ", "Z": "ℤ", "Q": "ℚ", "C": "ℂ", "Complex": "ℂ", "reals": "ℝ", "Reals": "ℝ", "natnums": "ℕ",
	"integers": "ℤ", "rationals": "ℚ", "H": "ℍ",
	"angle": "∠", "triangle": "△", "square": "□", "Box": "□", "degree": "°", "prime": "′", "infin": "∞",
	"bigstar": "★", "clubsuit": "♣", "diamondsuit": "♢", "heartsuit": "♡", "spadesuit": "♠", "top": "⊤", "bot": "⊥",
	"dagger": "†", "ddagger": "‡", "sharp": "♯", "flat": "♭", "natural": "♮", "checkmark": "✓", "S": "§", "P": "¶",
	"Alpha": "Α", "Beta": "Β", "Epsilon": "Ε", "Zeta": "Ζ", "Eta": "Η", "Iota": "Ι", "Kappa": "Κ", "Mu": "Μ", "Nu": "Ν",
	"Omicron": "Ο", "Rho": "Ρ", "Tau": "Τ", "Chi": "Χ", "blacksquare": "■", "complement": "∁", "Diamond": "◇",
	"%": "%", "$": "$", "#": "#", "_": "_", "&": "&amp;", "copyright": "©", "pounds": "£", "euro": "€",
}

var texOp = map[string]string{
	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←", "Rightarrow": "⇒", "Leftarrow": "⇐", "leftrightarrow": "↔",
	"Leftrightarrow": "⇔", "iff": "⟺", "implies": "⟹", "impliedby": "⟸", "mapsto": "↦", "longmapsto": "⟼",
	"longrightarrow": "⟶", "longleftarrow": "⟵", "Longrightarrow": "⟹", "Longleftarrow": "⟸", "longleftrightarrow": "⟷",
	"Longleftrightarrow": "⟺", "uparrow": "↑", "downarrow": "↓", "updownarrow": "↕", "Uparrow": "⇑", "Downarrow": "⇓",
	"nearrow": "↗", "searrow": "↘", "nwarrow": "↖", "swarrow": "↙", "hookrightarrow": "↪", "hookleftarrow": "↩",
	"rightleftharpoons": "⇌", "leftrightharpoons": "⇋", "rightharpoonup": "⇀", "twoheadrightarrow": "↠",
	"in": "∈", "notin": "∉", "ni": "∋", "owns": "∋", "cdot": "⋅", "centerdot": "⋅", "times": "×", "div": "÷", "pm": "±", "mp": "∓",
	"leq": "≤", "le": "≤", "geq": "≥", "ge": "≥", "leqslant": "⩽", "geqslant": "⩾", "neq": "≠", "ne": "≠", "approx": "≈",
	"equiv": "≡", "sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝", "doteq": "≐", "asymp": "≍", "ll": "≪", "gg": "≫",
	"prec": "≺", "succ": "≻", "preceq": "⪯", "succeq": "⪰", "lesssim": "≲", "gtrsim": "≳", "approxeq": "≊", "triangleq": "≜",
	"cdots": "⋯", "ldots": "…", "dots": "…", "dotsc": "…", "dotsb": "⋯", "dotsm": "⋯", "dotsi": "⋯", "vdots": "⋮", "ddots": "⋱",
	"subset": "⊂", "subseteq": "⊆", "supset": "⊃", "supseteq": "⊇", "subsetneq": "⊊", "supsetneq": "⊋", "sqsubseteq": "⊑",
	"cup": "∪", "cap": "∩", "setminus": "∖", "smallsetminus": "∖", "forall": "∀", "exists": "∃", "nexists": "∄",
	"neg": "¬", "lnot": "¬", "wedge": "∧", "land": "∧", "vee": "∨", "lor": "∨", "oplus": "⊕", "ominus": "⊖", "otimes": "⊗",
	"odot": "⊙", "oslash": "⊘", "circ": "∘", "bullet": "∙", "star": "⋆", "ast": "∗", "perp": "⊥", "parallel": "∥",
	"nparallel": "∦", "mid": "∣", "nmid": "∤", "|": "‖", "Vert": "‖", "vert": "|", "lvert": "|", "rvert": "|", "lVert": "‖", "rVert": "‖",
	"langle": "⟨", "rangle": "⟩", "lang": "⟨", "rang": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
	"{": "{", "}": "}", "lbrace": "{", "rbrace": "}", "lbrack": "[", "rbrack": "]", "colon": ":", "vdash": "⊢", "dashv": "⊣",
	"models": "⊨", "therefore": "∴", "because": "∵", "lt": "&lt;", "gt": "&gt;", "wr": "≀", "amalg": "⨿", "uplus": "⊎",
	"sqcup": "⊔", "sqcap": "⊓", "diamond": "⋄", "bigtriangleup": "△", "bigtriangledown": "▽", "triangleleft": "◁",
	"triangleright": "▷", "lhd": "⊲", "rhd": "⊳", "unlhd": "⊴", "unrhd": "⊵", "bowtie": "⋈", "smile": "⌣", "frown": "⌢",
	"cdotp": "⋅", "ldotp": ".", "nleq": "≰", "ngeq": "≱", "nsim": "≁", "ncong": "≇", "nsubseteq": "⊈", "nsupseteq": "⊉",
	"lessgtr": "≶", "leftharpoonup": "↼", "circlearrowleft": "↺", "circlearrowright": "↻", "divides": "∣", "And": "&amp;",
	"or": "∨", "and": "∧", "rarr": "→", "larr": "←", "lrarr": "↔", "harr": "↔", "Rarr": "⇒", "Larr": "⇐", "Harr": "⇔",
	"isin": "∈", "exist": "∃", "bull": "∙", "plusmn": "±", "nrightarrow": "↛", "nleftarrow": "↚", "nleftrightarrow": "↮",
	"nRightarrow": "⇏", "Updownarrow": "⇕", "vDash": "⊨", "leqq": "≦", "geqq": "≧", "pitchfork": "⋔", "rightrightarrows": "⇉",
	"leftleftarrows": "⇇", "boxplus": "⊞", "boxtimes": "⊠", "rightsquigarrow": "⇝", "dotso": "…", "veebar": "⊻",
	"circledcirc": "⊚", "sub": "⊂", "sube": "⊆", "supe": "⊇", "empty": "∅",
	"backslash": "∖", "surd": "√", "sqsupseteq": "⊒", "dotplus": "∔", "ltimes": "⋉", "rtimes": "⋊", "between": "≬",
}

var texLarge = map[string]string{
	"sum": "∑", "prod": "∏", "coprod": "∐", "int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮", "bigcup": "⋃", "bigcap": "⋂",
	"bigoplus": "⨁", "bigotimes": "⨂", "bigodot": "⨀", "bigvee": "⋁", "bigwedge": "⋀", "biguplus": "⨄", "bigsqcup": "⨆",
	"intop": "∫", "smallint": "∫", "oiint": "∯",
}

var texFunc = map[string]bool{
	"sin": true, "cos": true, "tan": true, "cot": true, "sec": true, "csc": true, "arcsin": true, "arccos": true, "arctan": true,
	"sinh": true, "cosh": true, "tanh": true, "coth": true, "log": true, "ln": true, "lg": true, "exp": true, "lim": true,
	"max": true, "min": true, "sup": true, "inf": true, "det": true, "dim": true, "ker": true, "deg": true, "gcd": true,
	"arg": true, "Pr": true, "hom": true, "limsup": true, "liminf": true, "sgn": true, "argmax": true, "argmin": true,
	"tr": true, "Tr": true, "rank": true, "erf": true, "lcm": true, "sech": true, "csch": true, "arcsec": true, "arccot": true,
}

var texSpace = map[string]string{
	",": "0.17em", ":": "0.22em", ">": "0.22em", ";": "0.28em", " ": "0.33em", "quad": "1em", "qquad": "2em",
	"!": "0", "enspace": "0.5em", "thinspace": "0.17em", "medspace": "0.22em", "thickspace": "0.28em", "negthinspace": "0",
	"space": "0.33em", "nobreakspace": "0.33em",
}

var texIgnore = map[string]bool{
	"displaystyle": true, "textstyle": true, "scriptstyle": true, "scriptscriptstyle": true, "nonumber": true, "notag": true,
	"mathstrut": true, "strut": true, "limits": true, "nolimits": true, "relax": true, "allowbreak": true, "nobreak": true,
	"left.": true, "normalsize": true, "small": true, "large": true, "Large": true, "huge": true, "tiny": true,
}

var texAccent = map[string]string{
	"hat": "^", "widehat": "^", "bar": "¯", "overline": "‾", "vec": "→", "dot": "˙", "ddot": "¨", "tilde": "~",
	"widetilde": "~", "overrightarrow": "→", "overleftarrow": "←", "check": "ˇ", "breve": "˘", "acute": "´", "grave": "`",
	"mathring": "˚",
}
