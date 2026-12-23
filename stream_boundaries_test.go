package marksani_test

import (
	"bytes"
	"os"
	"reflect"
	"runtime"
	"slices"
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
	want := outline(blocksOf(t, []byte(source)))
	for _, sep := range []string{"\r", "\r\n"} {
		src := strings.ReplaceAll(source, "\n", sep)
		if got := outline(blocksOf(t, []byte(src))); !slices.Equal(got, want) {
			t.Errorf("%q produced %q, want %q", src, got, want)
		}
		for cut := 0; cut <= len(src); cut++ {
			checkLive(t, src, cut)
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
	var stream delivery
	feedBlocks(t, &stream, []byte("# A\r\r"))
	stream.Preview()
	if len(content(stream.sealed)) != 0 {
		t.Fatal("sealed an unresolved CR")
	}
	feedBlocks(t, &stream, []byte("# B\r"))
	stream.Preview()
	if !reflect.DeepEqual(content(stream.sealed), blocksOf(t, []byte("# A\r\r"))) {
		t.Fatalf("did not resolve the bare CR: %+v", stream.sealed)
	}
}

func TestParagraphBoundaries(t *testing.T) {
	for _, src := range []string{"x < y\n\n", "first\n \n", "first\n\t\n", "first\r\n \t\r\n", "<div>\n\n", "<https://x.test>\n\n"} {
		var d delivery
		for i := range len(src) {
			feedBlocks(t, &d, []byte(src[i:i+1]))
		}
		d.Preview()
		if len(content(d.sealed)) != 1 {
			t.Fatalf("did not commit %q: %+v", src, d.sealed)
		}
		feedBlocks(t, &d, []byte(strings.Repeat("hello\n\n", 5000)))
		d.Finish()
		if len(content(d.sealed)) != 5001 || slices.ContainsFunc(content(d.sealed)[1:], func(block marksani.Block) bool {
			return block.Kind != marksani.Paragraph || projectedText(block) != "hello"
		}) {
			t.Fatalf("suffix became literal after %q", src)
		}
	}
	for _, src := range []string{"[see][r]", "- a", "~~~go"} {
		var d delivery
		feedBlocks(t, &d, []byte(src+"\n \t\n"))
		if len(content(d.sealed)) != 0 {
			t.Fatalf("premature seal for %q", src)
		}
	}
}

func TestStabilityEmptyListItem(t *testing.T) {
	const source = "- a\r\n-\r\n- b\r\n"
	for cut := 0; cut <= len(source); cut++ {
		checkBlockSplit(t, []byte(source), cut)
		checkLive(t, source, cut)
	}
	items := projectedBlocks(t, source, marksani.UnorderedList)[0].Children
	requireBlockKinds(t, items, marksani.ListItem, marksani.ListItem, marksani.ListItem)
	if items[1].Span != (marksani.Span{Start: 5, End: 8}) || len(items[1].Children) != 0 {
		t.Fatalf("empty list item = %+v, want bytes [5,8) and no children", items[1])
	}
}

func TestStabilityCodeBreak(t *testing.T) {
	runs := inlineParagraph(t, "`a\r\nb`")
	if len(runs) != 1 || runs[0].Kind != marksani.InlineCode || runs[0].Text != "a b" || runs[0].Span != (marksani.Span{Start: 1, End: 5}) {
		t.Errorf("code runs = %+v, want a b at [1,5)", runs)
	}
}

type paddedSource struct {
	pad  int
	rest string
}

func (p paddedSource) ReadAt(dst []byte, off int64) (int, error) {
	for i := range dst {
		if at := int(off) + i; at < p.pad {
			dst[i] = 'a'
		} else {
			dst[i] = p.rest[at-p.pad]
		}
	}
	return len(dst), nil
}

func liveHeap() uint64 {
	var stats runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&stats)
	return stats.HeapAlloc
}

func TestUnterminatedLineIsNotRetained(t *testing.T) {
	const chunks = 32
	const rest = "\r\n# still\r\n# still\r\n \t\r\n# after\n\n"
	chunk := bytes.Repeat([]byte("a"), 1<<20)
	var headings []string
	stream := marksani.NewStream("long", paddedSource{chunks * len(chunk), rest}, func(p marksani.Patch) error {
		for _, block := range p.Sealed {
			if block.Kind == marksani.Heading {
				headings = append(headings, projectedText(block))
			}
		}
		return nil
	})
	before := liveHeap()
	for range chunks {
		call(t, "Feed", stream.Feed(chunk))
	}
	if after := liveHeap(); after > before+4<<20 {
		t.Errorf("one unterminated line of %d MiB keeps %d bytes", chunks, after-before)
	}
	call(t, "Feed", stream.Feed([]byte(rest)))
	call(t, "Finish", stream.Finish())
	if !slices.Equal(headings, []string{"still", "still", "after"}) {
		t.Errorf("headings after the forced split: %q", headings)
	}
	runtime.KeepAlive(chunk)
}
