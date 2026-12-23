package marksani_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

type recorder struct {
	retained
	patches []marksani.Patch
	refuse  func(n int) error
}

func (r *recorder) sink(p marksani.Patch) error {
	r.patches = append(r.patches, p)
	if r.refuse == nil {
		return nil
	}
	return r.refuse(len(r.patches))
}

func (r *recorder) feed(t *testing.T, stream marksani.Stream, part []byte) {
	t.Helper()
	r.retained = append(r.retained, part...)
	call(t, "Feed", stream.Feed(part))
}

func call(t *testing.T, name string, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s returned %v", name, err)
	}
}

func requireRefusal(t *testing.T, stream marksani.Stream, want error) {
	t.Helper()
	for _, attempt := range []func() error{stream.Preview, stream.Finish, func() error { return stream.Feed(nil) }, func() error { return stream.Feed([]byte("too late")) }} {
		if err := attempt(); !errors.Is(err, want) {
			t.Fatalf("a refused call returned %v, want %v", err, want)
		}
	}
}

func requireSummaries(t *testing.T, patches []marksani.Patch, want ...string) {
	t.Helper()
	var got []string
	for _, patch := range patches {
		got = append(got, fmt.Sprintf("%d>%d through %d: %d sealed, %d tail, final %t", patch.Base, patch.Revision, patch.Through, len(patch.Sealed), len(patch.Tail), patch.Final))
	}
	if !slices.Equal(got, want) {
		t.Fatalf("patches\n got %q\nwant %q", got, want)
	}
}

func requireApplied(t *testing.T, patches []marksani.Patch, src string) {
	t.Helper()
	var sealed []marksani.Block
	for _, patch := range patches {
		sealed = append(sealed, patch.Sealed...)
		if !reflect.DeepEqual(content(slices.Concat(sealed, patch.Tail)), wholePreview(t, []byte(src[:patch.Through]))) {
			t.Fatalf("the view after patch %d differs from one whole feed of the first %d bytes", patch.Base, patch.Through)
		}
	}
	if last := patches[len(patches)-1]; !last.Final || last.Through != len(src) {
		t.Fatalf("the last patch does not finish the message: %+v", last)
	}
}

func TestFeedSealsAndPreviewRefreshesTheTail(t *testing.T) {
	const text = "# A\n\n- b\n- c\n"
	var r recorder
	stream := marksani.NewStream(generation, &r, r.sink)
	r.feed(t, stream, []byte(text[:8]))
	r.feed(t, stream, []byte(text[8:]))
	call(t, "Preview", stream.Preview())
	call(t, "Preview", stream.Preview())
	r.feed(t, stream, nil)
	call(t, "Finish", stream.Finish())
	requireSummaries(t, r.patches,
		"0>1 through 5: 2 sealed, 0 tail, final false",
		"1>2 through 13: 0 sealed, 1 tail, final false",
		"2>3 through 13: 1 sealed, 0 tail, final true")
	requireApplied(t, r.patches, text)
	requireRefusal(t, stream, marksani.ErrFinished)
	if len(r.patches) != 3 {
		t.Fatal("a refused call delivered a patch")
	}
}

func TestFeedSealsWithoutAdvertisingNewBytes(t *testing.T) {
	const text = "# A\n\npara\n\nmore"
	var r recorder
	stream := marksani.NewStream(generation, &r, r.sink)
	r.feed(t, stream, []byte(text[:10]))
	call(t, "Preview", stream.Preview())
	r.feed(t, stream, []byte(text[10:]))
	call(t, "Preview", stream.Preview())
	call(t, "Finish", stream.Finish())
	requireSummaries(t, r.patches,
		"0>1 through 5: 2 sealed, 0 tail, final false",
		"1>2 through 10: 0 sealed, 1 tail, final false",
		"2>3 through 11: 2 sealed, 0 tail, final false",
		"3>4 through 15: 0 sealed, 1 tail, final false",
		"4>5 through 15: 1 sealed, 0 tail, final true")
	requireApplied(t, r.patches, text)
}

func TestEmptyMessageFinishesWithOneEmptyPatch(t *testing.T) {
	var r recorder
	stream := marksani.NewStream("m3", &r, r.sink)
	r.feed(t, stream, nil)
	call(t, "Preview", stream.Preview())
	requireSummaries(t, r.patches)
	call(t, "Finish", stream.Finish())
	want := marksani.Patch{Generation: "m3", Base: 0, Revision: 1, Through: 0, Final: true}
	if !reflect.DeepEqual(r.patches, []marksani.Patch{want}) {
		t.Fatalf("patches = %+v, want %+v", r.patches, want)
	}
}

func TestStreamReadsRetainedBytesNotTheFeed(t *testing.T) {
	for _, invalid := range []string{"\xff", "\x80\x80\x80", "\xc0\xed\xa0\x80", "\xe2\x82"} {
		prefix := "안녕\r\n\r\nA" + invalid + " \ufffd **"
		const label = "표시"
		src := []byte(prefix + label + "**")
		blocks := blocksOf(t, src)
		var stream delivery
		chunk := bytes.Clone(src)
		feedBlocks(t, &stream, chunk)
		clear(chunk)
		if !reflect.DeepEqual(content(stream.Finish().Sealed), blocks) {
			t.Fatalf("the fed slice replaced the retained bytes for %x", invalid)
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

type shortStore []byte

func (s shortStore) ReadAt(p []byte, off int64) (int, error) {
	return copy(p, s[off:]), nil
}

func TestStreamNeedsTheRetainedBytes(t *testing.T) {
	text := retained("# A\n\nlast")
	for _, tc := range []struct {
		store marksani.SourceStore
		cause error
	}{{bytes.NewReader(text[:4]), io.EOF}, {shortStore(text[:4]), io.ErrUnexpectedEOF}} {
		var r recorder
		stream := marksani.NewStream("m4", tc.store, r.sink)
		err := stream.Feed([]byte(text))
		if !errors.Is(err, marksani.ErrSource) || !errors.Is(err, marksani.ErrFailed) || errors.Is(err, marksani.ErrSink) || !errors.Is(err, tc.cause) {
			t.Fatalf("feeding more than the store holds returned %v", err)
		}
		requireRefusal(t, stream, err)
		if len(r.patches) != 0 {
			t.Fatal("a short store did not fail the stream")
		}
	}
}

func TestStreamTransfersEachSealOnce(t *testing.T) {
	const first = "# 안녕\r\n\r\n"
	const suffix = "A &amp; **B**"
	var stream delivery
	feedBlocks(t, &stream, []byte(first+"A &amp; **"))
	before := checkIndependentPreviews(t, &stream)
	feedBlocks(t, &stream, []byte("B**"))
	last := stream.Finish()
	if len(content(last.Sealed)) != 1 || len(last.Tail) != 0 || !last.Final || last.Through != len(first+suffix) {
		t.Fatalf("final delivery must seal only the paragraph: %+v", last)
	}
	before.Tail[0].Runs[0].Text = "changed by reader"
	if !reflect.DeepEqual(content(last.Sealed)[0], blocksOf(t, []byte(first+suffix))[1]) {
		t.Fatal("a reader's edit to a published patch changed a later publication")
	}
	requireDrained(t, &stream, last.Through)
}

func checkIndependentPreviews(t *testing.T, stream *delivery) marksani.Patch {
	t.Helper()
	p := stream.Preview()
	if len(content(p.Sealed)) != 1 || content(p.Sealed)[0].Kind != marksani.Heading || len(p.Tail) != 1 || p.Final {
		t.Fatalf("expected a fixed heading and a revisable paragraph: %+v", p)
	}
	patches := stream.patches
	again := stream.Preview()
	if stream.patches != patches || len(again.Sealed) != 0 || !reflect.DeepEqual(again.Tail, p.Tail) {
		t.Fatalf("an unchanged preview delivered a patch: %+v", again)
	}
	return p
}

func requireDrained(t *testing.T, stream *delivery, through int) {
	t.Helper()
	patches := stream.patches
	requireRefusal(t, stream.stream, marksani.ErrFinished)
	if stream.patches != patches || stream.through != through || len(stream.tail) != 0 {
		t.Fatal("a refused call changed the final view or delivered content")
	}
}

func TestBlocksBoundExpansion(t *testing.T) {
	for _, tc := range []struct {
		src    string
		reason marksani.Reason
	}{
		{strings.Repeat("| h ", 128) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128), marksani.ReasonCellLimit},
		{"[r]: /" + strings.Repeat("x", 1024) + "\n\n" + strings.Repeat("[r][] ", 256), marksani.ReasonStepLimit},
		{strings.Repeat("> ", 256) + "text", marksani.ReasonDepthLimit},
	} {
		blocks := blocksOf(t, []byte(tc.src))
		if len(blocks) != 1 || blocks[0].Kind != marksani.Literal || blocks[0].Span.End != len(tc.src) || !diagnosed(blocks[0], tc.reason) {
			t.Fatalf("lost literal coverage for %.30q: %+v", tc.src, blocks)
		}
		if got := blocks[0].Runs[0].Text; got != tc.src[blocks[0].Span.Start:] {
			t.Fatalf("fallback modified readable source for %.30q", tc.src)
		}
	}
}

func TestStreamEveryByteSplit(t *testing.T) {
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

func FuzzStreamSplit(f *testing.F) {
	f.Add("<div>shown as written</div>", "\n\n")
	f.Add("[ref]: https://example.org/", "\n")
	f.Add("\x00\xff**", "글**\r\n")
	f.Add("- [x] [title][]\n\n", "[title]: https://example.org/")
	f.Add("```,", "\n")
	f.Fuzz(func(t *testing.T, left, right string) {
		checkBlockSplit(t, []byte(left+right), len(left))
	})
}

func TestBlockIDsKeyTopLevelStarts(t *testing.T) {
	var r recorder
	stream := marksani.NewStream("m/7", &r, r.sink)
	r.feed(t, stream, []byte("# A\n\n- b"))
	call(t, "Preview", stream.Preview())
	r.feed(t, stream, []byte("\n- c"))
	call(t, "Preview", stream.Preview())
	call(t, "Finish", stream.Finish())
	want := [][]string{{"m/7#0"}, {"m/7#5"}, {"m/7#5"}, {"m/7#5"}}
	if len(r.patches) != len(want) {
		t.Fatalf("got %d patches, want %d", len(r.patches), len(want))
	}
	for i, patch := range r.patches {
		blocks := content(slices.Concat(patch.Sealed, patch.Tail))
		if ids := blockIDs(blocks); !slices.Equal(ids, want[i]) {
			t.Fatalf("patch %d keys = %q, want %q", i, ids, want[i])
		}
		requireBareChildren(t, blocks)
	}
	if list := r.patches[2].Tail[0]; list.Kind != marksani.UnorderedList || len(list.Children) != 2 {
		t.Fatalf("a tentative block did not keep its key while it grew: %+v", list)
	}
}

func TestSinkFailureStopsDelivery(t *testing.T) {
	busy := errors.New("display busy")
	var r recorder
	r.refuse = func(n int) error {
		if n != 1 {
			t.Fatalf("delivery continued after a sink failure: patch %d", n)
		}
		return busy
	}
	stream := marksani.NewStream("m5", &r, r.sink)
	text := "# A\n\nlast"
	r.retained = append(r.retained, text...)
	err := stream.Feed([]byte(text))
	if !errors.Is(err, marksani.ErrSink) || !errors.Is(err, marksani.ErrFailed) || errors.Is(err, marksani.ErrSource) || !errors.Is(err, busy) {
		t.Fatalf("a sink failure returned %v", err)
	}
	requireRefusal(t, stream, err)
	if len(r.patches) != 1 {
		t.Fatal("a failed stream delivered another patch")
	}
}

func TestSourceFailureStopsDelivery(t *testing.T) {
	lost := errors.New("journal truncated")
	var r recorder
	stream := marksani.NewStream("m6", brokenStore{lost}, r.sink)
	err := stream.Feed([]byte("# A\n\nlast"))
	if !errors.Is(err, marksani.ErrSource) || !errors.Is(err, marksani.ErrFailed) || errors.Is(err, marksani.ErrSink) || !errors.Is(err, lost) {
		t.Fatalf("a store failure returned %v", err)
	}
	requireRefusal(t, stream, err)
	if len(r.patches) != 0 {
		t.Fatal("a failed stream delivered a patch")
	}
}
