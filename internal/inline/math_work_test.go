package inline

import (
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/util"
)

func examinedBy(source string) int {
	var examined int
	counting := util.Prioritized[parser.InlineParser](mathParser{examined: &examined}, 149)
	p := parser.New(parser.WithExtensions(NewParser(), NewMathParser()), parser.WithInlineParsers(counting))
	p.Parse([]byte(source))
	return examined
}

func TestFormulaExaminedBytes(t *testing.T) {
	for _, tc := range []struct {
		source string
		want   int
	}{
		{"$a $a $a ", 7},
		{"$a$a$", 1},
		{`\(\(\(`, 4},
		{"\\(\\(\\(`x`", 13},
		{"$5 and $x$", 7},
		{"$aaaa", 9},
		{"$$$$", 0},
	} {
		if got := examinedBy(tc.source); got != tc.want {
			t.Errorf("%q: examined %d bytes, want %d", tc.source, got, tc.want)
		}
	}
}

func TestFormulaWorkStaysLinear(t *testing.T) {
	const n = 1 << 15
	for _, tc := range []struct{ name, source string }{
		{"dollar run", strings.Repeat("$", 2*n)},
		{"detached", strings.Repeat("$a ", n)},
		{"pairs", strings.Repeat("$a$", n)},
		{"blank display", strings.Repeat("$$ ", n)},
		{"prices", strings.Repeat("$x$3 ", n)},
		{"attached", strings.Repeat("$5 ", n)},
		{"digit led", strings.Repeat("$5+2$원", n)},
		{"paren run", strings.Repeat(`\(`, n)},
		{"paren lines", strings.Repeat("\\( \n", n)},
		{"paren blocked", strings.Repeat(`\(`, n) + "`x`"},
		{"bracket blocked", strings.Repeat(`\[`, n) + "``x``"},
		{"display blocked", strings.Repeat("$$ ", n) + "`x`"},
		{"mixed blocked", strings.Repeat(`$$ \(\[`, n/2) + "`x`"},
		{"paren lines blocked", strings.Repeat("\\( \n", n) + "`x`\n"},
		{"dollar blocked", strings.Repeat("$a ", n) + "`x` `y`"},
		{"one pending", "$" + strings.Repeat("a", 4*n)},
		{"one open", `\(` + strings.Repeat("a", 4*n)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := examinedBy(tc.source)
			if got > 6*len(tc.source)+64 {
				t.Errorf("%d bytes of input examined %d bytes, above six passes", len(tc.source), got)
			}
		})
	}
}
