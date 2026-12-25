package proptest

import (
	"bytes"
	"io"
	"reflect"
	"slices"
	"strings"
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

type delivery struct {
	html      marksani.Stream
	blocks    marksani.BlockStream
	committed string
	sealed    []marksani.Block
}

func replayStream(t *testing.T, src []byte, chunks [][]byte) {
	t.Helper()
	var d delivery
	writeChunk(t, &d.html, nil)
	writeChunk(t, &d.blocks, nil)
	d.observe(t, nil)
	// Vary the number of writes between observations. Bound expensive
	// batch comparisons even for byte-at-a-time nested quote seeds.
	stride := 2 + len(chunks)/16
	at := 0
	for i, chunk := range chunks {
		writeChunk(t, &d.html, chunk)
		writeChunk(t, &d.blocks, chunk)
		at += len(chunk)
		if i%stride == 0 || i == len(chunks)-1 {
			d.observe(t, src[:at])
		}
	}
	d.finish(t, src)
}

func writeChunk(t *testing.T, dst io.Writer, chunk []byte) {
	t.Helper()
	if n, err := dst.Write(chunk); n != len(chunk) || err != nil {
		t.Fatalf("%T wrote %d of %d bytes, error %v", dst, n, len(chunk), err)
	}
}

func (d *delivery) checkHTML(t *testing.T, src []byte) {
	t.Helper()
	var html marksani.Stream
	writeChunk(t, &html, src)
	view := d.html.Snapshot()
	if view != html.Snapshot() || view != d.html.Snapshot() || !strings.HasPrefix(view.Committed, d.committed) {
		t.Fatalf("HTML commit or tail changed at byte %d", len(src))
	}
	if view.Committed+view.Tail != marksani.Preview(src) {
		t.Fatalf("HTML preview differs from batch at byte %d", len(src))
	}
	d.committed = view.Committed
}

func (d *delivery) observe(t *testing.T, src []byte) {
	t.Helper()
	d.checkHTML(t, src)
	p := d.blocks.Preview()
	if !d.accept(p, src, false) {
		t.Fatalf("block preview differs from batch at byte %d", len(src))
	}
	var whole marksani.BlockStream
	writeChunk(t, &whole, src)
	want := whole.Preview()
	if !reflect.DeepEqual(d.sealed, want.Sealed) || !reflect.DeepEqual(p.Tail, want.Tail) {
		t.Fatalf("seal boundary depends on writes at byte %d", len(src))
	}
	// Mutate the caller-owned preview before reading again.
	if len(p.Tail) != 0 && len(p.Tail[0].Runs) != 0 {
		p.Tail[0].Runs[0].Text = "edited by consumer"
	}
	again := d.blocks.Preview()
	if len(again.Sealed) != 0 || !d.accept(again, src, false) {
		t.Fatalf("repeated preview changed content at byte %d", len(src))
	}
	d.checkSource(t, src)
}

// Sealed is a delta. Tail replaces the previous tail on every observation.
func (d *delivery) accept(p marksani.Patch, src []byte, final bool) bool {
	if p.Through != len(src) || p.Final != final || (final && len(p.Tail) != 0) {
		return false
	}
	d.sealed = append(d.sealed, p.Sealed...)
	want := marksani.PreviewBlocks(src)
	if final {
		want = marksani.Blocks(src)
	}
	return reflect.DeepEqual(slices.Concat(d.sealed, p.Tail), want)
}

func (d *delivery) checkSource(t *testing.T, src []byte) {
	t.Helper()
	if !bytes.Equal(d.html.Source(), src) || !bytes.Equal(d.blocks.Source(), src) {
		t.Fatalf("raw source changed at byte %d", len(src))
	}
}

func (d *delivery) finish(t *testing.T, src []byte) {
	t.Helper()
	want := marksani.Snapshot{Committed: marksani.Render(src), Final: true}
	if !strings.HasPrefix(want.Committed, d.committed) || d.html.Finish() != want {
		t.Fatal("final HTML disagreed with batch")
	}
	if d.html.Finish() != want || d.html.Snapshot() != want {
		t.Fatal("final HTML changed or disagreed with batch")
	}
	if !d.accept(d.blocks.Finish(), src, true) {
		t.Fatal("final blocks disagreed with batch")
	}
	for _, p := range []marksani.Patch{d.blocks.Finish(), d.blocks.Preview()} {
		if len(p.Sealed) != 0 || !d.accept(p, src, true) {
			t.Fatal("finished stream delivered content again")
		}
	}
	d.checkSource(t, src)
}

func TestDeliveryRejectsLostOrRepeatedSeal(t *testing.T) {
	src := []byte("one\n\ntwo\n\ntail")
	var stream marksani.BlockStream
	writeChunk(t, &stream, src)
	p := stream.Preview()
	var control delivery
	if len(p.Sealed) != 2 || !control.accept(p, src, false) {
		t.Fatal("expected two seals in one preview")
	}
	var dropped, repeated delivery
	original := p.Sealed
	p.Sealed = original[1:]
	if dropped.accept(p, src, false) {
		t.Fatal("missed a lost seal")
	}
	p.Sealed = slices.Concat(original[:1], original)
	if repeated.accept(p, src, false) {
		t.Fatal("missed a repeated seal")
	}
}
