package marksani_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func projectedBlocks(t *testing.T, src string, kinds ...marksani.BlockKind) []marksani.Block {
	t.Helper()
	blocks := blocksOf(t, []byte(src))
	requireBlockKinds(t, blocks, kinds...)
	checkBlockRanges(t, blocks, marksani.Span{End: len(src)})
	return blocks
}

func requireBlockKinds(t *testing.T, blocks []marksani.Block, kinds ...marksani.BlockKind) {
	t.Helper()
	if len(blocks) != len(kinds) {
		t.Fatalf("want %v, got %+v", kinds, blocks)
	}
	for i, kind := range kinds {
		if blocks[i].Kind != kind {
			t.Fatalf("block %d: want %s, got %+v", i, kind, blocks[i])
		}
	}
}

func checkBlockRanges(t *testing.T, blocks []marksani.Block, parent marksani.Span) {
	t.Helper()
	for _, block := range blocks {
		s := block.Span
		if s.Start < parent.Start || s.End > parent.End || s.End < s.Start {
			t.Fatalf("%s span %+v outside remaining source %+v", block.Kind, s, parent)
		}
		for _, run := range block.Runs {
			if run.Span.Start < s.Start || run.Span.End > s.End || run.Span.End < run.Span.Start {
				t.Fatalf("run %+v outside %s span %+v", run, block.Kind, s)
			}
		}
		checkBlockRanges(t, block.Children, s)
		parent.Start = s.End
	}
}

func projectedText(block marksani.Block) string {
	var text strings.Builder
	for _, run := range block.Runs {
		text.WriteString(run.Text)
	}
	return text.String()
}

func TestBlocksKeepHeadingAndRuleSyntaxWithoutSeparatorLines(t *testing.T) {
	const src = "## 雪 ##\r\n\r\nname\n===\n\n***\n\n<div>hidden</div>\n\nend"
	blocks := projectedBlocks(t, src, marksani.Heading, marksani.Heading, marksani.Rule, marksani.Literal, marksani.Paragraph)
	for i, raw := range []string{"## 雪 ##\r\n", "name\n===\n", "***\n", "<div>hidden</div>\n", "end"} {
		s := blocks[i].Span
		if got := src[s.Start:s.End]; got != raw {
			t.Errorf("block %d owns %q, want %q", i, got, raw)
		}
	}
	if blocks[0].Level != 2 || projectedText(blocks[0]) != "雪" || blocks[1].Level != 1 || projectedText(blocks[1]) != "name" {
		t.Fatalf("heading level or visible text lost: %+v", blocks)
	}
}

func copiedKinds(t *testing.T, src string, blocks []marksani.Block) (string, []string) {
	t.Helper()
	var names, copies []string
	for _, block := range blocks {
		name := string(block.Kind)
		for _, run := range block.Runs {
			raw := src[run.Span.Start:run.Span.End]
			copies = append(copies, raw)
			if want := strings.ReplaceAll(raw, "\r\n", "\n"); run.Text != want {
				t.Errorf("%q shows %q for source %q", src, run.Text, raw)
			}
		}
		if len(block.Children) != 0 {
			inner, nested := copiedKinds(t, src, block.Children)
			name += "(" + inner + ")"
			copies = append(copies, nested...)
		}
		names = append(names, name)
	}
	return strings.Join(names, " "), copies
}

func TestRawHTMLStaysReadableAndCopiesWhole(t *testing.T) {
	for _, test := range []struct {
		src     string
		outline string
		copies  []string
	}{
		{"<div align=\"center\">**bold** text</div>\n\n", "literal", []string{"<div align=\"center\">**bold** text</div>\n"}},
		{"<div>\r\n**bold** &amp;\r\n</div>\r\n\r\nafter", "literal paragraph", []string{"<div>\r\n**bold** &amp;\r\n</div>\r\n", "after"}},
		{"  <!-- c\n\n  d -->\n", "literal", []string{"  <!-- c\n\n  d -->\n"}},
		{"> <div>\n> text\n\n", "quote(literal)", []string{"<div>\n", "text\n"}},
		{"- <pre>\n  x\n", "unordered_list(list_item(literal))", []string{"<pre>\n", "x\n"}},
		{"a <b>c</b> <br/>", "paragraph", []string{"a ", "<b>", "c", "</b>", " ", "<br/>"}},
		{"> a <!-- x\n> y --> z", "quote(paragraph)", []string{"a ", "<!-- x\n", "y -->", " z"}},
	} {
		got, copies := copiedKinds(t, test.src, blocksOf(t, []byte(test.src)))
		if got != test.outline || !slices.Equal(copies, test.copies) {
			t.Errorf("%q = %s copying %q, want %s copying %q", test.src, got, copies, test.outline, test.copies)
		}
		for cut := range len(test.src) {
			checkBlockSplit(t, []byte(test.src), cut)
		}
	}
}

func TestBlocksKeepQuotedTasksWithTheirOwnListItems(t *testing.T) {
	const src = "> 0. [x] outer\r\n>    - [ ] inner\r\n>    - plain\r\n> 1. next\r\n"
	quote := projectedBlocks(t, src, marksani.Quote)[0]
	requireBlockKinds(t, quote.Children, marksani.OrderedList)
	list := quote.Children[0]
	if list.StartNumber != 0 || !list.Tight || list.Span.Start != 2 {
		t.Fatalf("quoted zero-based list: %+v", list)
	}
	requireBlockKinds(t, list.Children, marksani.ListItem, marksani.ListItem)
	first := list.Children[0]
	requireBlockKinds(t, first.Children, marksani.Paragraph, marksani.UnorderedList)
	items := first.Children[1].Children
	requireBlockKinds(t, items, marksani.ListItem, marksani.ListItem)
	requireBlockKinds(t, items[0].Children, marksani.Paragraph)
	states := [4]marksani.Task{first.Task, items[0].Task, items[1].Task, list.Children[1].Task}
	if states != [4]marksani.Task{marksani.TaskDone, marksani.TaskOpen, "", ""} {
		t.Fatalf("task state by item: %q", states)
	}
	if projectedText(first.Children[0]) != "outer" || projectedText(items[0].Children[0]) != "inner" {
		t.Fatalf("task labels: %+v", first.Children)
	}
}

func TestBlocksPreserveLooseStartsAndEmptyItems(t *testing.T) {
	blocks := projectedBlocks(t, "7. one\n\n8. two\n\n+\n+ item\n+", marksani.OrderedList, marksani.UnorderedList)
	if blocks[0].StartNumber != 7 || blocks[0].Tight {
		t.Fatalf("loose list: %+v", blocks[0])
	}
	items := blocks[1].Children
	requireBlockKinds(t, items, marksani.ListItem, marksani.ListItem, marksani.ListItem)
	if len(items[0].Children) != 0 || len(items[2].Children) != 0 || items[2].Span.End-items[2].Span.Start != 1 {
		t.Fatalf("empty item content or marker lost: %+v", items)
	}
}

func TestBlocksAlignEveryCellIncludingOmittedColumns(t *testing.T) {
	const src = "first\n\n| L | C | R | D |\r\n| :-- | :-: | --: | --- |\r\n| 雪\xff\xfe | | z |\r\n| y |"
	table := projectedBlocks(t, src, marksani.Paragraph, marksani.Table)[1]
	requireBlockKinds(t, table.Children, marksani.TableHeader, marksani.TableRow, marksani.TableRow)
	want := [][]string{{"L", "C", "R", "D"}, {"雪�", "", "z", ""}, {"y", "", "", ""}}
	for i, row := range table.Children {
		requireBlockKinds(t, row.Children, marksani.TableCell, marksani.TableCell, marksani.TableCell, marksani.TableCell)
		for j, align := range []marksani.Alignment{marksani.AlignLeft, marksani.AlignCenter, marksani.AlignRight, ""} {
			cell := row.Children[j]
			if cell.Align != align || projectedText(cell) != want[i][j] {
				t.Fatalf("cell %d,%d: want %q aligned %q, got %+v", i, j, want[i][j], align, cell)
			}
		}
	}
	s := table.Children[1].Children[0].Span
	if src[s.Start:s.End] != "雪\xff\xfe" || table.Children[2].Children[3].Span != (marksani.Span{Start: len(src), End: len(src)}) {
		t.Fatalf("misplaced authored or padded cells: %+v", table.Children)
	}
}

func TestBlocksCodeKeepsOnlyAuthoredBreaks(t *testing.T) {
	for _, test := range []struct {
		src, language, body string
		fence               marksani.Fence
	}{
		{"```\n", "", "", marksani.OpenFence},
		{"```\n```", "", "", marksani.ClosedFence},
		{"~~~go title\r\nx\r\n\r\n~~~\r\n", "go", "x\n\n", marksani.ClosedFence},
		{"````go\nx\n```", "go", "x\n```", marksani.OpenFence},
		{"````\n~~~\n```` tail\n`````  \t", "", "~~~\n```` tail\n", marksani.ClosedFence},
		{"~~~sh\nx\n\n", "sh", "x\n\n", marksani.OpenFence},
		{"~~~\n\x1b[0m\tend\u202e", "", "�[0m\tend�", marksani.OpenFence},
		{"    indented\n    no LF", "", "indented\nno LF", ""},
	} {
		code := projectedBlocks(t, test.src, marksani.CodeBlock)[0]
		if code.Fence != test.fence || code.Language != test.language || projectedText(code) != test.body {
			t.Errorf("%q: want %q %q body %q, got %+v", test.src, test.fence, test.language, test.body, code)
		}
		if code.Span != (marksani.Span{End: len(test.src)}) {
			t.Errorf("code syntax outside span: %q, %+v", test.src, code.Span)
		}
	}
}

func TestBlocksCodeSkipsPrefixesAndRejectsOuterClosers(t *testing.T) {
	const src = "lead\n\n> - ~~~~go title\r\n>   π\xff\xfe\r\n>   ~~~\r\n>   ~~~~~\r\n> - tail\r\n"
	quote := projectedBlocks(t, src, marksani.Paragraph, marksani.Quote)[1]
	requireBlockKinds(t, quote.Children, marksani.UnorderedList)
	items := quote.Children[0].Children
	requireBlockKinds(t, items, marksani.ListItem, marksani.ListItem)
	requireBlockKinds(t, items[0].Children, marksani.CodeBlock)
	code := items[0].Children[0]
	if code.Fence != marksani.ClosedFence || projectedText(code) != "π�\n~~~\n" || len(code.Runs) != 2 {
		t.Fatalf("quoted code: %+v", code)
	}
	for i, raw := range []string{"π\xff\xfe\r\n", "~~~\r\n"} {
		run := code.Runs[i]
		if run.Kind != marksani.Text || src[run.Span.Start:run.Span.End] != raw {
			t.Errorf("body segment %d includes syntax or lost bytes: %+v", i, run)
		}
	}
	blocks := projectedBlocks(t, "> ```go\n> x\n```\n", marksani.Quote, marksani.CodeBlock)
	requireBlockKinds(t, blocks[0].Children, marksani.CodeBlock)
	if inner := blocks[0].Children[0]; inner.Fence != marksani.OpenFence || inner.Span.End != len("> ```go\n> x\n") {
		t.Fatalf("outer opener closed quoted code: %+v", inner)
	}
}
