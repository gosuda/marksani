package termmath

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
)

type Verdict uint8

const (
	Exact Verdict = iota + 1
	Approximate
	Cannot
)

type Reading struct {
	Text    string
	Cells   int
	Verdict Verdict
}

type Expression interface {
	Parts() (kind, value string, children []Expression)
}

func Cells(s string) int {
	return displaywidth.Options{EastAsianWidth: false}.String(s)
}

func Linearize(source string, root Expression) Reading {
	raw := Reading{Text: source, Cells: Cells(source), Verdict: Cannot}
	if root == nil {
		return raw
	}
	out := render(root, 0)
	if out.verdict == Cannot || out.text == "" {
		return raw
	}
	return Reading{Text: out.text, Cells: Cells(out.text), Verdict: out.verdict}
}

const maxTreeDepth = 64

type fragment struct {
	text                         string
	verdict                      Verdict
	compound                     bool
	sup, sub                     bool
	startsOperator, endsOperator bool
}

func fail() fragment { return fragment{verdict: Cannot} }

func worst(a, b Verdict) Verdict {
	if a > b {
		return a
	}
	return b
}

func render(node Expression, depth int) fragment {
	if node == nil || depth > maxTreeDepth {
		return fail()
	}
	kind, value, children := node.Parts()
	if len(children) == 0 {
		return leaf(kind, value)
	}
	parts := make([]fragment, len(children))
	grade := Exact
	for i, child := range children {
		parts[i] = render(child, depth+1)
		if parts[i].verdict == Cannot {
			return fail()
		}
		grade = worst(grade, parts[i].verdict)
	}
	return combine(kind, parts, grade)
}

func combine(kind string, parts []fragment, grade Verdict) fragment {
	switch kind {
	case "row":
		return join(parts, grade)
	case "group":
		if len(parts) == 1 {
			return fragment{text: "(" + parts[0].text + ")", verdict: grade}
		}
	case "fraction":
		if len(parts) == 2 {
			return fraction(parts[0], parts[1], grade)
		}
	case "root":
		return radical(parts, grade)
	case "sup":
		if len(parts) == 2 {
			return script(parts[0], parts[1], grade, super, "^", true)
		}
	case "sub":
		if len(parts) == 2 {
			return script(parts[0], parts[1], grade, sub, "_", false)
		}
	}
	return fail()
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

func isWordOperator(name string) bool {
	return name != "" && (name[0] >= 'A' && name[0] <= 'Z' || name[0] >= 'a' && name[0] <= 'z')
}

func leaf(kind, value string) fragment {
	switch kind {
	case "symbol":
		name := strings.TrimPrefix(value, `\`)
		text := symbols[name]
		operator := text != "" && text == name && isWordOperator(name)
		return fragment{text: text, startsOperator: operator, endsOperator: operator}
	case "operator":
		if validOperator(value) {
			return fragment{text: value, startsOperator: true, endsOperator: true}
		}
	case "atom":
		if validAtom(value) {
			return fragment{text: value, compound: strings.ContainsAny(value, "+-−*=<>±×÷, ")}
		}
	}
	return fail()
}

func join(parts []fragment, grade Verdict) fragment {
	var out strings.Builder
	compound := false
	for i, part := range parts {
		if i > 0 && needsOperatorSpace(parts[i-1], part) {
			out.WriteByte(' ')
			compound = true
		}
		out.WriteString(part.text)
		compound = compound || part.compound
	}
	return fragment{
		text:           out.String(),
		verdict:        grade,
		compound:       compound,
		startsOperator: parts[0].startsOperator,
		endsOperator:   parts[len(parts)-1].endsOperator,
	}
}

func needsOperatorSpace(left, right fragment) bool {
	if left.endsOperator && startsOperand(right.text) {
		return true
	}
	return right.startsOperator && endsOperand(left.text)
}

func startsOperand(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return operandBoundary(r)
}

func endsOperand(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	return operandBoundary(r)
}

func operandBoundary(r rune) bool {
	return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsNumber(r))
}

func groupOperand(part fragment) string {
	if part.compound || part.sup || part.sub {
		return "(" + part.text + ")"
	}
	return part.text
}

func fraction(num, den fragment, grade Verdict) fragment {
	return fragment{
		text:     groupOperand(num) + "/" + groupOperand(den),
		verdict:  worst(grade, Approximate),
		compound: true,
	}
}

func radical(parts []fragment, grade Verdict) fragment {
	if len(parts) == 1 {
		body := parts[0].text
		if utf8.RuneCountInString(body) > 1 {
			body = "(" + body + ")"
		}
		return fragment{text: "√" + body, verdict: grade}
	}
	if len(parts) == 2 {
		return fragment{
			text:    "root(" + commaSafe(parts[0]) + "," + commaSafe(parts[1]) + ")",
			verdict: worst(grade, Approximate),
		}
	}
	return fail()
}

func commaSafe(part fragment) string {
	if strings.ContainsRune(part.text, ',') {
		return "(" + part.text + ")"
	}
	return part.text
}

func script(base, arg fragment, grade Verdict, table map[rune]rune, mark string, isSup bool) fragment {
	target := groupScript(base, isSup)
	mapped, ok := translate(arg.text, table)
	out := fragment{verdict: grade, sup: base.sup || isSup, sub: base.sub || !isSup, startsOperator: base.startsOperator}
	if ok && mapped != "" {
		out.text = target + mapped
		return out
	}
	out.text = target + mark + "{" + arg.text + "}"
	out.verdict = worst(grade, Approximate)
	return out
}

func groupScript(base fragment, isSup bool) string {
	if base.compound || base.endsOperator || (isSup && base.sup) || (!isSup && base.sub) {
		return "(" + base.text + ")"
	}
	return base.text
}

func translate(s string, table map[rune]rune) (string, bool) {
	var out strings.Builder
	for _, r := range s {
		m, ok := table[r]
		if !ok {
			return "", false
		}
		out.WriteRune(m)
	}
	return out.String(), true
}

func alphabet(from, to string) map[rune]rune {
	src := []rune(from)
	dst := []rune(to)
	m := make(map[rune]rune, len(src))
	for i, r := range src {
		m[r] = dst[i]
	}
	return m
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
