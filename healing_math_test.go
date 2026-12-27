package marksani_test

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/math"
	"github.com/gosuda/marksani/termmath"
)

func TestPreviewHealingRevertsOnFinish(t *testing.T) {
	for _, tc := range []struct {
		src         string
		previewHTML string
		finalHTML   string
	}{
		{"**orbit _fast", "<p><strong>orbit <em>fast</em></strong></p>\n", "<p>**orbit _fast</p>\n"},
		{"[port](/pa", "<p><a>port</a></p>\n", "<p>[port](/pa</p>\n"},
		{"![moon](https://im", `<p><span class="pending-image">moon</span></p>` + "\n", "<p>![moon](https://im</p>\n"},
		{"sum $a+b", `<p>sum <span class="math-inline">a+b</span></p>` + "\n", "<p>sum $a+b</p>\n"},
		{"$$\nu+v$", `<div class="math-display">u+v</div>` + "\n", "<p>$$\nu+v$</p>\n"},
		{"item <span cla", "<p>item </p>\n", "<p>item &lt;span cla</p>\n"},
		{"Notes\n-", "<p>Notes</p>\n", "<h2>Notes</h2>\n"},
		{"- > 42", "<ul>\n<li>&gt; 42</li>\n</ul>\n", "<ul>\n<li>\n<blockquote>\n<p>42</p>\n</blockquote>\n</li>\n</ul>\n"},
	} {
		var s marksani.Stream
		write(t, &s, []byte(tc.src))
		snap := s.Snapshot()
		if snap.Committed+snap.Tail != tc.previewHTML || marksani.Preview([]byte(tc.src)) != tc.previewHTML {
			t.Errorf("%q preview = %q, want %q", tc.src, snap.Committed+snap.Tail, tc.previewHTML)
		}
		done := s.Finish()
		if done.Committed != tc.finalHTML || marksani.Render([]byte(tc.src)) != tc.finalHTML {
			t.Errorf("%q final = %q, want %q", tc.src, done.Committed, tc.finalHTML)
		}
	}
}

func TestStreamingMathAndTablesConvergeAtEveryCut(t *testing.T) {
	for _, src := range []string{
		"# Formulas\n\nInline $x^2 + 1$ and \\(u - v\\).\n\n$$\n\\frac{a+b}{2}\n$$\n\n```math\ny = z\n```\n",
		"\\begin{equation}\nE = mc^2\n\\end{equation}\n\n| Expr | Code |\n| --- | --- |\n| $2+7$ | `a|b` |\n",
		"Cost $5.50 today and $PATH stays prose, while **[guide](https://example.org/a(b))** resolves.\n",
	} {
		for cut := 0; cut <= len(src); cut++ {
			checkStream(t, src, cut)
			checkBlockSplit(t, []byte(src), cut)
		}
	}
}

func TestRootMathScannerParity(t *testing.T) {
	for _, tc := range []struct {
		src      string
		wantMath []string
	}{
		{"$a `b$` and $c$", []string{"c"}},
		{"$a `code` b$ and $c$", []string{"c"}},
		{`\(a ` + "`" + `b\)` + "`" + ` and $c$`, []string{"c"}},
		{"$2+3 `b$` and $c$", []string{"c"}},
		{"$a `b$ and plain text", []string{"a `b"}},
		{"$a \\`b$` and plain text", []string{"a \\`b"}},
		{`\(a ` + "`" + `b\) and plain text`, []string{"a `b"}},
		{"$x$3 and $z$", []string{"z"}},
		{"$x+$5+2$ and $z$", []string{"z"}},
		{"$x+$5+$2+1$", []string{"2+1"}},
		{"$x+$y+$z$", []string{"z"}},
		{"Set $HOME to $5 and $x$", []string{"x"}},
		{"$AB: 数量(件数)$`price$`", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[guide](overview \"price$\")", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[price$](https://example.org)", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[price$](overview)", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[guide](https://example.org)$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$[指南](overview)$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$<https://example.org/?q=price$>", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$、其中$\\alpha$", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$、其中：$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"($AB: 数量(件数)$)其中：$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"[$AB: 数量(件数)$] and [$\\alpha$]", []string{"AB: 数量(件数)", "\\alpha"}},
		{"[$AB: 数量(件数)$] and [$x^2$]", []string{"AB: 数量(件数)", "x^2"}},
		{"$AB: 数量(件数)$<span title=\"price$\">", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$<span title=\"price$\">$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+<span title=\"price$\">", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$+<span title=\"a\">b</span>+$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+1+$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$-1-$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+1,$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$-1,$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+x+$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+\\alpha+$(1)$", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[1]$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$|x|$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$+1+$\\alpha$+2+$\\beta$", []string{"AB: 数量(件数)", "\\alpha", "\\beta"}},
		{"$AB，$+1+$\\alpha$", []string{"AB，", "\\alpha"}},
		{"设置 $HOME: 见指南(可选)$\\alpha$+1+$\\beta$。", []string{"\\alpha", "\\beta"}},
		{"设置 $HOME，$\\frac{a}{b}$+1+$\\beta$", []string{"\\frac{a}{b}", "\\beta"}},
		{"设置 $HOME: 见指南(可选)$\\frac{a}{b}$+1+$\\beta$", []string{"\\frac{a}{b}", "\\beta"}},
		{"设置 $HOME，$[1]$[2]$\\beta$", []string{"[1]", "\\beta"}},
		{"设置 $HOME，$\\alpha$-y$。", []string{"\\alpha"}},
		{"设置 $HOME: 见指南(可选)$\\alpha$-y$。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview)(optional)$\\alpha$-y$。", []string{"\\alpha"}},
		{"设置 $HOME，$+1$-y$。", []string{"+1"}},
		{"设置 $HOME: 见指南(可选)$x^+$。", []string{"x^+"}},
		{"设置 $HOME，$\\alpha^*$。", []string{"\\alpha^*"}},
		{"设置 $HOME: 见指南(可选)$x^*$。", []string{"x^*"}},
		{"设置 $HOME，$x^ *$。", []string{"x^ *"}},
		{"设置 $HOME，$x_+$。", []string{"x_+"}},
		{"设置 $HOME，$\\mathbb{R}_>$。", []string{"\\mathbb{R}_>"}},
		{"设置 $HOME，$\\left< x \\right>$。", []string{"\\left< x \\right>"}},
		{"设置 $HOME，$\\left( x \\right/$。", []string{"\\left( x \\right/"}},
		{"$AB: 数量(件数)$<!-- price$ -->", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$<?pi price$ ?>", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$<![CDATA[price$]]>", []string{"AB: 数量(件数)"}},
		{"$AB，$", []string{"AB，"}},
		{"$AB；$", []string{"AB；"}},
		{"$AB：$ and $\\alpha$", []string{"AB：", "\\alpha"}},
		{"$AB: 数量，$", []string{"AB: 数量，"}},
		{"设置 $HOME，$x$。", []string{"x"}},
		{"设置 $HOME，$\\alpha$。", []string{"\\alpha"}},
		{"[$AB: 数量(件数)$], [$\\alpha$]", []string{"AB: 数量(件数)", "\\alpha"}},
		{"\"$AB: 数量(件数)$\" and \"$\\alpha$\"", []string{"AB: 数量(件数)", "\\alpha"}},
		{"'$AB: 数量(件数)$' and '$\\alpha$'", []string{"AB: 数量(件数)", "\\alpha"}},
		{"*$AB: 数量(件数)$* and *$\\alpha$*", []string{"AB: 数量(件数)", "\\alpha"}},
		{"_$AB: 数量(件数)$_ and _$\\alpha$_", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$--see ($\\alpha$)", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$-see ($\\alpha$)", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$[注]：$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"$AB: 数量(件数)$[optional]($\\alpha$)", []string{"AB: 数量(件数)"}},
		{"$AB: 数量(件数)$[![alt](img.png \"p$\")](https://example.org)$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"设置 $HOME: 见指南(可选)$[0,1]$。", []string{"[0,1]"}},
		{"设置 $HOME: 见指南(可选)$-x$。", []string{"-x"}},
		{"设置 $HOME: 见指南(可选)$|x|$。", []string{"|x|"}},
		{"Set $HOME for 1920×1080 output ($x$).", []string{"x"}},
		{"Pay $5 [guide](https://example.org \"Run `setup` from bash$\")", nil},
		{"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\") ($x$)", []string{"x"}},
		{"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\") and $x$", []string{"x"}},
		{"[guide][ref]($x$)\n\n[ref]: /guide", []string{"x"}},
		{"[guide][]($x$)\n\n[guide]: https://example.org", []string{"x"}},
		{"[outer [ref]]($x$)\n\n[ref]: https://example.org", []string{"x"}},
		{"$f[x](y)$", []string{"f[x](y)"}},
		{"$dp[i](u.val)$", []string{"dp[i](u.val)"}},
		{"$φ[i](u.val)$", []string{"φ[i](u.val)"}},
		{"$α₁[i](u.val)$", []string{"α₁[i](u.val)"}},
		{"$矩阵[i](u.val)$", []string{"矩阵[i](u.val)"}},
		{"$AB 甲 [i](x)$", []string{"AB 甲 [i](x)"}},
		{"$AB 甲[i](u.val)$", []string{"AB 甲[i](u.val)"}},
		{"$AB, 甲[i](x)$", []string{"AB, 甲[i](x)"}},
		{"$AB, 甲 [i](x)$", []string{"AB, 甲 [i](x)"}},
		{"$PATH: 甲[i](x)$", []string{"PATH: 甲[i](x)"}},
		{"$PATH: 甲[i](u.val)$", []string{"PATH: 甲[i](u.val)"}},
		{"$AB: 甲[idx](val)^2$", []string{"AB: 甲[idx](val)^2"}},
		{"$AB: 甲[idx](u.val)^2$", []string{"AB: 甲[idx](u.val)^2"}},
		{"$AB: 甲[idx](val)$", []string{"AB: 甲[idx](val)"}},
		{"$AB: 甲[idx](val) + 1$", []string{"AB: 甲[idx](val) + 1"}},
		{"$AB: 甲[idx](val) - 1$", []string{"AB: 甲[idx](val) - 1"}},
		{"$AB: 甲[idx](val) - (x + 1)$", []string{"AB: 甲[idx](val) - (x + 1)"}},
		{"$AB: 甲[idx](val)(x-y)$", []string{"AB: 甲[idx](val)(x-y)"}},
		{"$AB: 甲[idx](val) (x-y)$", []string{"AB: 甲[idx](val) (x-y)"}},
		{"$AB: 甲[idx](val)(x)$", []string{"AB: 甲[idx](val)(x)"}},
		{"$AB: 甲[idx](val)[k]$", []string{"AB: 甲[idx](val)[k]"}},
		{"$AB: 甲[idx](val) (x)$", []string{"AB: 甲[idx](val) (x)"}},
		{"$AB: 甲[idx](val) [k]$", []string{"AB: 甲[idx](val) [k]"}},
		{"$AB: 甲[idx](val) (dx-dy)$", []string{"AB: 甲[idx](val) (dx-dy)"}},
		{"$AB: 甲[idx](val) (x-dx)$", []string{"AB: 甲[idx](val) (x-dx)"}},
		{"$AB: 甲[idx](val) (offset-1)$", []string{"AB: 甲[idx](val) (offset-1)"}},
		{"$AB: 甲[idx](val)(offset-1)$", []string{"AB: 甲[idx](val)(offset-1)"}},
		{"$AB: 甲[idx](val) (max-min)$", []string{"AB: 甲[idx](val) (max-min)"}},
		{"$AB: 甲[idx](val) offset-x$", []string{"AB: 甲[idx](val) offset-x"}},
		{"$2 + 𝑓'$", []string{"2 + 𝑓'"}},
		{"$2 + 𝑥'$", []string{"2 + 𝑥'"}},
		{"$2 + x '$", []string{"2 + x '"}},
		{"$2 + 𝑥 '$", []string{"2 + 𝑥 '"}},
		{"$2 + 甲'$", []string{"2 + 甲'"}},
		{"$AB '$", []string{"AB '"}},
		{"$AB ∈ ]0,1[$", []string{"AB ∈ ]0,1["}},
		{"$AB, ]0,1[$", []string{"AB, ]0,1["}},
		{"$AB ∈ [0,1[$", []string{"AB ∈ [0,1["}},
		{"$2 + ]0,1[$", []string{"2 + ]0,1["}},
		{"$2 + ]lo,hi[$", []string{"2 + ]lo,hi["}},
		{"$2 + [lo,hi[$", []string{"2 + [lo,hi["}},
		{"$2 + 3，$", []string{"2 + 3，"}},
		{"$2+f[x](y)$", []string{"2+f[x](y)"}},
		{"$2 + f[x](y)$", []string{"2 + f[x](y)"}},
		{"$2 f[x](y)^2$", []string{"2 f[x](y)^2"}},
		{"$2 sin x/y [x](y)^2$", []string{"2 sin x/y [x](y)^2"}},
		{"$2 /sin [x](y)^2$", []string{"2 /sin [x](y)^2"}},
		{"$AB sin dx/dt [x](y)$", []string{"AB sin dx/dt [x](y)"}},
		{"$AB arcsin dx/dt [x](y)^2$", []string{"AB arcsin dx/dt [x](y)^2"}},
		{"$AB arccos dx/dt [x](y)^2$", []string{"AB arccos dx/dt [x](y)^2"}},
		{"$AB arctan dx/dt [x](y)^2$", []string{"AB arctan dx/dt [x](y)^2"}},
		{"$AB dx/dt [x](y)^2$", []string{"AB dx/dt [x](y)^2"}},
		{"$AB dx dV/dt [x](y)^2$", []string{"AB dx dV/dt [x](y)^2"}},
		{"$AB dP/dT [x](y)^2$", []string{"AB dP/dT [x](y)^2"}},
		{"$2! f[x](y)^2$", []string{"2! f[x](y)^2"}},
		{"$2! [x](y)^2$", []string{"2! [x](y)^2"}},
		{"$AB f[x](y)$", []string{"AB f[x](y)"}},
		{"$AB [x](y)$", []string{"AB [x](y)"}},
		{"$AB/x f[x](y)$", []string{"AB/x f[x](y)"}},
		{"$AB/x [z](y)$", []string{"AB/x [z](y)"}},
		{"$AB a/bc [x](y)$", []string{"AB a/bc [x](y)"}},
		{"$AB, f[x](y)$", []string{"AB, f[x](y)"}},
		{"$AB, [x](y)$", []string{"AB, [x](y)"}},
		{"$AB: [x](y)$", []string{"AB: [x](y)"}},
		{"$PATH: f[x](y)$", []string{"PATH: f[x](y)"}},
		{"$FN! f[x](y)$", []string{"FN! f[x](y)"}},
		{"$FN! [x](y)$", []string{"FN! [x](y)"}},
		{"$LHS = f[x](y)$", []string{"LHS = f[x](y)"}},
		{"$LHS := f[x](y)$", []string{"LHS := f[x](y)"}},
		{"$LHS:=f[x](y)$", []string{"LHS:=f[x](y)"}},
		{"Set $PATH: see [guide](guide.md) ($x$).", []string{"x"}},
		{"Set $PATH: see [guide](guide.md)($x$).", []string{"x"}},
		{"Set $HOME/bin: see [guide](guide.md) ($x$).", []string{"x"}},
		{"Set $HOME/bin: see [guide](guide.md)($x$).", []string{"x"}},
		{"Set $HOME via [guide](overview) ($\\alpha$).", []string{"\\alpha"}},
		{"Set $HOME via [guide](overview)($x$).", []string{"x"}},
		{"Set $PATH for non-[POSIX](overview) ($\\alpha$).", []string{"\\alpha"}},
		{"Check $HOME! See [guide](overview) ($\\alpha$).", []string{"\\alpha"}},
		{"Cost $5($x$).", []string{"x"}},
		{"Cost $5/item ($x$).", []string{"x"}},
		{"Cost $5/day ($x$).", []string{"x"}},
		{"Set $HOME ($x$).", []string{"x"}},
		{"Set $HOME: [guide](overview) ($x$).", []string{"x"}},
		{"Set $HOME: [guide](overview) ($\\alpha$).", []string{"\\alpha"}},
		{"Set $PATH: see /usr/bin [guide](overview) ($\\alpha$).", []string{"\\alpha"}},
		{"Set $PATH: /usr/bin [guide](overview) ($x$).", []string{"x"}},
		{"Set $PATH: see ./bin [guide](overview) ($x$).", []string{"x"}},
		{"Set $PATH: see /etc [guide](overview) ($x$).", []string{"x"}},
		{"Set $PATH: see docs/setup [guide](overview) ($x$).", []string{"x"}},
		{"Set $PATH: see /opt/go-1.22 [guide](overview) ($x$).", []string{"x"}},
		{"Set $PATH to db/dl/ [guide](overview) ($x$).", []string{"x"}},
		{"参考 $HOME: 详见[指南](guide.md) ($x$)。", []string{"x"}},
		{"参考 $HOME: 详见[指南](overview) ($x$)。", []string{"x"}},
		{"参考 $HOME：详见[指南](overview)（$x$）。", []string{"x"}},
		{"设置 $HOME，见[指南](guide.md) ($x$)。", []string{"x"}},
		{"设置 $HOME: 见[指南](guide.md) ($x$)。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) ($x$)。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) ($\\alpha$)。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview) - ($\\alpha$)。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview) -- ($x$)。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) non-default ($\\alpha$)。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview) for non-default values like \"$x$\"。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) for non-default values like \"$\\alpha$\"。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview) non-default '$x$'。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) UTF-8 \"$x$\"。", []string{"x"}},
		{"Set $HOME via [guide](overview) for non-default values like \"$x$\".", []string{"x"}},
		{"Set $HOME ($\\alpha$).", []string{"\\alpha"}},
		{"Set $HOME for non-default values like \"$x$\".", []string{"x"}},
		{"Set $HOME for non-default values like \"$\\alpha$\".", []string{"\\alpha"}},
		{"Cost $5/day for non-default values like \"$x$\".", []string{"x"}},
		{"Cost $5/day for non-default values like '$x$'.", []string{"x"}},
		{"设置 $HOME: 见[指南](overview)(可选)$x$。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview)(可选)$\\alpha$。", []string{"\\alpha"}},
		{"设置 $HOME: 见[指南](overview) (可选) $x$。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview)(optional)$x$。", []string{"x"}},
		{"设置 $HOME: 见[指南](overview)(optional) $x$。", []string{"x"}},
		{"设置 $HOME: 见指南(可选)$x$。", []string{"x"}},
		{"设置 $HOME: 见指南(可选)$\\alpha$。", []string{"\\alpha"}},
		{"$AB: 数量(件数)$、$\\alpha$", []string{"AB: 数量(件数)", "\\alpha"}},
		{"设置 $HOME: 见[指南](overview) for de-identified examples like \"$x$\"。", []string{"x"}},
		{"Set $HOME for non-default values like '$x$'.", []string{"x"}},
		{"Set $HOME for UTF-8 output like \"$x$\".", []string{"x"}},
		{"Set $HOME: read [notes] first, then [$x$].", []string{"x"}},
		{"Pay $5/day [note], then [$x$]", []string{"x"}},
		{"费用 $5/day，$x$。", []string{"x"}},
		{"The rate is $5/day for UTF-8 output like \"$x$\".", []string{"x"}},
		{"设置 $HOME: 见[指南](overview) 按 ` 键 ($\\alpha$)。", []string{"\\alpha"}},
		{"设置 $HOME，见[指南](overview) ($x$)。", []string{"x"}},
		{"设置 $HOME，见[指南](overview)（$x$）。", []string{"x"}},
		{"设置 $HOME，见[指南](overview)：$\\alpha > 0$。", []string{"\\alpha > 0"}},
		{"$\\sqrt[3]{8}$\n\n[3]: /notes", []string{"\\sqrt[3]{8}"}},
		{"$a[i][j](x)$\n\n[j]: /notes", []string{"a[i][j](x)"}},
		{"$f[x](y)$ and [guide](https://example.org \"Run `setup` from bash$\")", []string{"f[x](y)"}},
		{"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\")($f[x](y)$)", []string{"f[x](y)"}},
		{"Pay $5 [guide](https://example.org) + 1$", nil},
		{"Pay $5 via [guide](guide.md) + 1$", nil},
		{"Pay $5 via [guide](overview) + 1$.", nil},
		{"Pay $5 via [guide][ref] + 1$.\n\n[ref]: /overview", nil},
		{"Set $HOME via [guide](https://example.org) and pay 5$", nil},
		{"Set $HOME via [guide](guide.md) and pay 5$", nil},
		{"Set $PATH: see [guide](overview) and pay 5$", nil},
		{"Use $f[i](x)$per item", nil},
		{"Use $2 + f[i](x)$per item", nil},
	} {
		checkRootMathFormulas(t, tc.src, tc.wantMath)
	}
}

func checkRootMathFormulas(t *testing.T, src string, want []string) {
	t.Helper()
	var got []string
	for _, b := range marksani.Blocks([]byte(src)) {
		visitRuns(b, func(r marksani.Run) {
			if r.Kind == marksani.InlineMath {
				got = append(got, r.Text)
			}
		})
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Blocks(%q) math = %#v, want %#v", src, got, want)
	}
	for cut := 0; cut <= len(src); cut++ {
		checkStream(t, src, cut)
		checkBlockSplit(t, []byte(src), cut)
	}
}

func TestPriceAndShellVarBeforeDollarLinkTitleKeepLinksAndMath(t *testing.T) {
	for _, src := range []string{
		"Pay $5 [guide](https://example.org \"Run `setup` from bash$\")",
		"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\")",
		"Set $HOME via [guide](https://example.org)",
	} {
		checkLinkWithoutMath(t, src, "https://example.org")
	}
	for _, src := range []string{
		"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\")($x$)",
		"Set $HOME via [guide](https://example.org \"Run `setup` from bash$\") and $x$",
		"[guide][ref]($x$)\n\n[ref]: https://example.org",
	} {
		checkLinkWithTrailingMath(t, src, "https://example.org", "x")
	}
	checkRelativeShellLinkCases(t)
	checkExtensionlessAndRejectedCloserCases(t)
}

func checkRelativeShellLinkCases(t *testing.T) {
	t.Helper()
	for _, src := range []string{
		"Set $PATH: see [guide](guide.md)",
		"Set $HOME/bin: see [guide](guide.md)",
		"Set $HOME via [guide](guide.md)",
		"设置 $HOME，见[指南](guide.md)。",
		"设置 $HOME：见[指南](guide.md)。",
		"设置 $HOME: 见[指南](guide.md)。",
	} {
		checkLinkWithoutMath(t, src, "guide.md")
	}
	for _, src := range []string{
		"Set $PATH: see [guide](guide.md) ($x$).",
		"Set $PATH: see [guide](guide.md)($x$).",
		"Set $HOME/bin: see [guide](guide.md) ($x$).",
		"Set $HOME/bin: see [guide](guide.md)($x$).",
		"Pay $5: see [guide](guide.md)($x$).",
		"设置 $HOME，见[指南](guide.md) ($x$)。",
		"设置 $HOME: 见[指南](guide.md) ($x$)。",
	} {
		checkLinkWithTrailingMath(t, src, "guide.md", "x")
	}
}

func checkExtensionlessAndRejectedCloserCases(t *testing.T) {
	t.Helper()
	for _, src := range []string{
		"Check $HOME! [guide](overview)",
		"Check $HOME! See [guide](overview)",
		"Set $PATH: see /usr/bin [guide](overview).",
		"Set $PATH: /usr/bin [guide](overview).",
		"Set $PATH: see ./bin [guide](overview).",
		"Set $PATH: see /etc [guide](overview).",
		"Set $PATH: see docs/setup [guide](overview).",
		"Set $PATH to db/dl/ [guide](overview).",
		"参考 $HOME: 详见[指南](overview)。",
		"设置 $HOME: 见[指南](overview)。",
		"参考 $HOME：详见[指南](overview)。",
		"设置 $HOME，见[指南](overview)。",
		"Pay $5 via [guide](overview) + 1$.",
	} {
		checkLinkWithoutMath(t, src, "overview")
	}
	checkLinkWithoutMath(t, "Pay $5 via [guide][ref] + 1$.\n\n[ref]: /overview", "/overview")
	checkLinkWithoutMath(t, "参考 $HOME: 详见[指南](guide.md)。", "guide.md")
	checkLinkWithTrailingMath(t, "Set $HOME: [guide](overview) ($x$).", "overview", "x")
	for _, tc := range []struct{ src, tex string }{
		{"Set $HOME via [guide](overview) ($\\alpha$).", `\alpha`},
		{"Set $HOME via [guide](overview)($x$).", "x"},
		{"Check $HOME! See [guide](overview) ($\\alpha$).", `\alpha`},
		{"Set $PATH: see /etc [guide](overview) ($x$).", "x"},
		{"Set $PATH: see docs/setup [guide](overview) ($x$).", "x"},
		{"设置 $HOME，见[指南](overview) ($x$)。", "x"},
		{"设置 $HOME: 见[指南](overview) - ($\\alpha$)。", `\alpha`},
		{"Set $HOME via [guide](overview) for non-default values like \"$x$\".", "x"},
		{"设置 $HOME: 见[指南](overview) for non-default values like \"$x$\"。", "x"},
		{"设置 $HOME: 见[指南](overview) for non-default values like \"$\\alpha$\"。", `\alpha`},
		{"设置 $HOME: 见[指南](overview)(可选)$x$。", "x"},
		{"设置 $HOME: 见[指南](overview)(可选)$\\alpha$。", `\alpha`},
		{"设置 $HOME: 见[指南](overview)(optional)$x$。", "x"},
		{"$AB: 数量(件数)$[guide](overview \"price$\")", "AB: 数量(件数)"},
	} {
		checkLinkWithTrailingMath(t, tc.src, "overview", tc.tex)
	}
	for _, src := range []string{
		"Use $f[i](x)$per item",
		"Use $φ[i](u.val)$per item",
		"Use $矩阵[i](u.val)$per item",
		"Use $AB 甲[i](u.val)$per item",
		"Use $AB, 甲[i](x)$per item",
		"Use $PATH: 甲[i](u.val)$per item",
		"Use $PATH: 甲[idx](val)$per item",
		"Use $AB: 甲[idx](val)^2$per item",
		"Use $AB: 甲[idx](val)(x-y)$per item",
		"Use $AB: 甲[idx](val) (offset-1)$per item",
		"Use $AB: 甲[idx](val)(x)$per item",
		"Use $2 + f[i](x)$per item",
	} {
		if strings.Contains(marksani.Preview([]byte(src)), "math-inline") || strings.Contains(marksani.Render([]byte(src)), "math-inline") {
			t.Fatalf("rejected closer reopened inline math for %q: preview=%q render=%q", src, marksani.Preview([]byte(src)), marksani.Render([]byte(src)))
		}
	}
}

func checkLinkWithoutMath(t *testing.T, src, href string) {
	t.Helper()
	for _, got := range []string{marksani.Render([]byte(src)), marksani.Preview([]byte(src))} {
		if !strings.Contains(got, `<a href="`+href+`"`) || strings.Contains(got, `math-inline`) {
			t.Fatalf("unexpected output for %q: %q", src, got)
		}
	}
	if len(marksani.PreviewBlocks([]byte(src))[0].Runs) < 2 {
		t.Fatalf("PreviewBlocks(%q) lost link boundary: %+v", src, marksani.PreviewBlocks([]byte(src)))
	}
}

func checkLinkWithTrailingMath(t *testing.T, src, href, tex string) {
	t.Helper()
	for _, got := range []string{marksani.Render([]byte(src)), marksani.Preview([]byte(src))} {
		if !strings.Contains(got, `<a href="`+href+`"`) || !strings.Contains(got, `<span class="math-inline">`+tex+`</span>`) {
			t.Fatalf("missing link or inline math for %q: %q", src, got)
		}
	}
}

func TestDisplayMathBacktickGuards(t *testing.T) {
	if blocks := marksani.Blocks([]byte("$$a `$$` b$$")); len(blocks) != 1 || blocks[0].Kind != marksani.Paragraph {
		t.Fatalf("matched code span inside single-line display math should stay paragraph: %+v", blocks)
	}
	blocks := marksani.Blocks([]byte("$$a `b$$"))
	if len(blocks) != 1 || blocks[0].Kind != marksani.DisplayMath || projectedText(blocks[0]) != "a `b" {
		t.Fatalf("unmatched backtick inside single-line display math should parse: %+v", blocks)
	}
}

func TestDisplayMathInContainers(t *testing.T) {
	for _, src := range []string{
		"10. $$\n    a + b\n    $$\n",
		"- $$\n\n  a + b\n  $$\n",
		"> - $$\n>\n>   a + b\n>   $$\n",
	} {
		if !strings.Contains(marksani.Render([]byte(src)), `<div class="math-display">`) {
			t.Fatalf("expected display math in container for %q", src)
		}
		checkFragmentDelivery(t, src)
	}
}

func TestDisplayMathRejectsOuterCloserAndKeepsEmptyBytes(t *testing.T) {
	for _, src := range []string{
		"- $$\n  a + b\n$$\n",
		"> $$\n\n$$\n",
		"$$\n$$\n",
		"$$\n   \n$$\n",
		"> $$\n> $$\n",
		"hello\n$$",
		"- item\n  \\[",
		"- hello\n  $$\n  $$",
	} {
		if strings.Contains(marksani.Render([]byte(src)), "math-display") || strings.Contains(marksani.Preview([]byte(src)), "math-display") {
			t.Fatalf("unexpected display math for %q", src)
		}
		checkDocumentRanges(t, src, marksani.Blocks([]byte(src)))
		checkDocumentRanges(t, src, marksani.PreviewBlocks([]byte(src)))
		checkFragmentDelivery(t, src)
	}
	empty := marksani.Blocks([]byte("$$\n$$\n"))
	if len(empty) != 1 || empty[0].Span != (marksani.Span{End: 6}) || projectedText(empty[0]) != "$$\n$$" {
		t.Fatalf("empty closed display math lost closing line: %+v", empty)
	}
	if got := marksani.Preview([]byte("hello\n$$")); got != "<p>hello\n$$</p>\n" {
		t.Fatalf("empty trailing $$ split paragraph in Preview: %q", got)
	}
}

func TestMathBlockLinearizesThroughTermAdapter(t *testing.T) {
	const src = "Result: $\\frac{x+1}{2}$ and\n\n$$\n\\sqrt{a^2 + b^2}\n$$\n"
	blocks := marksani.Blocks([]byte(src))
	requireBlockKinds(t, blocks, marksani.Paragraph, marksani.DisplayMath)
	inlineBody := src[blocks[0].Runs[1].Span.Start:blocks[0].Runs[1].Span.End]
	displayBody := src[blocks[1].Runs[0].Span.Start:blocks[1].Runs[0].Span.End]
	checkFormulaReading(t, inlineBody, "(x+1)/2", termmath.Approximate)
	checkFormulaReading(t, displayBody, "√(a²+b²)", termmath.Exact)
}

func checkFormulaReading(t *testing.T, tex, want string, verdict termmath.Verdict) {
	t.Helper()
	f, err := math.Parse(tex)
	if err != nil {
		t.Fatalf("Parse(%q): %v", tex, err)
	}
	got := termmath.Linearize(f.Source, f.Term())
	if got.Text != want || got.Verdict != verdict {
		t.Fatalf("Linearize(%q) = %+v, want %q (%v)", tex, got, want, verdict)
	}
}

func TestTableCodeSpanPipesPreserveOriginalSpans(t *testing.T) {
	const src = "| Op | Meaning |\n| :--- | ---: |\n| `a|b` | bitwise **or** |\n"
	blocks := projectedBlocks(t, src, marksani.Table)
	row := blocks[0].Children[1]
	cell := row.Children[0]
	if cell.Align != marksani.AlignLeft || len(cell.Runs) != 1 {
		t.Fatalf("unexpected first cell: %+v", cell)
	}
	code := cell.Runs[0]
	if code.Kind != marksani.InlineCode || code.Text != "a|b" || src[code.Span.Start:code.Span.End] != "a|b" {
		t.Fatalf("code span lost unescaped pipe or byte range: %+v", code)
	}
	html := marksani.Render([]byte(src))
	if !strings.Contains(html, `<td style="text-align:left"><code>a|b</code></td>`) {
		t.Fatalf("unexpected table HTML: %s", html)
	}
}

func TestTableCodeSpanBackslashBeforePipe(t *testing.T) {
	const src = "| Op | Meaning |\n| --- | --- |\n| `a\\\\|b` | literal backslashes |\n"
	blocks := projectedBlocks(t, src, marksani.Table)
	cell := blocks[0].Children[1].Children[0]
	if len(cell.Runs) != 1 || cell.Runs[0].Kind != marksani.InlineCode || cell.Runs[0].Text != `a\\|b` {
		t.Fatalf("even backslashes before pipe split code span: %+v", cell)
	}
	checkFragmentDelivery(t, src)
}

func TestNestedMathFenceBoundariesAndEmptySegments(t *testing.T) {
	for _, src := range []string{
		"10. ~~~tex\n~~~tex\nHOME***",
		"> ~~~tex\n\n~~~tex\nx",
		"- $$\n  a + b\nOuter",
	} {
		checkDocumentRanges(t, src, marksani.Blocks([]byte(src)))
		checkDocumentRanges(t, src, marksani.PreviewBlocks([]byte(src)))
		checkFragmentDelivery(t, src)
	}
	preview := marksani.PreviewBlocks([]byte("10. ~~~tex\n~~~tex\nHOME***"))
	requireBlockKinds(t, preview, marksani.OrderedList, marksani.DisplayMath)
	if preview[0].Children[0].Children[0].Kind != marksani.CodeBlock {
		t.Fatalf("exited container math fence should not heal past frontier: %+v", preview[0])
	}
	blankFence := marksani.Blocks([]byte("```math\n\n```"))
	if len(blankFence) != 1 || blankFence[0].Kind != marksani.DisplayMath || len(blankFence[0].Runs) != 0 {
		t.Fatalf("blank math fence emitted empty run: %+v", blankFence)
	}
	partialLine := marksani.PreviewBlocks([]byte("$$\nu+v\n$"))
	if len(partialLine) != 1 || projectedText(partialLine[0]) != "u+v" {
		t.Fatalf("partial closing dollar line kept trailing newline: %+v", partialLine)
	}
}

func TestFencedMathHTMLAndExitedContainerParity(t *testing.T) {
	for _, lang := range []string{"math", "latex", "tex", "katex"} {
		src := "```" + lang + "\ny=z\n```"
		const want = "<div class=\"math-display\">y=z</div>\n"
		if marksani.Render([]byte(src)) != want || marksani.Preview([]byte(src)) != want {
			t.Fatalf("%s fence HTML mismatch: render=%q preview=%q", lang, marksani.Render([]byte(src)), marksani.Preview([]byte(src)))
		}
	}
	const exited = "- $$\n  **bold** &amp;\nOuter\n"
	if marksani.Preview([]byte(exited)) != marksani.Render([]byte(exited)) {
		t.Fatalf("exited unclosed math preview=%q != render=%q", marksani.Preview([]byte(exited)), marksani.Render([]byte(exited)))
	}
	checkFragmentDelivery(t, exited)
}

func TestEntityEscapeAndComparisonPreviewParity(t *testing.T) {
	for _, tc := range []struct {
		src, wantHTML, wantText string
	}{
		{"[cost $x&amp;y$](https://example.org)", "<p><a href=\"https://example.org\">cost $x&amp;y$</a></p>\n", "cost $x&y$"},
		{"[cost $x\\$y$](https://example.org)", "<p><a href=\"https://example.org\">cost $x$y$</a></p>\n", "cost $x$y$"},
		{"![cost $x&amp;y$](https://example.org)", "<p><img src=\"https://example.org\" alt=\"cost $x&amp;y$\"></p>\n", "cost $x&y$"},
	} {
		if got := marksani.Render([]byte(tc.src)); got != tc.wantHTML {
			t.Fatalf("Render(%q) = %q, want %q", tc.src, got, tc.wantHTML)
		}
		if got := projectedText(marksani.Blocks([]byte(tc.src))[0]); got != tc.wantText {
			t.Fatalf("Blocks(%q) text = %q, want %q", tc.src, got, tc.wantText)
		}
		checkFragmentDelivery(t, tc.src)
	}
	for _, tc := range []struct {
		src, wantPreviewHTML string
	}{
		{"- > 42 &amp; 50", "<ul>\n<li>&gt; 42 &amp; 50</li>\n</ul>\n"},
		{"- > 42 \\* 2", "<ul>\n<li>&gt; 42 * 2</li>\n</ul>\n"},
		{"- > 42 **km", "<ul>\n<li>&gt; 42 <strong>km</strong></li>\n</ul>\n"},
	} {
		if got := marksani.Preview([]byte(tc.src)); got != tc.wantPreviewHTML {
			t.Fatalf("Preview(%q) = %q, want %q", tc.src, got, tc.wantPreviewHTML)
		}
		checkDocumentRanges(t, tc.src, marksani.PreviewBlocks([]byte(tc.src)))
		checkFragmentDelivery(t, tc.src)
	}
}

func TestPendingLinkEscapesContainersAndSwallowRecovery(t *testing.T) {
	for _, tc := range []struct {
		src, wantPreview string
	}{
		{"[a](<\\\nb", "<p>[a](&lt;<br>\nb</p>\n"},
		{"[a](https://x.org\\\nb", "<p>[a](https://x.org<br>\nb</p>\n"},
		{"[a](https://x.org\\ bar", "<p>[a](https://x.org\\ bar</p>\n"},
		{"[a](https://x.org\\\tbar", "<p>[a](https://x.org\\\tbar</p>\n"},
		{"[a](https://x.org\\)more", "<p><a>a</a></p>\n"},
		{"> [hello](https://example.org\n> \"title", "<blockquote>\n<p><a>hello</a></p>\n</blockquote>\n"},
		{"[cost $x](https://example.org", "<p><a>cost $x</a></p>\n"},
		{"![cost $x](https://example.org", "<p><span class=\"pending-image\">cost $x</span></p>\n"},
		{"[cost $x](https://example.org)", "<p><a href=\"https://example.org\">cost $x</a></p>\n"},
		{"[use `code](https://example.org", "<p><a>use `code</a></p>\n"},
		{"[use `code](https://example.org)", "<p><a href=\"https://example.org\">use `code</a></p>\n"},
		{"[use `code](foo(bar \"t\")", "<p><a href=\"foo(bar\" title=\"t\">use `code</a></p>\n"},
		{"![use `code](https://example.org", "<p><span class=\"pending-image\">use `code</span></p>\n"},
		{"![use `code](https://example.org)", "<p><img src=\"https://example.org\" alt=\"use `code\"></p>\n"},
		{"[a <b](https://example.org", "<p><a>a &lt;b</a></p>\n"},
		{"![a <b](https://example.org", "<p><span class=\"pending-image\">a &lt;b</span></p>\n"},
		{"[a <span](https://example.org)", "<p><a href=\"https://example.org\">a &lt;span</a></p>\n"},
		{`[a \(b](https://example.org/\)c`, "<p>[a <span class=\"math-inline\">b](https://example.org/</span>c</p>\n"},
		{`[a <span title="](https://example.org">`, "<p>[a <!-- raw HTML omitted --></p>\n"},
		{`![a <span title="](https://example.org">`, "<p>![a <!-- raw HTML omitted --></p>\n"},
		{`[a <span title="](https://x.org"> [b](https://y.org`, "<p>[a <!-- raw HTML omitted --> <a>b</a></p>\n"},
	} {
		if got := marksani.Preview([]byte(tc.src)); got != tc.wantPreview {
			t.Fatalf("Preview(%q) = %q, want %q", tc.src, got, tc.wantPreview)
		}
		checkDocumentRanges(t, tc.src, marksani.PreviewBlocks([]byte(tc.src)))
		checkFragmentDelivery(t, tc.src)
	}
}

func TestIncompleteHTMLGrammarAndSetextTaskGuard(t *testing.T) {
	for _, tc := range []struct {
		src, wantPreview string
	}{
		{"x <y + z", "<p>x &lt;y + z</p>\n"},
		{"if x<y+1", "<p>if x&lt;y+1</p>\n"},
		{"if (x)<y+1", "<p>if (x)&lt;y+1</p>\n"},
		{"if a<b && c>d", "<p>if a&lt;b &amp;&amp; c&gt;d</p>\n"},
		{"fn(a<b)", "<p>fn(a&lt;b)</p>\n"},
		{"a<b, c", "<p>a&lt;b, c</p>\n"},
		{"visit <x:foo", "<p>visit &lt;x:foo</p>\n"},
		{"visit <x", "<p>visit </p>\n"},
		{"visit <foo_bar:baz", "<p>visit &lt;foo_bar:baz</p>\n"},
		{"mail <user@-bad", "<p>mail &lt;user@-bad</p>\n"},
		{"item <span class=\"box", "<p>item </p>\n"},
		{"item <input disabled type=\"checkbox", "<p>item </p>\n"},
		{"item </span", "<p>item </p>\n"},
		{"item <!-- comment", "<p>item </p>\n"},
		{"item <![CDATA[raw", "<p>item </p>\n"},
		{"item <!DOCTYPE html", "<p>item </p>\n"},
		{"visit <git+ssh", "<p>visit </p>\n"},
		{"visit <https://example.org/pa", "<p>visit </p>\n"},
		{"mail <first.last", "<p>mail </p>\n"},
		{"mail <user@example.org", "<p>mail </p>\n"},
	} {
		if got := marksani.Preview([]byte(tc.src)); got != tc.wantPreview {
			t.Fatalf("Preview(%q) = %q, want %q", tc.src, got, tc.wantPreview)
		}
		checkFragmentDelivery(t, tc.src)
	}

	const setextInItem = "- [x] Title\n  ---\n"
	const wantSetextHTML = "<ul>\n<li>\n<h2>[x] Title</h2>\n</li>\n</ul>\n"
	if got := marksani.Render([]byte(setextInItem)); got != wantSetextHTML {
		t.Fatalf("Render(%q) = %q, want %q", setextInItem, got, wantSetextHTML)
	}
	list := marksani.Blocks([]byte(setextInItem))
	if list[0].Children[0].Task != "" || projectedText(list[0].Children[0].Children[0]) != "[x] Title" {
		t.Fatalf("setext heading list item should not consume task checkbox: %+v", list)
	}
	checkFragmentDelivery(t, setextInItem)
}

func TestTablePreviewHTMLEscapedCodePipes(t *testing.T) {
	const partial = "| A | B |\n| `c\\|d` | y"
	const wantPartial = "<table>\n<thead>\n<tr>\n<th>A</th>\n<th>B</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td><code>c|d</code></td>\n<td>y</td>\n</tr>\n</tbody>\n</table>\n"
	if got := marksani.Preview([]byte(partial)); got != wantPartial {
		t.Fatalf("Preview(%q) =\n%s\nwant:\n%s", partial, got, wantPartial)
	}
	const mixed = "| A | B |\n| --- | --- |\n| `a|b` | `c\\|d` |\n"
	const wantMixed = "<table>\n<thead>\n<tr>\n<th>A</th>\n<th>B</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td><code>a|b</code></td>\n<td><code>c|d</code></td>\n</tr>\n</tbody>\n</table>\n"
	if got := marksani.Render([]byte(mixed)); got != wantMixed {
		t.Fatalf("Render(%q) =\n%s\nwant:\n%s", mixed, got, wantMixed)
	}
	checkFragmentDelivery(t, mixed)

	const evenSlashes = "| A\\\\| B |\n| --- | --- |\n| c\\\\| d |\n"
	const wantEven = "<table>\n<thead>\n<tr>\n<th>A\\</th>\n<th>B</th>\n</tr>\n</thead>\n<tbody>\n<tr>\n<td>c\\</td>\n<td>d</td>\n</tr>\n</tbody>\n</table>\n"
	if got := marksani.Render([]byte(evenSlashes)); got != wantEven {
		t.Fatalf("Render(%q) =\n%s\nwant:\n%s", evenSlashes, got, wantEven)
	}
	checkFragmentDelivery(t, evenSlashes)
}

func TestTableHeaderMismatchAndEvenBackslashBudget(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"| `a|b` |\n| --- | --- |\n", "<p>| <code>a|b</code> |\n| --- | --- |</p>\n"},
		{"| `a|b|c` |\n| --- | --- |\n", "<p>| <code>a|b|c</code> |\n| --- | --- |</p>\n"},
		{"| A\\\\| B | C |\n| --- | --- |\n", "<p>| A\\| B | C |\n| --- | --- |</p>\n"},
		{"| [A](foo(bar \"`\") a|b` | tail |\n| --- | --- |\n", "<p>| <a href=\"foo(bar\" title=\"`\">A</a> a|b` | tail |\n| --- | --- |</p>\n"},
	} {
		if got := marksani.Render([]byte(tc.src)); got != tc.want {
			t.Fatalf("Render(%q) = %q, want %q", tc.src, got, tc.want)
		}
		checkFragmentDelivery(t, tc.src)
	}

	oversized := "|a\\\\|b" + strings.Repeat("|a", 126) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 130)
	if blocks := marksani.Blocks([]byte(oversized)); len(blocks) != 1 || blocks[0].Kind != marksani.Literal {
		t.Fatalf("oversized 128-column table bypassed maxTableCells: %+v", blocks)
	}
	overwide := "|a\\\\|b" + strings.Repeat("|a", 127) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 130)
	if blocks := marksani.Blocks([]byte(overwide)); len(blocks) != 1 || blocks[0].Kind != marksani.Paragraph {
		t.Fatalf("129-cell header above 128-column delimiter should stay paragraph: %+v", blocks)
	}
}

func TestTableLinkTitleAndHTMLBackticks(t *testing.T) {
	for _, src := range []string{
		"| [A](https://example.org \"`\") | [B](https://example.org \"`\") |\n| --- | --- |\n",
		"| [`a|b`](https://example.org \"`\") | [B](https://example.org '`') |\n| --- | --- |\n",
		"| <span title=\"`\">A</span> | <span title=\"`\">B</span> |\n| --- | --- |\n",
		"| <a`b@example.org> | <c`d@example.org> |\n| --- | --- |\n",
		"| <1`a@example.org> | <2`b@example.org> |\n| --- | --- |\n",
		"| <!`a@example.org> | <?`b@example.org> |\n| --- | --- |\n",
		"| <1`a> a|b` | tail |\n| --- | --- |\n",
		"| <x:`> a|b` | tail |\n| --- | --- |\n",
		"| [A](foo(bar \"`\") | [B](https://example.org \"`\") |\n| --- | --- |\n",
		"| [A][`r] | [B][`s] |\n| --- | --- |\n\n[`r]: /a\n[`s]: /b\n",
	} {
		blocks := projectedBlocks(t, src, marksani.Table)
		if len(blocks[0].Children[0].Children) != 2 {
			t.Fatalf("Blocks(%q) header cells = %d, want 2", src, len(blocks[0].Children[0].Children))
		}
		html := marksani.Render([]byte(src))
		if !strings.HasPrefix(html, "<table>") || strings.Count(html, "<th>") != 2 {
			t.Fatalf("Render(%q) = %q, want 2-column table", src, html)
		}
		checkFragmentDelivery(t, src)
	}
}

func TestTableAutolinkDisablesEnclosingLink(t *testing.T) {
	src := "| [<https://example.org>](/u \"`\") a|b` | tail |\n| --- | --- |\n"
	html := marksani.Render([]byte(src))
	if !strings.HasPrefix(html, "<table>") || strings.Count(html, "<th>") != 2 {
		t.Fatalf("Render(%q) = %q, want 2-column table", src, html)
	}
}

func TestTableUnclosedHTMLTerminatorsStayLinear(t *testing.T) {
	for _, cell := range []string{
		strings.Repeat("<?", 3000) + "> `a|b`",
		strings.Repeat("<!--", 3000) + "> `a|b`",
		strings.Repeat("<![CDATA[", 3000) + "> `a|b`",
		strings.Repeat(`[a](x`, 3000) + "> `a|b`",
		strings.Repeat("<!D", 3000) + " `a|b`",
		strings.Repeat(`<a x="<a z='" y="' u='" v="'"`, 1000) + " !> `a|b`",
	} {
		src := "| " + cell + " | tail |\n| --- | --- |\n"
		blocks := projectedBlocks(t, src, marksani.Table)
		if len(blocks[0].Children[0].Children) != 2 {
			t.Fatalf("header cells = %d, want 2", len(blocks[0].Children[0].Children))
		}
		if !strings.HasPrefix(marksani.Preview([]byte(src)), "<table>") {
			t.Fatalf("Preview lost table")
		}
	}
}

func TestMathIntervalAndNoteEscapesStayLinear(t *testing.T) {
	codexRepro := strings.Repeat("[a]()", 3000) +
		"$AB: 见" + strings.Repeat("[aa_](aa)", 400) + "$" +
		strings.Repeat("[a]($)", 600) + "x$"
	spacedLinks := strings.Repeat("[a]()", 2500) +
		"$AB: " + strings.Repeat(" [aa_](aa)", 360) + "$" +
		strings.Repeat("[a]($)", 600) + "x$"
	codeBeforeMath := strings.Repeat("`c`", 4000) + strings.Repeat("$x+1$", 800)
	start := time.Now()
	for _, src := range []string{
		"$A[a](u)" + strings.Repeat(`\`, 32768) + "[$",
		"$AB: 见[指南](overview) " + strings.Repeat(`\`, 32768) + "[$",
		"$AB: 见[指南](overview) " + strings.Repeat(`\`, 3800) + "[$",
		"设置 $HOME: 见指南(" + strings.Repeat(`\`, 32768) + ")$x$",
		"设置 $HOME: 见指南(" + strings.Repeat(`\`, 3800) + ")$x$",
		codexRepro,
		spacedLinks,
		codeBeforeMath,
		strings.Repeat("[`a`]()", 3000),
		strings.Repeat("![a", 10000) + "]",
		strings.Repeat("$AB: 数量(件数)$[ ", 1200),
		strings.Repeat("$AB: 数量(件数)$[x+", 1000),
		strings.Repeat("$AB: 数量(件数)$[x+\\", 800),
		"$|x$ text | more",
		strings.Repeat("$-a", 5000) + "$",
	} {
		caseStart := time.Now()
		_ = marksani.Render([]byte(src))
		_ = marksani.Preview([]byte(src))
		if caseElapsed := time.Since(caseStart); caseElapsed > 1500*time.Millisecond {
			t.Fatalf("linear math/link stress case (len=%d) took %v, want <= 1.5s", len(src), caseElapsed)
		}
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("linear math/link stress suite took %v, want <= 5s", elapsed)
	}
}

func TestLookaheadPreviewParityAndFrontierHealing(t *testing.T) {
	for _, src := range []string{
		"设置 $HOME，$\\frac{a}{b}$+1+$\\beta$",
		"设置 $HOME，$\\alpha$-y$。",
		"设置 $HOME，$\\alpha^*$。",
		"设置 $HOME，$∞$。",
		"$AB: 数量(件数)$+1+$\\alpha$",
		"$AB: 数量(件数)$+[指南](overview)",
	} {
		if got, want := marksani.Preview([]byte(src)), marksani.Render([]byte(src)); got != want {
			t.Fatalf("Preview(%q) = %q, want Render %q", src, got, want)
		}
	}
	for _, tc := range []struct{ src, want string }{
		{"设置 $HOME，$+1", "<p>设置 $HOME，<span class=\"math-inline\">+1</span></p>\n"},
		{"设置 $HOME，$-1", "<p>设置 $HOME，<span class=\"math-inline\">-1</span></p>\n"},
		{"设置 $HOME，$[1]", "<p>设置 $HOME，<span class=\"math-inline\">[1]</span></p>\n"},
		{"设置 $HOME，$.5", "<p>设置 $HOME，<span class=\"math-inline\">.5</span></p>\n"},
		{"设置 $HOME，$|1|", "<p>设置 $HOME，<span class=\"math-inline\">|1|</span></p>\n"},
		{"设置 $HOME，$∞", "<p>设置 $HOME，<span class=\"math-inline\">∞</span></p>\n"},
		{"设置 $HOME，$f(", "<p>设置 $HOME，<span class=\"math-inline\">f(</span></p>\n"},
		{"设置 $HOME，$\\alpha+", "<p>设置 $HOME，<span class=\"math-inline\">\\alpha+</span></p>\n"},
		{"$AB: 数量(件数)$+1+$\\alpha", "<p><span class=\"math-inline\">AB: 数量(件数)</span>+1+<span class=\"math-inline\">\\alpha</span></p>\n"},
		{"设置 $HOME，$[1]$[2]$\\beta", "<p>设置 $HOME，<span class=\"math-inline\">[1]</span>[2]<span class=\"math-inline\">\\beta</span></p>\n"},
		{"$AB: 数量(件数)$+<span title=\"price", "<p><span class=\"math-inline\">AB: 数量(件数)</span>+</p>\n"},
	} {
		if got := marksani.Preview([]byte(tc.src)); got != tc.want {
			t.Fatalf("Preview(%q) = %q, want %q", tc.src, got, tc.want)
		}
	}
}
