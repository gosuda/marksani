package marksani_test

import (
	"bytes"
	"errors"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func requireExactPartition(t *testing.T, src string, top []marksani.Block) {
	t.Helper()
	at := 0
	var rebuilt strings.Builder
	for _, b := range top {
		if b.Span.Start != at || b.Span.End <= b.Span.Start || b.Span.End > len(src) {
			t.Fatalf("top-level block %s span %+v does not continue the partition at byte %d of %q", b.Kind, b.Span, at, src)
		}
		rebuilt.WriteString(src[b.Span.Start:b.Span.End])
		at = b.Span.End
		requireInsidePartition(t, src, b)
	}
	if at != len(src) || rebuilt.String() != src {
		t.Fatalf("partition covers %d of %d bytes and rebuilds %q, want the exact input %q", at, len(src), rebuilt.String(), src)
	}
}

func requireRunsInsideBlock(t *testing.T, b marksani.Block) {
	t.Helper()
	for _, r := range b.Runs {
		if r.Span.Start < b.Span.Start || r.Span.End > b.Span.End || r.Span.Start > r.Span.End {
			t.Fatalf("run %+v lies outside %s %+v", r, b.Kind, b.Span)
		}
		for _, s := range r.Body {
			if s.Start < r.Span.Start || s.End > r.Span.End || s.Start > s.End {
				t.Fatalf("body range %+v lies outside run %+v", s, r)
			}
		}
	}
}

func requireInsidePartition(t *testing.T, src string, b marksani.Block) {
	t.Helper()
	requireRunsInsideBlock(t, b)
	at := b.Span.Start
	for _, c := range b.Children {
		if c.Span.Start < at || c.Span.End > b.Span.End || c.Span.Start > c.Span.End {
			t.Fatalf("child %s %+v lies outside or behind %s %+v at byte %d", c.Kind, c.Span, b.Kind, b.Span, at)
		}
		at = c.Span.End
		requireInsidePartition(t, src, c)
	}
}

func visibleRunText(blocks []marksani.Block) string {
	var out strings.Builder
	var walk func([]marksani.Block)
	walk = func(bs []marksani.Block) {
		for _, b := range bs {
			for _, r := range b.Runs {
				out.WriteString(r.Text)
			}
			walk(b.Children)
		}
	}
	walk(blocks)
	return out.String()
}

func requireSafeVisibleText(t *testing.T, src, text string) {
	t.Helper()
	if !utf8.ValidString(text) {
		t.Fatalf("%q renders invalid UTF-8 %q", src, text)
	}
	for _, r := range text {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			t.Fatalf("%q renders an executable control %q in %q", src, r, text)
		}
	}
	if strings.Contains(text, "\x1b[") {
		t.Fatalf("%q renders an escape sequence in %q", src, text)
	}
}

func finishBytewise(t *testing.T, src string) []marksani.Block {
	t.Helper()
	var d delivery
	for i := 0; i < len(src); i++ {
		feedBlocks(t, &d, []byte(src[i:i+1]))
	}
	if len(src) == 0 {
		feedBlocks(t, &d, []byte{})
	}
	d.Preview()
	patch := d.Finish()
	if !patch.Final || patch.Through != len(src) || len(d.tail) != 0 {
		t.Fatalf("finish of %q delivered %+v with tail %+v", src, patch, d.tail)
	}
	return d.sealed
}

func TestEveryByteSweepRendersSafely(t *testing.T) {
	for b := range 256 {
		single := string([]byte{byte(b)})
		embedded := "x" + single + "MARK\n"
		for _, src := range []string{single, embedded} {
			sealed := finishBytewise(t, src)
			requireExactPartition(t, src, sealed)
			text := visibleRunText(sealed)
			requireSafeVisibleText(t, src, text)
			if src == embedded && !strings.Contains(text, "MARK") {
				t.Errorf("byte %d: readable neighbor after the byte is lost: visible %q for %q", b, text, src)
			}
			if b == 0x1b && strings.Contains(text, "\x1b") {
				t.Errorf("ESC byte survived as an escape in %q", text)
			}
		}
	}
}

func TestHostileSequenceSweepRendersSafely(t *testing.T) {
	sequences := []string{
		"\r\n", "\r\r\n", "\\", "&amp;", "&#0;", "&#x110000;", "`", "``", "$$", "**", "~~", "$", "\\(", "\\[",
		"\xff\xfe", "\xc3\x28", "\xe2\x82", "\x00\x00", "\x1b[31m", "\u202e", "\ufeff", "😀", "한",
		"<div>", "</div>", "<!--", "|", "- [ ] ", "```go\n", "\t    code\n", "&#xD800;",
	}
	for _, seq := range sequences {
		src := seq + "MARK\n"
		sealed := finishBytewise(t, src)
		requireExactPartition(t, src, sealed)
		text := visibleRunText(sealed)
		requireSafeVisibleText(t, src, text)
		if !strings.Contains(text, "MARK") {
			t.Errorf("sequence %q: readable neighbor MARK lost in visible %q", seq, text)
		}
	}
}

func TestAuthoredVisibleRolesAfterOverflow(t *testing.T) {
	cases := []struct{ src, want string }{
		{"", ""},
		{"\x00", "\uFFFD"},
		{"hi\x00there MARK\n", "hi\uFFFDthere MARK"},
		{"a\x1b[31mRED\n", "a\uFFFD[31mRED"},
		{"\xff\xfeMARK\n", "\uFFFD" + "MARK"},
		{"a\x00\x07b\n", "a\uFFFD\uFFFDb"},
		{"a\ufffdb\n", "a\ufffdb"},
		{"# head\x00er\n", "head\uFFFD" + "er"},
		{"```\ncode\x00x\n```\n", "code\uFFFDx\n"},
		{"> quote\xffMARK\n", "quote\uFFFD" + "MARK"},
		{"😀한국어 MARK\n", "😀한국어 MARK"},
		{"a\u202eMARK\n", "a\uFFFD" + "MARK"},
		{"plain readable neighbor\n", "plain readable neighbor"},
	}
	for _, tc := range cases {
		sealed := finishBytewise(t, tc.src)
		requireExactPartition(t, tc.src, sealed)
		if got := visibleRunText(sealed); got != tc.want {
			t.Errorf("%q renders visible %q, want authored %q", tc.src, got, tc.want)
		}
		requireSafeVisibleText(t, tc.src, visibleRunText(sealed))
	}
}

func TestPreviewPartitionAtEveryByte(t *testing.T) {
	src := "# T &amp;\r\n\r\npara \xff\x00 `code\r\n> quoted\r\n\r\n[id]: /url\n\n<span>x</span>\n\ntail"
	var d delivery
	for i := 0; i < len(src); i++ {
		feedBlocks(t, &d, []byte(src[i:i+1]))
		d.Preview()
		prefix := src[:i+1]
		view := slices.Concat(d.sealed, d.tail)
		requireExactPartition(t, prefix, view)
		requireSafeVisibleText(t, prefix, visibleRunText(view))
	}
	d.Finish()
	requireExactPartition(t, src, d.sealed)
	if len(d.tail) != 0 {
		t.Fatalf("EOF left a tail %+v for %q", d.tail, src)
	}
}

func TestAbandonedStreamDeliversNothingMore(t *testing.T) {
	retained := []byte("alpha beta gamma delta")
	calls := 0
	before := func() int {
		stream := marksani.NewStream("abandoned", bytes.NewReader(retained), func(marksani.Patch) error {
			calls++
			return nil
		})
		for _, chunk := range [][]byte{retained[:5], retained[5:11], retained[11:]} {
			if err := stream.Feed(chunk); err != nil {
				t.Fatal(err)
			}
		}
		if err := stream.Preview(); err != nil {
			t.Fatal(err)
		}
		return calls
	}()
	runtime.GC()
	buf := make([]byte, 4<<20)
	for range 100 {
		n := runtime.Stack(buf, true)
		if !bytes.Contains(buf[:n], []byte("marksani.(*stream)")) {
			break
		}
		runtime.GC()
	}
	n := runtime.Stack(buf, true)
	if bytes.Contains(buf[:n], []byte("marksani.(*stream)")) {
		t.Fatal("an abandoned stream left a goroutine running stream code")
	}
	if calls != before {
		t.Fatalf("an abandoned stream delivered after being dropped: %d->%d calls", before, calls)
	}
}

func stripIDs(blocks []marksani.Block) []marksani.Block {
	out := slices.Clone(blocks)
	for i := range out {
		out[i].ID = ""
		out[i].Children = stripIDs(out[i].Children)
	}
	return out
}

func replayHostBytes(t *testing.T, src string) ([]byte, []marksani.Block) {
	t.Helper()
	var host []byte
	var first delivery
	for i := 0; i < len(src); i++ {
		chunk := []byte(src[i : i+1])
		host = append(host, chunk...)
		feedBlocks(t, &first, chunk)
		if i%17 == 0 {
			first.Preview()
		}
	}
	if string(host) != src {
		t.Fatal("host retained bytes differ from the fed bytes")
	}
	first.Finish()
	original := first.sealed
	requireExactPartition(t, src, original)
	return host, original
}

func requireFirstRebuiltPatch(t *testing.T, patches []marksani.Patch) {
	t.Helper()
	if len(patches) == 0 || patches[0].Base != 0 || patches[0].Generation != "replay-gen" {
		t.Fatalf("rebuilt patches = %+v", patches)
	}
}

func requirePatchRevisionChain(t *testing.T, patches []marksani.Patch) {
	t.Helper()
	for i, p := range patches {
		if p.Generation != patches[0].Generation || p.Revision != p.Base+1 || i > 0 && p.Base != patches[i-1].Revision {
			t.Fatalf("rebuilt patch %d breaks the revision chain: %+v", i, p)
		}
	}
}

func requireRebuiltChain(t *testing.T, patches []marksani.Patch, srcLength int) {
	t.Helper()
	requireFirstRebuiltPatch(t, patches)
	requirePatchRevisionChain(t, patches)
	last := patches[len(patches)-1]
	if !last.Final || last.Through != srcLength {
		t.Fatalf("rebuilt last patch = %+v", last)
	}
}

func requireRebuiltView(t *testing.T, src string, host []byte, original []marksani.Block) {
	t.Helper()
	var patches []marksani.Patch
	rebuilt := marksani.NewStream("replay-gen", bytes.NewReader(host), func(p marksani.Patch) error {
		patches = append(patches, p)
		return nil
	})
	if err := rebuilt.Feed(host); err != nil {
		t.Fatal(err)
	}
	if err := rebuilt.Finish(); err != nil {
		t.Fatal(err)
	}
	requireRebuiltChain(t, patches, len(src))
	var replaySealed []marksani.Block
	for _, p := range patches {
		replaySealed = append(replaySealed, p.Sealed...)
	}
	requireExactPartition(t, src, replaySealed)
	if !reflect.DeepEqual(stripIDs(replaySealed), stripIDs(original)) {
		t.Fatalf("rebuilt under a new generation differs from the original beyond IDs\nreplay: %+v\norig:  %+v", stripIDs(replaySealed), stripIDs(original))
	}
	for _, b := range replaySealed {
		if want := "replay-gen#" + strconv.Itoa(b.Span.Start); b.ID != want {
			t.Fatalf("rebuilt block ID %q, want %q", b.ID, want)
		}
	}
}

func TestReplayRetainedBytesAsOneChunkNewGeneration(t *testing.T) {
	src := "# Title &amp;\r\n\r\n- `a\n  b` $x$\r\n\r\n```go\ncode\n```\n\ntail \xff\xfe MARK"
	host, original := replayHostBytes(t, src)
	requireRebuiltView(t, src, host, original)
}

func TestReplayAfterSinkFailure(t *testing.T) {
	busy := errors.New("display busy")
	var firstPatches []marksani.Patch
	host := []byte("# A\n\nlast tail")
	stream := marksani.NewStream("failed-gen", bytes.NewReader(host), func(p marksani.Patch) error {
		firstPatches = append(firstPatches, p)
		return busy
	})
	if err := stream.Feed(host); !errors.Is(err, marksani.ErrSink) {
		t.Fatalf("setup Feed = %v, want ErrSink", err)
	}
	var patches []marksani.Patch
	rebuilt := marksani.NewStream("after-failure", bytes.NewReader(host), func(p marksani.Patch) error {
		patches = append(patches, p)
		return nil
	})
	if err := rebuilt.Feed(host); err != nil {
		t.Fatal(err)
	}
	if err := rebuilt.Finish(); err != nil {
		t.Fatal(err)
	}
	var sealed []marksani.Block
	for _, p := range patches {
		sealed = append(sealed, p.Sealed...)
	}
	requireExactPartition(t, string(host), sealed)
	direct := finishBytewise(t, string(host))
	if !reflect.DeepEqual(stripIDs(sealed), stripIDs(direct)) {
		t.Fatal("replay after a sink failure differs from a direct finish beyond IDs")
	}
	_ = firstPatches
}
