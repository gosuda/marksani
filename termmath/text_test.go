package termmath_test

import (
	"bytes"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
	"github.com/gosuda/marksani/math"
	tm "github.com/gosuda/marksani/termmath"
)

func bundledFace(t *testing.T, name string) []byte {
	t.Helper()
	dir := os.Getenv("MARKSANI_FONT_DIR")
	if dir == "" {
		t.Skip("set MARKSANI_FONT_DIR to the STIX Two Math and Hanken Grotesk directory")
	}
	data, err := fs.ReadFile(os.DirFS(dir), name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func read(t *testing.T, source string) tm.Reading {
	t.Helper()
	formula, err := math.Parse(source)
	if err != nil {
		t.Fatalf("Parse(%q): %v", source, err)
	}
	return tm.Linearize(formula)
}

func narrow(text string, verdict tm.Verdict) tm.Reading {
	return tm.Reading{Text: text, Cells: utf8.RuneCountInString(text), Verdict: verdict}
}

func source(source string) tm.Reading {
	return narrow(source, tm.Cannot)
}

func TestLinearReadings(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   tm.Reading
	}{
		{`x_i^2`, narrow("xᵢ²", tm.Exact)},
		{`{a+b}_i`, narrow("(a+b)ᵢ", tm.Exact)},
		{`{x^2}_i`, narrow("(x²)ᵢ", tm.Exact)},
		{`{a+b}^2`, narrow("(a+b)²", tm.Exact)},
		{`{x^2}^3`, narrow("(x²)³", tm.Exact)},
		{`{{a+b}}^2`, narrow("(a+b)²", tm.Exact)},
		{`f''`, narrow("f″", tm.Exact)},
		{`x'^2`, narrow("x′²", tm.Exact)},
		{`\left(a+b\right)\times c`, narrow("(a+b)×c", tm.Exact)},
		{`a+b\times c`, narrow("a+b×c", tm.Exact)},
		{`\frac{x+1}{2}`, narrow("(x+1)/2", tm.Approximate)},
		{`\frac{x}{2}y`, narrow("(x/2)y", tm.Approximate)},
		{`\frac{a}{b}^2`, narrow("(a/b)²", tm.Approximate)},
		{`\frac{x}{\frac{x+\alpha}{2}}`, narrow("x/((x+α)/2)", tm.Approximate)},
		{`e^{i\pi}`, narrow("e^(iπ)", tm.Approximate)},
		{`x^{2^{3}}`, narrow("x^(2³)", tm.Approximate)},
		{`x_{12}^{n+1}`, narrow("x₁₂ⁿ⁺¹", tm.Exact)},
		{`x_{1Q}`, narrow("x_(1Q)", tm.Approximate)},
		{`\sqrt{\frac{x+\alpha}{2}}`, narrow("√((x+α)/2)", tm.Approximate)},
		{`\sqrt[{x,a}]{b}`, narrow("root((x,a),b)", tm.Approximate)},
		{`\sqrt[x]{a,b}`, narrow("root(x,(a,b))", tm.Approximate)},
		{`\sqrt[x]{\frac{a+b}{c}}`, narrow("root(x,(a+b)/c)", tm.Approximate)},
		{`\sin x`, narrow("sin x", tm.Exact)},
		{`\sin 2`, narrow("sin 2", tm.Exact)},
		{`2\sin^2 x`, narrow("2 sin² x", tm.Exact)},
		{`s i n x`, narrow("sinx", tm.Exact)},
		{`\sin(x)`, narrow("sin(x)", tm.Exact)},
		{`\sum_{i=1}^{n}`, narrow("∑ᵢ₌₁ⁿ", tm.Exact)},
		{`\int_0^1`, narrow("∫₀¹", tm.Exact)},
		{`x\,+\hspace{1em}y`, narrow("x+y", tm.Exact)},
		{`x\displaystyle\text{ if }y`, narrow("x if y", tm.Exact)},
		{`\iff`, narrow("⇔", tm.Exact)},
		{`\Leftrightarrow`, narrow("⇔", tm.Exact)},
		{`\to`, narrow("→", tm.Exact)},
		{`\rightarrow`, narrow("→", tm.Exact)},
		{`\leftarrow`, narrow("←", tm.Exact)},
		{`\leftrightarrow`, narrow("↔", tm.Exact)},
		{`\Rightarrow`, narrow("⇒", tm.Exact)},
	} {
		if got := read(t, tc.source); got != tc.want {
			t.Errorf("%q read as %+v, want %+v", tc.source, got, tc.want)
		}
	}
}

func TestUnsupportedFormulaShowsItsSource(t *testing.T) {
	const matrix = `\begin{matrix}a&b\end{matrix}`
	for _, tc := range []struct {
		source string
		want   tm.Reading
	}{
		{matrix, source(matrix)},
		{`\frac{x}{` + matrix + "}", source(`\frac{x}{` + matrix + "}")},
		{`\hat{x}`, source(`\hat{x}`)},
		{`\mathbb{R}`, source(`\mathbb{R}`)},
		{`\bigl(x\bigr)`, source(`\bigl(x\bigr)`)},
		{`\binom{n}{k}`, source(`\binom{n}{k}`)},
		{`\left[x\right]`, source(`\left[x\right]`)},
		{`\left(a\middle|b\right)`, source(`\left(a\middle|b\right)`)},
		{`x\tag{1}`, source(`x\tag{1}`)},
		{`\text{a/b}`, source(`\text{a/b}`)},
		{`\operatorname{tr}A`, source(`\operatorname{tr}A`)},
		{`\ell`, source(`\ell`)},
		{`x/bc`, source(`x/bc`)},
		{`\frac{}{2}`, source(`\frac{}{2}`)},
		{`x^{}`, source(`x^{}`)},
		{`'x`, source(`'x`)},
		{"x\u202e", narrow("x\ufffd", tm.Cannot)},
		{`x\text{a` + "\u202e" + `b}`, narrow("x\\text{a\ufffdb}", tm.Cannot)},
		{"x\u2066y", narrow("x\ufffdy", tm.Cannot)},
		{"\u200dx", narrow("\ufffdx", tm.Cannot)},
	} {
		if got := read(t, tc.source); got != tc.want {
			t.Errorf("%q read as %+v, want %+v", tc.source, got, tc.want)
		}
	}
}

func TestFallbackTextIsPrintable(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"plain", "plain"},
		{"x\x1b[31m", "x\ufffd[31m"},
		{"a\u202eb", "a\ufffdb"},
		{"\xff\xfe", "\ufffd\ufffd"},
		{"a\r\nb\tc", "a b c"},
		{"\u2028x\u2029", " x "},
	} {
		if got := tm.Fallback(tc.source); got != narrow(tc.want, tm.Cannot) {
			t.Errorf("Fallback(%q) = %+v, want %+v", tc.source, got, narrow(tc.want, tm.Cannot))
		}
	}
	for r := rune(0); r <= utf8.MaxRune; r++ {
		if !unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			continue
		}
		want := "a\ufffdb"
		if unicode.IsSpace(r) {
			want = "a b"
		}
		if got := tm.Fallback("a" + string(r) + "b"); got.Text != want || !printable(got.Text) {
			t.Fatalf("U+%04X gave %+v, want %q", r, got, want)
		}
	}
}

func printable(text string) bool {
	return utf8.ValidString(text) && strings.IndexFunc(text, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}

func TestRefusedFormulaSourceStaysUsable(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{"x\x00", "x\ufffd"},
		{"x\\text{a\x1bb}", "x\\text{a\ufffdb}"},
		{"\xff", "\ufffd"},
	} {
		_, err := math.Parse(tc.body)
		diagnostic, ok := errors.AsType[*math.Error](err)
		if !ok || diagnostic.Source != tc.body || !printable(diagnostic.Error()) {
			t.Fatalf("Parse(%q) = %v, want a printable diagnostic that keeps the body", tc.body, err)
		}
		if got := tm.Fallback(diagnostic.Source); got != narrow(tc.want, tm.Cannot) {
			t.Errorf("Fallback of refused %q = %+v, want %+v", tc.body, got, narrow(tc.want, tm.Cannot))
		}
	}
}

func TestSourceLimitAtTheFigureBoundary(t *testing.T) {
	digits := strings.Repeat("x", 16<<10-7)
	if got := read(t, `\text{`+digits+`}`); got != narrow(digits, tm.Exact) {
		t.Fatalf("a formula of 16 KiB read as %+v, want %d cells of exact text", got, len(digits))
	}
	over := `\text{` + strings.Repeat("x", 16<<10-6) + `}`
	_, err := math.Parse(over)
	diagnostic, ok := errors.AsType[*math.Error](err)
	if !ok || diagnostic.Code != math.CodeSourceLimit || diagnostic.Source != over || !strings.Contains(diagnostic.Message, "16384") {
		t.Fatalf("16 KiB + 1 bytes gave %v, want a source limit that names 16384 and keeps the body", err)
	}
	if got := tm.Fallback(diagnostic.Source); got != narrow(over, tm.Cannot) {
		t.Fatalf("the refused body is not usable: %+v", got)
	}
}

func TestReadsEveryFormulaWithinTheParserLimits(t *testing.T) {
	atoms := strings.Repeat("x", math.MaxNodes)
	if got := read(t, atoms); got != narrow(atoms, tm.Exact) {
		t.Fatalf("%d atoms read as %d cells with verdict %d", math.MaxNodes, got.Cells, got.Verdict)
	}
	roots := strings.Repeat(`\sqrt{`, math.MaxDepth) + "x" + strings.Repeat("}", math.MaxDepth)
	want := strings.Repeat("√(", math.MaxDepth) + "x" + strings.Repeat(")", math.MaxDepth)
	if got := read(t, roots); got != narrow(want, tm.Exact) {
		t.Fatalf("%d nested roots read as %d cells with verdict %d, want %d cells", math.MaxDepth, got.Cells, got.Verdict, len(want))
	}
}

func TestLiteralWidths(t *testing.T) {
	for _, literal := range []string{"$5 and $6", "$x$5", "a_1^2", "C:\\prices"} {
		if got := tm.Cells(literal); got != len(literal) {
			t.Fatalf("%q measures %d cells, want %d", literal, got, len(literal))
		}
	}
	if got := tm.Cells("界界"); got != 4 {
		t.Fatalf("two wide characters measure %d cells", got)
	}
	for count := 1; count <= 64; count++ {
		text := strings.Repeat("e\u0301界💻", count)
		if got := read(t, `\sqrt{\text{`+text+`}}`); got.Cells != 5*count+3 {
			t.Fatalf("%d clusters read as %d cells", count, got.Cells)
		}
	}
}

func TestStabilityAmbiguousWidth(t *testing.T) {
	saved := displaywidth.DefaultOptions
	t.Cleanup(func() { displaywidth.DefaultOptions = saved })
	for _, wide := range []bool{false, true} {
		displaywidth.DefaultOptions.EastAsianWidth = wide
		for text, want := range map[string]int{"α": 1, "e\u0301💻Ａ": 5} {
			if got := tm.Cells(text); got != want {
				t.Errorf("EastAsianWidth=%t, %q measures %d cells, want %d", wide, text, got, want)
			}
		}
		if got := read(t, `\iff`); got != narrow("⇔", tm.Exact) {
			t.Errorf("EastAsianWidth=%t, \\iff read as %+v", wide, got)
		}
		if displaywidth.DefaultOptions.EastAsianWidth != wide {
			t.Fatal("termmath changed the host width policy")
		}
	}
}

func TestOneFormulaDrivesImagePlacementAndUnicode(t *testing.T) {
	const body = `\frac{a+b}{c}+\sqrt{x}`
	formula, err := math.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	out, raster := drawFormula(t, formula)
	checkPlacedPixels(t, raster)
	if reading := tm.Linearize(formula); reading != narrow("((a+b)/c)+√(x)", tm.Approximate) {
		t.Fatalf("the same formula read as %+v", reading)
	}
	checkStackedFraction(t, out)
}

func drawFormula(t *testing.T, formula *math.Formula) (*math.Layout, *image.RGBA) {
	t.Helper()
	mathFace, err := math.ParseFont(bundledFace(t, "STIXTwoMath-Regular.otf"))
	if err != nil {
		t.Fatal(err)
	}
	text, err := math.NewTextFont(bundledFace(t, "HankenGrotesk-400.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	out, err := mathFace.Layout(formula, math.Options{Size: 24, Text: text})
	if err != nil {
		t.Fatal(err)
	}
	var encoded bytes.Buffer
	if err = out.WritePNG(&encoded, 8); err != nil {
		t.Fatal(err)
	}
	decoded, err := png.Decode(&encoded)
	if err != nil {
		t.Fatal(err)
	}
	raster := image.NewRGBA(decoded.Bounds())
	draw.Draw(raster, raster.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(raster, raster.Bounds(), decoded, decoded.Bounds().Min, draw.Over)
	return out, raster
}

func checkPlacedPixels(t *testing.T, raster *image.RGBA) {
	t.Helper()
	cells := image.Pt((raster.Bounds().Dx()+7)/8, (raster.Bounds().Dy()+15)/16)
	layered := env
	layered.Tmux, layered.Passthrough, layered.TmuxFrameBytes = true, true, 1<<20
	placement, err := tm.Detect(layered, kitty).Encode(raster, image.Pt(100, 40), 7)
	if err != nil || len(placement.Rows) != cells.Y {
		t.Fatalf("placement of a %v raster has %d rows, %v", raster.Bounds(), len(placement.Rows), err)
	}
	placed := decodePNG(t, unwrap(t, placement.Graphics, tm.Kitty), cells)
	if placed.Bounds() != raster.Bounds() || !bytes.Equal(placed.(*image.RGBA).Pix, raster.Pix) {
		t.Fatal("the placement carries different pixels than the formula raster")
	}
}

func checkStackedFraction(t *testing.T, out *math.Layout) {
	t.Helper()
	numerator, denominator := partBounds(t, out, "numerator"), partBounds(t, out, "denominator")
	if numerator.Max.Y > denominator.Min.Y || len(out.Rules) != 2 || len(out.Glyphs) < 5 {
		t.Fatalf("the image does not stack %v over %v with two rules: %d rules, %d glyphs", numerator, denominator, len(out.Rules), len(out.Glyphs))
	}
}

func partBounds(t *testing.T, out *math.Layout, role string) image.Rectangle {
	t.Helper()
	for _, node := range out.Expression() {
		if node.Role == role {
			return node.Bounds
		}
	}
	t.Fatalf("the formula has no %s", role)
	return image.Rectangle{}
}
