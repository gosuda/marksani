package inline

import (
	"bytes"
	"io"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/renderer/html"
)

type seen struct {
	kind  FormulaKind
	state FormulaState
	grade Grade
	span  string
	body  string
}

func (v seen) String() string {
	s := "<m " + v.kind.String()
	if v.state == Open {
		s += " open " + v.grade.String()
	}
	return s + ` "` + v.span + `" "` + v.body + `">`
}

func view(f *Formula, source []byte) seen {
	v := seen{f.FormulaKind, f.State, f.Grade, string(source[f.Span.Start:f.Span.Stop]), ""}
	for _, r := range f.Body {
		v.body += string(source[r.Start:r.Stop])
	}
	return v
}

func closed(kind FormulaKind, span string) seen {
	width := 1
	if kind == Display || strings.HasPrefix(span, `\(`) {
		width = 2
	}
	return seen{kind, Closed, Exact, span, span[width : len(span)-width]}
}

func opened(kind FormulaKind, grade Grade, span, body string) seen {
	return seen{kind, Open, grade, span, body}
}

func newMathParser(t *testing.T) parser.Parser {
	t.Helper()
	return parser.New(parser.WithExtensions(NewParser(), NewMathParser(), extension.NewTableParser()))
}

func mathParse(t *testing.T, source string) (ast.Node, []byte) {
	t.Helper()
	src := []byte(source)
	return newMathParser(t).Parse(src), src
}

func formulas(doc ast.Node, source []byte) []seen {
	var views []seen
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if f, ok := n.(*Formula); ok && entering {
			views = append(views, view(f, source))
		}
		return ast.WalkContinue, nil
	})
	return views
}

type formulaTag struct{}

func (formulaTag) Render(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	_, err := io.WriteString(w, view(n.(*Formula), source).String())
	return ast.WalkContinue, err
}

func mathHTML(t *testing.T, source string) string {
	t.Helper()
	doc, src := mathParse(t, source)
	var buf bytes.Buffer
	r := html.New(
		html.WithNodeRenderer(KindFormula, formulaTag{}),
		html.WithUnsafe(),
		html.WithExtensions(extension.NewStrikethroughHTMLRenderer(), extension.NewTableHTMLRenderer()),
	)
	if err := r.Render(&buf, src, doc); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func checkMath(t *testing.T, source, want string) {
	t.Helper()
	if got := mathHTML(t, source); got != want {
		t.Errorf("%q:\n got %s\nwant %s", source, strconv.Quote(got), strconv.Quote(want))
	}
}

func checkViews(t *testing.T, source string, want []seen) {
	t.Helper()
	doc, src := mathParse(t, source)
	if got := formulas(doc, src); !slices.Equal(got, want) {
		t.Errorf("%q: got %s, want %s", source, quoteViews(got), quoteViews(want))
	}
}

func quoteViews(views []seen) string {
	var b strings.Builder
	for _, v := range views {
		b.WriteString(strconv.Quote(v.String()))
		b.WriteByte(' ')
	}
	return b.String()
}

func onlyFormula(t *testing.T, before, formula, after string) {
	t.Helper()
	kind := Inline
	if strings.HasPrefix(formula, "$$") {
		kind = Display
	}
	checkViews(t, before+formula+after, []seen{closed(kind, formula)})
}

func paragraph(inner string) string {
	return "<p>" + inner + "</p>\n"
}

func TestFormulaRuleSeven(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   []seen
	}{
		{`$$x^2$$`, []seen{closed(Display, `$$x^2$$`)}},
		{"$$\nx\n$$", []seen{closed(Display, "$$\nx\n$$")}},
		{`$$`, []seen{opened(Display, High, `$$`, "")}},
		{"$$\nu+v$", []seen{opened(Display, High, "$$\nu+v$", "\nu+v$")}},
		{`$$x$`, []seen{opened(Display, High, `$$x$`, "x$")}},
		{`a $$ b $ c`, []seen{opened(Display, High, `$$ b $ c`, " b $ c")}},
		{`\[x=y\]`, []seen{closed(Display, `\[x=y\]`)}},
		{`\[` + "\nx\r\ny\r\n" + `\]`, []seen{closed(Display, `\[`+"\nx\r\ny\r\n"+`\]`)}},
		{`\[x=y`, []seen{opened(Display, High, `\[x=y`, "x=y")}},
		{`\(u-v\)`, []seen{closed(Inline, `\(u-v\)`)}},
		{`\(u-v`, []seen{opened(Inline, High, `\(u-v`, "u-v")}},
		{`$\alpha$`, []seen{closed(Inline, `$\alpha$`)}},
		{`$\alpha`, []seen{opened(Inline, Medium, `$\alpha`, `\alpha`)}},
		{`$x_i^2$`, []seen{closed(Inline, `$x_i^2$`)}},
		{`$x_i^`, []seen{opened(Inline, Medium, `$x_i^`, "x_i^")}},
		{`$2+3$`, []seen{closed(Inline, `$2+3$`)}},
		{`$x_2$`, []seen{closed(Inline, `$x_2$`)}},
		{`$2^3`, []seen{opened(Inline, Medium, `$2^3`, "2^3")}},
		{`sum $a+b`, []seen{opened(Inline, Medium, `$a+b`, "a+b")}},
		{"a $b$ c $d_1$ e $$f$$ g", []seen{
			closed(Inline, `$b$`), closed(Inline, `$d_1$`), closed(Display, `$$f$$`),
		}},
		{`수식은 $\frac{a}{b}$ 이다`, []seen{closed(Inline, `$\frac{a}{b}$`)}},
	} {
		checkViews(t, tc.source, tc.want)
	}
}

func TestFormulaStaysProse(t *testing.T) {
	for _, source := range []string{
		`$5`, `5$`, `US$10`, `₩5,000`, `가격은 $5 또는 $10입니다`, `$5 and $6`, `$5 and $10`,
		`a $5 b $6 c`, `$5$`, `$1,250.00$`, `$９`, `$5 + $10`, `$5+2 $`, `$5+2$９`, `$5+2$원`,
		`$ x $`, `$HOME$`, `$(date)`, `${VAR}`, `$45$`, `$PATH$`, `$ x$`, `$x $`, `$x$3`,
		"$a\nb$", `$missing`, `Cost $5.50 today.`, `pay $12`, `$5+2`, "$$\n$$", `$$ $$`, `$$$$`, `\x`,
		"trailing $", "$", `$a $b`, `$a $b $`, `$\`, `$\ ` + "x",
		`$5$\alpha$`, `a $5$ $x$3`, `$2+3$원`, `$45$개`, `$2^3$원`, `$2^n$개입니다`, `$x$3입니다`,
	} {
		if got := mathHTML(t, source); got != paragraph(source) {
			t.Errorf("%q: got %q, want plain paragraph", source, got)
		}
	}
	for _, tc := range []struct{ source, visible string }{
		{"$\u00a0x$", "$\u00a0x$"},
		{`$a\$`, `$a$`},
		{`\(\)`, `()`},
		{`\( \)`, `( )`},
		{`\[\]`, `[]`},
		{`\[ \]`, `[ ]`},
		{`\[` + "\n " + `\]`, "[\n]"},
		{`\\(x\\)`, `\(x\)`},
	} {
		if got := mathHTML(t, tc.source); got != paragraph(tc.visible) {
			t.Errorf("%q: got %q, want prose %q", tc.source, got, tc.visible)
		}
	}
}

func TestFormulaClosesBeforeLetters(t *testing.T) {
	for _, tc := range []struct{ source, inner string }{
		{`$x$abc`, `<m inline "$x$" "x">abc`},
		{`$x$입니다`, `<m inline "$x$" "x">입니다`},
		{`수식은 $x$입니다`, `수식은 <m inline "$x$" "x">입니다`},
		{`수식 $x_1$입니다`, `수식 <m inline "$x_1$" "x_1">입니다`},
		{`これは$x$です`, `これは<m inline "$x$" "x">です`},
		{`$X$Y`, `<m inline "$X$" "X">Y`},
		{`the $x$s`, `the <m inline "$x$" "x">s`},
		{`$5+2$원, 수식 $y$z`, `$5+2$원, 수식 <m inline "$y$" "y">z`},
	} {
		checkMath(t, tc.source, paragraph(tc.inner))
	}
}
