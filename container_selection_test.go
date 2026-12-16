package marksani_test

import (
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func TestTransformedBlocksKeepSourceOrder(t *testing.T) {
	for _, raw := range []string{"foo\nA | B\n-- | --\n===\n", "foo\nA | B\n-- | --\n---\n", "foo\r\nA | B\r\n-- | --\r\n===\r\n"} {
		src := "# Before\n\n" + raw
		blocks := marksani.Blocks([]byte(src))
		checkBlockRanges(t, blocks, marksani.Span{End: len(src)})
		if len(blocks) < 2 || blocks[0].Kind != marksani.Heading || blocks[1].Span.Start != strings.Index(src, "foo") {
			t.Fatalf("lost ordered content after the first heading: %+v", blocks)
		}
		if blocks[1].Kind == marksani.Literal && projectedText(blocks[1]) != strings.ReplaceAll(raw, "\r\n", "\n") {
			t.Fatalf("incomplete literal source: %+v", blocks[1])
		}
		checkBlockSplit(t, []byte(src), len(src)-2)
	}
}

func TestTransformedBlocksExcludePrecedingContainer(t *testing.T) {
	for _, container := range []string{"> before\n", "- before\n", "> - before\r\n"} {
		prefix := container + "\n"
		for _, ending := range []string{"===\n", "---\n"} {
			src := prefix + "foo\nA | B\n-- | --\n" + ending + "# After\n"
			blocks := marksani.Blocks([]byte(src))
			checkBlockRanges(t, blocks, marksani.Span{End: len(src)})
			if len(blocks) < 3 || blocks[0].Span.End != len(container) || blocks[1].Span.Start != len(prefix) || blocks[len(blocks)-1].Kind != marksani.Heading || projectedText(blocks[len(blocks)-1]) != "After" {
				t.Fatalf("transformed source crossed the neighbouring selections for %q: %+v", src, blocks)
			}
			checkBlockSplit(t, []byte(src), strings.Index(src, ending))
		}
	}
}

func TestLiteralSelectionRespectsContainerEdges(t *testing.T) {
	for _, tc := range []struct {
		root                 marksani.BlockKind
		prefix, body, suffix string
	}{
		{marksani.Quote, "> - [r]: /u\n> ", "foo\n>   A | B\n>   -- | --\n>   ===\n", ""},
		{marksani.Quote, "> - [r]: /u\n", "  foo\n>   A | B\n>   -- | --\n>   ===\n", ""},
		{marksani.UnorderedList, "- > [r]: /u\n  ", "foo\n  > A | B\n  > -- | --\n  > ===\n", ""},
		{marksani.Quote, "> > ", "  foo\n> > A | B\n> > -- | --\n> > ===\n", ">\n> # outer\n"},
	} {
		src := tc.prefix + tc.body + tc.suffix
		blocks := marksani.Blocks([]byte(src))
		checkBlockRanges(t, blocks, marksani.Span{End: len(src)})
		requireBlockKinds(t, blocks, tc.root)
		if len(blocks[0].Children) == 0 {
			t.Fatal("container has no children")
		}
		inner := blocks[0].Children[0]
		for inner.Kind != marksani.Literal && len(inner.Children) > 0 {
			if inner.Span.End > len(tc.prefix)+len(tc.body) {
				t.Errorf("%s includes the outer separator: %q", inner.Kind, src[inner.Span.Start:inner.Span.End])
			}
			inner = inner.Children[0]
		}
		if inner.Kind != marksani.Literal || src[inner.Span.Start:inner.Span.End] != tc.body || projectedText(inner) != tc.body {
			t.Errorf("selected %q from %q, want %q", src[inner.Span.Start:inner.Span.End], src, tc.body)
		}
		checkBlockSplit(t, []byte(src), len(tc.prefix)+len(tc.body)-1)
	}
}

func TestBlankCodeLinesKeepBothCRLFBytes(t *testing.T) {
	for _, src := range []string{"    a\r\n\r\n    b\r\n", "    a\r\n\r\n\r\n    b\r\n"} {
		var s marksani.BlockStream
		feedBlocks(t, &s, []byte(src))
		for _, doc := range [][]marksani.Block{marksani.Blocks([]byte(src)), s.Preview().Tail, s.Finish().Sealed} {
			requireBlockKinds(t, doc, marksani.CodeBlock)
			var raw strings.Builder
			for _, run := range doc[0].Runs {
				raw.WriteString(src[run.Span.Start:run.Span.End])
			}
			if got, want := raw.String(), strings.ReplaceAll(src, "    ", ""); got != want {
				t.Fatalf("copied %q, want %q", got, want)
			}
		}
	}
}

func TestCodeIndentationExcludesParentPrefix(t *testing.T) {
	for _, indent := range []string{"\t  ", "    ", "  \t"} {
		prefix := "> "
		src := prefix + indent + "x\n"
		quote := projectedBlocks(t, src, marksani.Quote)[0]
		requireBlockKinds(t, quote.Children, marksani.CodeBlock)
		code := quote.Children[0]
		if got := src[code.Span.Start:code.Span.End]; got != indent+"x\n" {
			t.Errorf("copied %q, want the four-column indentation %q and x", got, indent)
		}
	}
}

func TestLiteralSelectionOwnsIndentAfterContainerMarkers(t *testing.T) {
	for _, tc := range []struct{ before, marker, continuation string }{
		{"", "", ""},
		{"> before\n\n", "", ""},
		{"", "> ", "> "},
		{"", "> > ", "> > "},
		{"", "- ", "    "},
		{"", "12. ", "      "},
		{"", "- > ", "  > "},
		{"", "> - \t> ", ">     > "},
		{"- before\n\n", "  ", "  "},
		{"> - before\n>\n", ">   ", ">   "},
		{"> - before\n>\n", ">\t", ">   "},
		{"- before\n  - next\n\n", "\t", "    "},
	} {
		want := "  foo\n" + tc.continuation + "A | B\n" + tc.continuation + "-- | --\n" + tc.continuation + "===\n"
		src := tc.before + tc.marker + want
		checkLiteralIndent(t, src, want)
		checkLiteralIndent(t, strings.ReplaceAll(src, "\n", "\r\n"), strings.ReplaceAll(want, "\n", "\r\n"))
	}
}

func checkLiteralIndent(t *testing.T, src, want string) {
	t.Helper()
	var stream marksani.BlockStream
	split := strings.Index(src, "foo")
	feedBlocks(t, &stream, []byte(src[:split]))
	feedBlocks(t, &stream, []byte(src[split:]))
	for _, doc := range [][]marksani.Block{marksani.Blocks([]byte(src)), stream.Preview().Tail, stream.Finish().Sealed} {
		checkBlockRanges(t, doc, marksani.Span{End: len(src)})
		for len(doc) > 0 && len(doc[len(doc)-1].Children) > 0 {
			doc = doc[len(doc)-1].Children
		}
		if len(doc) == 0 {
			t.Fatalf("no blocks in %q", src)
		}
		b := doc[len(doc)-1]
		selected := src[b.Span.Start:b.Span.End]
		display := projectedText(b)
		if b.Kind != marksani.Literal || selected != want || display != strings.ReplaceAll(want, "\r\n", "\n") {
			t.Fatalf("%q: %s selected %q and displayed %q, want literal %q", src, b.Kind, selected, display, want)
		}
	}
}
