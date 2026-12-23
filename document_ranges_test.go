package marksani_test

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

func TestBlocksCoverOnlyOriginalSourceRanges(t *testing.T) {
	cases, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	for _, sample := range cases {
		t.Run(sample.ID, func(t *testing.T) {
			source := sample.Markdown
			blocks := blocksOf(t, []byte(source))
			checkBlockRanges(t, blocks, marksani.Span{End: len(source)})
			for _, block := range blocks {
				visitRuns(block, func(run marksani.Run) {
					if !utf8.ValidString(run.Text) || !utf8.ValidString(source[run.Span.Start:run.Span.End]) {
						t.Fatalf("run splits a scalar: %+v in %q", run, source)
					}
				})
			}
		})
	}
}

func TestTextRunsOwnTheirBytes(t *testing.T) {
	cases, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	sources := []string{"hello world", "a\x1b[31m\u202eb\r\nc", "雪\xff\xfe `a\r\nb`", "x&nbsp;y\\z&amp;", "<b>\x00</b>\t\v"}
	for _, row := range cases {
		sources = append(sources, row.Markdown)
	}
	for _, src := range sources {
		requireOwnedText(t, src, blocksOf(t, []byte(src)))
	}
}

func requireOwnedText(t *testing.T, src string, blocks []marksani.Block) {
	t.Helper()
	for _, block := range blocks {
		requireOwnText(t, src, block)
		requireOwnedText(t, src, block.Children)
	}
}

func requireOwnText(t *testing.T, src string, block marksani.Block) {
	t.Helper()
	if !slices.Contains([]marksani.BlockKind{marksani.Paragraph, marksani.Heading, marksani.TableCell, marksani.Literal}, block.Kind) {
		return
	}
	for _, run := range block.Runs {
		raw := []byte(src[run.Span.Start:run.Span.End])
		if run.Kind != marksani.Text || decodedUnit(raw) {
			continue
		}
		if text := displayOf(raw); run.Text != text {
			t.Errorf("%s shows %q for the bytes %q, want %q", block.Kind, run.Text, raw, text)
		}
	}
}

func decodedUnit(raw []byte) bool {
	return len(raw) == 2 && raw[0] == '\\' || len(raw) > 1 && raw[0] == '&' && raw[len(raw)-1] == ';'
}

func displayOf(raw []byte) string {
	text := string(bytes.ToValidUTF8(raw, []byte("\ufffd")))
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return utf8.RuneError
		}
		return r
	}, text)
}
