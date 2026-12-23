package marksani_test

import (
	"testing"

	"github.com/gosuda/marksani"
)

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
	var stream delivery
	feedBlocks(t, &stream, []byte(marker+language))
	pending := stream.Preview()
	for _, part := range [][]marksani.Block{pending.Tail, stream.Finish().Sealed} {
		requireBlockKinds(t, part, marksani.CodeBlock)
		if part[0].Language != language || part[0].Fence != marksani.OpenFence {
			t.Errorf("%q: lost language or invented a closure: %+v", marker+language, part[0])
		}
	}
}
