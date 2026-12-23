package marksani_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func plainSource(raw string) bool {
	return utf8.ValidString(raw) && !strings.ContainsAny(raw, `&\`) && strings.IndexFunc(raw, func(r rune) bool {
		return r != '\t' && r != '\n' && r != '\r' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r))
	}) < 0
}

func sourceOf(src string, r marksani.Run) string {
	if r.Body == nil {
		return src[r.Span.Start:r.Span.End]
	}
	var body strings.Builder
	for _, s := range r.Body {
		body.WriteString(src[s.Start:s.End])
	}
	return body.String()
}

func shownAs(raw string) string {
	return strings.ReplaceAll(strings.ReplaceAll(raw, "\r\n", "\n"), "\r", "\n")
}

func checkMapping(t *testing.T, src string, blocks []marksani.Block) {
	t.Helper()
	for _, b := range allBlocks(blocks) {
		for _, r := range b.Runs {
			if r.Kind != marksani.Text && r.Kind != marksani.InlineFormula {
				continue
			}
			raw := sourceOf(src, r)
			if plainSource(raw) && !strings.Contains(raw, "\r\r") && r.Text != shownAs(raw) {
				t.Errorf("%q: run %q maps to %q in %s", src, r.Text, raw, b.Kind)
			}
		}
	}
}

func FuzzRunsMapTheirSource(f *testing.F) {
	for _, seed := range []string{
		"- ~~~d2\r\n  a -> b\r\n  ~~~\r\n", "> $$\r\n> x\r\n> $$\r\n", "1. x\n\n   ~~~mermaid\n   graph\n   ~~~\n",
		"- [ ] **task\r\n", "| a |\r\n|---|\r\n| $x$ | y |\r\n", "![a](https://x.test/i.png", "<div>\r\n**x**\r\n</div>\r\n",
		"> a `b\r\n> c` d\r\n> e  \r\n> f\r\n", "| a | b |\n| c | d |\n| e | f |\n", "title $$y$$\r\n===\r\n",
		"[r] *x\r\n\r\n[r]: https://example.org\r\n", "~~~\r\ncode\r\n\r\n\tmore\r\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		var d delivery
		feedBlocks(t, &d, []byte(src))
		d.Preview()
		checkMapping(t, src, d.tail)
		d.Finish()
		checkMapping(t, src, d.sealed)
	})
}

func TestContainedFencesAreDiagrams(t *testing.T) {
	for _, src := range []string{
		"- ~~~d2\n  a -> b\n  ~~~\n", "> ~~~d2\r\n> a -> b\r\n> ~~~\r\n", "1. x\n\n   ~~~d2\n   a -> b\n   ~~~\n",
	} {
		blocks := allBlocks(blocksOf(t, []byte(src)))
		if last := blocks[len(blocks)-1]; last.Kind != marksani.Diagram || projectedText(last) != "a -> b\n" {
			t.Errorf("%q = %+v", src, last)
		}
	}
}
