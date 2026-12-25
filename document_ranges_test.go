package marksani_test

import (
	"os"
	"testing"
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
			checkDocumentRanges(t, sample.Markdown, marksani.Blocks([]byte(sample.Markdown)))
			checkDocumentRanges(t, sample.Markdown, marksani.PreviewBlocks([]byte(sample.Markdown)))
		})
	}
}

func checkDocumentRanges(t *testing.T, source string, blocks []marksani.Block) {
	t.Helper()
	checkBlockRanges(t, blocks, marksani.Span{End: len(source)})
	for _, block := range blocks {
		visitRuns(block, func(run marksani.Run) {
			if !utf8.ValidString(run.Text) || !utf8.ValidString(source[run.Span.Start:run.Span.End]) {
				t.Fatalf("run splits a scalar: %+v in %q", run, source)
			}
		})
	}
}
