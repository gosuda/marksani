package marksani_test

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func visibleText(t *testing.T, src string) string {
	t.Helper()
	var text strings.Builder
	for _, block := range blocksOf(t, []byte(src)) {
		visitRuns(block, func(run marksani.Run) {
			text.WriteString(run.Text)
		})
	}
	return text.String()
}

func TestMarkdownRoles(t *testing.T) {
	const src = "## **(주)**삼성\n\n" +
		"1. ~one~ and ~~two~~\n2. *three*\n\n" +
		"| Site | Value |\n| --- | --- |\n| [guide](https://example.org/docs) | `x < y` |\n\n" +
		"~~~go\nx < y && z\n~~~\n"
	requireOutline(t, src, strings.Join([]string{
		"heading level=2: **(주)**|삼성",
		"ordered_list number=1 tight",
		"  list_item",
		"    paragraph: ~one|~ and |~~two~~",
		"  list_item",
		"    paragraph: *three*",
		"table",
		"  table_header",
		"    table_cell: Site",
		"    table_cell: Value",
		"  table_row",
		"    table_cell: guide{https://example.org/docs}",
		"    table_cell: `x < y`",
		"code_block lang=go fence=closed: x < y && z⏎",
	}, "\n"))
}

func TestTaskStateBelongsToTheItem(t *testing.T) {
	requireOutline(t, "- [x] done\n- [ ] later\n", strings.Join([]string{
		"unordered_list tight",
		"  list_item task=done",
		"    paragraph: done",
		"  list_item task=open",
		"    paragraph: later",
	}, "\n"))
}

func TestActiveContentStaysInert(t *testing.T) {
	const src = "<script>run()</script>\n\nleft <b>middle</b> right\n\n" +
		"[one](JaVaScRiPt:run) [two](file:///private) ![three](data:text/html,payload)\n\n" +
		"[safe](https://example.org)"
	var targets []string
	for _, block := range blocksOf(t, []byte(src)) {
		visitRuns(block, func(run marksani.Run) {
			if run.Link != "" || run.ImageURL != "" {
				targets = append(targets, run.Link+run.ImageURL)
			}
		})
	}
	text := visibleText(t, src)
	for _, markup := range []string{"<script>run()</script>", "<b>middle</b>"} {
		if !strings.Contains(text, markup) {
			t.Errorf("markup %q is not shown as written in %q", markup, text)
		}
	}
	for _, label := range []string{"middle", "one", "two", "three", "safe"} {
		if !strings.Contains(text, label) {
			t.Errorf("lost label %q in %q", label, text)
		}
	}
	if strings.Join(targets, " ") != "https://example.org" {
		t.Errorf("targets = %q, want only the safe link", targets)
	}
}

func TestDisplayTextIsValidUTF8(t *testing.T) {
	for _, tc := range []struct{ src, visible string }{
		{"left\xffright", "left\ufffdright"},
		{"`left\xe2\x82`", "left\ufffd"},
		{strings.Repeat("\xffa", 16000), strings.Repeat("\ufffda", 16000)},
	} {
		if got := visibleText(t, tc.src); !utf8.ValidString(got) || !strings.Contains(got, tc.visible) {
			t.Errorf("invalid or missing text for %d bytes: %.80q", len(tc.src), got)
		}
	}
}

func TestMalformedDelimiterPreservesMarkdown(t *testing.T) {
	for _, cell := range []string{"::--::", "--:--", "- -", ":--::"} {
		src := "**caption**\n" + strings.Repeat("|"+cell, 128) + "|\n" + strings.Repeat("x\n", 128)
		var strong string
		for _, block := range blocksOf(t, []byte(src)) {
			visitRuns(block, func(run marksani.Run) {
				if run.Style&marksani.Strong != 0 {
					strong += run.Text
				}
			})
		}
		if strong != "caption" {
			t.Errorf("invalid delimiter %q suppressed emphasis: %q", cell, strong)
		}
	}
}

func TestSparseTableAfterInvalidDelimiter(t *testing.T) {
	for _, space := range []string{"\v", "\f"} {
		src := "lead\n|-" + space + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128)
		blocks := blocksOf(t, []byte(src))
		if len(blocks) != 1 || blocks[0].Kind != marksani.Literal || blocks[0].Span.End != len(src) || projectedText(blocks[0]) != strings.ReplaceAll(src, space, "\ufffd") {
			t.Errorf("invalid delimiter containing %q hid an oversized table: %+v", space, blocks)
		}
	}
}

func TestLimitsFallBackToLiteralSource(t *testing.T) {
	sparse := strings.Repeat("| head ", 128) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128)
	code := projectedBlocks(t, "```\n"+sparse+"```\n", marksani.CodeBlock)[0]
	if projectedText(code) != sparse {
		t.Errorf("table-like code was not preserved: %.80q", projectedText(code))
	}
	refs := "[r]: /" + strings.Repeat("x", 1024) + "\n\n" + strings.Repeat("[r][] ", 256)
	for _, tc := range []struct {
		src    string
		reason marksani.Reason
	}{
		{sparse, marksani.ReasonCellLimit},
		{refs, marksani.ReasonStepLimit},
		{strings.Repeat("> ", 256), marksani.ReasonDepthLimit},
		{strings.Repeat("*", 300) + "word" + strings.Repeat("*", 300), marksani.ReasonDepthLimit},
	} {
		src, reason := tc.src, tc.reason
		src += " <unsafe>"
		blocks := blocksOf(t, []byte(src))
		if len(blocks) != 1 || blocks[0].Kind != marksani.Literal || blocks[0].Span.End != len(src) || !diagnosed(blocks[0], reason) || projectedText(blocks[0]) != src[blocks[0].Span.Start:] {
			t.Errorf("expected literal source for %.40q, got %+v", src, blocks)
		}
	}
}

func TestStreamsRunConcurrently(t *testing.T) {
	var wg sync.WaitGroup
	for _, path := range []string{"north", "east", "south", "west"} {
		wg.Go(func() {
			src := []byte("[go][r]\n\n[r]: https://example.org/" + path)
			for range 16 {
				if err := referenceTarget(src); err != nil {
					t.Errorf("%v", err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func referenceTarget(src []byte) error {
	var sealed []marksani.Block
	stream := marksani.NewStream("r", bytes.NewReader(src), func(p marksani.Patch) error {
		sealed = append(sealed, p.Sealed...)
		return nil
	})
	if err := stream.Feed(src); err != nil {
		return fmt.Errorf("feed: %w", err)
	}
	if err := stream.Finish(); err != nil {
		return fmt.Errorf("finish: %w", err)
	}
	blocks := content(sealed)
	runs := blocks[len(blocks)-1].Runs
	if len(runs) != 1 || runs[0].Link == "" || runs[0].Link != string(src[bytes.LastIndex(src, []byte("https://example.org/")):]) {
		return fmt.Errorf("wrong reference: %+v", runs)
	}
	return nil
}
