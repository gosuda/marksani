package marksani_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

const regionLimit = 64 << 10

func diagnosed(block marksani.Block, reason marksani.Reason) bool {
	return slices.ContainsFunc(block.Diagnostics, func(d marksani.Diagnostic) bool { return d.Reason == reason })
}

func tiledDisplay(t *testing.T, src string, blocks []marksani.Block, end int) string {
	t.Helper()
	var text strings.Builder
	at := 0
	for _, block := range blocks {
		s := block.Span
		if s.Start != at || s.End > end || strings.HasSuffix(src[:s.End], "\r") && strings.HasPrefix(src[s.End:], "\n") {
			t.Fatalf("invalid split at byte %d: %s %+v", at, block.Kind, s)
		}
		visitRuns(block, func(run marksani.Run) { text.WriteString(run.Text) })
		at = s.End
	}
	if at != end {
		t.Fatalf("split blocks cover %d of %d bytes", at, end)
	}
	return text.String()
}

func requireResumed(t *testing.T, src string) []marksani.Block {
	t.Helper()
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Finish()
	blocks := d.sealed
	last := blocks[len(blocks)-1]
	if last.Kind != marksani.Heading || projectedText(last) != "after" {
		t.Fatalf("Markdown did not resume after the split: %+v", last)
	}
	return blocks[:len(blocks)-1]
}

func TestForcedSplitContinuesALongLineLiterally(t *testing.T) {
	for _, n := range []int{regionLimit - 2, regionLimit - 1, regionLimit, regionLimit + 1, 2*regionLimit + 1} {
		for _, ending := range []string{"\n", "\r\n"} {
			line := strings.Repeat("a", n)
			src := line + ending + "\n# after"
			head := requireResumed(t, src)
			text := tiledDisplay(t, src, head, len(src)-len("# after"))
			if got := strings.ReplaceAll(text, "\n", ""); got != line {
				t.Fatalf("split at %d lost bytes: %d shown", n, len(got))
			}
			if split := n+len(ending) > regionLimit; split != diagnosed(head[0], marksani.ReasonRegionLimit) && n+len(ending) != regionLimit {
				t.Errorf("split diagnosis at %d%q = %+v", n, ending, head[0].Diagnostics)
			}
			checkBlockSplit(t, []byte(src), regionLimit)
		}
	}
}

func TestForcedSplitKeepsScalarsWhole(t *testing.T) {
	line := strings.Repeat("a", regionLimit-3) + "𐀀" + strings.Repeat("b", 9)
	src := line + "\n\n# after"
	text := tiledDisplay(t, src, requireResumed(t, src), len(src)-len("# after"))
	if strings.Count(text, "𐀀") != 1 || strings.Contains(text, "\ufffd") {
		t.Fatal("split a scalar across the forced boundary")
	}
}

func TestForcedSplitShowsInvalidBytes(t *testing.T) {
	src := strings.Repeat("\xff", 2*regionLimit+1) + "\n\n# after"
	text := tiledDisplay(t, src, requireResumed(t, src), len(src)-len("# after"))
	if strings.Trim(text, "\ufffd\n") != "" {
		t.Fatalf("invalid bytes displayed as %.40q", text)
	}
}

func TestForcedSplitCarriesAnOpenFence(t *testing.T) {
	body := strings.Repeat("x = 1\n", regionLimit/6+100)
	src := "~~~py\n" + body + "~~~\n\n# after"
	head := requireResumed(t, src)
	if len(head) < 2 {
		t.Fatalf("expected a split fence, got %d blocks", len(head))
	}
	text := tiledDisplay(t, src, head, len(src)-len("# after"))
	head = content(head)
	for i, block := range head {
		if block.Kind != marksani.CodeBlock || block.Language != "py" {
			t.Fatalf("block %d of the split fence is %s %q", i, block.Kind, block.Language)
		}
	}
	first, last := head[0], head[len(head)-1]
	if first.Fence != marksani.OpenFence || last.Fence != marksani.ClosedFence || !diagnosed(last, marksani.ReasonRegionLimit) || text != body {
		t.Fatalf("split fence %s then %s, %d of %d body bytes", first.Fence, last.Fence, len(text), len(body))
	}
}

func containerFenceSource(opener, prefix string) (string, string) {
	var src, body strings.Builder
	src.WriteString(opener + "\n")
	for i := 0; i < 66; i++ {
		line := strings.Repeat("y", 1000) + "\n"
		body.WriteString(line)
		src.WriteString(prefix + line)
	}
	body.WriteString("**x\n")
	src.WriteString(prefix + "**x\n")
	src.WriteString(prefix + "```\n")
	src.WriteString("\n")
	src.WriteString("after *z*")
	return src.String(), body.String()
}

func nestedCode(t *testing.T, block marksani.Block) marksani.Block {
	t.Helper()
	var search func(marksani.Block) (marksani.Block, bool)
	search = func(b marksani.Block) (marksani.Block, bool) {
		if b.Kind == marksani.CodeBlock {
			return b, true
		}
		for _, child := range b.Children {
			if found, ok := search(child); ok {
				return found, true
			}
		}
		return marksani.Block{}, false
	}
	if found, ok := search(block); ok {
		return found
	}
	t.Fatalf("no descendant code block in %s", block.Kind)
	return marksani.Block{}
}

func TestForcedSplitCarriesFenceInContainer(t *testing.T) {
	tests := []struct {
		name   string
		opener string
		prefix string
	}{
		{name: "quote", opener: "> ```sh", prefix: "> "},
		{name: "list", opener: "- ```sh", prefix: "  "},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) { checkSplitContainerFence(t, tc.opener, tc.prefix, tc.name) })
	}
}

func checkSplitContainerFence(t *testing.T, opener, prefix, name string) {
	t.Helper()
	wantFirst := marksani.UnorderedList
	if name == "quote" {
		wantFirst = marksani.Quote
	}
	src, body := containerFenceSource(opener, prefix)
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Finish()
	blocks := content(d.sealed)
	if len(blocks) != 3 {
		t.Fatalf("split container fence produced %d content blocks, want 3", len(blocks))
	}
	firstCode := requireFirstCode(t, blocks[0], wantFirst, "sh")
	requireSecondCode(t, blocks[1], "sh")
	requireSplitBody(t, firstCode, blocks[1], body)
	requireAfterParagraph(t, blocks[2])
}

func requireFirstCode(t *testing.T, first marksani.Block, wantFirst marksani.BlockKind, lang string) marksani.Block {
	t.Helper()
	if first.Kind != wantFirst {
		t.Fatalf("first block = %s, want %s", first.Kind, wantFirst)
	}
	firstCode := nestedCode(t, first)
	if firstCode.Kind != marksani.CodeBlock || firstCode.Fence != marksani.OpenFence || firstCode.Language != lang {
		t.Fatalf("nested code in first block = %s %s %q, want %s %s %q", firstCode.Kind, firstCode.Fence, firstCode.Language, marksani.CodeBlock, marksani.OpenFence, lang)
	}
	return firstCode
}

func requireSecondCode(t *testing.T, second marksani.Block, lang string) {
	t.Helper()
	if second.Kind != marksani.CodeBlock || second.Fence != marksani.ClosedFence || second.Language != lang || !diagnosed(second, marksani.ReasonRegionLimit) {
		t.Fatalf("second block = %s %s %q %+v, want closed %s block diagnosed with %v", second.Kind, second.Fence, second.Language, second.Diagnostics, marksani.CodeBlock, marksani.ReasonRegionLimit)
	}
}

func requireSplitBody(t *testing.T, firstCode, second marksani.Block, body string) {
	t.Helper()
	var nestedText strings.Builder
	visitRuns(firstCode, func(run marksani.Run) { nestedText.WriteString(run.Text) })
	if text := nestedText.String() + projectedText(second); text != body {
		t.Fatalf("split container fence text = %d of %d body bytes", len(text), len(body))
	}
}

func requireAfterParagraph(t *testing.T, third marksani.Block) {
	t.Helper()
	if third.Kind != marksani.Paragraph {
		t.Fatalf("third block = %s, want %s", third.Kind, marksani.Paragraph)
	}
	if text := projectedText(third); text != "after z" {
		t.Fatalf("third block text = %q, want %q", text, "after z")
	}
	if !hasEmphasisZ(third) {
		t.Fatalf("third block has no emphasis run %q", "z")
	}
}

func hasEmphasisZ(block marksani.Block) bool {
	found := false
	visitRuns(block, func(run marksani.Run) {
		if run.Text == "z" && run.Style&marksani.Emphasis != 0 {
			found = true
		}
	})
	return found
}

func TestForcedSplitQuoteFenceKeepsAngleLines(t *testing.T) {
	var src, body strings.Builder
	src.WriteString("> ```sh\n")
	for i := 0; i < 66; i++ {
		line := strings.Repeat("y", 1000) + "\n"
		body.WriteString(line)
		src.WriteString("> " + line)
	}
	body.WriteString("> ```\n")
	src.WriteString("> > ```\n")
	body.WriteString("**x\n")
	src.WriteString("> **x\n")
	src.WriteString("> ```\n")
	src.WriteString("\n")
	src.WriteString("after *z*")
	var d delivery
	feedBlocks(t, &d, []byte(src.String()))
	d.Finish()
	blocks := content(d.sealed)
	if len(blocks) != 3 {
		t.Fatalf("split quote fence produced %d content blocks, want 3", len(blocks))
	}
	firstCode := requireFirstCode(t, blocks[0], marksani.Quote, "sh")
	requireSecondCode(t, blocks[1], "sh")
	requireSplitBody(t, firstCode, blocks[1], body.String())
	requireAfterParagraph(t, blocks[2])
}

func TestForcedSplitPreviewFenceCloserHoldback(t *testing.T) {
	tests := []struct {
		name     string
		trailing string
	}{
		{name: "three backticks", trailing: "```"},
		{name: "two backticks", trailing: "``"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			line := strings.Repeat("y", 1000) + "\n"
			src := "```sh\n" + strings.Repeat(line, 70) + tc.trailing
			var d delivery
			feedBlocks(t, &d, []byte(src))
			d.Preview()
			blocks := content(d.tail)
			if len(blocks) != 1 {
				t.Fatalf("preview tail produced %d content blocks, want 1", len(blocks))
			}
			block := blocks[0]
			if block.Kind != marksani.CodeBlock || block.Fence != marksani.OpenFence || block.Language != "sh" {
				t.Fatalf("preview tail block = %s %s %q, want %s %s %q", block.Kind, block.Fence, block.Language, marksani.CodeBlock, marksani.OpenFence, "sh")
			}
			text := projectedText(block)
			if strings.Contains(text, "`") {
				t.Fatalf("preview tail text contains a held-back backtick: %.40q", text)
			}
			if !strings.HasSuffix(text, strings.Repeat("y", 1000)+"\n") {
				t.Fatalf("preview tail text is %d bytes and does not end with a complete y-line", len(text))
			}
		})
	}
}

type indentedFenceCase struct {
	name      string
	header    string
	prefix    string
	own       string
	lang      string
	wantFirst marksani.BlockKind
}

func checkIndentedFence(t *testing.T, tc indentedFenceCase) {
	t.Helper()
	var src, body strings.Builder
	src.WriteString(tc.header)
	if !strings.HasSuffix(tc.header, "\n") {
		src.WriteString("\n")
	}
	for i := 0; i < 66; i++ {
		line := strings.Repeat("y", 1000) + "\n"
		body.WriteString(tc.own + line)
		src.WriteString(tc.prefix + tc.own + line)
	}
	body.WriteString(tc.own + "**x\n")
	src.WriteString(tc.prefix + tc.own + "**x\n")
	src.WriteString(tc.prefix + "```\n")
	src.WriteString("\n")
	src.WriteString("after *z*")
	var d delivery
	feedBlocks(t, &d, []byte(src.String()))
	d.Finish()
	blocks := content(d.sealed)
	if len(blocks) != 3 {
		t.Fatalf("split indented fence produced %d content blocks, want 3", len(blocks))
	}
	firstCode := requireFirstCode(t, blocks[0], tc.wantFirst, tc.lang)
	requireSecondCode(t, blocks[1], tc.lang)
	requireSplitBody(t, firstCode, blocks[1], body.String())
	requireAfterParagraph(t, blocks[2])
}

func TestForcedSplitIndentedListFenceText(t *testing.T) {
	tests := []indentedFenceCase{
		{name: "nested-list-4", header: "- a\n  - b\n\n    ```py\n", prefix: "    ", lang: "py", wantFirst: marksani.UnorderedList},
		{name: "ordered-10", header: "10. a\n\n    ```py\n", prefix: "    ", lang: "py", wantFirst: marksani.OrderedList},
		{name: "ordered-nested-5", header: "1. a\n   - b\n\n     ```py\n", prefix: "     ", lang: "py", wantFirst: marksani.OrderedList},
		{name: "list-later-2", header: "- a\n\n  ```sh\n", prefix: "  ", lang: "sh", wantFirst: marksani.UnorderedList},
		{name: "ordered-later-3", header: "1. a\n\n   ```sh\n", prefix: "   ", lang: "sh", wantFirst: marksani.OrderedList},
		{name: "top-indented", header: "  ```py\n", prefix: "  ", lang: "py", wantFirst: marksani.CodeBlock},
		{name: "quote-in-list", header: "- > ```sh\n", prefix: "  > ", own: "  ", lang: "sh", wantFirst: marksani.UnorderedList},
		{name: "list-quote-list", header: "- > - ```sh\n", prefix: "  >   ", own: "  ", lang: "sh", wantFirst: marksani.UnorderedList},
		{name: "nested-list-quote", header: "- - > ```sh\n", prefix: "    > ", lang: "sh", wantFirst: marksani.UnorderedList},
		{name: "quote-nested-4", header: "> - a\n>   - b\n>\n>     ```py\n", prefix: ">     ", lang: "py", wantFirst: marksani.Quote},
		{name: "quote-ordered-10", header: "> 10. a\n>\n>     ```sh\n", prefix: ">     ", lang: "sh", wantFirst: marksani.Quote},
		{name: "quote-list-6", header: "> - a\n>\n>      ```py\n", prefix: ">      ", lang: "py", wantFirst: marksani.Quote},
		{name: "deep-list-8", header: "- t0\n\n  - t1\n\n    10. t2\n\n        ```sh\n", prefix: "        ", lang: "sh", wantFirst: marksani.UnorderedList},
		{name: "three-markers", header: "- - - a\n\n      ```py\n", prefix: "      ", lang: "py", wantFirst: marksani.UnorderedList},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) { checkIndentedFence(t, tc) })
	}
}

func TestForcedSplitQuoteCommentStaysLiteral(t *testing.T) {
	src := "> <!--\n" + strings.Repeat("> "+strings.Repeat("y", 1000)+" **bold**\n", 66) + "> -->\n\nafter *z*\n"
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Finish()
	blocks := content(d.sealed)
	if len(blocks) != 3 {
		t.Fatalf("split quote comment produced %d content blocks, want 3", len(blocks))
	}
	second := blocks[1]
	if second.Kind != marksani.Literal || !diagnosed(second, marksani.ReasonRegionLimit) {
		t.Fatalf("second block = %s %+v, want %s diagnosed with %v", second.Kind, second.Diagnostics, marksani.Literal, marksani.ReasonRegionLimit)
	}
	if text := projectedText(second); !strings.Contains(text, "**bold**") {
		t.Fatalf("second block text does not contain literal %q: %.40q", "**bold**", text)
	}
	hasStrong := false
	visitRuns(second, func(run marksani.Run) {
		if run.Style&marksani.Strong != 0 {
			hasStrong = true
		}
	})
	if hasStrong {
		t.Fatalf("second block has a %v run, want literal text", marksani.Strong)
	}
}

func TestForcedSplitQuoteTabKeepsExtraColumns(t *testing.T) {
	var src, body strings.Builder
	src.WriteString("> ```sh\n")
	for i := 0; i < 66; i++ {
		line := strings.Repeat("y", 1000) + "\n"
		body.WriteString("  " + line)
		src.WriteString(">\t" + line)
	}
	body.WriteString("  **x\n")
	src.WriteString(">\t**x\n")
	src.WriteString("> ```\n")
	src.WriteString("\n")
	src.WriteString("after *z*")
	var d delivery
	feedBlocks(t, &d, []byte(src.String()))
	d.Finish()
	blocks := content(d.sealed)
	if len(blocks) != 3 {
		t.Fatalf("split quote tab fence produced %d content blocks, want 3", len(blocks))
	}
	firstCode := requireFirstCode(t, blocks[0], marksani.Quote, "sh")
	requireSecondCode(t, blocks[1], "sh")
	requireSplitBody(t, firstCode, blocks[1], body.String())
	requireAfterParagraph(t, blocks[2])
}

func TestForcedSplitSealsIndentedListParagraphs(t *testing.T) {
	src := "   - a\n\n" + strings.Repeat("     x\n", 20000)
	var d delivery
	feedBlocks(t, &d, []byte(src))
	if len(d.sealed) == 0 {
		t.Fatal("no blocks sealed before Finish")
	}
	last := d.sealed[len(d.sealed)-1]
	if last.Span.End <= len(src)-regionLimit {
		t.Fatalf("last sealed block ends at %d, want > %d", last.Span.End, len(src)-regionLimit)
	}
	for _, block := range d.sealed {
		if diagnosed(block, marksani.ReasonBoundaryDisagreement) {
			t.Fatalf("sealed block %s diagnosed with %v", block.Kind, marksani.ReasonBoundaryDisagreement)
		}
	}
}
