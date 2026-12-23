package marksani_test

import (
	"errors"
	"io"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/gosuda/marksani"
)

const generation = "test"

type retained []byte

func (b retained) ReadAt(p []byte, off int64) (int, error) {
	if off >= int64(len(b)) {
		return 0, io.EOF
	}
	n := copy(p, b[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type delivery struct {
	retained
	t        *testing.T
	stream   marksani.Stream
	sealed   []marksani.Block
	tail     []marksani.Block
	reported int
	through  int
	revision uint64
	final    bool
	patches  int
	keys     map[string]bool
}

func (d *delivery) accept(p marksani.Patch) error {
	d.t.Helper()
	d.patches++
	d.checkPatch(p)
	d.checkKeys(p.Sealed, p.Tail)
	d.sealed = append(d.sealed, p.Sealed...)
	d.tail = p.Tail
	d.through, d.revision, d.final = p.Through, p.Revision, p.Final
	return nil
}

func (d *delivery) checkPatch(p marksani.Patch) {
	d.t.Helper()
	if d.final || p.Generation != generation || p.Base != d.revision || p.Revision != d.revision+1 || p.Through < d.through || p.Final && len(p.Tail) != 0 {
		d.t.Fatalf("invalid patch %+v", p)
	}
	sealedEnd := blockEnd(d.sealed)
	checkBlockRanges(d.t, p.Sealed, marksani.Span{Start: sealedEnd, End: p.Through})
	checkBlockRanges(d.t, p.Tail, marksani.Span{Start: max(sealedEnd, blockEnd(p.Sealed)), End: p.Through})
	requireTiled(d.t, slices.Concat(p.Sealed, p.Tail), marksani.Span{Start: sealedEnd, End: p.Through})
}

func requireTiled(t *testing.T, blocks []marksani.Block, whole marksani.Span) {
	t.Helper()
	at := whole.Start
	for _, block := range blocks {
		if block.Span.Start != at || block.Span.End <= at {
			t.Fatalf("top-level blocks leave a hole or overlap at byte %d: %s %+v", at, block.Kind, block.Span)
		}
		at = block.Span.End
	}
	if at != whole.End {
		t.Fatalf("top-level blocks cover %d of %+v", at, whole)
	}
}

func (d *delivery) checkKeys(sealed, tail []marksani.Block) {
	d.t.Helper()
	if d.keys == nil {
		d.keys = make(map[string]bool)
	}
	for _, block := range sealed {
		d.checkKey(block)
		d.keys[block.ID] = true
	}
	live := make(map[string]bool)
	for _, block := range tail {
		d.checkKey(block)
		if live[block.ID] {
			d.t.Fatalf("key %q repeats inside one tail", block.ID)
		}
		live[block.ID] = true
	}
}

func (d *delivery) checkKey(block marksani.Block) {
	d.t.Helper()
	if block.ID != generation+"#"+strconv.Itoa(block.Span.Start) || d.keys[block.ID] {
		d.t.Fatalf("block at byte %d has the repeated or malformed key %q", block.Span.Start, block.ID)
	}
	requireBareChildren(d.t, block.Children)
}

func blockEnd(blocks []marksani.Block) int {
	if len(blocks) == 0 {
		return 0
	}
	return blocks[len(blocks)-1].Span.End
}

func (d *delivery) feed(part []byte) {
	d.t.Helper()
	d.retained = append(d.retained, part...)
	if d.stream == nil {
		d.stream = marksani.NewStream(generation, d, d.accept)
	}
	if err := d.stream.Feed(part); err != nil {
		d.t.Fatalf("Feed returned %v", err)
	}
}

func feedBlocks(t *testing.T, d *delivery, part []byte) {
	t.Helper()
	d.t = t
	d.feed(part)
}

func (d *delivery) Preview() marksani.Patch {
	d.t.Helper()
	d.feed(nil)
	if err := d.stream.Preview(); err != nil {
		d.t.Fatalf("Preview returned %v", err)
	}
	return d.report()
}

func (d *delivery) Finish() marksani.Patch {
	d.t.Helper()
	d.feed(nil)
	if err := d.stream.Finish(); err != nil {
		d.t.Fatalf("Finish returned %v", err)
	}
	return d.report()
}

func (d *delivery) report() marksani.Patch {
	patch := marksani.Patch{Through: d.through, Final: d.final, Sealed: d.sealed[d.reported:], Tail: d.tail}
	d.reported = len(d.sealed)
	return patch
}

func content(blocks []marksani.Block) []marksani.Block {
	return slices.DeleteFunc(slices.Clone(blocks), func(b marksani.Block) bool { return b.Kind == marksani.Trivia })
}

func blocksOf(t *testing.T, src []byte) []marksani.Block {
	t.Helper()
	var d delivery
	feedBlocks(t, &d, src)
	d.Finish()
	return content(d.sealed)
}

func wholePreview(t *testing.T, src []byte) []marksani.Block {
	t.Helper()
	if len(src) <= 8<<10 && (len(src) == 0 || src[len(src)-1] == '\n') {
		return blocksOf(t, src)
	}
	var d delivery
	feedBlocks(t, &d, src)
	d.Preview()
	return content(slices.Concat(d.sealed, d.tail))
}

func checkBlockSplit(t *testing.T, src []byte, cut int) {
	t.Helper()
	var s delivery
	feedBlocks(t, &s, src[:cut])
	p := s.Preview()
	if p.Final || p.Through != cut || !reflect.DeepEqual(content(slices.Concat(p.Sealed, p.Tail)), wholePreview(t, src[:cut])) {
		t.Fatalf("preview changed meaning at byte %d of %.30q", cut, src)
	}
	feedBlocks(t, &s, src[cut:])
	end := s.Finish()
	if !end.Final || end.Through != len(src) || len(end.Tail) != 0 || !reflect.DeepEqual(content(slices.Concat(p.Sealed, end.Sealed)), blocksOf(t, src)) {
		t.Fatalf("a sealed block changed at byte %d of %.30q", cut, src)
	}
}

func checkLive(t *testing.T, src string, cuts ...int) {
	t.Helper()
	var d delivery
	start := 0
	for _, end := range append(slices.Clone(cuts), len(src)) {
		feedBlocks(t, &d, []byte(src[start:end]))
		d.Preview()
		if !reflect.DeepEqual(content(slices.Concat(d.sealed, d.tail)), wholePreview(t, []byte(src[:end]))) {
			t.Fatalf("view at byte %d of %.30q differs from the whole prefix", end, src)
		}
		start = end
	}
	end := d.Finish()
	if !end.Final || end.Through != len(src) || len(end.Tail) != 0 || !reflect.DeepEqual(content(d.sealed), blocksOf(t, []byte(src))) {
		t.Fatalf("finish at cuts %v of %.30q differs from the whole message", cuts, src)
	}
}

func TestMarkdownAtEveryByteBoundary(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ name, src, want string }{
		{"paragraphs", "# Notes\r\n\r\n**雪** & tea", "heading level=1: Notes\nparagraph: **雪**| & tea"},
		{"setext", "Title\n---\n", "heading level=2: Title"},
		{"late reference", "[see][ref]\n\n[ref]: https://example.org/page\n", "paragraph: see{https://example.org/page}"},
		{"early definition", "[ref]: https://example.org/page\n\n[see][ref]\n", "paragraph: see{https://example.org/page}"},
		{"loose list", "- one\n\n- two\n", "unordered_list\n  list_item\n    paragraph: one\n  list_item\n    paragraph: two"},
		{"ordered list", "1. one\n\n2. two\n", "ordered_list number=1\n  list_item\n    paragraph: one\n  list_item\n    paragraph: two"},
		{"fence", "~~~\n**one**\n\n# two\n~~~\n", "code_block fence=closed: **one**⏎⏎# two⏎"},
		{"unclosed fence", "```\n<a>\n", "code_block fence=open: <a>⏎"},
		{"unfinished inline", "**open [link](", "paragraph: **open **|**[**|**link](**"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			requireOutline(t, test.src, test.want)
			cuts := make([]int, len(test.src))
			for i := range cuts {
				cuts[i] = i
				checkLive(t, test.src, i)
			}
			checkLive(t, test.src, cuts...)
		})
	}
}

func TestStreamCommitsParagraphsButKeepsRevisableBlocks(t *testing.T) {
	for _, pending := range []string{"- one\n\n", "1. one\n\n", "[see][ref]\n\n", "```\ncode\n\n", "~~~\ncode\n\n"} {
		var stream delivery
		feedBlocks(t, &stream, []byte("first\n"))
		feedBlocks(t, &stream, []byte("\n"))
		view := stream.Preview()
		if len(content(view.Sealed)) != 1 || content(view.Sealed)[0].Kind != marksani.Paragraph || len(content(view.Tail)) != 0 {
			t.Fatalf("completed paragraph not committed: %+v", view)
		}
		feedBlocks(t, &stream, []byte("second\r\n\r"))
		feedBlocks(t, &stream, []byte("\n"+pending))
		view = stream.Preview()
		if len(content(view.Sealed)) != 1 || projectedText(content(view.Sealed)[0]) != "second" || len(content(stream.sealed)) != 2 || len(content(view.Tail)) == 0 {
			t.Fatalf("wrong stable prefix before %q: %+v", pending, view)
		}
	}
}

func TestPublicationsOutliveTheFeedAndStayUnchanged(t *testing.T) {
	const prefix = "first\n\n**open\x00\xff"
	const suffix = "**\n\nlast"
	var r recorder
	stream := marksani.NewStream(generation, &r, r.sink)
	feedCleared(t, &r, stream, prefix)
	call(t, "Preview", stream.Preview())
	held := r.patches[len(r.patches)-1]
	tail := blocksOf(t, []byte(prefix))[1:]
	if !reflect.DeepEqual(held.Tail, tail) {
		t.Fatalf("clearing the fed slice changed the preview: %+v", held)
	}
	feedCleared(t, &r, stream, suffix)
	call(t, "Finish", stream.Finish())
	requireApplied(t, r.patches, prefix+suffix)
	if !reflect.DeepEqual(held.Tail, tail) {
		t.Fatalf("later feeds changed an earlier publication: %+v", held)
	}
}

func feedCleared(t *testing.T, r *recorder, stream marksani.Stream, text string) {
	t.Helper()
	chunk := []byte(text)
	r.feed(t, stream, chunk)
	clear(chunk)
}

func TestFinishRejectsCallsWithoutDeliveringAgain(t *testing.T) {
	for _, tc := range []struct {
		src     string
		patches int
	}{{"", 1}, {"done\n\nunfinished *", 2}} {
		var source retained
		var patches []marksani.Patch
		stream := marksani.NewStream(generation, &source, func(p marksani.Patch) error {
			patches = append(patches, p)
			return nil
		})
		chunk := []byte(tc.src)
		source = append(source, chunk...)
		if err := stream.Feed(chunk); err != nil {
			t.Fatal(err)
		}
		if err := stream.Finish(); err != nil {
			t.Fatal(err)
		}
		for _, call := range []func() error{stream.Preview, stream.Finish, func() error { return stream.Feed(nil) }, func() error { return stream.Feed([]byte("more")) }} {
			if err := call(); !errors.Is(err, marksani.ErrFinished) {
				t.Fatalf("a finished stream accepted a call: %v", err)
			}
		}
		if len(patches) != tc.patches || !patches[len(patches)-1].Final {
			t.Fatalf("%q was delivered %d times, want %d", tc.src, len(patches), tc.patches)
		}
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
		checkLive(t, first+middle+last, len(first), len(first)+len(middle))
	})
}
