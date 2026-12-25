package marksani_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func write(t *testing.T, stream *marksani.Stream, p []byte) {
	t.Helper()
	if n, err := stream.Write(p); err != nil || n != len(p) {
		t.Fatalf("Write accepted %d of %d bytes: %v", n, len(p), err)
	}
}

func checkPrefix(t *testing.T, stream *marksani.Stream, src, committed string) string {
	t.Helper()
	view := stream.Snapshot()
	if view.Final || !strings.HasPrefix(view.Committed, committed) {
		t.Fatalf("stream closed or rewrote committed HTML at byte %d", len(src))
	}
	if string(stream.Source()) != src {
		t.Fatalf("source changed at byte %d", len(src))
	}
	var whole marksani.Stream
	write(t, &whole, []byte(src))
	if view != whole.Snapshot() || view != stream.Snapshot() {
		t.Fatalf("snapshot depends on chunking or observation at byte %d", len(src))
	}
	if view.Committed+view.Tail != marksani.Preview([]byte(src)) {
		t.Fatalf("preview disagrees with Preview at byte %d", len(src))
	}
	return view.Committed
}

func checkStream(t *testing.T, src string, cuts ...int) {
	t.Helper()
	var stream marksani.Stream
	var committed string
	start := 0
	for _, end := range append(cuts, len(src)) {
		write(t, &stream, []byte(src[start:end]))
		committed = checkPrefix(t, &stream, src[:end], committed)
		start = end
	}
	want := marksani.Snapshot{Committed: marksani.Render([]byte(src)), Final: true}
	if !strings.HasPrefix(want.Committed, committed) || stream.Finish() != want {
		t.Fatalf("Finish rewrote committed HTML or disagreed with Render at cuts %v", cuts)
	}
	if stream.Finish() != want || stream.Snapshot() != want || string(stream.Source()) != src {
		t.Fatalf("final view or source changed at cuts %v", cuts)
	}
}

func TestMarkdownAtEveryByteBoundary(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, src, want string }{
		{"paragraphs", "# Notes\r\n\r\n**雪** & tea", "<h1>Notes</h1><p><strong>雪</strong> &amp; tea</p>"},
		{"setext", "Title\n---\n", "<h2>Title</h2>"},
		{"late reference", "[see][ref]\n\n[ref]: /page\n", `<p><a href="/page">see</a></p>`},
		{"early definition", "[ref]: /page\n\n[see][ref]\n", `<p><a href="/page">see</a></p>`},
		{"loose list", "- one\n\n- two\n", "<ul><li><p>one</p></li><li><p>two</p></li></ul>"},
		{"ordered list", "1. one\n\n2. two\n", "<ol><li><p>one</p></li><li><p>two</p></li></ol>"},
		{"fence", "~~~\n**one**\n\n# two\n~~~\n", "<pre><code>**one**\n\n# two\n</code></pre>"},
		{"unclosed fence", "```\n<a>\n", "<pre><code>&lt;a&gt;\n</code></pre>"},
		{"unfinished inline", "**open [link](", "<p>**open [link](</p>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			got := strings.TrimSpace(marksani.Render([]byte(test.src)))
			if strings.ReplaceAll(got, ">\n<", "><") != test.want {
				t.Fatalf("Render(%q) = %q, want %q", test.src, got, test.want)
			}
			cuts := make([]int, len(test.src))
			for i := range cuts {
				cuts[i] = i
				checkStream(t, test.src, i)
			}
			checkStream(t, test.src, cuts...)
		})
	}
}

func TestStreamCommitsParagraphsButKeepsRevisableBlocks(t *testing.T) {
	for _, pending := range []string{"- one\n\n", "1. one\n\n", "[see][ref]\n\n", "```\ncode\n\n", "~~~\ncode\n\n"} {
		var stream marksani.Stream
		write(t, &stream, []byte("first\n"))
		write(t, &stream, []byte("\n"))
		if view := stream.Snapshot(); strings.TrimSpace(view.Committed) != "<p>first</p>" || view.Tail != "" {
			t.Fatalf("completed paragraph not committed: %+v", view)
		}
		write(t, &stream, []byte("second\r\n\r"))
		write(t, &stream, []byte("\n"+pending))
		view := stream.Snapshot()
		if view.Committed != marksani.Render([]byte("first\n\nsecond\r\n\r\n")) || view.Tail == "" {
			t.Fatalf("wrong stable prefix before %q: %+v", pending, view)
		}
	}
}

func TestStreamOwnsBytesAndRetainsSnapshots(t *testing.T) {
	const (
		prefix = "first\n\n**open\x00\xff"
		suffix = "**\n\nlast"
	)
	var stream marksani.Stream
	input := []byte(prefix)
	write(t, &stream, input)
	clear(input)
	output := stream.Source()
	if string(output) != prefix {
		t.Fatalf("Write retained caller storage or changed bytes: %q", output)
	}
	clear(output)
	before := stream.Snapshot()
	want := marksani.Snapshot{Committed: strings.Clone(before.Committed), Tail: strings.Clone(before.Tail)}
	write(t, &stream, []byte(suffix))
	final := stream.Finish()
	if string(stream.Source()) != prefix+suffix || final.Committed != marksani.Render([]byte(prefix+suffix)) {
		t.Fatal("mutating a Source copy changed the stream")
	}
	if before != want {
		t.Fatalf("later writes changed an earlier snapshot: %+v, was %+v", before, want)
	}
}

func TestFinishRejectsWritesWithoutChangingState(t *testing.T) {
	var empty, pending marksani.Stream
	write(t, &pending, []byte("done\n\nunfinished *"))
	for _, stream := range []*marksani.Stream{&empty, &pending} {
		src := string(stream.Source())
		final := marksani.Snapshot{Committed: marksani.Render([]byte(src)), Final: true}
		if got := stream.Finish(); got != final {
			t.Fatalf("Finish(%q) = %+v, want %+v", src, got, final)
		}
		for _, p := range [][]byte{nil, []byte("more")} {
			if n, err := stream.Write(p); n != 0 || !errors.Is(err, marksani.ErrClosed) {
				t.Fatalf("Write(%q) after Finish = (%d, %v), want (0, ErrClosed)", p, n, err)
			}
		}
		if stream.Snapshot() != final || string(stream.Source()) != src {
			t.Fatal("rejected write changed final view or source")
		}
	}
}

func TestOversizedRegionStaysLiteralUntilBlankLine(t *testing.T) {
	const (
		limit = 32 << 10
		start = "# <tag> & "
	)
	atLimit := start + strings.Repeat("x", limit-len(start))
	if got := marksani.Render([]byte("first\n\n" + atLimit)); !strings.Contains(got, "<h1>") {
		t.Fatal("a region of exactly 32 KiB was treated as oversized after an earlier paragraph")
	}
	over := atLimit + "Z"
	got := marksani.Render([]byte(over))
	if !strings.Contains(got, "# &lt;tag&gt; &amp;") || strings.Contains(got, "<h1>") || strings.Count(got, "Z") != 1 {
		t.Fatal("a region one byte over the limit was not escaped as literal text")
	}
	const resume = "\n# resumed\n"
	src := over + "\n**still literal** <end> &\r\n\r" + resume
	checkStream(t, src, limit-1, limit, limit+1, len(src)-len(resume))
	got = marksani.Render([]byte(src))
	if !strings.Contains(got, "**still literal** &lt;end&gt; &amp;") || !strings.Contains(got, "<h1>resumed</h1>") {
		t.Fatal("literal fallback did not end at the next empty line")
	}
}

func TestScalarAcrossLiteralWindows(t *testing.T) {
	const edge = 32 << 10
	src := strings.Repeat("a", edge-3) + "𐀀" + strings.Repeat("b", edge-5) + "\r\n\r\n# Done\n\n"
	checkStream(t, src, edge-1, edge, 2*edge-3, 2*edge-1)
	got := marksani.Render([]byte(src))
	if strings.Count(got, "𐀀") != 1 || strings.Contains(got, "\ufffd") || !strings.Contains(got, "<h1>Done</h1>") {
		t.Error("split scalar or missing heading after literal text")
	}
}

func TestInvalidByteAfterCompleteScalar(t *testing.T) {
	const edge = 32 << 10
	src := strings.Repeat("a", edge-4) + "\U00010000\x80"
	checkStream(t, src, edge)
	got := marksani.Render([]byte(src))
	_, rest, found := strings.Cut(got, "\U00010000")
	if !found || !strings.Contains(rest, "\ufffd") || strings.Count(got, "\ufffd") != 1 {
		t.Fatal("expected the complete scalar followed by one replacement character")
	}
}

func FuzzStream(f *testing.F) {
	f.Add("", "", "")
	f.Add("\xff\x00\xe9", "\x9b", "\xaa\r\n\r\nnext")
	f.Add("first\r", "\n\r", "\nsecond\n---")
	f.Add("[see][ref]\n\n", "[ref]: /", "page\n")
	f.Add("- one\n", "\n- two\n\n", "  indented")
	f.Add("``", "`go\n\n**literal**\n`", "``\n\n[broken](")
	f.Fuzz(func(t *testing.T, first, middle, last string) {
		checkStream(t, first+middle+last, len(first), len(first)+len(middle))
	})
}
