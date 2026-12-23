package commit_test

import (
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/work"
)

type cost struct {
	perByte float64
	regions int
	reasons map[string]int
}

func charge(source string) cost {
	tally := cost{reasons: map[string]int{}}
	var s commit.Scanner
	record := func(c commit.Cut) {
		if c.Proof != "" {
			tally.regions++
		}
		if c.Diagnostic != "" {
			tally.reasons[c.Diagnostic]++
		}
	}
	s.Feed([]byte(source), record)
	s.Finish(record)
	tally.perByte = float64(s.Work()) / float64(len(source))
	return tally
}

var hostile = []string{
	"*a*", "[a][b] ", "|a|b|c|\n|-|-|-|\n", "```\n```\n", "- a\n\n", "<div>\n\n", "\n", "[a]: /u \"t\"\n\n", "[a]: /u\n", "|",
	"<!--\n\n", "a|", "> ", "\t", "[x]\n\n[x]: /u\n\n", "  ```\n  x\n  ```\n", "<!-- x --><!-- y -->",
}

func TestHostileCost(t *testing.T) {
	for _, unit := range hostile {
		base := 0.0
		for scale := 1; scale <= 8; scale *= 2 {
			got := charge(strings.Repeat(unit, 600*scale))
			if got.reasons[string(work.StepLimit)] != 0 || got.perByte > 128 {
				t.Errorf("%q at %dx exhausted its budget: %+v", unit, scale, got)
			}
			if scale == 1 {
				base = got.perByte
			}
			if got.perByte > base*1.25+0.5 {
				t.Errorf("%q at %dx costs %.1f steps per byte, 1x costs %.1f", unit, scale, got.perByte, base)
			}
			t.Logf("%q at %dx: %.1f steps per byte, %d regions, %v", unit, scale, got.perByte, got.regions, got.reasons)
		}
	}
}

func TestLimitedCost(t *testing.T) {
	deep := strings.Repeat("> ", 40) + "x\n\n"
	wide := strings.Repeat("|a", 260) + "|\n" + strings.Repeat("|-", 260) + "|\n\nx\n\n"
	for _, tc := range []struct{ source, want string }{{deep, string(work.DepthLimit)}, {wide, string(work.ColumnLimit)}} {
		got := charge(tc.source)
		if got.reasons[tc.want] == 0 || got.reasons[string(work.StepLimit)] != 0 {
			t.Errorf("%q: %v, want %s", tc.source, got.reasons, tc.want)
		}
		if got.perByte > 128 {
			t.Errorf("%q: %.1f steps per byte", tc.source, got.perByte)
		}
	}
}

func TestCarriedLookaheadEarnsItsAllowance(t *testing.T) {
	got := charge("- [map]\r\n\r\n[map]: https://example.org/route?lang=ja&amp;v=3\r\n")
	if len(got.reasons) != 0 {
		t.Errorf("a definition read as lookahead ran out of work: %v", got.reasons)
	}
}
