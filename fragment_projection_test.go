package marksani_test

import (
	"html"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func checkFragmentDelivery(t *testing.T, src string) {
	t.Helper()
	for cut := 0; cut <= len(src); cut++ {
		checkBlockSplit(t, []byte(src), cut)
		checkStream(t, src, cut)
	}
}

func TestStabilityImageAlt(t *testing.T) {
	for _, tc := range []struct{ label, want string }{
		{"use `foo` today", "use foo today"},
		{"<https://x.test>", "https://x.test"},
		{"x  \ny", "x\ny"},
		{"x\r\ny", "x\ny"},
		{"**\"A\" *&amp; B*** `&amp; <x>`", "\"A\" & B &amp; <x>"},
		{"![**go**](https://img.test)", "go"},
	} {
		src := "![" + tc.label + "](https://x.test)"
		checkFragmentDelivery(t, src)
		runs := inlineParagraph(t, src)
		if len(runs) != 1 || runs[0].Kind != marksani.Image || runs[0].Text != tc.want {
			t.Errorf("image runs for %q = %+v, want %q", src, runs, tc.want)
		}
		_, after, found := strings.Cut(marksani.Render([]byte(src)), ` alt="`)
		raw, _, closed := strings.Cut(after, `"`)
		if !found || !closed || html.UnescapeString(raw) != tc.want || strings.ContainsAny(raw, "<>") {
			t.Errorf("image alt for %q = %q, want escaped %q", src, raw, tc.want)
		}
	}
}

func TestStabilityFinalEscapedPipe(t *testing.T) {
	for _, tc := range []struct{ raw, want string }{
		{`d\|`, "d|"},
		{`d\||`, "d|"},
		{`d|`, "d"},
		{`d\\|`, `d\`},
		{"d\\| \t", "d|"},
	} {
		src := "a|b\n---|---\nc|" + tc.raw + "\n"
		checkFragmentDelivery(t, src)
		checkLastCell(t, src, 1, tc.want)
	}
	src := "a|d\\|\n---|---\nc|d\n"
	checkFragmentDelivery(t, src)
	checkLastCell(t, src, 0, "d|")
}

func checkLastCell(t *testing.T, src string, row int, want string) {
	t.Helper()
	table := projectedBlocks(t, src, marksani.Table)[0]
	requireBlockKinds(t, table.Children, marksani.TableHeader, marksani.TableRow)
	cells := table.Children[row].Children
	requireBlockKinds(t, cells, marksani.TableCell, marksani.TableCell)
	cell := cells[1]
	if got := projectedText(cell); got != want {
		t.Errorf("last cell for %q = %q, want %q", src, got, want)
	}
	if want == "d|" && src[cell.Span.Start:cell.Span.End] != `d\|` {
		t.Errorf("escaped pipe for %q has wrong selection %+v", src, cell.Span)
	}
	tag := []string{"th", "td"}[row]
	if got := marksani.Render([]byte(src)); !strings.Contains(got, "<"+tag+">"+want+"</"+tag+">") {
		t.Errorf("last cell for %q missing from %q", src, got)
	}
}

func TestStabilityNonTableBudget(t *testing.T) {
	for _, tc := range []struct {
		header        string
		columns, rows int
		kind          marksani.BlockKind
		html          string
	}{
		{"**caption**", 127, 128, marksani.Literal, "<pre>"},
		{"**caption**", 128, 128, marksani.Literal, "<pre>"},
		{"**caption**", 129, 128, marksani.Paragraph, "<strong>caption</strong>"},
		{`**caption**\|a`, 128, 128, marksani.Literal, "<pre>"},
		{"**caption**", 128, 127, marksani.Table, "<table>"},
	} {
		src := "|" + tc.header + strings.Repeat("|a", tc.columns-1) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", tc.rows)
		blocks := projectedBlocks(t, src, tc.kind)
		if tc.kind == marksani.Paragraph && !slices.ContainsFunc(blocks[0].Runs, func(run marksani.Run) bool {
			return run.Style&marksani.Strong != 0 && run.Text == "caption"
		}) {
			t.Error("non-table lost the strong caption")
		}
		if !strings.Contains(marksani.Render([]byte(src)), tc.html) {
			t.Errorf("%d columns and %d body lines should produce %q", tc.columns, tc.rows, tc.html)
		}
	}
}

func TestStabilityNestedTabSelection(t *testing.T) {
	for _, prefix := range []string{"> -\t", "- -\t", "> - -\t", "> -\t-\t"} {
		for _, end := range []string{"\n", "\r\n"} {
			checkNestedSelection(t, prefix, "\tx"+end)
		}
	}
}

func checkNestedSelection(t *testing.T, prefix, content string) {
	t.Helper()
	src := prefix + content
	checkFragmentDelivery(t, src)
	var stream marksani.BlockStream
	feedBlocks(t, &stream, []byte(src))
	for _, doc := range [][]marksani.Block{marksani.Blocks([]byte(src)), stream.Preview().Tail, stream.Finish().Sealed} {
		checkBlockRanges(t, doc, marksani.Span{End: len(src)})
		for len(doc) == 1 && len(doc[0].Children) > 0 {
			doc = doc[0].Children
		}
		requireBlockKinds(t, doc, marksani.CodeBlock)
		if span := doc[0].Span; span.Start != len(prefix) || span.End != len(src) {
			t.Errorf("code for %q selected %q, want %q", src, src[span.Start:span.End], content)
		}
	}
}

func TestStabilityFenceLanguageAtEOF(t *testing.T) {
	for _, marker := range []string{"~~~", "```"} {
		for _, language := range []string{"c", "r", "go", ""} {
			checkFenceLanguage(t, marker, language)
		}
	}
}

func checkFenceLanguage(t *testing.T, marker, language string) {
	t.Helper()
	want := "<pre><code>"
	if language != "" {
		want = `<pre><code class="language-` + language + `">`
	}
	for _, suffix := range []string{"", "\n", "\r\n", "\n" + marker + "\n"} {
		src := marker + language + suffix
		checkFragmentDelivery(t, src)
		code := projectedBlocks(t, src, marksani.CodeBlock)[0]
		state := marksani.OpenFence
		if strings.Contains(suffix, marker) {
			state = marksani.ClosedFence
		}
		if code.Fence != state || code.Language != language {
			t.Errorf("fence for %q = %+v", src, code)
		}
		if got := marksani.Render([]byte(src)); !strings.HasPrefix(got, want) {
			t.Errorf("language for %q in %q, want %q", src, got, want)
		}
	}
}
