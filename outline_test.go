package marksani_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

var runForm = map[marksani.RunKind]func(string) string{
	marksani.Text:       func(text string) string { return text },
	marksani.InlineCode: func(text string) string { return "`" + text + "`" },
	marksani.SoftBreak:  func(string) string { return "<soft>" },
	marksani.HardBreak:  func(string) string { return "<hard>" },
	marksani.Image:      func(text string) string { return "![" + text + "]" },
}

func outline(blocks []marksani.Block) []string {
	return outlineAt(blocks, 0)
}

func outlineAt(blocks []marksani.Block, depth int) []string {
	var lines []string
	for _, block := range blocks {
		lines = append(lines, strings.Repeat("  ", depth)+string(block.Kind)+attributes(block)+shown(block.Runs))
		lines = append(lines, outlineAt(block.Children, depth+1)...)
	}
	return lines
}

func attributes(block marksani.Block) string {
	var text string
	for _, attr := range []struct {
		set  bool
		text string
	}{
		{block.Level != 0, " level=" + strconv.Itoa(block.Level)},
		{block.Kind == marksani.OrderedList, " number=" + strconv.Itoa(block.StartNumber)},
		{block.Tight, " tight"},
		{block.Task != "", " task=" + string(block.Task)},
		{block.Language != "", " lang=" + block.Language},
		{block.Fence != "", " fence=" + string(block.Fence)},
		{block.Align != "", " align=" + string(block.Align)},
	} {
		if attr.set {
			text += attr.text
		}
	}
	return text
}

func shown(runs []marksani.Run) string {
	var parts []string
	for _, run := range runs {
		parts = append(parts, showRun(run))
	}
	if len(parts) == 0 {
		return ""
	}
	return ": " + strings.Join(parts, "|")
}

func showRun(run marksani.Run) string {
	text := runForm[run.Kind](strings.ReplaceAll(run.Text, "\n", "⏎"))
	return showTarget(run, showStyle(run, text))
}

func showStyle(run marksani.Run, text string) string {
	if run.Style&marksani.Strong != 0 {
		text = "**" + text + "**"
	}
	if run.Style&marksani.Emphasis != 0 {
		text = "*" + text + "*"
	}
	if run.Style&marksani.Strike != 0 {
		text = "~~" + text + "~~"
	}
	return text
}

func showTarget(run marksani.Run, text string) string {
	switch {
	case run.ImageURL != "":
		return text + "{" + run.ImageURL + "}"
	case run.Link != "":
		return text + "{" + run.Link + "}"
	}
	return text
}

func requireOutline(t *testing.T, src string, want string) {
	t.Helper()
	if got := outline(blocksOf(t, []byte(src))); !slices.Equal(got, strings.Split(want, "\n")) {
		t.Fatalf("outline of %q\n got %q\nwant %q", src, got, strings.Split(want, "\n"))
	}
}

func blockIDs(blocks []marksani.Block) []string {
	var ids []string
	for _, block := range blocks {
		ids = append(ids, block.ID)
	}
	return ids
}

func requireBareChildren(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	for _, block := range blocks {
		requireKeyless(t, block.Children)
	}
}

func requireKeyless(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	for _, block := range blocks {
		if block.ID != "" {
			t.Fatalf("child %s carries the key %q", block.Kind, block.ID)
		}
		requireKeyless(t, block.Children)
	}
}
