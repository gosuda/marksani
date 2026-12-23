package termmath

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
	"github.com/gosuda/marksani/math"
)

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

type reader struct{ verdict Verdict }

func Linearize(formula *math.Formula) Reading {
	r := reader{verdict: Exact}
	result := r.list(formula.Body)
	if formula.Tag != nil || result.text == "" {
		return Fallback(formula.Source)
	}
	return Reading{Text: result.text, Cells: Cells(result.text), Verdict: r.verdict}
}

func Fallback(source string) Reading {
	text := printable(source)
	return Reading{Text: text, Cells: Cells(text), Verdict: Cannot}
}

func Cells(text string) int {
	return displaywidth.Options{}.String(text)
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

type row struct {
	out      strings.Builder
	previous rune
	result   fragment
}

func (r *reader) list(nodes []math.Node) fragment {
	if single, count := visible(nodes); count == 1 {
		return r.node(single)
	}
	joined := row{result: fragment{compound: true}}
	for _, n := range nodes {
		if invisible(n) {
			continue
		}
		f := r.node(n)
		if f.text == "" {
			return f
		}
		joined.add(f)
	}
	joined.result.text = joined.out.String()
	return joined.result
}

func visible(nodes []math.Node) (single math.Node, count int) {
	for _, n := range nodes {
		if !invisible(n) {
			single, count = n, count+1
		}
	}
	return single, count
}

func invisible(n math.Node) bool {
	switch n := n.(type) {
	case *math.Space, *math.StyleChange:
		return true
	case *math.Text:
		return n.Value == ""
	}
	return false
}

func (j *row) add(f fragment) {
	text := f.text
	if strings.Contains(text, "/") && f.compound {
		text = f.grouped()
		f.startsOperator, f.endsOperator = false, false
	}
	first, _ := utf8.DecodeRuneInString(text)
	switch {
	case j.out.Len() == 0:
		j.result.startsOperator = f.startsOperator
	case operatorBoundary(j.result, f, j.previous, first):
		j.out.WriteByte(' ')
	}
	j.out.WriteString(text)
	j.previous, _ = utf8.DecodeLastRuneInString(text)
	j.result.endsOperator = f.endsOperator
}

func (r *reader) node(n math.Node) fragment {
	switch n := n.(type) {
	case *math.Symbol, *math.Number, *math.Text, *math.Operator:
		return leaf(n)
	case *math.Group:
		return r.list(n.Body)
	case *math.Scripts:
		return r.scripts(n)
	case *math.Fraction:
		return r.fraction(n)
	case *math.Radical:
		return r.radical(n)
	case *math.Fence:
		return r.fence(n)
	}
	return fragment{}
}

func leaf(n math.Node) fragment {
	switch n := n.(type) {
	case *math.Symbol:
		return spelling(n.Command, n.Value)
	case *math.Operator:
		return spelling(n.Command, n.Value)
	case *math.Number:
		return atom(n.Digits)
	case *math.Text:
		return atom(n.Value)
	}
	return fragment{}
}

func spelling(command string, value rune) fragment {
	if command == "" {
		return atom(string(value))
	}
	text := symbols[command]
	operator := text != "" && text == command
	return fragment{text: text, startsOperator: operator, endsOperator: operator}
}

func unsafeAtom(ch rune) bool { return ch == '/' || unsafeText(ch) }

func unsafeText(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }

func atom(value string) fragment {
	if utf8.ValidString(value) && strings.IndexFunc(value, unsafeAtom) < 0 {
		return fragment{text: value, compound: strings.ContainsAny(value, "+-−*=<>±×÷, ")}
	}
	return fragment{}
}

func operatorBoundary(left, right fragment, previous, first rune) bool {
	return left.endsOperator && (unicode.IsLetter(first) || unicode.IsNumber(first)) ||
		right.startsOperator && (unicode.IsLetter(previous) || unicode.IsNumber(previous))
}

func group(f fragment) fragment {
	if f.text == "" {
		return f
	}
	return fragment{text: "(" + f.text + ")"}
}

func (r *reader) scripts(n *math.Scripts) fragment {
	base := r.node(n.Base)
	if _, braced := n.Base.(*math.Group); braced {
		base = group(base)
	}
	if base.text == "" {
		return base
	}
	if n.Primes > 0 {
		base = fragment{text: base.grouped() + primes(n.Primes), startsOperator: base.startsOperator, endsOperator: base.endsOperator}
	}
	if n.Sub != nil {
		base = r.script(base, r.list(n.Sub.Body), "_", sub)
	}
	if n.Sup != nil {
		base = r.script(base, r.list(n.Sup.Body), "^", super)
	}
	return base
}

var primeMarks = [...]rune{'′', '″', '‴', '⁗'}

func primes(count int) string {
	if count <= len(primeMarks) {
		return string(primeMarks[count-1])
	}
	return strings.Repeat("′", count)
}

func (r *reader) script(a, b fragment, mark string, glyphs map[rune]rune) fragment {
	if a.text == "" || b.text == "" {
		return fragment{}
	}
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

func (r *reader) fraction(n *math.Fraction) fragment {
	numerator, denominator := r.list(n.Numerator), r.list(n.Denominator)
	if n.Command == "binom" || numerator.text == "" || denominator.text == "" {
		return fragment{}
	}
	r.verdict = Approximate
	return fragment{text: numerator.grouped() + "/" + denominator.grouped(), compound: true}
}

func (r *reader) radical(n *math.Radical) fragment {
	body := r.list(n.Body)
	if body.text == "" {
		return fragment{}
	}
	if n.Index == nil {
		return fragment{text: "√(" + body.text + ")"}
	}
	index := r.list(n.Index.Body)
	if index.text == "" {
		return fragment{}
	}
	r.verdict = Approximate
	return fragment{text: "root(" + index.rootArgument() + "," + body.rootArgument() + ")"}
}

func (r *reader) fence(n *math.Fence) fragment {
	if n.Left.Value != '(' || n.Right.Value != ')' || len(n.Segments) != 1 {
		return fragment{}
	}
	return group(r.list(n.Segments[0]))
}

func printable(source string) string {
	if utf8.ValidString(source) && strings.IndexFunc(source, unsafeText) < 0 {
		return source
	}
	var out strings.Builder
	for len(source) > 0 {
		r, size := utf8.DecodeRuneInString(source)
		if strings.HasPrefix(source, "\r\n") {
			size = 2
		}
		out.WriteRune(printableRune(r, size))
		source = source[size:]
	}
	return out.String()
}

func printableRune(r rune, size int) rune {
	switch {
	case unicode.IsSpace(r):
		return ' '
	case r == utf8.RuneError && size == 1, unsafeText(r):
		return utf8.RuneError
	}
	return r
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
		"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε", "zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ", "lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "omicron": "ο", "pi": "π", "varpi": "ϖ", "rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ", "phi": "ϕ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
		"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π", "Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
		"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "⋅", "sum": "∑", "prod": "∏", "int": "∫", "oint": "∮", "partial": "∂", "nabla": "∇", "infty": "∞", "to": "→", "rightarrow": "→", "leftarrow": "←", "Rightarrow": "⇒", "leftrightarrow": "↔", "iff": "⇔", "Leftrightarrow": "⇔", "le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "ne": "≠", "neq": "≠", "approx": "≈", "equiv": "≡", "in": "∈", "notin": "∉", "subset": "⊂", "subseteq": "⊆", "cup": "∪", "cap": "∩", "forall": "∀", "exists": "∃", "emptyset": "∅", "land": "∧", "lor": "∨", "neg": "¬", "lim": "lim", "sin": "sin", "cos": "cos", "tan": "tan", "log": "log", "ln": "ln",
	}
)
