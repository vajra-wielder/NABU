package wikitext

import (
	"strings"
	"unicode"
)

// ceToMathML writes chemistry in mhchem's notation (\ce{...} and <chem>)
// as MathML: H2O with its 2 lowered, SO4^2- with its charge raised,
// 2H2 + O2 -> 2H2O with its coefficients and arrows (labelled ones too:
// ->[heat]), ^{239}_{94}Pu with its mass and atomic numbers before it.
func ceToMathML(src string) (string, bool) {
	var out []string // finished pieces
	src = strings.TrimSpace(src)
	i := 0
	atStart := true // at the start of a term: digits are a coefficient
	last := func() (string, bool) {
		if len(out) == 0 {
			return "", false
		}
		v := out[len(out)-1]
		out = out[:len(out)-1]
		return v, true
	}
	// readScript reads what follows ^ or _: {group} or a run of digits and signs.
	readScript := func() (string, bool) {
		if i < len(src) && src[i] == '{' {
			e := strings.IndexByte(src[i:], '}')
			if e < 0 {
				return "", false
			}
			v := src[i+1 : i+e]
			i += e + 1
			return v, true
		}
		j := i
		for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '+' || src[j] == '-' || src[j] == '.') {
			j++
		}
		if j == i {
			return "", false
		}
		v := src[i:j]
		i = j
		return v, true
	}
	charge := func(v string) string {
		return "<mrow><mn>" + escText(strings.Map(func(r rune) rune {
			if r == '-' {
				return '−'
			}
			return r
		}, strings.TrimRight(v, "+-"))) + "</mn><mo>" + strings.Replace(strings.TrimLeft(v, "0123456789"), "-", "−", -1) + "</mo></mrow>"
	}
	for i < len(src) {
		c := src[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n':
			i++
			atStart = true
			continue
		case strings.HasPrefix(src[i:], "->") || strings.HasPrefix(src[i:], "<=>") || strings.HasPrefix(src[i:], "<->") ||
			strings.HasPrefix(src[i:], "<-") || strings.HasPrefix(src[i:], "<=>>") || strings.HasPrefix(src[i:], "<<=>"):
			arrow, n := "→", 2
			switch {
			case strings.HasPrefix(src[i:], "<=>"):
				arrow, n = "⇌", 3
			case strings.HasPrefix(src[i:], "<->"):
				arrow, n = "↔", 3
			case strings.HasPrefix(src[i:], "<-"):
				arrow, n = "←", 2
			}
			i += n
			// ->[above][below]
			var labels []string
			for len(labels) < 2 && i < len(src) && src[i] == '[' {
				depth, j := 0, i
				for ; j < len(src); j++ {
					if src[j] == '[' {
						depth++
					} else if src[j] == ']' {
						depth--
						if depth == 0 {
							break
						}
					}
				}
				if j >= len(src) {
					return "", false
				}
				lab := src[i+1 : j]
				i = j + 1
				m, ok := TexToMathML(lab, false)
				if !ok {
					m, ok = ceToMathML(lab)
					if !ok {
						return "", false
					}
				} else {
					m = strings.TrimSuffix(strings.SplitN(m, "<mrow>", 2)[1], "</mrow></math>")
				}
				labels = append(labels, "<mrow>"+m+"</mrow>")
			}
			mo := `<mo stretchy="true" lspace="0.3em" rspace="0.3em">` + arrow + "</mo>"
			switch len(labels) {
			case 0:
				out = append(out, mo)
			case 1:
				out = append(out, "<mover>"+mo+labels[0]+"</mover>")
			default:
				out = append(out, "<munderover>"+mo+labels[1]+labels[0]+"</munderover>")
			}
			atStart = true
			continue
		case c == '^' || c == '_':
			i++
			v, ok := readScript()
			if !ok {
				return "", false
			}
			if atStart {
				// before an element: its mass (^) and atomic (_) numbers
				sup, sub := "", ""
				if c == '^' {
					sup = v
				} else {
					sub = v
				}
				if i < len(src) && (src[i] == '^' || src[i] == '_') {
					c2 := src[i]
					i++
					v2, ok := readScript()
					if !ok {
						return "", false
					}
					if c2 == '^' {
						sup = v2
					} else {
						sub = v2
					}
				}
				el, n := element(src[i:])
				if n == 0 {
					return "", false
				}
				i += n
				out = append(out, `<mmultiscripts><mi mathvariant="normal">`+escText(el)+`</mi><mprescripts/>`+
					scriptOrNone(sub)+scriptOrNone(sup)+"</mmultiscripts>")
				atStart = false
				continue
			}
			base, ok := last()
			if !ok {
				return "", false
			}
			tag := "msup"
			sv := charge(v)
			if c == '_' {
				tag, sv = "msub", "<mn>"+escText(v)+"</mn>"
			}
			out = append(out, "<"+tag+">"+base+sv+"</"+tag+">")
			continue
		case c >= '0' && c <= '9':
			j := i
			for j < len(src) && (src[j] >= '0' && src[j] <= '9' || src[j] == '.' || src[j] == '/') {
				j++
			}
			n := src[i:j]
			i = j
			if atStart {
				out = append(out, "<mn>"+escText(n)+"</mn>")
				continue
			}
			base, ok := last()
			if !ok {
				return "", false
			}
			// a charge right after: Fe3+? no: the digits are a count; charges come with ^
			out = append(out, "<msub>"+base+"<mn>"+escText(n)+"</mn></msub>")
			continue
		case (c == '+' || c == '-') && !atStart && (i+1 == len(src) || strings.ContainsRune(" )]}", rune(src[i+1]))):
			// H+ , OH- : a charge
			i++
			base, ok := last()
			if !ok {
				return "", false
			}
			out = append(out, "<msup>"+base+"<mo>"+strings.Replace(string(c), "-", "−", 1)+"</mo></msup>")
			continue
		case c == '+':
			i++
			out = append(out, "<mo>+</mo>")
			atStart = true
			continue
		case c == '=' || c == '#':
			// bonds
			i++
			out = append(out, map[byte]string{'=': "<mo>=</mo>", '#': "<mo>≡</mo>"}[c])
			continue
		case c == '-':
			i++
			out = append(out, "<mo>−</mo>")
			continue
		case c == '*' || c == '.' && i+1 < len(src) && src[i+1] != ' ':
			i++
			out = append(out, "<mo>⋅</mo>")
			atStart = true
			continue
		case c == '(' || c == ')' || c == '[' || c == ']' || c == '{' || c == '}':
			i++
			ch := string(c)
			if c == '{' || c == '}' {
				continue // grouping only
			}
			out = append(out, `<mo stretchy="false">`+ch+"</mo>")
			if c == '(' || c == '[' {
				atStart = false // (aq), [H+]: not a coefficient inside
			}
			continue
		case c == '\\':
			// TeX inside: \gamma, \alpha...
			j := i + 1
			for j < len(src) && isLetter(src[j]) {
				j++
			}
			m, ok := TexToMathML(src[i:j], false)
			if !ok {
				return "", false
			}
			i = j
			out = append(out, strings.TrimSuffix(strings.SplitN(m, "<mrow>", 2)[1], "</mrow></math>"))
			atStart = false
			continue
		case c == ',' || c == ';' || c == ':':
			i++
			out = append(out, "<mo>"+string(c)+"</mo>")
			continue
		}
		el, n := element(src[i:])
		if n == 0 {
			return "", false
		}
		i += n
		out = append(out, `<mi mathvariant="normal">`+escText(el)+"</mi>")
		atStart = false
	}
	if len(out) == 0 {
		return "", false
	}
	return "<mrow>" + strings.Join(out, "") + "</mrow>", true
}

// element reads an element symbol (Fe), or a word (aq, heat), or a letter.
func element(s string) (string, int) {
	if s == "" {
		return "", 0
	}
	r := rune(s[0])
	if !unicode.IsLetter(r) {
		return "", 0
	}
	j := 1
	if unicode.IsUpper(r) {
		for j < len(s) && s[j] >= 'a' && s[j] <= 'z' && j < 3 {
			j++
		}
		return s[:j], j
	}
	for j < len(s) && s[j] >= 'a' && s[j] <= 'z' {
		j++
	}
	return s[:j], j
}

func scriptOrNone(v string) string {
	if v == "" {
		return "<none/>"
	}
	return "<mn>" + escText(v) + "</mn>"
}

// ChemToMathML writes a <chem> or <ce> formula as a whole MathML formula.
func ChemToMathML(src string, display bool) (string, bool) {
	m, ok := ceToMathML(src)
	if !ok {
		return "", false
	}
	mode := "inline"
	if display {
		mode = "block"
	}
	return `<math display="` + mode + `" alttext="` + escAttrMath(src) + `">` + m + `</math>`, true
}
