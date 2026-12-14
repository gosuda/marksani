package math

import (
	"slices"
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

func TestScanOpenAndCurrency(t *testing.T) {
	for _, tc := range []struct {
		source, body  string
		display, open bool
	}{
		{`$5 and $6`, `5 and $6`, false, true},
		{`$5$`, `5`, false, false},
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
