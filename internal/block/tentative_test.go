package block_test

import (
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/work"
)

func partial(text string) block.Line {
	return block.Line{Text: text, Start: 100, Partial: true}
}

func TestMayCloseOnlyWhileTheLineCanStillClose(t *testing.T) {
	m := work.Preview()
	fence, ok := block.OpenFence(m, block.Line{Text: "````"})
	if !ok {
		t.Fatal("no fence")
	}
	for text, want := range map[string]bool{
		"`": true, "```": true, "````": true, "`````  ": true, "   ``": true,
		"": false, "    ``": false, "`` ": false, "``x": false, "~~": false, "````x": false,
	} {
		if got := fence.MayClose(m, partial(text)); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	if fence.MayClose(m, block.Line{Text: "``"}) || fence.MayClose(m, block.Line{Text: "``", Partial: true, Container: 1}) {
		t.Error("a complete or foreign line may close")
	}
}

func established(t *testing.T, m work.Meter) *block.Table {
	t.Helper()
	var table block.Table
	for i, text := range []string{"| A | B |", "| 1 | 2 |", "| 3 | 4 |"} {
		if !table.Add(m, block.Line{Text: text, Start: i * 10}) {
			t.Fatal(text)
		}
	}
	return &table
}

func cellTexts(text string, row block.Row) string {
	var cells []string
	for _, c := range row.Cells {
		cells = append(cells, text[c.Start-100:c.End-100])
	}
	return strings.Join(cells, ",")
}

func TestTentativeRowsNeedAnEstablishedMatchingShape(t *testing.T) {
	m := work.Preview()
	var empty block.Table
	if _, ok := empty.Tentative(m, partial("| a")); ok {
		t.Error("an empty table offered a row")
	}
	table := established(t, m)
	for text, want := range map[string]string{"| 5": "5,", "| 5 | 6 |": "5,6", "|": ","} {
		row, ok := table.Tentative(m, partial(text))
		if got := cellTexts(text, row); !ok || got != want {
			t.Errorf("%q: %q %v, want %q", text, got, ok, want)
		}
	}
	for _, text := range []string{"", "prose", "5 | 6", "| 5 | 6 | 7"} {
		if _, ok := table.Tentative(m, partial(text)); ok {
			t.Errorf("%q joined the table", text)
		}
	}
	if len(table.Rows) != 3 {
		t.Errorf("tentative rows changed the table: %d", len(table.Rows))
	}
}
