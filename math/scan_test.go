package math

import (
	"slices"
	"strings"
	"testing"
)

func TestScanPreservesSource(t *testing.T) {
	const prefix = "π `ignore $x$` \\$7 "
	const first = `$a\$b$`
	const second = "~~~math\r\n  x% note\r\n~~~~\r\n"
	const between = "\n```go\n$not$\n```\n    $code$\n"
	const source = prefix + first + between + second
	const a = len(prefix)
	const b = a + len(first) + len(between)
	want := []Match{
		{Span{a, a + len(first)}, Span{a + 1, a + len(first) - 1}, false, false},
		{Span{b, len(source)}, Span{b + 9, len(source) - 6}, true, false},
	}
	if got := Scan(source); !slices.Equal(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestDisplayIndent(t *testing.T) {
	for _, source := range []string{"$$\n    x\n$$", "\\[\r\n\tx\r\n\\]"} {
		got := Scan(source)
		if len(got) != 1 || got[0].Open || !got[0].Display || got[0].Span != (Span{0, len(source)}) {
			t.Errorf("Scan(%q) = %+v", source, got)
		}
	}
	if got := Scan("    $$x$$\n\t\\[x\\]"); len(got) != 0 {
		t.Errorf("indented code matched: %+v", got)
	}
}

func TestScanDollarLookalikes(t *testing.T) {
	for _, tc := range []struct{ source, formula string }{
		{`$5`, ``},
		{`5$`, ``},
		{`US$10`, ``},
		{`₩5,000`, ``},
		{`가격은 $5 또는 $10입니다`, ``},
		{`$5 and $6`, ``},
		{`$5 and $10`, ``},
		{`a $5 b $6 c`, ``},
		{`$5$`, ``},
		{`$1,250.00$`, ``},
		{`$９`, ``},
		{`$5 + $10`, ``},
		{`$5+2 $`, ``},
		{`$5+2$９`, ``},
		{`$5+2$원`, ``},
		{`$ x $`, ``},
		{`$HOME$`, ``},
		{`$(date)`, ``},
		{`${VAR}`, ``},
		{`$x$`, `$x$`},
		{`$X$`, `$X$`},
		{`$0$`, `$0$`},
		{`$2+3$`, `$2+3$`},
		{`$2^n$`, `$2^n$`},
		{`$3\pi$`, `$3\pi$`},
		{`$5 and $x$`, `$x$`},
		{`Costs $5 ($x$).`, `$x$`},
		{`$５:$2+3$`, `$2+3$`},
		{"literal ` then $x$", "$x$"},
		{"literal `` and `hidden $y$` then $x$", "$x$"},
		{`$5 and $6 then $2+3$`, `$2+3$`},
		{`가격 $5, 수식 $x$`, `$x$`},
	} {
		got := Scan(tc.source)
		if tc.formula == "" {
			if len(got) != 0 {
				t.Errorf("Scan(%q) = %+v, want text", tc.source, got)
			}
			continue
		}
		start := strings.Index(tc.source, tc.formula)
		end := start + len(tc.formula)
		want := Match{Span: Span{start, end}, Body: Span{start + 1, end - 1}}
		if len(got) != 1 || got[0] != want {
			t.Errorf("Scan(%q) = %+v, want %+v", tc.source, got, want)
		}
	}
}

func TestScanPriceProsePreservesFormulaOpener(t *testing.T) {
	checkOnlyDollarMatch(t, "$5 - total (", "$5+2$", ")")
	checkOnlyDollarMatch(t, "$5 - total (", "$x$", ")")
	checkOnlyDollarMatch(t, "$12.50/item:", `$x\$y$`, ".")
}

func TestScanUnicodePriceProsePreservesFormulaOffsets(t *testing.T) {
	checkOnlyDollarMatch(t, "가격 $５ + 세금 (", "$２^３$", ")입니다")
	checkOnlyDollarMatch(t, "가격 $５/개:", "$α$", " 끝")
	checkOnlyDollarMatch(t, "가격 $５/개（", "$２^３$", "）")
	checkOnlyDollarMatch(t, "가격 $５/개：", "$２^３$", "")
}

func TestScanNumericCloserDoesNotReopen(t *testing.T) {
	checkOnlyDollarMatch(t, "$5+2$원, 수식 ", "$x$", "")
	checkOnlyDollarMatch(t, "$２^3$９, ", "$α$", "")
	checkOnlyDollarMatch(t, "$5 + 2$원, 수식 (", "$β$", ")")
	checkOnlyDollarMatch(t, "$5 + 2$원, `text$` 및 ", "$x$", "")
	checkOnlyDollarMatch(t, "$5+2$원, 수식 (", "$$ x $$", ")")
	checkOnlyDollarMatch(t, "$5+2$원, 수식 (", `$\alpha$`, ")")
	checkOnlyDollarMatch(t, "$5+2$원, 수식 (", "$2+(3)$", ")")
	checkOnlyDollarMatch(t, "$5 - total (", "$$ x $$", ")")
	checkOnlyDollarMatch(t, "$5 - total (", `$\alpha$`, ")")
	checkOnlyDollarMatch(t, "$12.50/item:", "$$ x $$", "")
	checkOnlyDollarMatch(t, "$12.50/item:", `$\alpha$`, "")
	checkOnlyDollarMatch(t, "$5+2$원, 수식 （", `$\alpha$`, "）")
}

func TestScanNumericTeXCloserNotPriceSeparator(t *testing.T) {
	checkOnlyDollarMatch(t, "", `$2+3\:$`, "")
	checkOnlyDollarMatch(t, "", `$2x\in\left]0,1\right[$`, "")
	checkOnlyDollarMatch(t, `$2+3\:$원, 수식 `, "$x$", "")
	checkOnlyDollarMatch(t, `$2x\in\left]0,1\right[$원, 수식 `, "$x$", "")
}

func TestScanPriceBeforeCodeSpan(t *testing.T) {
	checkOnlyDollarMatch(t, "$5 (`$x$`) and ", "$y$", "")
	checkOnlyDollarMatch(t, "$5 - ``$x$`` then ", "$α$", "")
	checkOnlyDollarMatch(t, "$5 (`", "$x$", ")")
}

func TestScanCodeSpanWithIndentedContinuation(t *testing.T) {
	checkOnlyDollarMatch(t, "Use `literal $x$\n    continuation`. ", "$y$", "")
	checkOnlyDollarMatch(t, "Use ``literal $x$\r\n\tcontinuation``. ", "$β$", "")
}

func TestScanIndentedParagraphContinuation(t *testing.T) {
	checkOnlyDollarMatch(t, "paragraph\n    ", "$x$", "")
	checkOnlyDollarMatch(t, "paragraph\r\n\t", "$β$", "")
	checkOnlyDollarMatch(t, "intro\n\n    $x$\n\t$y$\n", "$z$", "")
}

func TestScanCodeOpenerAfterEscapedBacktick(t *testing.T) {
	checkOnlyDollarMatch(t, "`a` \\``$x$` ", "$y$", "")
	checkOnlyDollarMatch(t, "`a` \\```$x$`` ", "$y$", "")
	checkOnlyDollarMatch(t, "`a` \\`", "$x$", "`")
	checkOnlyDollarMatch(t, "`a` \\``", "$x$", "``")
}

func checkOnlyDollarMatch(t *testing.T, before, formula, after string) {
	t.Helper()
	source := before + formula + after
	start, end := len(before), len(before)+len(formula)
	width := 1
	if strings.HasPrefix(formula, "$$") {
		width = 2
	}
	want := Match{Span: Span{start, end}, Body: Span{start + width, end - width}, Display: width == 2}
	if got := Scan(source); len(got) != 1 || got[0] != want {
		t.Errorf("Scan(%q) = %+v, want %+v", source, got, want)
	}
}

func TestScanOpenAndCurrency(t *testing.T) {
	for _, tc := range []struct {
		source, body  string
		display, open bool
	}{
		{`$x$5`, `x$5`, false, true},
		{`$x$９`, `x$９`, false, true},
		{`$x $`, `x $`, false, true},
		{`\(a\)`, `a`, false, false},
		{`\[a\]`, `a`, true, false},
		{`$$ x $$`, ` x `, true, false},
		{`\(a`, `a`, false, true},
		{`\[a`, `a`, true, true},
		{`$$x$`, `x$`, true, true},
		{"```math\nx", "x", true, true},
	} {
		got := Scan(tc.source)
		if len(got) != 1 {
			t.Fatalf("Scan(%q) = %+v", tc.source, got)
		}
		m := got[0]
		if m.Open != tc.open || m.Display != tc.display || tc.source[m.Body.Start:m.Body.End] != tc.body {
			t.Errorf("Scan(%q) = %+v", tc.source, m)
		}
	}
	for _, source := range []string{`$ x$`, `\$x\$`, `\[ \]`, "$\u00a0x$"} {
		if got := Scan(source); len(got) != 0 {
			t.Errorf("Scan(%q) = %+v", source, got)
		}
	}
}

func TestDrawMeasuredEmLayout(t *testing.T) {
	formula := mustParse(t, `\text{ab}+\frac{a}{b}\tag{1}`)
	if got := formula.Spoken(); got != "ab + fraction a over b end fraction tag (1)" {
		t.Fatalf("spoken: %q", got)
	}
	out, err := testFont(t).LayoutEm(formula, halfEmText{}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Glyphs) != 3 || len(out.Rules) != 1 || len(out.Texts) != 2 || out.Texts[0].Size != 1 {
		t.Fatalf("items: %+v", out)
	}
	checkFirstTextBox(t, out)
	paths := 0
	if err := out.Paths(func([]Segment) error { paths++; return nil }); err != nil || paths != 6 {
		t.Fatalf("painted %d paths: %v", paths, err)
	}
}

func checkFirstTextBox(t *testing.T, out *Layout) {
	t.Helper()
	var boxes []Box
	out.Boxes(func(b Box) bool { boxes = append(boxes, b); return false })
	if len(boxes) != 1 || boxes[0].Width != 1 || boxes[0].Span != (Span{0, 9}) {
		t.Fatalf("first text box: %+v", boxes)
	}
}

func TestScanMixedIndent(t *testing.T) {
	for _, indent := range []string{"\t", " \t", "  \t", "   \t", "    "} {
		checkOnlyDollarMatch(t, indent+"$x$\r\n\r\n", "$y$", "")
		checkOnlyDollarMatch(t, "intro\n"+indent, "$x$", "")
	}
	checkOnlyDollarMatch(t, "   ", "$x$", "")
}

func TestScanFormulaStopsBeforeCode(t *testing.T) {
	for _, before := range []string{
		"$a `b$` and ",
		"$a ``b`$`` and ",
		"$$a `b$$` and ",
		"\\[a `b\\]` and ",
		"\\(a `b\\)` and ",
		"$2+3 `b$` and ",
		"$a `code` b$ and ",
	} {
		checkOnlyDollarMatch(t, before, "$c$", "")
	}
	checkOnlyDollarMatch(t, "", "$a `b$", " and plain text")
	checkOnlyDollarMatch(t, "", "$a \\`b$", "` and plain text")
	checkOnlyDollarMatch(t, "", "$a$", " `$b$`")
}

func TestScanAfterInvalidDollar(t *testing.T) {
	for _, prefix := range []string{"$x$3", "$x$5", "$x$９", "$x$abc"} {
		want := Match{Span: Span{0, len(prefix)}, Body: Span{1, len(prefix)}, Open: true}
		if got := Scan(prefix); len(got) != 1 || got[0] != want {
			t.Errorf("Scan(%q) = %+v, want %+v", prefix, got, want)
		}
		checkOnlyDollarMatch(t, prefix+" and ", "$z$", "")
		checkOnlyDollarMatch(t, prefix+" and `$hidden$` ", "$z$", "")
		checkOnlyDollarMatch(t, prefix+" then $5 and ", "$2+3$", "")
		checkOnlyDollarMatch(t, prefix+` and \$ `, `$u\$v$`, "")
	}
	checkOnlyDollarMatch(t, "", `$x\$3 + y$`, "")
}

func TestScanFormulaAfterShellVariable(t *testing.T) {
	checkOnlyDollarMatch(t, "Set $HOME to ", "$x$", "")
	checkOnlyDollarMatch(t, "Set $HOME to\t", "$2+3$", ".")
	checkOnlyDollarMatch(t, "Set $HOME to\u00a0", "$$ x $$", "")
	checkOnlyDollarMatch(t, "Set $HOME to $5 and ", "$x$", "")
	checkOnlyDollarMatch(t, `Set $HOME to \$5 and `, `$a\$b$`, "")
}

func TestScanLineEndings(t *testing.T) {
	for _, lineEnd := range []string{"\n", "\r", "\r\n"} {
		before := "```go" + lineEnd + "$x$" + lineEnd + "```" + lineEnd
		start := len(before)
		body := start + len("~~~math") + len(lineEnd)
		src := before + "~~~math" + lineEnd + "a" + lineEnd + "~~~" + lineEnd
		want := Match{Span: Span{start, len(src)}, Body: Span{body, body + 1 + len(lineEnd)}, Display: true}
		if got := Scan(src); len(got) != 1 || got[0] != want {
			t.Errorf("Scan(%q) = %+v, want %+v", src, got, want)
		}
		checkOnlyDollarMatch(t, "$2+"+lineEnd+"3$ then ", "$z$", "")
	}
}

func TestScanFenceAcrossCRLF(t *testing.T) {
	const source = "~~~math\r\nx\r\n~~~\r\n"
	for cut := len("~~~math"); cut <= len(source); cut++ {
		start := min(cut, len("~~~math\r\n"))
		want := Match{Span: Span{0, cut}, Body: Span{start, cut}, Display: true, Open: cut < len(source)-2}
		if !want.Open {
			want.Body.End = len("~~~math\r\nx\r\n")
		}
		if got := Scan(source[:cut]); len(got) != 1 || got[0] != want {
			t.Errorf("Scan(%q) = %+v, want %+v", source[:cut], got, want)
		}
	}
}
