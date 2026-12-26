package termmath_test

import (
	"testing"

	"github.com/gosuda/marksani/math"
	tm "github.com/gosuda/marksani/termmath"
)

func TestParsedFormula(t *testing.T) {
	const (
		matrix = `\begin{matrix}a&b\end{matrix}`
		nested = `\frac{x}{` + matrix + "}"
		binom  = `\binom{n}{k}`
		tagged = `x=1\tag{2}`
		wide   = `\widehat{x+y}`
	)
	for _, tc := range []struct {
		source string
		want   tm.Reading
	}{
		{`x_i^2`, tm.Reading{Text: "xᵢ²", Cells: 3, Verdict: tm.Exact}},
		{`{a+b}^2`, tm.Reading{Text: "(a+b)²", Cells: 6, Verdict: tm.Exact}},
		{`{x^2}^3`, tm.Reading{Text: "(x²)³", Cells: 5, Verdict: tm.Exact}},
		{`{f'}^2`, tm.Reading{Text: "(f′)²", Cells: 5, Verdict: tm.Exact}},
		{`{f'{}}^2`, tm.Reading{Text: "(f′)²", Cells: 5, Verdict: tm.Exact}},
		{`{x{}}^2+{\displaystyle y}_0`, tm.Reading{Text: "x²+y₀", Cells: 5, Verdict: tm.Exact}},
		{`\left(a+b\right)\times c`, tm.Reading{Text: "(a+b)×c", Cells: 7, Verdict: tm.Exact}},
		{`\left[a+b\right]`, tm.Reading{Text: "[a+b]", Cells: 5, Verdict: tm.Exact}},
		{`\left\{x\middle|y\right\}`, tm.Reading{Text: "{x|y}", Cells: 5, Verdict: tm.Exact}},
		{`\bigl(x\bigr)`, tm.Reading{Text: "(x)", Cells: 3, Verdict: tm.Exact}},
		{`a+b\times c`, tm.Reading{Text: "a+b×c", Cells: 5, Verdict: tm.Exact}},
		{`\frac{x+1}{2}`, tm.Reading{Text: "(x+1)/2", Cells: 7, Verdict: tm.Approximate}},
		{`\sqrt{x+1}`, tm.Reading{Text: "√(x+1)", Cells: 6, Verdict: tm.Exact}},
		{`\sqrt[3]{x}`, tm.Reading{Text: "root(3,x)", Cells: 9, Verdict: tm.Approximate}},
		{`f''_i(x)`, tm.Reading{Text: "f′′ᵢ(x)", Cells: 7, Verdict: tm.Exact}},
		{`\hat{x}+\vec{v}`, tm.Reading{Text: "x\u0302+v\u20d7", Cells: 3, Verdict: tm.Exact}},
		{`\widehat{x}+\widetilde{y}`, tm.Reading{Text: "x\u0302+y\u0303", Cells: 3, Verdict: tm.Exact}},
		{`\overrightarrow{v}+\overleftarrow{u}`, tm.Reading{Text: "v\u20d7+u\u20d6", Cells: 3, Verdict: tm.Exact}},
		{`\hat{\displaystyle x}+\bar{x{}}`, tm.Reading{Text: "x\u0302+x\u0304", Cells: 3, Verdict: tm.Exact}},
		{`\vec{\mathbf{v}}+\hat{\mathbf{i}}`, tm.Reading{Text: "𝐯\u20d7+𝐢\u0302", Cells: 3, Verdict: tm.Exact}},
		{`\hat{\mathrm{x}}+\bar{{x}}`, tm.Reading{Text: "x\u0302+x\u0304", Cells: 3, Verdict: tm.Exact}},
		{`\mathbb{R}\setminus\{0\}`, tm.Reading{Text: "ℝ∖{0}", Cells: 5, Verdict: tm.Exact}},
		{`\mathbf{A}_0`, tm.Reading{Text: "𝐀₀", Cells: 2, Verdict: tm.Exact}},
		{`\mathbf{\iff}`, tm.Reading{Text: "⇔", Cells: 1, Verdict: tm.Exact}},
		{`{}+x{}+y`, tm.Reading{Text: "+x+y", Cells: 4, Verdict: tm.Exact}},
		{`x{\displaystyle}y{\!}z`, tm.Reading{Text: "xyz", Cells: 3, Verdict: tm.Exact}},
		{`x+\mathrm{}\left.\right.y`, tm.Reading{Text: "x+y", Cells: 3, Verdict: tm.Exact}},
		{`\operatorname{erf} x`, tm.Reading{Text: "erf x", Cells: 5, Verdict: tm.Exact}},
		{`2\limsup_n x_n`, tm.Reading{Text: "2 lim supₙ xₙ", Cells: 13, Verdict: tm.Exact}},
		{`\displaystyle \int_0^1 x\,\mathrm{d}x`, tm.Reading{Text: "∫₀¹x dx", Cells: 7, Verdict: tm.Exact}},
		{`\text{if }x\ge 0`, tm.Reading{Text: "if x≥0", Cells: 6, Verdict: tm.Exact}},
		{`\iff`, tm.Reading{Text: "⇔", Cells: 1, Verdict: tm.Exact}},
		{`\Leftrightarrow`, tm.Reading{Text: "⇔", Cells: 1, Verdict: tm.Exact}},
		{`{}`, tm.Reading{Text: "{}", Cells: 2, Verdict: tm.Cannot}},
		{matrix, tm.Reading{Text: matrix, Cells: len(matrix), Verdict: tm.Cannot}},
		{nested, tm.Reading{Text: nested, Cells: len(nested), Verdict: tm.Cannot}},
		{binom, tm.Reading{Text: binom, Cells: len(binom), Verdict: tm.Cannot}},
		{tagged, tm.Reading{Text: tagged, Cells: len(tagged), Verdict: tm.Cannot}},
		{wide, tm.Reading{Text: wide, Cells: len(wide), Verdict: tm.Cannot}},
	} {
		f, err := math.Parse(tc.source)
		if err != nil {
			t.Fatalf("parse %q: %v", tc.source, err)
		}
		if got := tm.Linearize(f.Source, f.Term()); got != tc.want {
			t.Errorf("%q gave %+v, want %+v", tc.source, got, tc.want)
		}
	}
}
