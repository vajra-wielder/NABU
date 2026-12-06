package wikitext

// TeX's symbols as MathML: letters, operators, large operators, function
// names, spaces and accents, for texmath.go.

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
