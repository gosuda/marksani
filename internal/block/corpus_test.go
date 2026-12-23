package block_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/corpus"
	"github.com/gosuda/marksani/internal/proptest"
)

type reference struct {
	id, src string
	align   []string
}

func corpusByID(t *testing.T) map[string]corpus.Case {
	t.Helper()
	cases, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	byID := make(map[string]corpus.Case, len(cases))
	for _, c := range cases {
		byID[c.ID] = c
	}
	return byID
}

func chunked(t *testing.T, k config, markdown string) {
	t.Helper()
	err := proptest.Convergence(k.render(t), proptest.Case{Source: []byte(markdown), A: []byte{1}})
	if err != nil {
		t.Fatal(err)
	}
}

func expectedFence(t *testing.T, id string, c corpus.Case) (corpus.Node, config) {
	t.Helper()
	node := c.Expected.Children[0]
	var k config
	if node.Kind == "quote" {
		node = node.Children[0]
		k = config{prefixes: []string{"> "}}
	}
	if node.Kind != "code_block" || node.Text == nil {
		t.Fatalf("%s: expected kind %s", id, node.Kind)
	}
	return node, k
}

func TestCorpusFences(t *testing.T) {
	byID := corpusByID(t)
	for _, id := range []string{"fences-1", "fences-2", "fences-3", "fences-4", "fences-5", "fences-6", "fences-7"} {
		c := byID[id]
		node, k := expectedFence(t, id, c)
		info := ""
		if node.Info != nil {
			info = *node.Info
		}
		o := k.whole(t, c.Markdown)
		lang, _, _ := strings.Cut(o.found[0].fence.Info, " ")
		lang, _, _ = strings.Cut(lang, "\t")
		unclosed := id == "fences-1" || id == "fences-6"
		if lang != info || o.found[0].body != *node.Text || o.found[0].closed != !unclosed {
			t.Fatalf("%s: language %q, body %q, closed %t; the reference says %q %q", id, lang, o.found[0].body, o.found[0].closed, info, *node.Text)
		}
		chunked(t, k, c.Markdown)
	}
}

func plain(node corpus.Node) (string, bool) {
	if len(node.Children) != 1 || node.Children[0].Kind != "text" || node.Children[0].Text == nil {
		return "", false
	}
	return *node.Children[0].Text, true
}

func checkCells(t *testing.T, ref reference, got []block.Span, want []corpus.Node) {
	t.Helper()
	if len(got) < len(want) {
		t.Fatalf("%s: %d cells, the reference has %d", ref.id, len(got), len(want))
	}
	for i, node := range want {
		text := strings.ReplaceAll(ref.src[got[i].Start:got[i].End], `\|`, "|")
		if expected, ok := plain(node); ok && expected != text {
			t.Fatalf("%s cell %d: %q, the reference says %q", ref.id, i, text, expected)
		}
		expectedAlign := "none"
		if node.Align != nil {
			expectedAlign = *node.Align
		}
		if ref.align != nil && ref.align[i] != expectedAlign {
			t.Fatalf("%s cell %d: align %s, the reference says %s", ref.id, i, ref.align[i], expectedAlign)
		}
	}
}

func checkTable(t *testing.T, id, src string, o outcome, root corpus.Node) {
	t.Helper()
	found := tables(o)
	if len(found) != 1 || !found[0].Exact || len(root.Children) == 0 {
		t.Fatalf("%s: %d tables, want one exact table", id, len(found))
	}
	table := found[0]
	checkCells(t, reference{id + " header", src, table.Align}, table.Rows[0].Cells, root.Children[0].Children[0].Children)
	var body []corpus.Node
	if len(root.Children) > 1 {
		body = root.Children[1].Children
	}
	if len(table.Rows) != len(body)+1 {
		t.Fatalf("%s: %d rows, the reference has %d", id, len(table.Rows)-1, len(body))
	}
	for i, row := range body {
		name := fmt.Sprintf("%s row %d", id, i)
		got := table.Rows[i+1]
		checkCells(t, reference{name, src, nil}, got.Cells, row.Children)
		if got.Excess != (len(got.Cells) > len(table.Align)) {
			t.Fatalf("%s: %d cells with excess %t", name, len(got.Cells), got.Excess)
		}
	}
}

func TestCorpusTables(t *testing.T) {
	byID := corpusByID(t)
	ids := []string{"gfm-198", "gfm-199", "gfm-200", "gfm-201", "gfm-202", "gfm-203", "gfm-204", "gfm-205", "tables-2", "tables-3", "tables-4"}
	for _, id := range ids {
		c := byID[id]
		o := (config{}).whole(t, c.Markdown)
		root := c.Expected.Children[0]
		if root.Kind == "table" {
			checkTable(t, id, c.Markdown, o, root)
		} else if len(tables(o)) != 0 {
			t.Fatalf("%s: %d tables inside a paragraph", id, len(tables(o)))
		}
		chunked(t, config{}, c.Markdown)
	}
	if c := byID["tables-1"]; len(tables((config{}).whole(t, c.Markdown))) != 0 {
		t.Fatal("tables-1: one data row inferred a table")
	}
}
