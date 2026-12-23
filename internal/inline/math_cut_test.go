package inline

import (
	"cmp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/text"
)

type cutLabel struct {
	text    string
	pending int
	closes  int
	until   int
}

func TestFormulaAtEveryByteCut(t *testing.T) {
	for _, tc := range []struct {
		name, source string
		labels       []cutLabel
	}{
		{"signs", `pre $\alpha$ b $$x^2$$ c \(y_1\) d \[z\] e $５^３$ f $2+3$ g`, []cutLabel{
			{`$\alpha$`, 3, 0, 0},
			{`$$x^2$$`, 2, 0, 0},
			{`\(y_1\)`, 2, 0, 0},
			{`\[z\]`, 2, 0, 0},
			{`$５^３$`, 5, 0, 0},
			{`$2+3$`, -1, 0, 0},
		}},
		{"cjk", `수식 $x$입니다` + "\n\n" + `$$` + "\n" + `x+1` + "\n" + `$$` + "\n\n" + `가격 \(\frac{a}{b}`, []cutLabel{
			{`$x$`, -1, 0, 0}, {`$$` + "\n" + `x+1` + "\n" + `$$`, 2, 0, 0}, {`\(\frac{a}{b}`, 2, -1, 0},
		}},
		{"unfinished", `sum $a+b`, []cutLabel{{`$a+b`, 3, -1, 0}}},
		{"pending before break", "sum $a+b  \nx", []cutLabel{{`$a+b`, 3, -1, 0}}},
		{"script before letters", "$2^n$개입니다", []cutLabel{{`$2^n$`, 3, 0, 6}}},
		{"command before letters", `pre $\alpha$입니다`, []cutLabel{{`$\alpha$`, 3, 0, 0}}},
		{"price", `pay $12`, nil},
		{"word", `$missing`, nil},
		{"display", `$$`, []cutLabel{{`$$`, 2, -1, 0}}},
		{"paren", `x \(y`, []cutLabel{{`\(`, 2, -1, 0}}},
		{"prices", `cost $5 and $6 then $2+3$.`, []cutLabel{{`$2+3$`, -1, 0, 0}}},
		{"attached digit", `$x$3 and $z$`, []cutLabel{{`$x$`, -1, 0, 4}, {`$z$`, -1, 0, 0}}},
		{"code", "`code $x$` then $y$", []cutLabel{{`$x$`, -1, 0, 4}, {`$y$`, -1, 0, 0}}},
		{"blank", `p $$ $$ q`, []cutLabel{{`$$ $$`, 2, -1, 5}}},
		{"emphasis", `**bold** $x_i$ *em* and $y_1$`, []cutLabel{{`$x_i$`, 3, 0, 0}, {`$y_1$`, 3, 0, 0}}},
		{"carriage return", "a $x$\r\n\r\n$b$\r\n", []cutLabel{{`$x$`, -1, 0, 0}, {`$b$`, -1, 0, 0}}},
		{"quote", "> $x$ and\n> $$y$$\n> text", []cutLabel{{`$x$`, -1, 0, 0}, {`$$y$$`, 2, 0, 0}}},
		{"escaped", `\$5 then $\frac{a}{b}$ and \\(x\\)`, []cutLabel{{`$\frac{a}{b}$`, 3, 0, 0}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newMathParser(t)
			for cut := 0; cut <= len(tc.source); cut++ {
				src := []byte(tc.source[:cut])
				doc := p.Parse(src)
				checkTiling(t, doc, src)
				want := expectCut(tc.source, tc.labels, cut)
				if got := formulas(doc, src); !slices.Equal(got, want) {
					t.Errorf("cut %d %q: got %s, want %s", cut, tc.source[:cut], quoteViews(got), quoteViews(want))
				}
			}
		})
	}
}

func expectCut(source string, labels []cutLabel, cut int) []seen {
	var views []seen
	for _, l := range labels {
		start := strings.Index(source, l.text)
		shape := shape(l.text)
		rel := cut - start
		closes := cmp.Or(l.closes, len(l.text))
		if rel < cmp.Or(max(l.pending, 0), closes) || l.until > 0 && rel >= l.until {
			continue
		}
		if closes < 0 || rel < closes {
			end := openEnd(source, start, cut, shape.width)
			views = append(views, seen{shape.kind, Open, shape.grade, source[start:end], source[start+shape.width : end]})
			continue
		}
		if !cutsRune(source, start+closes, cut) {
			views = append(views, seen{shape.kind, Closed, Exact, l.text, l.text[shape.width : len(l.text)-shape.width]})
		}
	}
	return views
}

type formulaShape struct {
	width int
	kind  FormulaKind
	grade Grade
}

func shape(text string) formulaShape {
	s := formulaShape{1, Inline, Medium}
	switch text[:2] {
	case `$$`:
		return formulaShape{2, Display, High}
	case `\(`:
		return formulaShape{2, Inline, High}
	case `\[`:
		return formulaShape{2, Display, High}
	}
	return s
}

func cutsRune(source string, at, cut int) bool {
	_, size := utf8.DecodeRuneInString(source[at:])
	return cut > at && cut-at < size
}

func openEnd(source string, start, cut, width int) int {
	end := len(strings.TrimRight(source[:cut], " \t\r\n"))
	if width == 1 {
		if i := strings.IndexAny(source[start:end], "\r\n"); i >= 0 {
			end = start + i
		}
		end = max(start+width, len(strings.TrimRight(source[:end], " \t")))
	}
	return end
}

const ownedMarks = "`*_~"

func checkTiling(t *testing.T, doc ast.Node, source []byte) {
	t.Helper()
	err := ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			switch n.Kind() {
			case ast.KindParagraph, ast.KindHeading, extast.KindTableCell:
				checkTiles(t, n, source)
			}
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func checkTiles(t *testing.T, block ast.Node, source []byte) {
	t.Helper()
	segs := block.(ast.BlockNode).Source()
	if len(segs) == 0 {
		return
	}
	var leaves []ast.Node
	collectLeaves(block, &leaves)
	if !tileable(leaves) {
		return
	}
	at, line := segs[0].Start, 0
	for _, leaf := range leaves {
		for _, r := range leafRanges(leaf) {
			gap := source[at:r.Start]
			if r.Start < at {
				t.Fatalf("cut %q: %T at %d overlaps %d", source, leaf, r.Start, at)
			}
			if !ownedGap(gap, segs, line, r.Start) {
				t.Fatalf("cut %q: %T skips %q", source, leaf, gap)
			}
			line += strings.Count(string(source[at:r.Stop]), "\n")
			at = r.Stop
		}
	}
	head := max(at, segs[min(line, len(segs)-1)].Start)
	if rest := source[head:segs[len(segs)-1].Stop]; strings.Trim(string(rest), " \t\r"+ownedMarks) != "" {
		t.Fatalf("cut %q: trailing %q after %d is unowned", source, rest, head)
	}
}

func collectLeaves(n ast.Node, out *[]ast.Node) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c.Kind() {
		case ast.KindEmphasis, ast.KindStrong, extast.KindStrikethrough:
			collectLeaves(c, out)
		default:
			*out = append(*out, c)
		}
	}
}

func tileable(leaves []ast.Node) bool {
	for _, leaf := range leaves {
		if len(leafRanges(leaf)) == 0 {
			return false
		}
	}
	return true
}

func leafRanges(n ast.Node) []text.Index {
	switch n := n.(type) {
	case *Formula:
		return []text.Index{n.Span}
	case *ast.Text:
		if !n.Value.IsOwned() {
			return []text.Index{n.Value.Index()}
		}
	case *ast.CodeSpan:
		if !n.Value.IsOwned() {
			return n.Value.Indices()
		}
	}
	return nil
}

func ownedGap(gap []byte, segs []text.Segment, line, next int) bool {
	s := strings.TrimLeft(string(gap), ownedMarks)
	if s == "" {
		return true
	}
	if nl := strings.IndexByte(s, '\n'); nl >= 0 {
		if strings.Count(s, "\n") != 1 || strings.Trim(s[:nl], " \t\r\\") != "" || line+1 >= len(segs) {
			return false
		}
		line++
	}
	start, head := segs[line].Start, next-len(gap)
	return start >= head && strings.Trim(string(gap[start-head:]), ownedMarks) == ""
}

func FuzzFormulaGrammar(f *testing.F) {
	for _, seed := range []string{`$x$ ` + "`c`", `$$a \[b`, `\(a\) *e* $5$`, "a $\\alpha\nb", "$a `b$` $c$", "$x$3 $y$", "    $z$", "$$\n_", "0\n*00*", "> *a*\n> `c` *b*", "`\n0`", "`\n 0`", "`\n\r`", "`\n\rx`", ">`\n>`", "> `$x`\n> y"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 96 {
			t.Skip()
		}
		p := newMathParser(t)
		for cut := 0; cut <= len(source); cut++ {
			src := []byte(source[:cut])
			checkTiling(t, p.Parse(src), src)
		}
	})
}
