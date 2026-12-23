package heal_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/heal"
	"github.com/gosuda/marksani/internal/work"
)

func TestContainersKeepTheirPrefixes(t *testing.T) {
	for _, tc := range []struct{ source, outline, edits string }{
		{"> **a\n> b", `strong["a\nb"]`, "5/high/9+2"},
		{"- [x] **a", `strong["a"]`, "5/high/9+2"},
		{"- [ ] `a", `code?("a")`, "4/high/8+1"},
		{"- [x](/pa", `"(/pa"`, ""},
		{"# **a #", `strong["a"]`, "5/high/5+2"},
		{"**a\r\nb  ", `strong["a\nb"]`, "5/high/6+2"},
		{"| *h | b |\n|---|---|\n| **c | d |", `"d"`, ""},
		{"a | **c\n---|---\n", `strong["c"]`, "5/high/7+2"},
		{"> [a](\n> /u", `link?["a"]`, "6/medium/11+1"},
		{"> `a\n> b", `code?("a\nb")`, "4/high/8+1"},
	} {
		r := read(t, tc.source)
		if got := outline(tc.source, r.Values); got != tc.outline {
			t.Errorf("%q:\n got %s\nwant %s", tc.source, got, tc.outline)
		}
		if got := edits(r, tc.source); got != tc.edits {
			t.Errorf("%q edits: got %q, want %q", tc.source, got, tc.edits)
		}
	}
}

func TestTableCellStaysInsideItsCell(t *testing.T) {
	source := "| *h | b |\n|---|---|\n| **c | d |"
	var got []string
	for _, node := range inlineBlocks([]byte(source)) {
		got = append(got, outline(source, readNode(t, source, node).Values))
	}
	if want := []string{`em["h"]`, `"b"`, `strong["c"]`, `"d"`}; !slices.Equal(got, want) {
		t.Errorf("cells %q, want %q", got, want)
	}
}

func TestRawBlocksAreNeverRead(t *testing.T) {
	for _, source := range []string{"```\n**a\n```", "    **a", "<div>\n**a\n</div>"} {
		original := []byte(source)
		for root := range grammar.Parse(original).Children() {
			if r := heal.Inline(meter(original), original, root); len(r.Values) != 0 || len(r.Edits) != 0 {
				t.Errorf("%q: read a raw block as %+v", source, r)
			}
		}
	}
}

func TestReferenceLinksSurviveRepair(t *testing.T) {
	source := "[a][r] [r] **b\n\n[r]: /u_v \"t\""
	var doc ast.Node
	for _, node := range inlineBlocks([]byte(source)) {
		doc = node
		break
	}
	r := readNode(t, source, doc)
	if got, want := outline(source, r.Values), `link</u_v>["a"] " " link</u_v>["r"] " " strong["b"]`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestProjectionKeepsAffinity(t *testing.T) {
	r := read(t, "**a *b  ")
	if got := []int{r.Edits.Project(6, heal.Before), r.Edits.Project(6, heal.After), r.Edits.Project(8, heal.Before)}; !slices.Equal(got, []int{6, 9, 11}) {
		t.Errorf("project %v", got)
	}
	for projected, source := range map[int]int{5: 5, 6: 6, 7: 6, 9: 6, 10: 7} {
		if got := r.Edits.Source(projected); got != source {
			t.Errorf("source of %d is %d, want %d", projected, got, source)
		}
	}
	strong := r.Values[0]
	if strong.Input != (block.Span{Start: 0, End: 6}) || strong.Projected != (block.Span{Start: 0, End: 9}) {
		t.Errorf("strong spans %v %v", strong.Input, strong.Projected)
	}
}

func lines(source string, partial bool) []block.Line {
	var out []block.Line
	for start := 0; start < len(source); {
		end := strings.IndexByte(source[start:], '\n')
		if end < 0 {
			return append(out, block.Line{Text: source[start:], Start: start, Partial: partial})
		}
		out = append(out, block.Line{Text: source[start : start+end], Start: start})
		start += end + 1
	}
	return out
}

func fenceView(source string, code heal.FencedCode) string {
	var parts []string
	for _, l := range code.Body {
		parts = append(parts, source[l.Span.Start:l.Span.End])
	}
	s := strings.Join(parts, "|")
	if code.Open {
		s = "open " + s
	}
	if code.Tentative.End > code.Tentative.Start {
		s += " tentative " + source[code.Tentative.Start:code.Tentative.End]
	}
	if code.Diagram {
		s += " diagram"
	}
	return s
}

func TestOpenFence(t *testing.T) {
	for _, tc := range []struct {
		source  string
		partial bool
		want    string
	}{
		{"```go\n**a", true, "open **a"},
		{"```go\na\n``", true, "open a tentative ``"},
		{"```go\na\n```", true, "open a tentative ```"},
		{"````\na\n```  ", true, "open a|```  "},
		{"````\na\n````  ", true, "open a tentative ````  "},
		{"````\na\n``", false, "open a|``"},
		{"```go\na\n``x", true, "open a|``x"},
		{"```go\na\n``\nb", true, "open a|``|b"},
		{"~~~\na\n``", true, "open a|``"},
		{"```mermaid\ngraph\n```", true, "open graph tentative ```"},
		{"```mermaid\ngraph\n```", false, "graph diagram"},
		{"```mermaid\ngraph\n```\n", true, "graph diagram"},
		{"  ```\n  a\n", false, "open a"},
		{"```j", true, "open "},
	} {
		code, ok := heal.Fence(meter([]byte(tc.source)), lines(tc.source, tc.partial))
		if got := fenceView(tc.source, code); !ok || got != tc.want {
			t.Errorf("%q partial=%v: got %q %v, want %q", tc.source, tc.partial, got, ok, tc.want)
		}
		checkFenceEdit(t, tc.source, code)
	}
	if _, ok := heal.Fence(meter(nil), lines("``\na", true)); ok {
		t.Error("two backticks opened a fence")
	}
}

func checkFenceEdit(t *testing.T, source string, code heal.FencedCode) {
	t.Helper()
	var want heal.Edits
	if code.Open {
		whole := block.Span{Start: 0, End: len(strings.TrimSuffix(source, "\n"))}
		want = heal.Edits{{Input: whole, Projected: whole, Grade: heal.High, Rule: heal.RuleFence}}
	}
	if !slices.Equal(code.Edits, want) {
		t.Errorf("%q: edits %+v, want %+v", source, code.Edits, want)
	}
}

func gridView(source string, grid heal.Grid) string {
	var rows []string
	for _, row := range grid.Rows {
		var cells []string
		for _, c := range row.Cells {
			cells = append(cells, source[c.Start:c.End])
		}
		rows = append(rows, strings.Join(cells, ","))
	}
	s := strings.Join(rows, ";")
	if grid.Tentative {
		s += " tentative"
	}
	return s
}

func TestMissingSeparatorTable(t *testing.T) {
	for _, tc := range []struct{ source, want string }{
		{"| A | B |\n| 1 | 2 |\n| 3 | 4 |", "A,B;1,2;3,4"},
		{"a|b\n1|2\n3|4", "a,b;1,2;3,4"},
		{"| `x|y` | B |\n| 1 | 2 |\n| 3 | 4 |", "`x|y`,B;1,2;3,4"},
		{"| A | B |\n| 1 | 2 |\n| 3 | 4 |\n| 5 |", "A,B;1,2;3,4;5, tentative"},
		{"| A | B |\n| 1 | 2 |\n| 3 |", ""},
		{"| A | B |\n| 1 | 2 |\n| 3 | 4 |\nprose", ""},
		{"| A | B |\n| 1 | 2 |\n| 3 | 4 | 5 |", ""},
		{"| A | B |\n| 1 | 2 |\n3 | 4", ""},
		{"| A | A |\n| 1 | 2 |\n| 3 | 4 |", ""},
		{"| A |  |\n| 1 | 2 |\n| 3 | 4 |", ""},
		{"| A |\n| 1 |\n| 3 |", ""},
		{"| A | B |\n| --- | --- |\n| 1 | 2 |", ""},
		{"a \\| b\n1 \\| 2\n3 \\| 4", ""},
		{"| A | $|x| + 1$ |\n| 1 | $|y| + 2$ |\n| 3 | $|z| + 3$ |", ""},
		{"| A | \\(a|b\\) |\n| 1 | \\(c|d\\) |\n| 3 | \\(e|f\\) |", ""},
		{"| A | $5 |\n| 1 | $6 |\n| 3 | $7 |", "A,$5;1,$6;3,$7"},
		{"A | B", ""},
		{"intro\n| A | B |\n| 1 | 2 |\n| 3 | 4 |", ""},
		{"| A | B |\n| 1 | 2 |\n| 3 | 4 |\nx", ""},
	} {
		partial := strings.HasSuffix(tc.source, "| 5 |") || strings.HasSuffix(tc.source, "\nx")
		grid, ok := heal.Table(meter([]byte(tc.source)), lines(tc.source, partial))
		if got := gridView(tc.source, grid); got != tc.want || ok != (tc.want != "") {
			t.Errorf("%q: got %q %v, want %q", tc.source, got, ok, tc.want)
		}
		if !ok {
			continue
		}
		at := strings.IndexByte(tc.source, '\n') + 1
		separator := len("|\n") + len(" --- |")*len(grid.Rows[0].Cells)
		want := heal.Edit{Input: block.Span{Start: at, End: at}, Projected: block.Span{Start: at, End: at + separator}, Grade: heal.Medium, Rule: heal.RuleTable}
		if len(grid.Edits) != 1 || grid.Edits[0] != want {
			t.Errorf("%q: edits %+v, want %+v", tc.source, grid.Edits, want)
		}
	}
}

func TestTableNeedsACompleteRow(t *testing.T) {
	for _, input := range [][]block.Line{nil, {{Text: "| a | b |", Partial: true}}} {
		if grid, ok := heal.Table(work.Preview(), input); ok {
			t.Errorf("%v: table %+v without complete rows", input, grid)
		}
	}
}

func TestExhaustionKeepsMappedSource(t *testing.T) {
	source := []byte("> **a\n> b")
	node := inlineBlocks(source)[0]
	var budget work.Budget
	m := budget.Region()
	if !m.Charge(work.BaseSteps) {
		t.Fatal(m.Reason())
	}
	r := heal.Inline(m, source, node)
	if r.Reason != work.StepLimit || len(r.Edits) != 0 || outline(string(source), r.Values) != `"**a\nb"` {
		t.Errorf("got %s %q %+v", r.Reason, outline(string(source), r.Values), r.Edits)
	}
}

func TestCandidatesStopAtTheRegionCap(t *testing.T) {
	source := []byte("`a")
	node := inlineBlocks(source)[0]
	m := meter(source)
	for i := range work.MaxCandidates + 2 {
		r := heal.Inline(m, source, node)
		healed := len(r.Edits) == 1 && r.Edits[0].Rule == heal.RuleCode
		if healed != (i < work.MaxCandidates) {
			t.Errorf("attempt %d: %+v", i, r.Edits)
		}
		if !healed && (len(r.Edits) != 1 || r.Edits[0].Grade != heal.Unsure || r.Reason != work.Running) {
			t.Errorf("attempt %d past the cap: %+v %s", i, r.Edits, r.Reason)
		}
	}
}

func TestUnaffordableCandidateKeepsExactReading(t *testing.T) {
	source := []byte("*a " + strings.Repeat("x", 4000))
	node := inlineBlocks(source)[0]
	m := meter(source)
	spare := work.BaseSteps + work.StepsPerByte*len(source) - 6*len(source)
	if !m.Charge(spare - 100) {
		t.Fatal(m.Reason())
	}
	r := heal.Inline(m, source, node)
	if r.Reason != work.Running || len(r.Edits) != 1 || r.Edits[0].Grade != heal.Unsure {
		t.Errorf("got %s %+v", r.Reason, r.Edits)
	}
}

func TestStormsStayInsideTheBudget(t *testing.T) {
	for _, unit := range []string{"*a ", "`", "`` a ", "[a](", "**a _b ", "<a ", "$a+", "~~a ", "\\*", "a](b "} {
		for _, n := range []int{64, 512, 4096} {
			source := []byte(strings.Repeat(unit, n/len(unit)+1))
			var budget work.Budget
			m := budget.Region()
			for range source {
				m.Advance()
			}
			for _, node := range inlineBlocks(source) {
				heal.Inline(m, source, node)
			}
			if m.Reason() != work.Running {
				t.Errorf("%q x%d: %s after %d steps for %d bytes", unit, n, m.Reason(), budget.Spent(), len(source))
			}
		}
	}
}

func FuzzInline(f *testing.F) {
	for _, seed := range []string{
		"**a *b", "`a [b](c", "> **a\n> _b", "[a](<b \"c", "$$a\n**b", "| *a | `b |\n|-|-|\n| [c](d | $e^ |", "**(주)**삼성 *한",
		"- [x] ~~a~", "a <b *c", "# *a #", "![a](b\\", "**a\r\nb", "\\(**x", "*a*b**c***d", "[a][r] **b\n\n[r]: /u",
	} {
		f.Add(seed)
	}
	alphabet := []string{"*", "**", "_", "~~", "`", "``", "[", "]", "(", ")", "!", "<", ">", "$", "$$", "\\", " ", "  ", "\n", "> ", "- ", "a", "1", "한", "\"", "|", ":", "&amp;", "\r", "\t", "#", "."}
	state := uint32(1)
	draw := func(n int) int {
		state = state*1664525 + 1013904223
		return int(state>>16) % n
	}
	for range 3000 {
		var b strings.Builder
		for range 1 + draw(14) {
			b.WriteString(alphabet[draw(len(alphabet))])
		}
		f.Add(b.String())
	}
	f.Fuzz(func(t *testing.T, source string) {
		if len(source) > 1<<12 {
			return
		}
		original := []byte(source)
		for _, node := range inlineBlocks(original) {
			r := readNode(t, source, node)
			checkSparse(t, source, node, r)
		}
	})
}

func checkSparse(t *testing.T, source string, node ast.Node, r heal.Reading) {
	t.Helper()
	var inserted []heal.Edit
	for _, e := range r.Edits {
		if e.Virtual() {
			inserted = append(inserted, e)
		}
	}
	if len(inserted) == 0 {
		return
	}
	at := inserted[0].Input.Start
	for _, e := range inserted {
		if e.Input.Start != at || e.Grade != heal.High && e.Grade != heal.Medium {
			t.Errorf("%q: insertion %+v beside one at %d", source, e, at)
		}
	}
	spans := grammar.Content(node)
	if rest := source[at:spans[len(spans)-1].End]; strings.Trim(rest, " \t\r\n\\") != "" {
		t.Errorf("%q: insertion at %d precedes %q", source, at, rest)
	}
}
