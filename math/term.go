package math

import (
	"strings"
	"unicode/utf8"

	"github.com/gosuda/marksani/termmath"
)

type termExpr struct {
	kind     string
	value    string
	children []termmath.Expression
	scripted bool
}

func (e termExpr) Parts() (string, string, []termmath.Expression) {
	return e.kind, e.value, e.children
}

// Term exposes the parsed formula as a read-only termmath.Expression view
// suitable for termmath.Linearize without reparsing TeX.
func (f *Formula) Term() termmath.Expression {
	if f == nil {
		return nil
	}
	if f.Tag != nil {
		return termExpr{kind: "tag"}
	}
	return termNodes(f.Body, "")
}

// TermNode exposes a single parsed AST node as a termmath.Expression view.
func TermNode(n Node) termmath.Expression {
	if n == nil {
		return nil
	}
	out, ok := convertTermNode(n, "")
	if !ok {
		return termExpr{kind: "empty"}
	}
	return out
}

func termNodes(body []Node, alphabet string) termExpr {
	children := make([]termmath.Expression, 0, len(body))
	for _, child := range body {
		if expr, ok := convertTermNode(child, alphabet); ok {
			children = append(children, expr)
		}
	}
	return termExpr{kind: "row", children: children}
}

func nonEmptyRow(body []Node, alphabet string) (termExpr, bool) {
	row := termNodes(body, alphabet)
	if len(row.children) == 0 {
		return termExpr{}, false
	}
	return row, true
}

func convertTermNode(n Node, alphabet string) (termExpr, bool) {
	switch v := n.(type) {
	case *Symbol:
		return termSymbol(v, alphabet), true
	case *Number:
		return termAtom(mapAlphabet(v.Digits, alphabet)), true
	case *Group:
		return nonEmptyRow(v.Body, alphabet)
	case *Scripts:
		return termScripts(v, alphabet), true
	case *Fraction:
		return termFraction(v, alphabet), true
	case *Radical:
		return termRadical(v, alphabet), true
	default:
		return convertCompoundTerm(n, alphabet)
	}
}

func convertCompoundTerm(n Node, alphabet string) (termExpr, bool) {
	switch v := n.(type) {
	case *Operator:
		return termOperator(v), true
	case *Fence:
		return termFence(v, alphabet)
	case *SizedDelimiter:
		return termDelimiter(v.Delimiter)
	case *Accent:
		return termAccent(v, alphabet), true
	case *Alphabet:
		return nonEmptyRow(v.Body, v.Command)
	case *Text:
		return termText(v)
	default:
		return convertLayoutTerm(n)
	}
}

func convertLayoutTerm(n Node) (termExpr, bool) {
	switch v := n.(type) {
	case *Space:
		if v.Amount <= 0 {
			return termExpr{}, false
		}
		return termAtom(" "), true
	case *StyleChange:
		return termExpr{}, false
	case *Environment:
		return termExpr{kind: v.Name}, true
	default:
		return termExpr{kind: "unsupported"}, true
	}
}

func termAtom(s string) termExpr {
	return termExpr{kind: "atom", value: s}
}

func mapAlphabet(s, alphabet string) string {
	if alphabet == "" || alphabet == "mathrm" {
		return s
	}
	var out strings.Builder
	for _, r := range s {
		out.WriteRune(styledRune(r, alphabet))
	}
	return out.String()
}

func termSymbol(v *Symbol, alphabet string) termExpr {
	if alphabet != "" && alphabet != "mathrm" {
		if styled := styledRune(v.Value, alphabet); styled != v.Value {
			return termAtom(string(styled))
		}
	}
	if v.Command != "" {
		return termExpr{kind: "symbol", value: v.Command}
	}
	return termAtom(string(v.Value))
}

func termOperator(v *Operator) termExpr {
	if v.Name != "" {
		return termExpr{kind: "operator", value: v.Name}
	}
	if v.Command != "" {
		return termExpr{kind: "symbol", value: v.Command}
	}
	return termAtom(string(v.Value))
}

func termFraction(v *Fraction, alphabet string) termExpr {
	if v.Command == "binom" {
		return termExpr{kind: "binom"}
	}
	return termExpr{
		kind:     "fraction",
		children: []termmath.Expression{termNodes(v.Numerator, alphabet), termNodes(v.Denominator, alphabet)},
	}
}

func termRadical(v *Radical, alphabet string) termExpr {
	radicand := termNodes(v.Body, alphabet)
	if v.Index == nil {
		return termExpr{kind: "root", children: []termmath.Expression{radicand}}
	}
	index := termNodes(v.Index.Body, alphabet)
	return termExpr{kind: "root", children: []termmath.Expression{index, radicand}}
}

func termScripts(v *Scripts, alphabet string) termExpr {
	if v.Base == nil {
		return termExpr{kind: "scripts"}
	}
	base, ok := convertTermNode(v.Base, alphabet)
	if !ok {
		return termExpr{kind: "scripts"}
	}
	base = groupScriptBase(v.Base, base)
	if v.Primes > 0 {
		base = attachPrimes(base, v.Primes)
	}
	if v.Sub != nil {
		base = termExpr{kind: "sub", children: []termmath.Expression{base, termNodes(v.Sub.Body, alphabet)}}
	}
	if v.Sup != nil {
		base = termExpr{kind: "sup", children: []termmath.Expression{base, termNodes(v.Sup.Body, alphabet)}}
	}
	base.scripted = base.scripted || hasScriptAttachments(v)
	return base
}

func hasScriptAttachments(v *Scripts) bool {
	return v.Primes > 0 || v.Sub != nil || v.Sup != nil
}

func groupScriptBase(raw Node, base termExpr) termExpr {
	if _, ok := raw.(*Group); !ok || isSingleUnscriptedRow(base) {
		return base
	}
	return termExpr{kind: "group", children: []termmath.Expression{base}}
}

func isSingleUnscriptedRow(expr termExpr) bool {
	for expr.kind == "row" && len(expr.children) == 1 {
		inner, ok := expr.children[0].(termExpr)
		if !ok {
			return false
		}
		expr = inner
	}
	return !expr.scripted && expr.kind != "row"
}

func attachPrimes(base termExpr, count int) termExpr {
	marks := strings.Repeat("′", count)
	if base.kind == "atom" && !strings.ContainsAny(base.value, "+-−*=<>±×÷, /") {
		base.value += marks
		return base
	}
	return termExpr{kind: "row", children: []termmath.Expression{base, termAtom(marks)}}
}

func termFence(v *Fence, alphabet string) (termExpr, bool) {
	if len(v.Segments) == 1 && v.Left.Value == '(' && v.Right.Value == ')' {
		if inner, ok := nonEmptyRow(v.Segments[0], alphabet); ok {
			return termExpr{kind: "group", children: []termmath.Expression{inner}}, true
		}
	}
	var children []termmath.Expression
	children = appendDelimiter(children, v.Left)
	for i, seg := range v.Segments {
		if i > 0 && i <= len(v.Middles) {
			children = appendDelimiter(children, v.Middles[i-1])
		}
		row := termNodes(seg, alphabet)
		children = append(children, row.children...)
	}
	children = appendDelimiter(children, v.Right)
	if len(children) == 0 {
		return termExpr{}, false
	}
	return termExpr{kind: "row", children: children}, true
}

func appendDelimiter(dst []termmath.Expression, d Delimiter) []termmath.Expression {
	if expr, ok := termDelimiter(d); ok {
		return append(dst, expr)
	}
	return dst
}

func termDelimiter(d Delimiter) (termExpr, bool) {
	if d.Value == 0 {
		return termExpr{}, false
	}
	return termAtom(string(d.Value)), true
}

var termCombiningAccents = map[string]rune{
	"hat": '\u0302', "widehat": '\u0302',
	"check": '\u030C',
	"tilde": '\u0303', "widetilde": '\u0303',
	"acute": '\u0301', "grave": '\u0300',
	"dot": '\u0307', "ddot": '\u0308',
	"breve": '\u0306', "bar": '\u0304',
	"vec": '\u20D7', "overrightarrow": '\u20D7', "overleftarrow": '\u20D6',
	"overline": '\u0305', "underline": '\u0332',
}

func termAccent(v *Accent, alphabet string) termExpr {
	mark, ok := termCombiningAccents[v.Command]
	if !ok {
		return termExpr{kind: "accent"}
	}
	base, ok := singleRuneRow(v.Body, alphabet)
	if !ok {
		return termExpr{kind: "accent"}
	}
	return termAtom(base + string(mark))
}

func singleRuneRow(body []Node, alphabet string) (string, bool) {
	expr, ok := nonEmptyRow(body, alphabet)
	if !ok {
		return "", false
	}
	for expr.kind == "row" && len(expr.children) == 1 {
		inner, isTerm := expr.children[0].(termExpr)
		if !isTerm {
			return "", false
		}
		expr = inner
	}
	if len(expr.children) != 0 {
		return "", false
	}
	text := resolveLeafText(expr)
	return text, utf8.RuneCountInString(text) == 1
}

func resolveLeafText(expr termExpr) string {
	switch expr.kind {
	case "atom":
		return expr.value
	case "symbol":
		if cmd, ok := commandTable[expr.value]; ok && cmd.kind == kindSymbol {
			return string(cmd.value)
		}
	}
	return ""
}

func termText(v *Text) (termExpr, bool) {
	if v.Value == "" {
		return termExpr{}, false
	}
	return termAtom(v.Value), true
}
