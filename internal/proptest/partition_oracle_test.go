package proptest

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func requireIndependentPartition(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	at := 0
	var rebuilt strings.Builder
	for _, b := range blocks {
		if b.Span.Start != at || b.Span.End <= b.Span.Start || b.Span.End > len(src) {
			t.Fatalf("independent partition: block %s span %+v does not continue at byte %d of %d", b.Kind, b.Span, at, len(src))
		}
		rebuilt.WriteString(string(src[b.Span.Start:b.Span.End]))
		at = b.Span.End
		requireRunsInside(t, b)
	}
	if at != len(src) || rebuilt.String() != string(src) {
		t.Fatalf("independent partition covers %d of %d bytes, rebuilding %q, want the exact input", at, len(src), rebuilt.String())
	}
}

func requireRunsInside(t *testing.T, b marksani.Block) {
	t.Helper()
	for _, r := range b.Runs {
		requireRunInsidePartition(t, b, r)
		requireSafeRunText(t, r.Text)
	}
	at := b.Span.Start
	for _, c := range b.Children {
		if c.Span.Start < at || c.Span.End > b.Span.End || c.Span.Start > c.Span.End {
			t.Fatalf("independent partition: child %s %+v lies outside %s %+v at byte %d", c.Kind, c.Span, b.Kind, b.Span, at)
		}
		at = c.Span.End
		requireRunsInside(t, c)
	}
}

func requireRunInsidePartition(t *testing.T, b marksani.Block, r marksani.Run) {
	t.Helper()
	if r.Span.Start < b.Span.Start || r.Span.End > b.Span.End || r.Span.Start > r.Span.End {
		t.Fatalf("independent partition: run %+v lies outside %s %+v", r, b.Kind, b.Span)
	}
	for _, s := range r.Body {
		if s.Start < r.Span.Start || s.End > r.Span.End || s.Start > s.End {
			t.Fatalf("independent partition: body range %+v lies outside run %+v", s, r)
		}
	}
}

func requireSafeRunText(t *testing.T, text string) {
	t.Helper()
	if !utf8.ValidString(text) {
		t.Fatalf("independent partition: run text %q is not valid UTF-8", text)
	}
	for _, ch := range text {
		if ch != '\t' && ch != '\n' && (unicode.IsControl(ch) || unicode.Is(unicode.Bidi_Control, ch)) {
			t.Fatalf("independent partition: run text %q carries executable control %q", text, ch)
		}
	}
}
