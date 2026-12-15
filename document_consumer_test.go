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

func TestBlockStreamPrintsSealedRolesOnce(t *testing.T) {
	var stream marksani.BlockStream
	var scrollback, preview []terminalRow
	feed := func(chunk string) marksani.Patch {
		t.Helper()
		if _, err := stream.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
		return stream.Preview()
	}
	display := func(patch marksani.Patch, printed []terminalRow, live ...terminalRow) {
		t.Helper()
		scrollback = drawRows(scrollback, patch.Sealed)
		preview = drawRows(preview[:0], patch.Tail)
		if !slices.Equal(scrollback, printed) || !slices.Equal(preview, live) {
			t.Fatalf("at byte %d: scrollback %+v, preview %+v; want %+v and %+v", patch.Through, scrollback, preview, printed, live)
		}
	}

	heading := terminalRow{role: marksani.Heading, text: "東京散歩"}
	pending := terminalRow{role: marksani.UnorderedList, text: "地図\ufffd [雪&茶][map]へ", bold: "雪&茶"}
	resolved := terminalRow{role: marksani.UnorderedList, text: "地図\ufffd 雪&茶へ", bold: "雪&茶", underlined: "雪&茶"}
	display(feed(walkHeading+walkItem), []terminalRow{heading}, pending)
	display(feed(walkDefinition), []terminalRow{heading}, resolved)
	for range 2 {
		display(stream.Finish(), []terminalRow{heading, resolved})
	}
}

type glyphPosition struct{ row, column int }

type linkTarget struct {
	label, url string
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
			if active == nil || active.url != run.Link {
				active = &linkTarget{url: run.Link, selection: run.Span}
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
	document := marksani.Blocks([]byte(source))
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
