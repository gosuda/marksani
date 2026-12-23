package proptest

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/gosuda/marksani"
)

func TestStreamDelivery(t *testing.T) {
	seed := 0
	run := func(c Case) {
		seed++
		for _, m := range [][]byte{c.A, c.B} {
			chunks := c.chunks(m)
			t.Run("schedule", func(t *testing.T) {
				t.Logf("seed %d, cuts %v", seed, streamCuts(chunks))
				replayStream(t, c.Source, chunks)
			})
		}
	}
	seeds(run)
	run(Case{Source: []byte("one\n\ntwo\r\n\r\n**three"), A: []byte{1}})
	run(Case{Source: []byte("[hidden]: /url\n\n"), A: []byte{1, 0, 0}})
	run(Case{Source: []byte("> <div>\r\n> *x*\n\n- <!-- a\n\n  b -->\n\n<p>c</p> <br/> d\n\n|<i>|\n|-|\n"), A: []byte{1}, B: []byte{0, 0, 1}})
}

func streamCuts(chunks [][]byte) []int {
	cuts := make([]int, len(chunks))
	at := 0
	for i, chunk := range chunks {
		at += len(chunk)
		cuts[i] = at
	}
	return cuts
}

// view is what a client holds after applying every patch it received.
type view struct {
	sealed   []marksani.Block
	tail     []marksani.Block
	through  int
	revision uint64
	final    bool
}

func (v *view) apply(p marksani.Patch) error {
	if v.final || p.Generation != "live" || p.Base != v.revision || p.Revision != p.Base+1 || p.Through < v.through || p.Final && len(p.Tail) != 0 {
		return fmt.Errorf("invalid patch %+v", p)
	}
	v.sealed = append(v.sealed, p.Sealed...)
	v.tail = p.Tail
	v.through, v.revision, v.final = p.Through, p.Revision, p.Final
	return nil
}

func (v *view) blocks() []marksani.Block {
	return slices.Concat(v.sealed, v.tail)
}

type session struct {
	stream  marksani.Stream
	patches []marksani.Patch
	arrived []string
}

func start(t *testing.T, source []byte) *session {
	t.Helper()
	s := &session{}
	s.stream = marksani.NewStream("live", bytes.NewReader(source), func(p marksani.Patch) error {
		s.patches = append(s.patches, p)
		s.arrived = append(s.arrived, fingerprint(p))
		return nil
	})
	return s
}

func fingerprint(p marksani.Patch) string {
	return fmt.Sprintf("%#v", p)
}

func (s *session) call(t *testing.T, name string, call func() error) {
	t.Helper()
	if err := call(); err != nil {
		t.Fatalf("%s returned %v", name, err)
	}
}

func (s *session) feed(t *testing.T, chunk []byte) {
	t.Helper()
	before, through := len(s.patches), 0
	if before > 0 {
		through = s.patches[before-1].Through
	}
	s.call(t, "Feed", func() error { return s.stream.Feed(chunk) })
	for i, p := range s.patches[before:] {
		if i != 0 || len(p.Sealed) == 0 || p.Final || p.Through > through && len(p.Tail) != 0 {
			t.Fatalf("Feed delivered %d patches after %d bytes covered: %s", len(s.patches)-before, through, fingerprint(p))
		}
	}
}

func checkBlocks(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	end := 0
	for _, b := range blocks {
		if b.ID != "live#"+strconv.Itoa(b.Span.Start) {
			t.Fatalf("block at byte %d has ID %q", b.Span.Start, b.ID)
		}
		if b.Span.Start != end || b.Span.End <= b.Span.Start || b.Span.End > len(src) {
			t.Fatalf("%s span %+v after byte %d of %d", b.Kind, b.Span, end, len(src))
		}
		end = b.Span.End
		if b.Kind != marksani.Literal && !endsLine(src, end) {
			t.Fatalf("%s span %+v ends inside a line", b.Kind, b.Span)
		}
		checkInside(t, b)
	}
	if end != len(src) {
		t.Fatalf("blocks cover %d of %d bytes", end, len(src))
	}
}

func follows(s marksani.Span, after, limit int) bool {
	return s.Start >= after && s.End >= s.Start && s.End <= limit
}

func endsLine(src []byte, at int) bool {
	return at == len(src) || src[at-1] == '\n' || src[at-1] == '\r' && src[at] != '\n'
}

func checkInside(t *testing.T, parent marksani.Block) {
	t.Helper()
	outer := parent.Span
	for _, run := range parent.Runs {
		if !follows(run.Span, outer.Start, outer.End) {
			t.Fatalf("run %+v outside %s %+v", run.Span, parent.Kind, outer)
		}
	}
	at := outer.Start
	for _, child := range parent.Children {
		if child.ID != "" || !follows(child.Span, at, outer.End) {
			t.Fatalf("child %s %q %+v outside %s %+v after byte %d", child.Kind, child.ID, child.Span, parent.Kind, outer, at)
		}
		at = child.Span.End
		checkInside(t, child)
	}
}

func (s *session) view() (view, error) {
	var v view
	for _, p := range s.patches {
		if err := v.apply(p); err != nil {
			return v, err
		}
	}
	return v, nil
}

func (s *session) unchanged(t *testing.T) {
	t.Helper()
	for i, p := range s.patches {
		if fingerprint(p) != s.arrived[i] {
			t.Fatalf("a later delivery changed patch %d", i)
		}
	}
}

func replayStream(t *testing.T, src []byte, chunks [][]byte) {
	t.Helper()
	live := start(t, src)
	at, previews := 0, 0
	stride := 2 + len(chunks)/16
	for i, chunk := range chunks {
		live.feed(t, chunk)
		at += len(chunk)
		if i%stride == 0 || i == len(chunks)-1 {
			previews++
			checkPreview(t, live, src[:at])
		}
	}
	live.call(t, "Finish", live.stream.Finish)
	checkFinal(t, live, src, len(chunks)+previews+1)
}

func checkFinal(t *testing.T, live *session, src []byte, bound int) {
	t.Helper()
	got, err := live.view()
	if err != nil {
		t.Fatal(err)
	}
	batch := finish(t, src)
	if !got.final || got.through != len(src) || len(got.tail) != 0 || !reflect.DeepEqual(got.sealed, batch.sealed) {
		t.Fatalf("final blocks disagree with one whole feed: %d sealed of %d, %d in tail, through %d", len(got.sealed), len(batch.sealed), len(got.tail), got.through)
	}
	if len(live.patches) > bound {
		t.Fatalf("delivery is unbounded: %d patches for at most %d feeds, previews and one finish", len(live.patches), bound)
	}
	checkBlocks(t, src, got.sealed)
	requireIndependentPartition(t, src, got.sealed)
	live.unchanged(t)
	requireRefused(t, live)
}

func requireRefused(t *testing.T, live *session) {
	t.Helper()
	delivered := len(live.patches)
	for _, call := range []func() error{live.stream.Preview, live.stream.Finish, func() error { return live.stream.Feed(nil) }} {
		if err := call(); !errors.Is(err, marksani.ErrFinished) {
			t.Fatalf("a finished stream accepted a call: %v", err)
		}
	}
	if len(live.patches) != delivered {
		t.Fatal("a refused call delivered a patch")
	}
}

func checkPreview(t *testing.T, live *session, prefix []byte) {
	t.Helper()
	live.call(t, "Preview", live.stream.Preview)
	got, err := live.view()
	if err != nil {
		t.Fatal(err)
	}
	checkBlocks(t, prefix, got.blocks())
	requireIndependentPartition(t, prefix, got.blocks())
	batch := start(t, prefix)
	batch.call(t, "Feed", func() error { return batch.stream.Feed(prefix) })
	batch.call(t, "Preview", batch.stream.Preview)
	want, err := batch.view()
	if err != nil {
		t.Fatal(err)
	}
	if got.through != len(prefix) || !reflect.DeepEqual(got.sealed, want.sealed) || !reflect.DeepEqual(got.tail, want.tail) {
		t.Fatalf("seal boundary or preview depends on the writes at byte %d: %d sealed of %d", len(prefix), len(got.sealed), len(want.sealed))
	}
	delivered := len(live.patches)
	live.call(t, "Preview", live.stream.Preview)
	if len(live.patches) != delivered {
		t.Fatalf("an unchanged preview delivered a patch at byte %d", len(prefix))
	}
}

func finish(t *testing.T, src []byte) view {
	t.Helper()
	s := start(t, src)
	s.call(t, "Feed", func() error { return s.stream.Feed(src) })
	s.call(t, "Finish", s.stream.Finish)
	v, err := s.view()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestDeliveryRejectsLostOrRepeatedSeal(t *testing.T) {
	src := []byte("one\n\ntwo\n\ntail")
	control := start(t, src)
	control.call(t, "Feed", func() error { return control.stream.Feed(src) })
	control.call(t, "Preview", control.stream.Preview)
	want, err := control.view()
	if err != nil || len(control.patches[0].Sealed) < 2 {
		t.Fatalf("expected several seals in one delivery: %v, %+v", err, control.patches)
	}
	original := control.patches[0].Sealed
	for name, fault := range map[string]func([]marksani.Patch){
		"lost":     func(p []marksani.Patch) { p[0].Sealed = original[1:] },
		"repeated": func(p []marksani.Patch) { p[0].Sealed = slices.Concat(original[:1], original) },
	} {
		patches := slices.Clone(control.patches)
		fault(patches)
		var faulty view
		for _, p := range patches {
			if err := faulty.apply(p); err != nil {
				t.Fatal(err)
			}
		}
		if reflect.DeepEqual(faulty.blocks(), want.blocks()) {
			t.Fatalf("missed a %s seal", name)
		}
	}
}
