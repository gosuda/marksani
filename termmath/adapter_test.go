package termmath_test

import (
	"testing"

	"github.com/gosuda/marksani/math"
	tm "github.com/gosuda/marksani/termmath"
)

// This example adapter supports a subset of the parser. An unsupported
// child stays in the tree so Linearize can refuse the whole formula.
func parsedRow(body []math.Node) expr {
	children := make([]tm.Expression, len(body))
	for i, child := range body {
		children[i] = parsedNode(child)
	}
	return node("row", children...)
}

func parsedNode(n math.Node) expr {
	switch v := n.(type) {
	case *math.Symbol:
		if v.Command != "" {
			return expr{"symbol", v.Command, nil}
		}
		return atom(string(v.Value))
	case *math.Number:
		return atom(v.Digits)
	case *math.Group:
		return parsedRow(v.Body)
	case *math.Scripts:
		return parsedScripts(v)
	case *math.Fence:
		return parsedFence(v)
	case *math.Fraction:
		if v.Command != "binom" {
			return node("fraction", parsedRow(v.Numerator), parsedRow(v.Denominator))
		}
	}
	return node("unsupported")
}

func parsedFence(fence *math.Fence) expr {
	if fence.Left.Value == '(' && fence.Right.Value == ')' && len(fence.Segments) == 1 {
		return node("group", parsedRow(fence.Segments[0]))
	}
	return node("unsupported")
}

func parsedScripts(s *math.Scripts) expr {
	if s.Primes != 0 {
		return node("unsupported")
	}
	base := parsedNode(s.Base)
	if _, grouped := s.Base.(*math.Group); grouped {
		base = node("group", base)
	}
	if s.Sub != nil {
		base = node("sub", base, parsedRow(s.Sub.Body))
	}
	if s.Sup != nil {
		base = node("sup", base, parsedRow(s.Sup.Body))
	}
	return base
}

func TestParsedFormula(t *testing.T) {
	const (
		matrix = `\begin{matrix}a&b\end{matrix}`
		nested = `\frac{x}{` + matrix + "}"
	)
	for _, tc := range []struct {
		source string
		want   tm.Reading
	}{
		{`x_i^2`, tm.Reading{Text: "xᵢ²", Cells: 3, Verdict: tm.Exact}},
		{`{a+b}^2`, tm.Reading{Text: "(a+b)²", Cells: 6, Verdict: tm.Exact}},
		{`{x^2}^3`, tm.Reading{Text: "(x²)³", Cells: 5, Verdict: tm.Exact}},
		{`\left(a+b\right)\times c`, tm.Reading{Text: "(a+b)×c", Cells: 7, Verdict: tm.Exact}},
		{`a+b\times c`, tm.Reading{Text: "a+b×c", Cells: 5, Verdict: tm.Exact}},
		{`\frac{x+1}{2}`, tm.Reading{Text: "(x+1)/2", Cells: 7, Verdict: tm.Approximate}},
		{`\iff`, tm.Reading{Text: "⇔", Cells: 1, Verdict: tm.Exact}},
		{`\Leftrightarrow`, tm.Reading{Text: "⇔", Cells: 1, Verdict: tm.Exact}},
		{matrix, tm.Reading{Text: matrix, Cells: len(matrix), Verdict: tm.Cannot}},
		{nested, tm.Reading{Text: nested, Cells: len(nested), Verdict: tm.Cannot}},
	} {
		f, err := math.Parse(tc.source)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.source, err)
		}
		if got := tm.Linearize(f.Source, parsedRow(f.Body)); got != tc.want {
			t.Errorf("%q gave %+v, want %+v", tc.source, got, tc.want)
		}
	}
}
