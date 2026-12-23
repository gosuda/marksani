package main

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"github.com/gosuda/marksani"
)

type patchLog struct{ patches []marksani.Patch }

func (l *patchLog) sink(patch marksani.Patch) error {
	l.patches = append(l.patches, patch)
	return nil
}

func sealedBlocks(patches []marksani.Patch) []marksani.Block {
	var blocks []marksani.Block
	for _, patch := range patches {
		blocks = append(blocks, patch.Sealed...)
	}
	return blocks
}

func checkPatchChain(t *testing.T, generation string, patches []marksani.Patch) {
	t.Helper()
	for i, patch := range patches {
		if patch.Generation != generation || patch.Base != uint64(i) || patch.Revision != uint64(i)+1 {
			t.Fatalf("patch %d = generation %q base %d revision %d", i, patch.Generation, patch.Base, patch.Revision)
		}
	}
}

func checkTiling(t *testing.T, generation string, length int, blocks []marksani.Block) {
	t.Helper()
	at := 0
	for _, block := range blocks {
		if block.Span.Start != at {
			t.Fatalf("block %s starts at %d, want %d", block.ID, block.Span.Start, at)
		}
		if want := fmt.Sprintf("%s#%d", generation, block.Span.Start); block.ID != want {
			t.Fatalf("block ID = %q, want %q", block.ID, want)
		}
		at = block.Span.End
	}
	if at != length {
		t.Fatalf("sealed blocks end at %d, want %d", at, length)
	}
}

func TestRunWholeFeed(t *testing.T) {
	var out bytes.Buffer
	if err := run(&out); err != nil {
		t.Fatal(err)
	}
	want := "walk:1#0 heading {0 7}\nwalk:1#7 trivia {7 8}\nwalk:1#8 paragraph {8 28}\n"
	if out.String() != want {
		t.Fatalf("run output = %q, want %q", out.String(), want)
	}
}

func TestWholeFeedFinish(t *testing.T) {
	text := []byte("# Walk\n\nTake the **train**.\n")
	log := &patchLog{}
	stream := marksani.NewStream("consumer:1", bytes.NewReader(text), log.sink)
	if err := stream.Feed(text); err != nil {
		t.Fatal(err)
	}
	if err := stream.Finish(); err != nil {
		t.Fatal(err)
	}
	checkPatchChain(t, "consumer:1", log.patches)
	checkTiling(t, "consumer:1", len(text), sealedBlocks(log.patches))
	last := log.patches[len(log.patches)-1]
	if !last.Final || last.Through != len(text) {
		t.Fatalf("last patch = final %v through %d, want final through %d", last.Final, last.Through, len(text))
	}
	if err := stream.Feed(text); !errors.Is(err, marksani.ErrFinished) {
		t.Fatalf("Feed after Finish = %v, want ErrFinished", err)
	}
	if err := stream.Preview(); !errors.Is(err, marksani.ErrFinished) {
		t.Fatalf("Preview after Finish = %v, want ErrFinished", err)
	}
}

func TestChunkedPreviewMatchesWholeFeed(t *testing.T) {
	text := []byte("# Walk\n\n- 지도\n- 차\n\nTake the **train**.\n")
	whole := &patchLog{}
	wholeStream := marksani.NewStream("consumer:2", bytes.NewReader(text), whole.sink)
	if err := wholeStream.Feed(text); err != nil {
		t.Fatal(err)
	}
	if err := wholeStream.Finish(); err != nil {
		t.Fatal(err)
	}

	midRune := bytes.Index(text, []byte("도")) + 1
	chunks := [][]byte{text[:3], text[3:midRune], text[midRune : midRune+9], text[midRune+9:]}
	log := &patchLog{}
	stream := marksani.NewStream("consumer:2", bytes.NewReader(text), log.sink)
	for _, chunk := range chunks {
		if err := stream.Feed(chunk); err != nil {
			t.Fatal(err)
		}
		if err := stream.Preview(); err != nil {
			t.Fatal(err)
		}
	}
	previews := 0
	for _, patch := range log.patches {
		if !patch.Final {
			previews++
		}
	}
	if previews == 0 {
		t.Fatal("chunked feeds and previews delivered no live patch")
	}
	if err := stream.Finish(); err != nil {
		t.Fatal(err)
	}
	checkPatchChain(t, "consumer:2", log.patches)
	checkTiling(t, "consumer:2", len(text), sealedBlocks(log.patches))

	want, got := sealedBlocks(whole.patches), sealedBlocks(log.patches)
	if len(got) != len(want) {
		t.Fatalf("chunked sealed %d blocks, whole feed %d", len(got), len(want))
	}
	for i := range want {
		if got[i].ID != want[i].ID || got[i].Kind != want[i].Kind || got[i].Span != want[i].Span {
			t.Fatalf("block %d = %s %s %v, want %s %s %v", i, got[i].ID, got[i].Kind, got[i].Span, want[i].ID, want[i].Kind, want[i].Span)
		}
	}
}

type failStore struct {
	data []byte
	err  error
}

func (s failStore) ReadAt(p []byte, off int64) (int, error) {
	if off >= 8 {
		return 0, s.err
	}
	return copy(p, s.data[off:]), nil
}

func TestSourceFailure(t *testing.T) {
	text := []byte("# Walk\n\nTake the **train**.\n")
	lost := errors.New("journal truncated")
	stream := marksani.NewStream("consumer:3", failStore{text, lost}, func(marksani.Patch) error { return nil })
	if err := stream.Feed(text); err != nil {
		t.Fatalf("Feed over the readable prefix = %v, want nil", err)
	}
	err := stream.Finish()
	if !errors.Is(err, marksani.ErrSource) || !errors.Is(err, marksani.ErrFailed) || !errors.Is(err, lost) {
		t.Fatalf("Finish err = %v, want ErrSource wrapping the host error", err)
	}
	if again := stream.Preview(); !errors.Is(again, lost) || errors.Is(again, marksani.ErrFinished) {
		t.Fatalf("Preview after failure = %v, want the same source failure", again)
	}
	if again := stream.Finish(); !errors.Is(again, lost) {
		t.Fatalf("second Finish after failure = %v, want the same source failure", again)
	}
}

func TestSinkFailure(t *testing.T) {
	text := []byte("# A short walk\n\n")
	busy := errors.New("display busy")
	calls := 0
	stream := marksani.NewStream("consumer:4", bytes.NewReader(text), func(marksani.Patch) error {
		calls++
		return busy
	})
	err := stream.Feed(text)
	if !errors.Is(err, marksani.ErrSink) || !errors.Is(err, marksani.ErrFailed) || !errors.Is(err, busy) {
		t.Fatalf("Feed err = %v, want ErrSink wrapping the host error", err)
	}
	if again := stream.Finish(); !errors.Is(again, busy) {
		t.Fatalf("Finish after failure = %v, want the same sink failure", again)
	}
	if calls != 1 {
		t.Fatalf("sink calls = %d, want 1", calls)
	}
}
