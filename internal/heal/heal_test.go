package heal_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/heal"
	"github.com/gosuda/marksani/internal/work"
)

func meter(source []byte) work.Meter {
	var budget work.Budget
	m := budget.Region()
	for range source {
		m.Advance()
	}
	return m
}

func inlineBlocks(source []byte) []ast.Node {
	var out []ast.Node
	_ = ast.Walk(grammar.Parse(source), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && n.FirstChild() != nil {
			_, isBlock := n.(ast.BlockNode)
			_, isInline := n.FirstChild().(ast.InlineNode)
			if isBlock && isInline {
				out = append(out, n)
			}
		}
		return ast.WalkContinue, nil
	})
	return out
}

func read(t *testing.T, source string) heal.Reading {
	t.Helper()
	blocks := inlineBlocks([]byte(source))
	if len(blocks) == 0 {
		t.Fatalf("%q has no inline block", source)
	}
	return readNode(t, source, blocks[len(blocks)-1])
}

func readNode(t *testing.T, source string, node ast.Node) heal.Reading {
	t.Helper()
	original := []byte(source)
	r := heal.Inline(meter(original), original, node)
	if string(original) != source {
		t.Fatalf("%q: source was rewritten to %q", source, original)
	}
	checkCopy(t, source, node, r)
	return r
}

func checkCopy(t *testing.T, source string, node ast.Node, r heal.Reading) {
	t.Helper()
	c := copyCheck{t: t, source: source, spans: grammar.Content(node), edits: r.Edits}
	c.values(r.Values)
	for _, e := range r.Edits {
		if !c.inside(e.Input) {
			t.Errorf("%q: edit %+v leaves the block %v", source, e, c.spans)
		}
	}
}

type copyCheck struct {
	t      *testing.T
	source string
	spans  []block.Span
	edits  heal.Edits
}

func (c copyCheck) inside(s block.Span) bool {
	holds := func(at int) bool {
		return slices.ContainsFunc(c.spans, func(l block.Span) bool { return at >= l.Start && at <= l.End })
	}
	return s.Start <= s.End && holds(s.Start) && holds(s.End)
}

func (c copyCheck) values(values []heal.Value) {
	c.t.Helper()
	for _, v := range values {
		c.value(v)
		c.values(v.Children)
	}
}

func (c copyCheck) value(v heal.Value) {
	c.t.Helper()
	if !c.inside(v.Input) {
		c.t.Errorf("%q: value %v input %v leaves the block %v", c.source, v.Kind, v.Input, c.spans)
	}
	for _, b := range v.Body {
		if !c.inside(b) || b.Start < v.Input.Start || b.End > v.Input.End {
			c.t.Errorf("%q: body %v of %v outside input %v", c.source, b, v.Kind, v.Input)
		}
	}
	if c.edits.Project(v.Input.Start, heal.After) != v.Projected.Start {
		c.t.Errorf("%q: %v projects %v to %v", c.source, v.Kind, v.Input, v.Projected)
	}
	if c.edits.Source(v.Projected.Start) != v.Input.Start || c.edits.Source(v.Projected.End) != v.Input.End {
		c.t.Errorf("%q: %v projected %v does not map back to %v", c.source, v.Kind, v.Projected, v.Input)
	}
}

var names = map[heal.Kind]string{
	heal.Text: "text", heal.Code: "code", heal.Emphasis: "em", heal.Strong: "strong", heal.Strike: "strike",
	heal.Link: "link", heal.Image: "image", heal.Formula: "math", heal.Autolink: "autolink", heal.HTML: "html",
}

func outline(source string, values []heal.Value) string {
	var out []string
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, fmt.Sprintf("%q", text.String()))
			text.Reset()
		}
	}
	for _, v := range values {
		if v.Kind == heal.Text {
			for _, b := range v.Body {
				text.WriteString(source[b.Start:b.End])
			}
			if v.Break != 0 {
				text.WriteByte('\n')
			}
			continue
		}
		flush()
		out = append(out, describe(source, v))
	}
	flush()
	return strings.Join(out, " ")
}

func describe(source string, v heal.Value) string {
	s := names[v.Kind]
	if v.Pending {
		s += "?"
	}
	var body strings.Builder
	for _, b := range v.Body {
		body.WriteString(source[b.Start:b.End])
	}
	if slices.Contains([]heal.Kind{heal.Code, heal.Formula, heal.Autolink, heal.HTML}, v.Kind) {
		return fmt.Sprintf("%s(%q)", s, body.String())
	}
	if v.Destination != "" {
		s += "<" + v.Destination + ">"
	}
	return s + "[" + outline(source, v.Children) + "]"
}

func edits(r heal.Reading, source string) string {
	var out []string
	for _, e := range r.Edits {
		out = append(out, fmt.Sprintf("%d/%s/%d+%d", e.Rule, e.Grade, e.Input.Start, e.Projected.End-e.Projected.Start))
	}
	return strings.Join(out, " ")
}

type want struct{ source, outline, edits string }

func check(t *testing.T, cases []want) {
	t.Helper()
	for _, tc := range cases {
		r := read(t, tc.source)
		if got := outline(tc.source, r.Values); got != tc.outline {
			t.Errorf("%q:\n got %s\nwant %s", tc.source, got, tc.outline)
		}
		if got := edits(r, tc.source); got != tc.edits {
			t.Errorf("%q edits:\n got %q\nwant %q", tc.source, got, tc.edits)
		}
		if r.Reason != work.Running {
			t.Errorf("%q: stopped with %q", tc.source, r.Reason)
		}
		if !utf8.ValidString(outline(tc.source, r.Values)) && utf8.ValidString(tc.source) {
			t.Errorf("%q: split a rune", tc.source)
		}
	}
}

func TestExactSyntaxIsProtected(t *testing.T) {
	check(t, []want{
		{`\*a`, `"\\*a"`, ""},
		{`\**glow`, `"\\**glow"`, ""},
		{`\* *glow`, `"\\* " em["glow"]`, "5/high/8+1"},
		{"`**token`", `code("**token")`, ""},
		{"`a` *b", `code("a") " " em["b"]`, "5/high/6+1"},
		{"[x](/a*b) y", `link</a*b>["x"] " y"`, ""},
		{"<http://a/*b> <i t=\"**\">", `autolink("<http://a/*b>") " " html("<i t=\"**\">")`, ""},
		{"$a*b^2$ **c", `math("a*b^2") " " strong["c"]`, "5/high/11+2"},
		{"**x**", `strong["x"]`, ""},
	})
}

func TestCJKEmphasisBindsWithoutRepair(t *testing.T) {
	check(t, []want{
		{"**(주)**삼성", `strong["(주)"] "삼성"`, ""},
		{"삼성**(주)**", `"삼성" strong["(주)"]`, ""},
		{"**안녕**하세요", `strong["안녕"] "하세요"`, ""},
		{"이것은**(가)**", `"이것은" strong["(가)"]`, ""},
		{"日本語**「重要」**です", `"日本語" strong["「重要」"] "です"`, ""},
		{"**“重点”**内容", `strong["“重点”"] "内容"`, ""},
		{"内容**“重点”**", `"内容" strong["“重点”"]`, ""},
		{"**(a)**Ａ", `strong["(a)"] "Ａ"`, ""},
		{"Ａ**(a)**", `"Ａ" strong["(a)"]`, ""},
		{"**(a)**ｱ", `strong["(a)"] "ｱ"`, ""},
		{"ｱ**(a)**", `"ｱ" strong["(a)"]`, ""},
		{"**(a)**㈱︎", `strong["(a)"] "㈱︎"`, ""},
		{"㈱︎**(a)**", `"㈱︎" strong["(a)"]`, ""},
		{"**(a)**㊗︎", `strong["(a)"] "㊗︎"`, ""},
		{"㊗︎**(a)**", `"㊗︎" strong["(a)"]`, ""},
		{"**(a)**한", `strong["(a)"] "한"`, ""},
		{"한**(a)**", `"한" strong["(a)"]`, ""},
		{"*(주)*삼성", `em["(주)"] "삼성"`, ""},
		{`a**"b"**c`, `"a**\"b\"**c"`, "10/unsure/6+2"},
		{`__"안녕"__하세요`, `"__\"안녕\"__하세요"`, "10/unsure/0+2 10/unsure/10+2"},
		{"** 안녕**", `"** 안녕**"`, ""},
		{"**안녕 **하세요", `"**안녕 **하세요"`, "10/unsure/0+2 10/unsure/9+2"},
	})
}

func TestCJKOpenersHealAtCJKBoundaries(t *testing.T) {
	check(t, []want{
		{"한국어**(주)", `"한국어" strong["(주)"]`, "5/high/16+2"},
		{"日本語**「重要", `"日本語" strong["「重要"]`, "5/high/20+2"},
		{"Ａ**「a", `"Ａ" strong["「a"]`, "5/high/9+2"},
		{"ｱ**(a", `"ｱ" strong["(a"]`, "5/high/7+2"},
		{"㈱︎**(a", `"㈱︎" strong["(a"]`, "5/high/10+2"},
		{"Latin**(주)", `"Latin**(주)"`, ""},
	})
}

func TestTildes(t *testing.T) {
	check(t, []want{
		{"100~200 그리고 300~400", `"100~200 그리고 300~400"`, ""},
		{"~x~ ~~~y~~~", `"~x~ ~~~y~~~"`, ""},
		{"~~x~~", `strike["x"]`, ""},
		{"~~drift", `strike["drift"]`, "5/high/7+2"},
		{"~~drift~", `strike["drift"]`, "5/high/8+1"},
		{"drift~", `"drift~"`, ""},
		{"100~~200", `"100~~200"`, ""},
		{"100 ~~200", `"100 ~~200"`, ""},
		{"~~a 100~", "\"~~a 100~\"", "10/unsure/0+2"},
		{"see ~~/etc", `"see ~~/etc"`, ""},
	})
}

func TestCodeSpanClosers(t *testing.T) {
	check(t, []want{
		{"`value", `code?("value")`, "4/high/6+1"},
		{"``a`b`", "\"``a\" code(\"b\")", "10/unsure/0+2"},
		{"```a``", `code?("a")`, "4/high/6+1"},
		{"x `value  ", `"x " code?("value")`, "4/high/8+1"},
		{"``   ", "\"``\"", ""},
		{"`", "\"`\"", ""},
		{"a ` ", "\"a `\"", ""},
		{"**`token", `strong[code?("token")]`, "4/high/8+1 5/high/8+2"},
		{"`**token", `code?("**token")`, "4/high/8+1"},
		{"*x* `y", `em["x"] " " code?("y")`, "4/high/6+1"},
		{"a \\`b", "\"a \\\\`b\"", ""},
		{"x ```y\n``", "\"x ```y\\n``\"", ""},
		{"`a\\", `code?("a\\")`, "4/high/3+1"},
		{"`a *b* c", "\"`a \" em[\"b\"] \" c\"", "10/unsure/0+1"},
		{"`a [b](u)", "\"`a \" link<u>[\"b\"]", "10/unsure/0+1"},
		{"`$a+b", `code?("$a+b")`, "4/high/5+1"},
		{"`$x^2$ y", "\"`\" math(\"x^2\") \" y\"", "10/unsure/0+1"},
		{"`$$x", `code?("$$x")`, "4/high/4+1"},
	})
}

func TestEmphasisClosers(t *testing.T) {
	check(t, []want{
		{"**orbit _fast", `strong["orbit " em["fast"]]`, "5/high/13+1 5/high/13+2"},
		{"**north  ", `strong["north"]`, "5/high/7+2"},
		{`**north\`, `strong["north"] "\\"`, "5/high/7+2"},
		{"**pond*", `strong["pond"]`, "5/high/7+1"},
		{"***pond**", `em[strong["pond"]]`, "5/high/9+1"},
		{"__x_", `strong["x"]`, "5/high/4+1"},
		{"_orbit", `em["orbit"]`, "5/high/6+1"},
		{"*새벽", `em["새벽"]`, "5/high/7+1"},
		{"**a *b", `strong["a " em["b"]]`, "5/high/6+1 5/high/6+2"},
		{"**a** **b", `strong["a"] " " strong["b"]`, "5/high/9+2"},
		{"*a* b **c*", `em["a"] " b " strong["c"]`, "5/high/10+1"},
		{"_a **b*", `em["a " strong["b"]]`, "5/high/7+1 5/high/7+1"},
		{"**glow", `strong["glow"]`, "5/high/6+2"},
		{"**[lake](/l)", `strong[link</l>["lake"]]`, "5/high/12+2"},
		{"**x\n**y", `"**x\n**y"`, "10/unsure/0+2 10/unsure/4+2"},
		{"**Node.js", `strong["Node.js"]`, "5/high/9+2"},
		{"**_note", `strong[em["note"]]`, "5/high/7+1 5/high/7+2"},
		{"(**see", `"(" strong["see"]`, "5/high/6+2"},
	})
}

func TestStopsGuessing(t *testing.T) {
	check(t, []want{
		{"**", `"**"`, ""},
		{"north **", `"north **"`, ""},
		{"x **", `"x **"`, ""},
		{"** orbit", `"** orbit"`, ""},
		{"_uid, _gid", `"_uid, _gid"`, "10/unsure/0+1 10/unsure/6+1"},
		{"my_private_key", `"my_private_key"`, ""},
		{"3*9", `"3*9"`, ""},
		{"3 *4", `"3 *4"`, ""},
		{"2 ** 8", `"2 ** 8"`, ""},
		{"see *.go", `"see *.go"`, ""},
		{"**/*.ts", `"**/*.ts"`, ""},
		{"*_test.go", `"*_test.go"`, ""},
		{"see *-linux.tar.gz", `"see *-linux.tar.gz"`, ""},
		{"_my_var", `"_my_var"`, ""},
		{"__init_subclass", `"__init_subclass"`, ""},
		{"f(x)*g", `"f(x)*g"`, ""},
		{"a *q *q", `"a *q *q"`, "10/unsure/2+1 10/unsure/5+1"},
		{"**a **b*", `"**a *" em["b"]`, "10/unsure/0+2 10/unsure/4+2"},
		{"**!!", `"**!!"`, ""},
		{"**Memo:**below", `"**Memo:**below"`, "10/unsure/0+2 10/unsure/7+2"},
		{"item <span cla", `"item <span cla"`, "10/unsure/5+9"},
		{"**note <br", `"**note <br"`, "10/unsure/7+3"},
		{"`x` <a t=\"**b", `code("x") " <a t=\"**b"`, "10/unsure/4+9"},
		{"item < 8", `"item < 8"`, ""},
		{"pay $12", `"pay $12"`, ""},
		{"$5 and $6", `"$5 and $6"`, ""},
		{"cost $5 and $", `"cost $5 and $"`, ""},
	})
}

func TestIncompleteLinksStayInert(t *testing.T) {
	check(t, []want{
		{"[port](/pa", `link?["port"]`, "6/medium/10+1"},
		{"![moon](https://im", `image?["moon"]`, "6/medium/18+1"},
		{"[map](/a(b)", `link?["map"]`, "6/medium/11+1"},
		{"[map](/a(b(c", `link?["map"]`, "6/medium/12+3"},
		{`[a](<u v`, `link?["a"]`, "6/medium/8+2"},
		{`[a](/u "ti`, `link?["a"]`, "6/medium/10+2"},
		{`[a](/u 'ti`, `link?["a"]`, "6/medium/10+2"},
		{`[a](/u (ti`, `link?["a"]`, "6/medium/10+2"},
		{`[a](/u "t" `, `link?["a"]`, "6/medium/10+1"},
		{`[a](/u\`, `link?["a"]`, "6/medium/7+2"},
		{`[a](/u "t\`, `link?["a"]`, "6/medium/10+3"},
		{"**[lake](/l", `strong[link?["lake"]]`, "6/medium/11+1 5/high/11+2"},
		{"[**bold**](/u", `link?[strong["bold"]]`, "6/medium/13+1"},
		{"![](x", `image?[]`, "6/medium/5+1"},
		{"`[a](/u`", `code("[a](/u")`, ""},
		{"`[a](/u", `code?("[a](/u")`, "4/high/7+1"},
		{"[a](/u`b", `link?["a"]`, "6/medium/8+1"},
		{"[a](/u `b", `"[a](/u " code?("b")`, "4/high/9+1"},
		{"[port", `"[port"`, ""},
		{"![moon]", `"![moon]"`, ""},
		{"[x] y", `"[x] y"`, ""},
		{"[](x", `"[](x"`, ""},
		{"[a](", `"[a]("`, ""},
		{"[a](/u v", `"[a](/u v"`, ""},
		{`[a\](/u`, `"[a\\](/u"`, ""},
		{"[a](/$x^2", `link?["a"]`, "6/medium/9+1"},
	})
}

func TestMathProjection(t *testing.T) {
	check(t, []want{
		{"$$\nu+v$", `math?("\nu+v")`, "7/high/0+7"},
		{"$$u+v$$", `math("u+v")`, ""},
		{`\[x=y\`, `math?("x=y")`, "7/high/0+6"},
		{`\(u-v`, `math?("u-v")`, "7/high/0+5"},
		{"sum $a+b", `"sum " math?("a+b")`, "7/medium/4+4"},
		{"pay $12", `"pay $12"`, ""},
		{"$5+2$원", `"$5+2$원"`, ""},
		{"$45$개", `"$45$개"`, ""},
		{"$x$abc", `math("x") "abc"`, ""},
		{"**$a+b", `strong[math?("a+b")]`, "7/medium/2+5 7/medium/6+1 5/high/6+2"},
		{"**$$x+1$", `strong[math?("x+1")]`, "7/high/2+7 7/high/8+1 5/high/8+2"},
		{`*\(a`, `em[math?("a")]`, "7/high/1+5 7/high/4+2 5/high/4+1"},
	})
}

func TestMixedProse(t *testing.T) {
	check(t, []want{
		{"**a `b c", `strong["a " code?("b c")]`, "4/high/8+1 5/high/8+2"},
		{"*a [b](/u", `em["a " link?["b"]]`, "6/medium/9+1 5/high/9+1"},
		{"Run `make *` then **go", `"Run " code("make *") " then " strong["go"]`, "5/high/22+2"},
		{"see [docs](/a_b) and _note", `"see " link</a_b>["docs"] " and " em["note"]`, "5/high/26+1"},
		{"**The `x` value", `strong["The " code("x") " value"]`, "5/high/15+2"},
		{"> - **a\n>   b", `strong["a\nb"]`, "5/high/13+2"},
		{"**a\n===", `strong["a"]`, "5/high/3+2"},
		{"## **a", `strong["a"]`, "5/high/6+2"},
		{"a **b** c", `"a " strong["b"] " c"`, ""},
		{"**a ![i](/u", `strong["a " image?["i"]]`, "6/medium/11+1 5/high/11+2"},
	})
}
