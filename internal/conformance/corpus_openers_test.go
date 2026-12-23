package conformance_test

import (
	"slices"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

func compareMathOpenerEvents(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	want := mathOpenerWantEvents(row.ID)
	if want == nil {
		t.Fatalf("no pinned math-opener events for %s", row.ID)
	}
	got := subjectEvents(blocks)
	if !slices.Equal(got, want) {
		t.Errorf("math-opener events for %q differ\n%s", row.Markdown, eventDiff(got, want))
	}
}

func paraEvents(runs ...strictEvent) []strictEvent {
	out := []strictEvent{{kind: "paragraph"}}
	out = append(out, runs...)
	return append(out, strictEvent{kind: "end"})
}

func mathOpenerWantEvents(id string) []strictEvent {
	switch id {
	case "commonmark-12":
		return paraEvents(
			strictEvent{kind: "text", text: "!\"#$%&'()*+,-./:;<=>?@"},
			strictEvent{kind: "math", text: "\\\\"},
			strictEvent{kind: "text", text: "^_`{|}~"},
		)
	case "commonmark-14":
		return paraEvents(
			strictEvent{kind: "text", text: "*not emphasized*\n<br/> not a tag\n"},
			strictEvent{kind: "math", text: "not a link](/foo)\n\\`not code`\n1\\. not a list\n\\* not a list\n\\# not a heading\n\\[foo]: /url \"not a reference\"\n\\&ouml; not a character entity"},
		)
	case "commonmark-515":
		return paraEvents(
			strictEvent{kind: "text", text: "[link "},
			strictEvent{kind: "math", text: "bar](/uri)"},
		)
	case "commonmark-529":
		return paraEvents(
			strictEvent{kind: "text", text: "[link "},
			strictEvent{kind: "math", text: "bar][ref]"},
		)
	case "commonmark-592":
		return paraEvents(
			strictEvent{kind: "text", text: "!"},
			strictEvent{kind: "math", text: "foo]"},
		)
	}
	return nil
}
