package marksani_test

import (
	"slices"
	"testing"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

const (
	walkHeading    = "# 東京散歩\r\n\r\n"
	walkItem       = "- 地図\xff [**雪&amp;茶**][map]へ\r\n\r\n"
	walkDefinition = "[map]: https://example.org/route?lang=ja&amp;v=3\r\n"
)

func visitRuns(block marksani.Block, visit func(marksani.Run)) {
	for _, run := range block.Runs {
		visit(run)
	}
	for _, child := range block.Children {
		visitRuns(child, visit)
	}
}

type terminalRow struct {
	role                   marksani.BlockKind
	text, bold, underlined string
}

func drawRows(rows []terminalRow, blocks []marksani.Block) []terminalRow {
	for _, block := range blocks {
		row := terminalRow{role: block.Kind}
		visitRuns(block, func(run marksani.Run) {
			row.text += run.Text
			if run.Style&marksani.Strong != 0 {
				row.bold += run.Text
			}
			if run.Link != "" {
				row.underlined += run.Text
			}
		})
		rows = append(rows, row)
	}
	return rows
}

func TestStreamPrintsSealedRolesOnce(t *testing.T) {
	var stream delivery
	var scrollback, preview []terminalRow
	feed := func(chunk string) marksani.Patch {
		t.Helper()
		feedBlocks(t, &stream, []byte(chunk))
		return stream.Preview()
	}
	display := func(patch marksani.Patch, printed []terminalRow, live ...terminalRow) {
		t.Helper()
		scrollback = drawRows(scrollback, content(patch.Sealed))
		preview = drawRows(preview[:0], content(patch.Tail))
		if !slices.Equal(scrollback, printed) || !slices.Equal(preview, live) {
			t.Fatalf("at byte %d: scrollback %+v, preview %+v; want %+v and %+v", patch.Through, scrollback, preview, printed, live)
		}
	}

	heading := terminalRow{role: marksani.Heading, text: "東京散歩"}
	pending := terminalRow{role: marksani.UnorderedList, text: "地図\ufffd [雪&茶][map]へ", bold: "雪&茶"}
	resolved := terminalRow{role: marksani.UnorderedList, text: "地図\ufffd 雪&茶へ", bold: "雪&茶", underlined: "雪&茶"}
	display(feed(walkHeading+walkItem), []terminalRow{heading}, pending)
	display(feed(walkDefinition), []terminalRow{heading}, resolved)
	display(stream.Finish(), []terminalRow{heading, resolved})
	requireDrained(t, &stream, len(walkHeading+walkItem+walkDefinition))
}

func TestStreamRetractsAnApparentFenceCloser(t *testing.T) {
	const heading = "# 경로\r\n\r\n"
	const diagram = "~~~d2\r\nnorth -> south\r\n~~~"
	const rest = " not a closer\r\n"
	const closeLine = "~~~\r\n"
	var stream delivery
	feedBlocks(t, &stream, []byte(heading+diagram))
	first := stream.Preview()
	first.Sealed, first.Tail = content(first.Sealed), content(first.Tail)
	requireBlockKinds(t, first.Sealed, marksani.Heading)
	requireBlockKinds(t, first.Tail, marksani.CodeBlock)
	anchor := first.Tail[0].Span.Start
	if anchor != len(heading) || first.Tail[0].Fence != marksani.OpenFence {
		t.Fatalf("a partial closer must stay tentative at byte %d: %+v", len(heading), first)
	}

	feedBlocks(t, &stream, []byte(rest))
	next := stream.Preview()
	next.Sealed, next.Tail = content(next.Sealed), content(next.Tail)
	requireBlockKinds(t, next.Sealed)
	requireBlockKinds(t, next.Tail, marksani.CodeBlock)
	retracted := next.Tail[0]
	if retracted.Span.Start != anchor || retracted.Fence != marksani.OpenFence || projectedText(retracted) != "north -> south\n~~~ not a closer\n" {
		t.Fatalf("a disproved closer must return to the same code block: %+v", retracted)
	}

	feedBlocks(t, &stream, []byte(closeLine+"\r\nBelow\r\n"))
	end := stream.Finish()
	end.Sealed, end.Tail = content(end.Sealed), content(end.Tail)
	requireBlockKinds(t, end.Sealed, marksani.Diagram, marksani.Paragraph)
	requireBlockKinds(t, end.Tail)
	figure := end.Sealed[0]
	requireSealedDiagram(t, figure, string(stream.retained[figure.Span.Start:figure.Span.End]), diagram+rest+closeLine)
}

func requireSealedDiagram(t *testing.T, figure marksani.Block, copied, want string) {
	t.Helper()
	if figure.Fence != marksani.ClosedFence || figure.Language != "d2" {
		t.Fatalf("sealed figure lost its identity: %+v", figure)
	}
	if !diagnosed(figure, marksani.ReasonEngineAbsent) {
		t.Fatalf("a diagram without an engine needs its reason: %+v", figure)
	}
	if copied != want {
		t.Fatalf("copy included the following paragraph or lost authored bytes: %q", copied)
	}
}

type glyphPosition struct{ row, column int }

type linkTarget struct {
	label, url string
	opening    int
	selection  marksani.Span
}

func layoutLinks(blocks []marksani.Block, columns int) map[glyphPosition]*linkTarget {
	hits := make(map[glyphPosition]*linkTarget)
	row := 0
	for _, block := range blocks {
		var active *linkTarget
		offset := 0
		visitRuns(block, func(run marksani.Run) {
			start := offset
			offset += utf8.RuneCountInString(run.Text)
			if run.Link == "" {
				active = nil
				return
			}
			if active == nil || active.opening != run.LinkStart {
				active = &linkTarget{url: run.Link, opening: run.LinkStart, selection: run.Span}
			}
			active.label += run.Text
			active.selection.End = run.Span.End
			for i := start; i < offset; i++ {
				hits[glyphPosition{row + i/columns, i % columns}] = active
			}
		})
		row += (offset + columns - 1) / columns
	}
	return hits
}

func TestBlocksKeepLinkSelectionAfterReflow(t *testing.T) {
	const source = walkHeading + walkItem + walkDefinition
	document := blocksOf(t, []byte(source))
	for _, view := range []struct {
		columns int
		points  []glyphPosition
	}{
		{12, []glyphPosition{{1, 4}, {1, 5}, {1, 6}}},
		{3, []glyphPosition{{3, 1}, {3, 2}, {4, 0}}},
	} {
		hits := layoutLinks(document, view.columns)
		if len(hits) != len(view.points) {
			t.Fatalf("width %d: active glyphs %v, want %v", view.columns, hits, view.points)
		}
		for _, point := range view.points {
			hit := hits[point]
			if hit == nil || hit.label != "雪&茶" || hit.url != "https://example.org/route?lang=ja&v=3" {
				t.Fatalf("width %d at %+v: wrong accessible link %+v", view.columns, point, hit)
			}
			if raw := source[hit.selection.Start:hit.selection.End]; raw != "雪&amp;茶" {
				t.Fatalf("width %d at %+v: selection copied %q instead of the original label", view.columns, point, raw)
			}
		}
	}
}

func TestAdjacentLinksRetainDistinctSelections(t *testing.T) {
	adjacent := blocksOf(t, []byte("[a](https://a.org)[b](https://a.org)"))
	grouped := blocksOf(t, []byte("[**a**b](https://a.org)"))
	for _, columns := range []int{1, 8} {
		first, second := glyphPosition{}, glyphPosition{1 / columns, 1 % columns}
		hits := layoutLinks(adjacent, columns)
		checkLinkTarget(t, hits[first], "a", marksani.Span{Start: 1, End: 2})
		checkLinkTarget(t, hits[second], "b", marksani.Span{Start: 19, End: 20})
		hits = layoutLinks(grouped, columns)
		checkLinkTarget(t, hits[first], "ab", marksani.Span{Start: 3, End: 7})
		if hits[first] != hits[second] {
			t.Errorf("styled label split across targets at width %d", columns)
		}
	}
}

func checkLinkTarget(t *testing.T, hit *linkTarget, label string, selection marksani.Span) {
	t.Helper()
	if hit == nil || hit.label != label || hit.selection != selection || hit.url != "https://a.org" {
		t.Errorf("want %q at %+v, got %+v", label, selection, hit)
	}
}

func TestLinkIdentityUsesOriginalOpeningBytes(t *testing.T) {
	const prefix = "first\n\n\xff "
	for _, link := range []string{"[a](https://a.org)", "<https://a.org>", "[a][r]\n\n[r]: https://a.org"} {
		src := prefix + link
		for cut := 0; cut <= len(src); cut++ {
			checkBlockSplit(t, []byte(src), cut)
		}
		runs := inlineParagraph(t, src)
		if last := runs[len(runs)-1]; last.LinkStart != len(prefix) || last.Link != "https://a.org" {
			t.Errorf("%q: expected link at byte %d, got %+v", link, len(prefix), last)
		}
	}
}
