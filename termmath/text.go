package termmath

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
)

type Expression interface {
	Parts() (kind, value string, children []Expression)
}

type Verdict uint8

const (
	Cannot Verdict = iota
	Approximate
	Exact
)

type Reading struct {
	Text    string
	Cells   int
	Verdict Verdict
}

type reader struct {
	remaining int
	verdict   Verdict
}

func Linearize(source string, expression Expression) Reading {
	r := reader{4096, Exact}
	text := source
	if expression != nil {
		result := r.read(expression, 0)
		if result.text == "" {
			r.verdict = Cannot
		} else {
			text = result.text
		}
	}
	return Reading{text, displaywidth.Options{}.String(text), r.verdict}
}

type fragment struct {
	text                         string
	compound                     bool
	sup, sub                     bool
	startsOperator, endsOperator bool
}

func (f fragment) grouped() string {
	if f.compound {
		return "(" + f.text + ")"
	}
	return f.text
}

func (f fragment) rootArgument() string {
	if strings.Contains(f.text, ",") {
		return f.grouped()
	}
	return f.text
}

func (r *reader) read(e Expression, depth int) fragment {
	if depth >= 32 || e == nil || r.remaining <= 0 {
		return fragment{}
	}
	kind, value, children := e.Parts()
	if len(kind) > 16 || len(value) >= r.remaining {
		return fragment{}
	}
	r.remaining -= 1 + len(value)
	if len(children) > r.remaining {
		return fragment{}
	}
	return r.node(kind, value, children, depth)
}

func (r *reader) node(kind, value string, children []Expression, depth int) fragment {
	if len(children) == 0 {
		return leaf(kind, value)
	}
	if kind == "row" {
		return r.row(children, depth+1)
	}
	if len(children) > 2 {
		return fragment{}
	}
	first := r.read(children[0], depth+1)
	if first.text == "" {
		return fragment{}
	}
	if len(children) == 1 {
		return unary(kind, first)
	}
	return r.binary(kind, first, r.read(children[1], depth+1))
}

func unsafeAtom(ch rune) bool {
	return ch == '/' || unicode.In(ch, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp)
}

func validAtom(value string) bool {
	return utf8.ValidString(value) && strings.IndexFunc(value, unsafeAtom) < 0
}

func validOperator(value string) bool {
	return value != "" && validAtom(value)
}

func isWordOperator(text string) bool {
	return text != "" && (text[0] >= 'A' && text[0] <= 'Z' || text[0] >= 'a' && text[0] <= 'z')
}

func leaf(kind, value string) fragment {
	switch kind {
	case "symbol":
		name := strings.TrimPrefix(value, `\`)
		text := symbols[name]
		op := isWordOperator(text)
		return fragment{text: text, startsOperator: op, endsOperator: op}
	case "operator":
		if validOperator(value) {
			return fragment{text: value, startsOperator: true, endsOperator: true}
		}
	case "atom":
		if validAtom(value) {
			return fragment{text: value, compound: strings.ContainsAny(value, "+-−*=<>±×÷, ")}
		}
	}
	return fragment{}
}

func operatorBoundary(left, right fragment, previous, first rune) bool {
	return left.endsOperator && (unicode.IsLetter(first) || unicode.IsNumber(first)) ||
		right.startsOperator && (unicode.IsLetter(previous) || unicode.IsNumber(previous))
}

func (r *reader) row(children []Expression, depth int) fragment {
	var out strings.Builder
	var previous rune
	result := fragment{compound: true}
	for _, e := range children {
		f := r.read(e, depth)
		if f.text == "" || len(children) == 1 {
			return f
		}
		text := f.text
		if strings.Contains(text, "/") && f.compound {
			text = f.grouped()
			f.startsOperator, f.endsOperator = false, false
		}
		first, _ := utf8.DecodeRuneInString(text)
		if out.Len() == 0 {
			result.startsOperator = f.startsOperator
		} else if operatorBoundary(result, f, previous, first) {
			out.WriteByte(' ')
		}
		out.WriteString(text)
		previous, _ = utf8.DecodeLastRuneInString(text)
		result.endsOperator = f.endsOperator
	}
	result.text = out.String()
	return result
}

func unary(kind string, f fragment) fragment {
	switch kind {
	case "root":
		return fragment{text: "√(" + f.text + ")"}
	case "group":
		return fragment{text: "(" + f.text + ")"}
	}
	return fragment{}
}

func (r *reader) binary(kind string, a, b fragment) fragment {
	if b.text == "" {
		return fragment{}
	}
	switch kind {
	case "fraction":
		r.verdict = Approximate
		return fragment{text: a.grouped() + "/" + b.grouped(), compound: true}
	case "root":
		r.verdict = Approximate
		return fragment{text: "root(" + a.rootArgument() + "," + b.rootArgument() + ")"}
	case "sup":
		return r.script(a, b, "^", super)
	case "sub":
		return r.script(a, b, "_", sub)
	}
	return fragment{}
}

func (r *reader) script(a, b fragment, mark string, glyphs map[rune]rune) fragment {
	result := fragment{sup: a.sup, sub: a.sub}
	if mark == "^" {
		if a.sup {
			return fragment{}
		}
		result.sup = true
	} else {
		if a.sub {
			return fragment{}
		}
		result.sub = true
	}
	if !a.compound {
		result.startsOperator, result.endsOperator = a.startsOperator, a.endsOperator
	}
	var out strings.Builder
	out.WriteString(a.grouped())
	for _, ch := range b.text {
		glyph, ok := glyphs[ch]
		if !ok {
			r.verdict = Approximate
			result.text = a.grouped() + mark + "(" + b.text + ")"
			return result
		}
		out.WriteRune(glyph)
	}
	result.text = out.String()
	return result
}

func alphabet(from, to string) map[rune]rune {
	result := make(map[rune]rune, len(from))
	for _, letter := range from {
		glyph, n := utf8.DecodeRuneInString(to)
		result[letter] = glyph
		to = to[n:]
	}
	return result
}

var (
	super   = alphabet("0123456789+-−=()abcdefghijklmnoprstuvwxyz", "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁻⁼⁽⁾ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖʳˢᵗᵘᵛʷˣʸᶻ")
	sub     = alphabet("0123456789+-−=()aehijklmnoprstuvxβγρφχ", "₀₁₂₃₄₅₆₇₈₉₊₋₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓᵦᵧᵨᵩᵪ")
	symbols = map[string]string{
		"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "varkappa": "ϰ", "lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "omicron": "ο", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
		"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
		"ne": "≠", "neq": "≠", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "leqslant": "⩽", "geqslant": "⩾", "ll": "≪", "gg": "≫",
		"approx": "≈", "sim": "∼", "simeq": "≃", "cong": "≅", "asymp": "≍", "doteq": "≐", "equiv": "≡", "propto": "∝",
		"prec": "≺", "succ": "≻", "preceq": "⪯", "succeq": "⪰",
		"in": "∈", "notin": "∉", "ni": "∋", "subset": "⊂", "subseteq": "⊆", "subsetneq": "⊊", "supset": "⊃", "supseteq": "⊇", "supsetneq": "⊋",
		"mid": "∣", "parallel": "∥", "perp": "⟂", "models": "⊨",
		"leftarrow": "←", "gets": "←", "rightarrow": "→", "to": "→", "leftrightarrow": "↔",
		"Leftarrow": "⇐", "Rightarrow": "⇒", "Leftrightarrow": "⇔", "iff": "⇔",
		"mapsto": "↦", "longleftarrow": "⟵", "longrightarrow": "⟶", "longleftrightarrow": "⟷",
		"Longleftarrow": "⟸", "Longrightarrow": "⟹", "Longleftrightarrow": "⟺", "longmapsto": "⟼",
		"implies": "⟹", "impliedby": "⟸",
		"uparrow": "↑", "downarrow": "↓", "updownarrow": "↕", "Uparrow": "⇑", "Downarrow": "⇓", "Updownarrow": "⇕",
		"hookleftarrow": "↩", "hookrightarrow": "↪",
		"cup": "∪", "cap": "∩", "setminus": "∖", "emptyset": "∅",
		"land": "∧", "wedge": "∧", "lor": "∨", "vee": "∨", "lnot": "¬", "neg": "¬",
		"forall": "∀", "exists": "∃", "nexists": "∄", "complement": "∁",
		"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "⋅", "ast": "∗", "star": "⋆", "circ": "∘", "bullet": "∙",
		"oplus": "⊕", "ominus": "⊖", "otimes": "⊗", "odot": "⊙",
		"infty": "∞", "partial": "∂", "nabla": "∇", "ell": "ℓ", "hbar": "ℏ", "Re": "ℜ", "Im": "ℑ",
		"aleph": "ℵ", "angle": "∠", "triangle": "△", "prime": "′", "top": "⊤", "bot": "⊥",
		"dots": "…", "ldots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱", "colon": ":",
		"{": "{", "}": "}", "lbrace": "{", "rbrace": "}", "#": "#", "$": "$", "%": "%", "&": "&", "_": "_", "|": "‖",
		"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋", "lceil": "⌈", "rceil": "⌉",
		"vert": "|", "Vert": "‖", "lvert": "|", "rvert": "|", "lVert": "‖", "rVert": "‖", "backslash": `\`,
		"sum": "∑", "prod": "∏", "coprod": "∐", "bigcup": "⋃", "bigcap": "⋂", "bigvee": "⋁", "bigwedge": "⋀",
		"bigoplus": "⨁", "bigotimes": "⨂", "bigodot": "⨀",
		"int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮",
		"sin": "sin", "cos": "cos", "tan": "tan", "cot": "cot", "sec": "sec", "csc": "csc",
		"sinh": "sinh", "cosh": "cosh", "tanh": "tanh", "coth": "coth", "sech": "sech", "csch": "csch",
		"arcsin": "arcsin", "arccos": "arccos", "arctan": "arctan",
		"log": "log", "ln": "ln", "lg": "lg", "exp": "exp",
		"arg": "arg", "deg": "deg", "dim": "dim", "ker": "ker", "hom": "hom",
		"det": "det", "gcd": "gcd", "Pr": "Pr",
		"lim": "lim", "limsup": "lim sup", "liminf": "lim inf", "sup": "sup", "inf": "inf", "max": "max", "min": "min",
	}
)
