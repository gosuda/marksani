package marksani_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func feedBlocks(t *testing.T, s *marksani.BlockStream, part []byte) {
	t.Helper()
	n, err := s.Write(part)
	if n != len(part) || err != nil {
		t.Fatalf("wrote %d of %d bytes: %v", n, len(part), err)
	}
}

func TestBlockStreamTransfersEachSealOnce(t *testing.T) {
	const first = "# 안녕\r\n\r\n"
	const suffix = "A &amp; **B**"
	var stream marksani.BlockStream
	feedBlocks(t, &stream, []byte(first+"A &amp; **"))
	before := checkIndependentPreviews(t, &stream)
	feedBlocks(t, &stream, []byte("B**"))
	last := stream.Finish()
	if len(last.Sealed) != 1 || len(last.Tail) != 0 || !last.Final || last.Through != len(first+suffix) {
		t.Fatalf("final delivery must seal only the paragraph: %+v", last)
	}
	if !reflect.DeepEqual(last.Sealed[0], marksani.Blocks([]byte(first + suffix))[1]) || before.Tail[0].Runs[0].Text == "changed by reader" {
		t.Fatal("one reader or a later write changed the other reader's snapshot")
	}
	requireDrained(t, &stream, last.Through)
}

func checkIndependentPreviews(t *testing.T, stream *marksani.BlockStream) marksani.Patch {
	t.Helper()
	p := stream.Preview()
	if len(p.Sealed) != 1 || p.Sealed[0].Kind != marksani.Heading || len(p.Tail) != 1 || p.Final {
		t.Fatalf("expected a fixed heading and a revisable paragraph: %+v", p)
	}
	before := stream.Preview()
	if len(before.Sealed) != 0 || !reflect.DeepEqual(before.Tail, p.Tail) {
		t.Fatalf("a second preview printed history or changed the tail: %+v", before)
	}
	p.Tail[0].Runs[0].Text = "changed by reader"
	return before
}

func requireDrained(t *testing.T, stream *marksani.BlockStream, through int) {
	t.Helper()
	for _, p := range []marksani.Patch{stream.Finish(), stream.Preview()} {
		if !p.Final || p.Through != through || len(p.Sealed)+len(p.Tail) != 0 {
			t.Fatalf("observing a finished stream re-emitted content: %+v", p)
		}
	}
	for _, part := range [][]byte{nil, []byte("too late")} {
		if n, err := stream.Write(part); n != 0 || !errors.Is(err, marksani.ErrClosed) {
			t.Fatalf("closed stream accepted %d bytes: %v", n, err)
		}
	}
}

func TestBlockStreamPreservesRawBytes(t *testing.T) {
	for _, invalid := range []string{"\xff", "\x80\x80\x80", "\xc0\xed\xa0\x80", "\xe2\x82"} {
		prefix := "안녕\r\n\r\nA" + invalid + " \ufffd **"
		const label = "표시"
		src := []byte(prefix + label + "**")
		want := bytes.Clone(src)
		blocks := marksani.Blocks(src)
		var stream marksani.BlockStream
		feedBlocks(t, &stream, src)
		clear(src)
		clear(stream.Source())
		if !bytes.Equal(stream.Source(), want) || !reflect.DeepEqual(stream.Finish().Sealed, blocks) {
			t.Fatalf("caller storage changed the document for %x", invalid)
		}
		found := false
		for _, r := range blocks[1].Runs {
			if r.Style&marksani.Strong != 0 {
				found = r.Text == label && r.Span == (marksani.Span{Start: len(prefix), End: len(prefix + label)})
			}
		}
		if !found {
			t.Fatalf("repaired UTF-8 shifted the original label range: %+v", blocks[1].Runs)
		}
	}
}

func TestBlockStreamLimitsResumeAtBlankLine(t *testing.T) {
	const edge = 32 << 10
	before := "# " + strings.Repeat("a", edge-5)
	if got := marksani.Blocks([]byte(before + "가")); len(got) != 1 || got[0].Kind != marksani.Heading {
		t.Fatal("heading ending at the byte limit was not parsed")
	}
	text := before + "𐀀\x1b[31m\r\n**still literal**\r\n\r\n"
	src := []byte(text + "# resumed")
	var stream marksani.BlockStream
	feedBlocks(t, &stream, src[:edge])
	feedBlocks(t, &stream, src[edge:])
	p := stream.Preview()
	display, pos := literalPrefix(t, p.Sealed, len(text))
	if pos != len(text) || display != before+"𐀀\ufffd[31m\n**still literal**\n\n" {
		t.Fatalf("literal source lost a scalar or retained controls: covered %d bytes, displayed %d", pos, len(display))
	}
	if len(p.Tail) != 1 || p.Tail[0].Kind != marksani.Heading || p.Tail[0].Span.Start != pos {
		t.Fatal("new heading was not recognized after fallback")
	}
}

func literalPrefix(t *testing.T, sealed []marksani.Block, limit int) (string, int) {
	t.Helper()
	var display strings.Builder
	pos := 0
	for _, block := range sealed {
		if block.Kind != marksani.Literal || block.Span.Start != pos || block.Span.End > limit {
			t.Fatalf("literal coverage changed at %d: %s %+v", pos, block.Kind, block.Span)
		}
		pos = block.Span.End
		for _, run := range block.Runs {
			display.WriteString(run.Text)
		}
	}
	return display.String(), pos
}

func TestBlocksBoundExpansion(t *testing.T) {
	for _, src := range []string{
		strings.Repeat("| h ", 128) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128),
		"[r]: /" + strings.Repeat("x", 1024) + "\n\n" + strings.Repeat("[r][] ", 256),
		strings.Repeat("> ", 256) + "text",
		strings.Repeat("\xffa", 16000),
	} {
		blocks := marksani.Blocks([]byte(src))
		if len(blocks) != 1 || blocks[0].Kind != marksani.Literal || blocks[0].Span != (marksani.Span{End: len(src)}) {
			t.Fatalf("lost literal coverage for %.30q", src)
		}
		if got := blocks[0].Runs[0].Text; !utf8.ValidString(got) || got != strings.ToValidUTF8(src, "\ufffd") {
			t.Fatalf("fallback modified readable source for %.30q", src)
		}
	}
}

func checkBlockSplit(t *testing.T, src []byte, cut int) {
	t.Helper()
	var s marksani.BlockStream
	feedBlocks(t, &s, src[:cut])
	p := s.Preview()
	if p.Final || p.Through != cut || !reflect.DeepEqual(slices.Concat(p.Sealed, p.Tail), marksani.PreviewBlocks(src[:cut])) {
		t.Fatalf("preview changed meaning at byte %d of %.100q", cut, src)
	}
	feedBlocks(t, &s, src[cut:])
	end := s.Finish()
	if !end.Final || end.Through != len(src) || len(end.Tail) != 0 || !reflect.DeepEqual(slices.Concat(p.Sealed, end.Sealed), marksani.Blocks(src)) {
		t.Fatalf("a sealed block changed at byte %d of %.100q", cut, src)
	}
}

func TestBlockStreamEveryByteSplit(t *testing.T) {
	for _, source := range []string{
		"# 먼저\n\n- [**guide**][ref]\n\n[ref]: https://example.org\n",
		"title\r\n---\r\n\r\n> quote\n> `two\n> lines`\n",
		"| A | B |\n| :- | -: |\n| text | **값** |\n",
		"hello\x80\xff **나**\n\n~~~go\n<script>\n~~~\n",
	} {
		for cut := 0; cut <= len(source); cut++ {
			checkBlockSplit(t, []byte(source), cut)
		}
	}
}

func FuzzBlockStream(f *testing.F) {
	f.Add("<div>not displayed</div>", "\n\n")
	f.Add("[ref]: https://example.org/", "\n")
	f.Add("\x00\xff**", "글**\r\n")
	f.Add("- [x] [title][]\n\n", "[title]: https://example.org/")
	f.Add("```,", "\n")
	f.Fuzz(func(t *testing.T, left, right string) {
		checkBlockSplit(t, []byte(left+right), len(left))
	})
}
