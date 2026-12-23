package inline

import (
	"slices"
	"strings"
	"testing"
)

const backtick = "`"

func exact(kind FormulaKind, span, body string) seen {
	return seen{kind, Closed, Exact, span, body}
}

func TestFormulaPriceProse(t *testing.T) {
	onlyFormula(t, "$5 - total (", "$5+2$", ")")
	onlyFormula(t, "$5 - total (", "$x$", ")")
	onlyFormula(t, "$12.50/item:", `$x\$y$`, ".")
	onlyFormula(t, "가격 $５ + 세금 (", "$２^３$", ")입니다")
	onlyFormula(t, "가격 $５/개:", "$α$", " 끝")
	onlyFormula(t, "가격 $５/개（", "$２^３$", "）")
	onlyFormula(t, "가격 $５/개：", "$２^３$", "")
	onlyFormula(t, "$５:", "$2+3$", "")
}

func TestFormulaInvalidCloserYields(t *testing.T) {
	for _, tc := range []struct{ before, formula, after string }{
		{"$5+2$원, 수식 ", "$x$", ""},
		{"$２^3$９, ", "$α$", ""},
		{"$5 + 2$원, 수식 (", "$β$", ")"},
		{"$5 + 2$원, `text$` 및 ", "$x$", ""},
		{"$5+2$원, 수식 (", "$$ x $$", ")"},
		{"$5+2$원, 수식 (", `$\alpha$`, ")"},
		{"$5+2$원, 수식 (", "$2+(3)$", ")"},
		{"$5 - total (", "$$ x $$", ")"},
		{"$5 - total (", `$\alpha$`, ")"},
		{"$12.50/item:", "$$ x $$", ""},
		{"$12.50/item:", `$\alpha$`, ""},
		{"$5+2$원, 수식 （", `$\alpha$`, "）"},
		{"", `$2+3\:$`, ""},
		{"", `$2x\in\left]0,1\right[$`, ""},
		{`$2+3\:$원, 수식 `, "$x$", ""},
		{`$2x\in\left]0,1\right[$원, 수식 `, "$x$", ""},
		{"Set $HOME to ", "$x$", ""},
		{"Set $HOME to\t", "$2+3$", "."},
		{"Set $HOME to\u00a0", "$$ x $$", ""},
		{"Set $HOME to $5 and ", "$x$", ""},
		{`Set $HOME to \$5 and `, `$a\$b$`, ""},
	} {
		onlyFormula(t, tc.before, tc.formula, tc.after)
	}
}

func TestFormulaStopsBeforeCodeSpan(t *testing.T) {
	for _, before := range []string{
		"$a `b$` and ", "$a ``b`$`` and ", "$$a `b$$` and ",
		`\[a ` + backtick + `b\]` + backtick + ` and `, `\(` + backtick + `b\)` + backtick + ` and `,
		"$2+3 `b$` and ", "$a `code` b$ and ",
	} {
		onlyFormula(t, before, "$c$", "")
	}
	for _, tc := range []struct{ before, formula, after string }{
		{"", "$a `b$", " and plain text"},
		{"", "$a \\`b$", "` and plain text"},
		{"", "$a$", " `$b$`"},
		{"$5 (`$x$`) and ", "$y$", ""},
		{"$5 - ``$x$`` then ", "$α$", ""},
		{"$5 (`", "$x$", ")"},
		{"Use `literal $x$\n    continuation`. ", "$y$", ""},
		{"Use ``literal $x$\r\n\tcontinuation``. ", "$β$", ""},
		{"`a` \\``$x$` ", "$y$", ""},
		{"`a` \\```$x$`` ", "$y$", ""},
		{"`a` \\`", "$x$", "`"},
		{"`a` \\``", "$x$", "``"},
	} {
		onlyFormula(t, tc.before, tc.formula, tc.after)
	}
	checkViews(t, "$$a \\```b`` c$$", []seen{opened(Display, High, `$$`, "")})
	checkViews(t, "$$a ``b\\``` c$$", []seen{opened(Display, High, `$$`, "")})
	checkViews(t, "$$a \\``b\\`` c$$", []seen{opened(Display, High, `$$`, "")})
	checkMath(t, "$a `b$` and $c$", paragraph(`$a <code>b$</code> and <m inline "$c$" "c">`))
	checkMath(t, `\(`+`a `+backtick+`b\)`+backtick+` and $c$`, paragraph(`(a <code>b\)</code> and <m inline "$c$" "c">`))
}

func TestFormulaAfterAttachedCloser(t *testing.T) {
	for _, prefix := range []string{`$x$3`, `$x$5`, `$x$９`} {
		checkViews(t, prefix, nil)
		onlyFormula(t, prefix+" and ", "$z$", "")
		onlyFormula(t, prefix+" and `$hidden$` ", "$z$", "")
		onlyFormula(t, prefix+" then $5 and ", "$2+3$", "")
		onlyFormula(t, prefix+` and \$ `, `$u\$v$`, "")
	}
	checkViews(t, `$x$abc and $z$`, []seen{closed(Inline, `$x$`), closed(Inline, `$z$`)})
	checkMath(t, "$x$abc and `$hidden$` $z$", paragraph(`<m inline "$x$" "x">abc and <code>$hidden$</code> <m inline "$z$" "z">`))
	onlyFormula(t, "", `$x\$3 + y$`, "")
}

func TestFormulaLineEndings(t *testing.T) {
	for _, lineEnd := range []string{"\n", "\r\n"} {
		before := "```go" + lineEnd + "$x$" + lineEnd + "```" + lineEnd
		onlyFormula(t, before, "$z$", "")
		checkViews(t, "a $x$"+lineEnd+"b $y$", []seen{closed(Inline, "$x$"), closed(Inline, "$y$")})
	}
	for _, lineEnd := range []string{"\n", "\r", "\r\n"} {
		onlyFormula(t, "$2+"+lineEnd+"3$ then ", "$z$", "")
		checkViews(t, "sum $a+b"+lineEnd+"3$ then $z$", []seen{opened(Inline, Medium, "$a+b", "a+b"), closed(Inline, "$z$")})
	}
	checkViews(t, "a $x$\rb $y$", []seen{closed(Inline, "$x$"), closed(Inline, "$y$")})
}

func TestFormulaEscapedDollars(t *testing.T) {
	for _, tc := range []struct{ source, inner string }{
		{`\$\alpha\$`, `$\alpha$`},
		{`\$x$`, `$x$`},
		{`\\$x$`, `\<m inline "$x$" "x">`},
		{`$a\$b$`, `<m inline "$a\$b$" "a\$b">`},
		{`\$$x$`, `$<m inline "$x$" "x">`},
		{`$x\$3 + y$`, `<m inline "$x\$3 + y$" "x\$3 + y">`},
		{`Set $HOME to \$5 and $a\$b$`, `Set $HOME to $5 and <m inline "$a\$b$" "a\$b">`},
		{`\(x\\)`, `<m inline open high "\(x\\)" "x\\)">`},
		{`\\(x\\)`, `\(x\)`},
		{`$\\alpha$`, `<m inline "$\\alpha$" "\\alpha">`},
	} {
		checkMath(t, tc.source, paragraph(tc.inner))
	}
}

func TestFormulaYieldsToEarlierSpans(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"`$x$`", paragraph("<code>$x$</code>")},
		{"```go\n$x$\n```", "<pre><code class=\"language-go\">$x$\n</code></pre>\n"},
		{"~~~txt\n$$\nu+v$\n~~~", "<pre><code class=\"language-txt\">$$\nu+v$\n</code></pre>\n"},
		{"~~~math\r\n  x% note\r\n~~~~\r\n", "<pre><code class=\"language-math\">  x% note\r\n</code></pre>\n"},
		{"    $x$\n\t$$y$$", "<pre><code>$x$\n$$y$$\n</code></pre>\n"},
		{"<div>\n$x$\n</div>\n", "<div>\n$x$\n</div>\n"},
		{"<span title=\"$x$\">y</span>", paragraph(`<span title="$x$">y</span>`)},
		{"<http://a.b/$x$>", paragraph(`<a href="http://a.b/$x$">http://a.b/$x$</a>`)},
		{"[a]($x$)", paragraph(`<a href="$x$">a</a>`)},
		{"[t]: $x$\n\n[t]", paragraph(`<a href="$x$">t</a>`)},
		{"`*$x$*`", paragraph("<code>*$x$*</code>")},
		{"$a <b> c$", paragraph(`<m inline "$a <b> c$" "a <b> c">`)},
		{"$[a](b)$", paragraph(`<m inline "$[a](b)$" "[a](b)">`)},
		{"[$x$](abc)", paragraph(`<a href="abc"><m inline "$x$" "x"></a>`)},
	} {
		checkMath(t, tc.source, tc.want)
	}
}

func TestFormulaTables(t *testing.T) {
	checkMath(t, "| a | $x$ |\n|---|---|\n| b | $$y$$ |",
		"<table>\n<thead>\n<tr>\n<th>a</th>\n<th><m inline \"$x$\" \"x\"></th>\n</tr>\n</thead>\n"+
			"<tbody>\n<tr>\n<td>b</td>\n<td><m display \"$$y$$\" \"y\"></td>\n</tr>\n</tbody>\n</table>\n")
	checkMath(t, "| $x | $y$ |\n|---|---|",
		"<table>\n<thead>\n<tr>\n<th>$x</th>\n<th><m inline \"$y$\" \"y\"></th>\n</tr>\n</thead>\n</table>\n")
	checkMath(t, "| $\\alpha | $z$ |\n|---|---|",
		"<table>\n<thead>\n<tr>\n<th><m inline open medium \"$\\alpha\" \"\\alpha\"></th>\n"+
			"<th><m inline \"$z$\" \"z\"></th>\n</tr>\n</thead>\n</table>\n")
	checkMath(t, "| $a\\|b$ | $c$ |\n|---|---|\n| `$d$` | $e$ |",
		"<table>\n<thead>\n<tr>\n<th><m inline \"$a\\|b$\" \"a\\|b\"></th>\n<th><m inline \"$c$\" \"c\"></th>\n</tr>\n</thead>\n"+
			"<tbody>\n<tr>\n<td><code>$d$</code></td>\n<td><m inline \"$e$\" \"e\"></td>\n</tr>\n</tbody>\n</table>\n")
}

func TestFormulaWithEmphasis(t *testing.T) {
	for _, tc := range []struct{ source, inner string }{
		{"*$x$*", `<em><m inline "$x$" "x"></em>`},
		{"**bold $x_i$ bold**", `<strong>bold <m inline "$x_i$" "x_i"> bold</strong>`},
		{"$a *b* c$", `<m inline "$a *b* c$" "a *b* c">`},
		{"***$x$***", `<em><strong><m inline "$x$" "x"></strong></em>`},
		{"_a $x_1$ b_", `<em>a <m inline "$x_1$" "x_1"> b</em>`},
		{"$x$*y*", `<m inline "$x$" "x"><em>y</em>`},
		{"**$x$**삼성", `<strong><m inline "$x$" "x"></strong>삼성`},
		{"漢字**$x$**です", `漢字<strong><m inline "$x$" "x"></strong>です`},
		{`*$\alpha*`, `*<m inline open medium "$\alpha*" "\alpha*">`},
		{"*~~$x$~~*", `<em><del><m inline "$x$" "x"></del></em>`},
		{"**$x$**", `<strong><m inline "$x$" "x"></strong>`},
	} {
		checkMath(t, tc.source, paragraph(tc.inner))
	}
}

func TestFormulaNextToCJK(t *testing.T) {
	checkViews(t, "수식 $x$ 입니다", []seen{closed(Inline, "$x$")})
	checkViews(t, "수식 $x$，입니다", []seen{closed(Inline, "$x$")})
	checkViews(t, "**수식** $x_i^2$ 이다", []seen{closed(Inline, "$x_i^2$")})
	checkViews(t, "가격은 $5 또는 $10입니다", nil)
	checkViews(t, "수식 $x_1$입니다", []seen{closed(Inline, "$x_1$")})
	checkViews(t, "これは$x$です", []seen{closed(Inline, "$x$")})
	checkViews(t, "가격 $5, 수식 $x$", []seen{closed(Inline, "$x$")})
	checkViews(t, "수식은 $\\alpha 는", []seen{opened(Inline, Medium, `$\alpha 는`, `\alpha 는`)})
}

func TestFormulaInContainers(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   []seen
	}{
		{"> $$\n> a+b\n> $$", []seen{exact(Display, "$$\n> a+b\n> $$", "\na+b\n")}},
		{"- $$x$$\n- $y$", []seen{exact(Display, "$$x$$", "x"), closed(Inline, "$y$")}},
		{"1. $x$", []seen{closed(Inline, "$x$")}},
		{"# $x$", []seen{closed(Inline, "$x$")}},
		{"$$\n  x\n$$", []seen{exact(Display, "$$\n  x\n$$", "\nx\n")}},
		{"  $$x$$  ", []seen{closed(Display, "$$x$$")}},
		{"> $\\alpha", []seen{opened(Inline, Medium, `$\alpha`, `\alpha`)}},
		{"> \\(a\n> b\\)", []seen{exact(Inline, `\(a`+"\n"+`> b\)`, "a\nb")}},
		{"Title $$x$$\n=====", []seen{closed(Display, "$$x$$")}},
		{"$$a$$\n\n$$b$$", []seen{closed(Display, "$$a$$"), closed(Display, "$$b$$")}},
		{"- $$\n  a+b\n  $$", []seen{exact(Display, "$$\n  a+b\n  $$", "\na+b\n")}},
		{"# $$x$$ #", []seen{closed(Display, "$$x$$")}},
		{"![alt $x$](u)", []seen{closed(Inline, "$x$")}},
		{"[$$x](y)", []seen{opened(Display, High, "$$x](y)", "x](y)")}},
		{"$$\n\n$$", []seen{opened(Display, High, `$$`, ""), opened(Display, High, `$$`, "")}},
	} {
		checkViews(t, tc.source, tc.want)
	}
}

func TestFormulaNextToBreaksAndTags(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"a $x$\nb", paragraph("a <m inline \"$x$\" \"x\">\nb")},
		{"a\n$x$ b", paragraph("a\n<m inline \"$x$\" \"x\"> b")},
		{"$$\nx\n$$\nb", paragraph("<m display \"$$\nx\n$$\" \"\nx\n\">\nb")},
		{"sum $a+b  \nx", paragraph("sum <m inline open medium \"$a+b\" \"a+b\"><br>\nx")},
		{`\\[x\\]`, paragraph(`\[x\]`)},
		{"<!-- $x$ -->", "<!-- $x$ -->"},
		{"$a <http://x> b$", paragraph(`<m inline "$a <http://x> b$" "a <http://x> b">`)},
		{"![alt $x$](u)", paragraph(`<img src="u" alt="alt ">`)},
	} {
		checkMath(t, tc.source, tc.want)
	}
}

func TestFormulaDiffersFromCorpusRows(t *testing.T) {
	checkViews(t, "$x$abc", []seen{closed(Inline, "$x$")})
	checkViews(t, "[cost $x$](abc)", []seen{closed(Inline, "$x$")})
}

func TestFormulaCorpusRows(t *testing.T) {
	for _, tc := range []struct {
		id, source string
		want       []seen
	}{
		{"math-1", "$x+7$", []seen{closed(Inline, "$x+7$")}},
		{"math-2", "$$x^3$$", []seen{closed(Display, "$$x^3$$")}},
		{"math-3", `\(u-v\)`, []seen{closed(Inline, `\(u-v\)`)}},
		{"math-4", `\[x=y\]`, []seen{closed(Display, `\[x=y\]`)}},
		{"math-5", "$$\na+b\n$$", []seen{closed(Display, "$$\na+b\n$$")}},
		{"math-6", "$2+7$", []seen{closed(Inline, "$2+7$")}},
		{"math-7", `\$x$`, nil},
		{"math-8", "`$x$`", nil},
		{"math-10", "```go\n$x$\n```", nil},
		{"math-11", "<div>\n$x$\n</div>\n", nil},
		{"math-12", "$5 and $10", nil},
		{"math-13", "$45$", nil},
		{"math-14", "$PATH$", nil},
		{"math-15", "$ x$", nil},
		{"math-16", "$x $", nil},
		{"math-17", "$x$3", nil},
		{"math-19", "$a\nb$", nil},
		{"math-20", "$missing", nil},
		{"math-21", "Cost $5.50 today.", nil},
		{"math-22", "$" + strings.Repeat("x", 4097) + "\n", nil},
		{"healing-55", "$$\nu+v$", []seen{opened(Display, High, "$$\nu+v$", "\nu+v$")}},
		{"healing-56", "$$u+v$$", []seen{closed(Display, "$$u+v$$")}},
		{"healing-57", "~~~txt\n$$\nu+v$\n~~~", nil},
		{"healing-58", "sum $a+b", []seen{opened(Inline, Medium, "$a+b", "a+b")}},
		{"healing-59", "pay $12", nil},
		{"healing-60", "~~~txt\nsum $a+b\n~~~", nil},
	} {
		doc, src := mathParse(t, tc.source)
		if got := formulas(doc, src); !slices.Equal(got, tc.want) {
			t.Errorf("%s %q: got %s, want %s", tc.id, tc.source, quoteViews(got), quoteViews(tc.want))
		}
	}
}
