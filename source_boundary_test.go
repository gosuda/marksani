package marksani_test

import (
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func TestLiteralCutsPreserveWholeCRLF(t *testing.T) {
	const limit = 32 << 10
	for _, prefix := range []string{"", "first\n\n"} {
		text := strings.Repeat("a", limit-1)
		literal := text + "\r\n\r\n"
		source := prefix + literal + "# Back"
		for _, split := range []int{limit - 1, limit, limit + 1, limit + 2} {
			cut := len(prefix) + split
			checkBlockSplit(t, []byte(source), cut)
		}
		checkLiteralLineEndings(t, source, prefix, text)
	}
}

func checkLiteralLineEndings(t *testing.T, source, prefix, text string) {
	t.Helper()
	var visible strings.Builder
	end := len(prefix)
	for _, block := range marksani.Blocks([]byte(source)) {
		if block.Kind != marksani.Literal {
			continue
		}
		if block.Span.Start != end || strings.HasSuffix(source[block.Span.Start:block.Span.End], "\r") {
			t.Fatalf("invalid cut between CR and LF: %+v after %d", block.Span, end)
		}
		end = block.Span.End
		visible.WriteString(projectedText(block))
	}
	if end != len(source)-len("# Back") || visible.String() != text+"\n\n" {
		t.Fatalf("lost or corrupted a line ending at source byte %d", end)
	}
}

func TestNestedQuoteSelectionExcludesOuterSeparators(t *testing.T) {
	for _, tc := range []struct{ inner, gap string }{
		{"> # inner\n", ">\n"},
		{"> # inner\r\n", "> \r\n>\t\r\n"},
		{"> # inner\n> >\n", ">\n"},
		{">\n", ">\n"},
	} {
		src := "> " + tc.inner + tc.gap + "> # outer\n"
		outer := projectedBlocks(t, src, marksani.Quote)[0]
		requireBlockKinds(t, outer.Children, marksani.Quote, marksani.Heading)
		s := outer.Children[0].Span
		if got := src[s.Start:s.End]; got != tc.inner {
			t.Errorf("nested quote selected %q, want %q", got, tc.inner)
		}
	}
}

func TestUnterminatedFenceRetainsLanguage(t *testing.T) {
	for _, marker := range []string{"~~~", "```", "````"} {
		for _, language := range []string{"c", "r", "x", "go", ""} {
			checkFencePreview(t, marker, language)
		}
	}
}

func checkFencePreview(t *testing.T, marker, language string) {
	t.Helper()
	var stream marksani.BlockStream
	feedBlocks(t, &stream, []byte(marker+language))
	pending := stream.Preview()
	for _, part := range [][]marksani.Block{pending.Tail, stream.Finish().Sealed} {
		requireBlockKinds(t, part, marksani.CodeBlock)
		if part[0].Language != language || part[0].Fence != marksani.OpenFence {
			t.Errorf("%q: lost language or invented a closure: %+v", marker+language, part[0])
		}
	}
}
