package conformance_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

func compareEventsTransformed(t *testing.T, row corpus.Case, blocks []marksani.Block, transform func([]strictEvent) []strictEvent) {
	t.Helper()
	got := subjectEvents(blocks)
	want := transform(expectedEvents(row.Expected.Children))
	if !slices.Equal(got, want) {
		t.Errorf("strict events for %q differ\n%s", row.Markdown, eventDiff(got, want))
	}
}

var blockEventKinds = map[string]bool{
	"paragraph": true, "heading": true, "quote": true, "list": true,
	"ordered_list": true, "item": true, "code_block": true, "rule": true,
	"table": true, "head": true, "body": true, "row": true,
	"header": true, "cell": true, "display_math": true, "html_block": true, "diagram": true,
}

func blockStructureEvents(events []strictEvent) []strictEvent {
	var out []strictEvent
	for _, event := range events {
		if event.kind == "end" || blockEventKinds[event.kind] {
			if event.kind == "display_math" {
				event.kind = "paragraph"
			}
			out = append(out, event)
		}
	}
	return out
}

func compareBlockStructure(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	got := blockStructureEvents(subjectEvents(blocks))
	want := blockStructureEvents(expectedEvents(row.Expected.Children))
	if !slices.Equal(got, want) {
		t.Errorf("block structure for %q differs\n got %+v\nwant %+v", row.Markdown, got, want)
	}
}

func expectedProjectedText(row corpus.Case) string {
	var b strings.Builder
	for _, event := range expectedEvents(row.Expected.Children) {
		switch event.kind {
		case "text", "code", "math", "image":
			b.WriteString(event.text)
		case "break":
			b.WriteString("\n")
		}
	}
	return b.String()
}

const markerChars = "*_`~[]()<>\\$ \t\n"

func markerOnly(text string) bool {
	for _, c := range text {
		if !strings.ContainsRune(markerChars, c) {
			return false
		}
	}
	return true
}

func checkRepairedProjection(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	expected := expectedProjectedText(row)
	cursor := 0
	walkRuns(blocks, func(r marksani.Run) {
		idx := strings.Index(expected[cursor:], r.Text)
		if idx < 0 {
			t.Errorf("repaired row %s: subject run %q not found in expected projection %q at byte %d", row.ID, r.Text, expected, cursor)
			return
		}
		if gap := expected[cursor : cursor+idx]; !markerOnly(gap) {
			t.Errorf("repaired row %s: non-syntax gap %q before subject run %q", row.ID, gap, r.Text)
		}
		cursor += idx + len(r.Text)
	})
	if suffix := expected[cursor:]; suffix != "" && !strings.ContainsRune(markerChars, rune(suffix[0])) {
		t.Errorf("repaired row %s: expected suffix %q after last subject run is not syntax-led", row.ID, suffix)
	}
}

func excessTruncatedBlocks(blocks []marksani.Block) []marksani.Block {
	out := make([]marksani.Block, len(blocks))
	for i, block := range blocks {
		out[i] = truncateTable(block)
	}
	return out
}

func truncateTable(block marksani.Block) marksani.Block {
	if block.Kind != marksani.Table {
		return block
	}
	width := 0
	for _, child := range block.Children {
		if child.Kind == marksani.TableHeader {
			width = len(child.Children)
		}
	}
	table := block
	table.Children = make([]marksani.Block, len(block.Children))
	for j, row := range block.Children {
		table.Children[j] = row
		if row.Kind == marksani.TableRow && len(row.Children) > width {
			table.Children[j].Children = row.Children[:width]
		}
	}
	return table
}

type mathDelim struct{ open, close string }

var mathDelims = []mathDelim{
	{"$$", "$$"}, {"\\[", "\\]"}, {"\\(", "\\)"}, {"$\\[", "]"}, {"[\\", "]"}, {"$", "$"},
}

func splitMathExpectedEvents(events []strictEvent) []strictEvent {
	var out []strictEvent
	for _, event := range events {
		if event.kind != "text" {
			appendEvent(&out, event)
			continue
		}
		for _, piece := range splitMathText(event) {
			appendEvent(&out, piece)
		}
	}
	return out
}

func findMathOpener(text string) (int, mathDelim) {
	best := -1
	var bestDelim mathDelim
	for _, d := range mathDelims {
		idx := strings.Index(text, d.open)
		if idx < 0 {
			continue
		}
		if best < 0 || idx < best || idx == best && len(d.open) > len(bestDelim.open) {
			best = idx
			bestDelim = d
		}
	}
	return best, bestDelim
}

func splitMathText(event strictEvent) []strictEvent {
	var out []strictEvent
	text := event.text
	for {
		idx, delim := findMathOpener(text)
		if idx < 0 {
			if text != "" {
				out = append(out, strictEvent{kind: "text", text: text, link: event.link, title: event.title, style: event.style})
			}
			return out
		}
		if idx > 0 {
			out = append(out, strictEvent{kind: "text", text: text[:idx], link: event.link, title: event.title, style: event.style})
		}
		rest := text[idx+len(delim.open):]
		closeIdx := strings.Index(rest, delim.close)
		if closeIdx < 0 {
			out = append(out, strictEvent{kind: "text", text: text[idx:], link: event.link, title: event.title, style: event.style})
			return out
		}
		out = append(out, strictEvent{kind: "math", text: rest[:closeIdx], link: event.link, title: event.title, style: event.style})
		text = rest[closeIdx+len(delim.close):]
	}
}

func mathFenceLanguage(markdown string) string {
	line, _, _ := strings.Cut(markdown, "\n")
	return firstWord(strings.Trim(line, "`~"))
}

func mathFenceEvents(events []strictEvent, row corpus.Case) []strictEvent {
	out := make([]strictEvent, len(events))
	copy(out, events)
	for i := range out {
		if out[i].kind == "display_math" {
			out[i].kind = "code_block"
			out[i].text = mathFenceLanguage(row.Markdown)
			if i+1 < len(out) && out[i+1].kind == "text" {
				if !strings.HasSuffix(out[i+1].text, "\n") {
					out[i+1].text += "\n"
				}
			}
		}
	}
	return out
}

func mathEnvEvents(events []strictEvent, row corpus.Case) []strictEvent {
	var out []strictEvent
	for i := 0; i < len(events); i++ {
		if events[i].kind == "display_math" {
			out = append(out, strictEvent{kind: "paragraph"})
			out = append(out, strictEvent{kind: "text", text: strings.TrimSuffix(row.Markdown, "\n")})
			out = append(out, strictEvent{kind: "end"})
			i += 2
			continue
		}
		out = append(out, events[i])
	}
	return out
}

func compareTables1Events(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	want := []strictEvent{
		{kind: "paragraph"},
		{kind: "text", text: strings.TrimSuffix(row.Markdown, "\n")},
		{kind: "end"},
	}
	got := subjectEvents(blocks)
	if !slices.Equal(got, want) {
		t.Errorf("tables-1 events differ\n%s", eventDiff(got, want))
	}
}

func compareTables3Events(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	want := []strictEvent{
		{kind: "table"},
		{kind: "head"},
		{kind: "row"},
		{kind: "header"},
		{kind: "text", text: "A"},
		{kind: "end"},
		{kind: "header"},
		{kind: "text", text: "B"},
		{kind: "end"},
		{kind: "end"},
		{kind: "end"},
		{kind: "body"},
		{kind: "row"},
		{kind: "cell"},
		{kind: "code", text: "a"},
		{kind: "end"},
		{kind: "cell"},
		{kind: "text", text: "b`"},
		{kind: "end"},
		{kind: "cell"},
		{kind: "text", text: "y"},
		{kind: "end"},
		{kind: "end"},
		{kind: "end"},
		{kind: "end"},
	}
	got := subjectEvents(blocks)
	if !slices.Equal(got, want) {
		t.Errorf("tables-3 events differ\n%s", eventDiff(got, want))
	}
}
