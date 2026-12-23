package marksani_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func allBlocks(blocks []marksani.Block) []marksani.Block {
	var out []marksani.Block
	for _, b := range blocks {
		out = append(out, b)
		out = append(out, allBlocks(b.Children)...)
	}
	return out
}

func diagnosedSpans(blocks []marksani.Block, reason marksani.Reason) []marksani.Span {
	var out []marksani.Span
	for _, b := range allBlocks(blocks) {
		for _, d := range b.Diagnostics {
			if d.Reason == reason {
				out = append(out, d.Span)
			}
		}
	}
	return out
}

func shownRuns(runs []marksani.Run) string {
	var parts []string
	for _, r := range runs {
		parts = append(parts, fmt.Sprintf("%s %q %d %s", r.Kind, r.Text, r.Grade, r.Reason))
	}
	return strings.Join(parts, "; ")
}

func TestDisplayFormulaIsItsOwnBlock(t *testing.T) {
	for _, tc := range []struct {
		src, body, runs string
		fence           marksani.Fence
	}{
		{"$$\nx^2\n$$\n", "x^2", `text "x^2" 0 `, marksani.ClosedFence},
		{"> $$\n> a\n> b\n> $$\n", "a\n> b", `text "a\n" 0 ; text "b" 0 `, marksani.ClosedFence},
		{"$$\nu+v", "u+v", `text "u+v" 1 unclosed formula`, marksani.OpenFence},
	} {
		blocks := blocksOf(t, []byte(tc.src))
		formulas := slices.DeleteFunc(allBlocks(blocks), func(b marksani.Block) bool { return b.Kind != marksani.Formula })
		if len(formulas) != 1 {
			t.Fatalf("%q: want one formula, got %+v", tc.src, blocks)
		}
		f := formulas[0]
		if got := shownRuns(f.Runs); got != tc.runs || f.Fence != tc.fence {
			t.Errorf("%q: %s %s, want %s %s", tc.src, f.Fence, got, tc.fence, tc.runs)
		}
		if got := tc.src[f.Runs[0].Span.Start:f.Runs[len(f.Runs)-1].Span.End]; got != tc.body {
			t.Errorf("%q: TeX copies %q, want %q", tc.src, got, tc.body)
		}
	}
}

func TestInlineFormulaMapsItsBody(t *testing.T) {
	const src = "> so $$a\n> +b$$ and $c_1$\n"
	runs := blocksOf(t, []byte(src))[0].Children[0].Runs
	formulas := slices.DeleteFunc(slices.Clone(runs), func(r marksani.Run) bool { return r.Kind != marksani.InlineFormula })
	if len(formulas) != 2 || !formulas[0].Display || formulas[1].Display {
		t.Fatalf("formula runs = %s", shownRuns(runs))
	}
	var body strings.Builder
	for _, s := range formulas[0].Body {
		body.WriteString(src[s.Start:s.End])
	}
	if body.String() != "a\n+b" || formulas[0].Text != "a\n+b" {
		t.Errorf("display body = %q %+v", body.String(), formulas[0])
	}
	if s := formulas[1].Span; formulas[1].Body != nil || src[s.Start:s.End] != "c_1" {
		t.Errorf("inline body = %+v", formulas[1])
	}
}

func TestDiagramsNeedTheirEngine(t *testing.T) {
	for _, tc := range []struct {
		language string
		options  marksani.Options
		reason   marksani.Reason
	}{
		{"mermaid", marksani.Options{}, marksani.ReasonEngineAbsent},
		{"mermaid", marksani.Options{Mermaid: true}, ""},
		{"mermaid", marksani.Options{D2: true, Images: true}, marksani.ReasonEngineAbsent},
		{"d2", marksani.Options{D2: true}, marksani.ReasonImagesAbsent},
		{"d2", marksani.Options{D2: true, Images: true}, ""},
		{"d2", marksani.Options{Images: true}, marksani.ReasonEngineAbsent},
	} {
		src := []byte("~~~" + tc.language + "\na -> b\n~~~\n")
		var sealed []marksani.Block
		stream := marksani.NewStream(generation, bytes.NewReader(src), func(p marksani.Patch) error {
			sealed = append(sealed, p.Sealed...)
			return nil
		}, tc.options)
		call(t, "Feed", stream.Feed(src))
		call(t, "Finish", stream.Finish())
		b := sealed[0]
		var reason marksani.Reason
		if len(b.Diagnostics) == 1 {
			reason = b.Diagnostics[0].Reason
		}
		if b.Kind != marksani.Diagram || b.Language != tc.language || projectedText(b) != "a -> b\n" || reason != tc.reason {
			t.Errorf("%s with %+v = %+v", tc.language, tc.options, b)
		}
	}
}

func TestOnlyClosedSmallFencesAreDiagrams(t *testing.T) {
	large := "~~~d2\n" + strings.Repeat("a -> b\n", 16<<10/7+1) + "~~~\n"
	for _, tc := range []struct {
		src  string
		kind marksani.BlockKind
	}{
		{"~~~mermaid\ngraph\n", marksani.CodeBlock},
		{"```mermaid\ngraph\n```\n", marksani.Diagram},
		{large, marksani.CodeBlock},
	} {
		b := blocksOf(t, []byte(tc.src))[0]
		if b.Kind != tc.kind {
			t.Errorf("%.20q is %s, want %s", tc.src, b.Kind, tc.kind)
		}
	}
	if len(diagnosedSpans(blocksOf(t, []byte(large)), marksani.ReasonSourceLimit)) != 1 {
		t.Error("an oversized diagram needs its reason")
	}
}

func TestTriviaOwnsSkippedBytes(t *testing.T) {
	var d delivery
	const src = "\n\n[r]: https://example.org\n\n# A\n"
	feedBlocks(t, &d, []byte(src))
	d.Finish()
	var trivia strings.Builder
	for _, b := range d.sealed {
		if b.Kind == marksani.Trivia {
			trivia.WriteString(src[b.Span.Start:b.Span.End])
		}
	}
	if got := trivia.String(); got != strings.TrimSuffix(src, "# A\n") {
		t.Errorf("trivia owns %q", got)
	}
}

func TestRepairsCarryGradeAndReason(t *testing.T) {
	for _, tc := range []struct{ src, want string }{
		{"**bold", `text "bold" 1 unclosed emphasis`},
		{"`code", `code "code" 1 unclosed code span`},
		{"see [docs](https://x", `text "see " 0 ; text "docs" 2 incomplete link`},
		{`__"안녕"__하`, "text \"__\" 3 ambiguous delimiter; text \"\\\"안녕\\\"\" 0 ; text \"__\" 3 ambiguous delimiter; text \"하\" 0 "},
		{"sum $a+b", `text "sum " 0 ; formula "a+b" 2 unclosed formula`},
	} {
		if got := shownRuns(blocksOf(t, []byte(tc.src))[0].Runs); got != tc.want {
			t.Errorf("%q:\n got %s\nwant %s", tc.src, got, tc.want)
		}
	}
}

func TestPendingLinksStayInert(t *testing.T) {
	runs := blocksOf(t, []byte("[label](https://example.org/pa"))[0].Runs
	if len(runs) != 1 || runs[0].Link != "" || runs[0].Style&marksani.Linked == 0 || runs[0].Grade != marksani.Medium {
		t.Errorf("pending link = %+v", runs)
	}
}

func TestMissingSeparatorReadsATable(t *testing.T) {
	const src = "| Name | Size |\n| a | 1 |\n| b | 2 |\n"
	table := blocksOf(t, []byte(src))[0]
	if table.Kind != marksani.Table || len(table.Children) != 3 || len(diagnosedSpans([]marksani.Block{table}, marksani.ReasonMissingSeparator)) != 1 {
		t.Fatalf("table = %+v", table)
	}
	cell := table.Children[2].Children[1]
	if got := shownRuns(cell.Runs); got != `text "2" 2 missing table separator` {
		t.Errorf("cell = %s", got)
	}
}

func TestExcessCellsStayVisible(t *testing.T) {
	const src = "| a |\n|---|\n| b | **c** | d |\n"
	table := blocksOf(t, []byte(src))[0]
	row := table.Children[1]
	var cells []string
	for _, c := range row.Children {
		cells = append(cells, src[c.Span.Start:c.Span.End]+"="+projectedText(c))
	}
	if want := []string{"b=b", "**c**=c", "d=d"}; !slices.Equal(cells, want) {
		t.Errorf("cells = %q, want %q", cells, want)
	}
	spans := diagnosedSpans([]marksani.Block{table}, marksani.ReasonExcessCells)
	if len(spans) != 1 || src[spans[0].Start:spans[0].End] != "**c** | d" {
		t.Errorf("excess diagnostics = %+v", spans)
	}
}

func TestRegionCapsFallBackToLiteralSource(t *testing.T) {
	for _, tc := range []struct {
		src    string
		reason marksani.Reason
	}{
		{strings.Repeat("|a", 257) + "|\n" + strings.Repeat("|-", 257) + "|\n", marksani.ReasonColumnLimit},
		{"|a|\n|-|\n" + strings.Repeat("|b|c|\n", 300), marksani.ReasonDiagnosticLimit},
		{strings.Repeat("- ", 40) + "x\n", marksani.ReasonDepthLimit},
		{strings.Repeat("*a* ", 9000), marksani.ReasonNodeLimit},
	} {
		blocks := blocksOf(t, []byte(tc.src))
		if len(blocks) != 1 || blocks[0].Kind != marksani.Literal || len(diagnosedSpans(blocks, tc.reason)) != 1 {
			t.Errorf("%.20q: want %s, got %.300v", tc.src, tc.reason, blocks)
		}
	}
}

func TestReferenceWindowBoundsForwardDefinitions(t *testing.T) {
	const definition = "[r]: https://example.org/\n"
	for _, tc := range []struct {
		gap    int
		linked bool
	}{{16<<10 - len("[r]\n\n") - len(definition) + 1, true}, {16<<10 - len("[r]\n\n") - len(definition) + 2, false}} {
		src := "[r]\n\n" + strings.Repeat("x", tc.gap-2) + "\n\n" + definition
		run := blocksOf(t, []byte(src))[0].Runs[0]
		if (run.Link != "") != tc.linked {
			t.Errorf("definition ending at byte %d: link %q", len(src)-1, run.Link)
		}
	}
}

func TestDefinitionsBeyondTheMapStayVisible(t *testing.T) {
	var src strings.Builder
	for i := range 1100 {
		fmt.Fprintf(&src, "[k%d]: /u\n", i)
	}
	blocks := blocksOf(t, []byte(src.String()+"\n[k0] [k1099]\n"))
	if got := len(diagnosedSpans(blocks, marksani.ReasonDefinitionLimit)); got != 1100-1024 {
		t.Fatalf("%d definitions shown beyond the limit", got)
	}
	if last := blocks[len(blocks)-1]; last.Runs[0].Style&marksani.Linked == 0 || projectedText(last) != "k0 [k1099]" {
		t.Errorf("references = %+v", last.Runs)
	}
}

func requirePreviewWindow(t *testing.T, src string, tail []marksani.Block) {
	t.Helper()
	if len(tail) != 2 || tail[0].Kind != marksani.Paragraph || tail[1].Kind != marksani.Literal || tail[0].Span.End > 8<<10 || tail[1].Span.End != len(src) {
		t.Fatalf("preview window = %d blocks", len(tail))
	}
	if !diagnosed(tail[1], marksani.ReasonPreviewLimit) || projectedText(tail[1]) != src[tail[1].Span.Start:] {
		t.Errorf("preview remainder = %+v", tail[1].Diagnostics)
	}
}

func TestPreviewReadsOnlyItsWindow(t *testing.T) {
	line := "**bold** words\n"
	src := strings.Repeat(line, 8<<10/len(line)+100)
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Preview()
	requirePreviewWindow(t, src, content(d.tail))
	d.Finish()
	if final := content(d.sealed); len(final) != 1 || final[0].Kind != marksani.Paragraph || final[0].Span.End != len(src) {
		t.Errorf("finish was charged to the preview window: %d blocks", len(final))
	}
}

func TestBoundaryDisagreementHoldsUntilTheEnd(t *testing.T) {
	var d delivery
	feedBlocks(t, &d, []byte("- a\n\n> q\n\n  ```\n\nx\n  ```\n\nafter\n"))
	if len(d.sealed) != 0 {
		t.Fatalf("a disputed prefix was published: %+v", d.sealed)
	}
	d.Finish()
	if !diagnosed(d.sealed[0], marksani.ReasonBoundaryDisagreement) {
		t.Errorf("the held blocks need their reason: %+v", d.sealed[0])
	}
}
