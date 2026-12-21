package marksani_test

import (
	"os"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

func TestNormalizedLineEndings(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		switch row.ID {
		case "commonmark-278", "commonmark-280", "commonmark-281", "commonmark-283", "commonmark-284", "commonmark-315",
			"commonmark-121", "commonmark-335", "commonmark-336", "commonmark-337", "commonmark-640", "commonmark-641":
			t.Run(row.ID, func(t *testing.T) { checkEndings(t, row.Markdown) })
		}
	}
	checkEndings(t, "# A\n\n# B\n")
	checkEndings(t, "~~~go\nx\n~~~\n")
	checkEndings(t, "![a `b\n \t c`](https://x.test)")
}

func checkEndings(t *testing.T, source string) {
	t.Helper()
	want := marksani.Render([]byte(source))
	for _, sep := range []string{"\r", "\r\n"} {
		src := strings.ReplaceAll(source, "\n", sep)
		if got := marksani.Render([]byte(src)); got != want {
			t.Errorf("%q produced %q, want %q", src, got, want)
		}
		for cut := 0; cut <= len(src); cut++ {
			checkStream(t, src, cut)
			checkBlockSplit(t, []byte(src), cut)
		}
	}
}

func TestOriginalSelectionAfterRepair(t *testing.T) {
	const src = "\xff\xff\r\n`a\r\nb`"
	runs := inlineParagraph(t, src)
	if len(runs) != 3 || runs[2].Span != (marksani.Span{Start: 5, End: 9}) || runs[2].Text != "a b" {
		t.Fatalf("original code bytes shifted: %+v", runs)
	}
	var stream marksani.Stream
	write(t, &stream, []byte("# A\r\r"))
	if stream.Snapshot().Committed != "" {
		t.Fatal("committed an unresolved CR")
	}
	write(t, &stream, []byte("# B\r"))
	if stream.Snapshot().Committed != "<h1>A</h1>\n" {
		t.Fatal("did not resolve the bare CR")
	}
}

func TestParagraphBoundaries(t *testing.T) {
	for _, src := range []string{"x < y\n\n", "first\n \n", "first\n\t\n", "first\r\n \t\r\n"} {
		var s marksani.Stream
		var b marksani.BlockStream
		for i := range len(src) {
			write(t, &s, []byte(src[i:i+1]))
			feedBlocks(t, &b, []byte(src[i:i+1]))
		}
		if s.Snapshot().Committed != marksani.Render([]byte(src)) || len(b.Preview().Sealed) != 1 {
			t.Fatalf("did not commit %q", src)
		}
		write(t, &s, []byte(strings.Repeat("hello\n\n", 5000)))
		if strings.Count(s.Finish().Committed, "<p>hello</p>") != 5000 {
			t.Fatal("suffix became literal")
		}
	}
	for _, src := range []string{"<div>", "<https://x.test>", "[see][r]", "- a", "~~~go"} {
		var s marksani.Stream
		write(t, &s, []byte(src+"\n \t\n"))
		if s.Snapshot().Committed != "" {
			t.Fatalf("premature seal for %q", src)
		}
	}
}

func TestLiteralDisplayAtCut(t *testing.T) {
	const limit = 32 << 10
	for _, n := range []int{limit - 1, limit, limit + 1} {
		for _, suffix := range []string{"\n", "\r\n", "\x00"} {
			prefix := strings.Repeat("a", n)
			source := prefix + suffix + "B<&\n \t\n# after"
			html := marksani.Render([]byte(source))
			// Simulate the one leading LF removed by an HTML pre element.
			text := strings.ReplaceAll(html, "<pre>\n", "<pre>")
			text = strings.NewReplacer("<pre>", "", "<span></span>", "", "</pre>\n", "").Replace(text)
			sep := "\n"
			if suffix == "\x00" {
				sep = "\ufffd"
			}
			if text != prefix+sep+"B&lt;&amp;\n \t\n<h1>after</h1>\n" {
				t.Errorf("lost literal bytes for %q at %d", suffix, n)
			}
			checkStream(t, source, n, n+1)
			checkBlockSplit(t, []byte(source), n+1)
		}
	}
}

func TestInvalidRunAcrossWindows(t *testing.T) {
	const limit = 32 << 10
	for _, src := range []string{strings.Repeat("\xff", limit*2+1), strings.Repeat("x", limit-1) + "\xff\xffB\ufffd"} {
		want := strings.ToValidUTF8(src, "\ufffd")
		text, end := literalPrefix(t, marksani.Blocks([]byte(src)), len(src))
		if end != len(src) || text != want {
			t.Fatal("literal pieces changed byte coverage or display")
		}
		if strings.Count(marksani.Render([]byte(src)), "\ufffd") != strings.Count(want, "\ufffd") {
			t.Fatal("HTML replacement count changed")
		}
		checkBlockSplit(t, []byte(src), limit)
		checkStream(t, src, limit-1, limit, limit+1)
	}
}

func TestStabilityEmptyListItem(t *testing.T) {
	const source = "- a\r\n-\r\n- b\r\n"
	for cut := 0; cut <= len(source); cut++ {
		checkBlockSplit(t, []byte(source), cut)
		checkStream(t, source, cut)
	}
	const want = "<ul>\n<li>a</li>\n<li></li>\n<li>b</li>\n</ul>\n"
	if got := marksani.Render([]byte(source)); got != want {
		t.Errorf("list HTML = %q, want %q", got, want)
	}
	items := projectedBlocks(t, source, marksani.UnorderedList)[0].Children
	requireBlockKinds(t, items, marksani.ListItem, marksani.ListItem, marksani.ListItem)
	if items[1].Span != (marksani.Span{Start: 5, End: 8}) || len(items[1].Children) != 0 {
		t.Fatalf("empty list item = %+v, want bytes [5,8) and no children", items[1])
	}
}

func TestStabilityCodeBreak(t *testing.T) {
	const source = "`a\r\nb`"
	if got := marksani.Render([]byte(source)); got != "<p><code>a b</code></p>\n" {
		t.Errorf("unexpected HTML code span %q", got)
	}
	runs := inlineParagraph(t, source)
	if len(runs) != 1 || runs[0].Kind != marksani.InlineCode || runs[0].Text != "a b" || runs[0].Span != (marksani.Span{Start: 1, End: 5}) {
		t.Errorf("code runs = %+v, want a b at [1,5)", runs)
	}
}
