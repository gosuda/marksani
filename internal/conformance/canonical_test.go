package conformance_test

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

type clientView struct {
	generation string
	revision   uint64
	through    int
	sealed     []marksani.Block
	tail       []marksani.Block
	final      bool
}

func (v *clientView) apply(p marksani.Patch) error {
	switch {
	case v.final:
		return fmt.Errorf("patch after final: %+v", p)
	case p.Generation != v.generation:
		return fmt.Errorf("generation %q, want %q", p.Generation, v.generation)
	case p.Base != v.revision:
		return fmt.Errorf("base gap: patch base %d, applied revision %d", p.Base, v.revision)
	case p.Revision != p.Base+1:
		return fmt.Errorf("revision %d is not base %d plus one", p.Revision, p.Base)
	case p.Through < v.through:
		return fmt.Errorf("through %d decreases from %d", p.Through, v.through)
	case p.Final && len(p.Tail) != 0:
		return fmt.Errorf("final patch carries a tail")
	}
	v.sealed = append(v.sealed, p.Sealed...)
	v.tail = p.Tail
	v.revision, v.through, v.final = p.Revision, p.Through, p.Final
	return nil
}

func (v *clientView) blocks() []marksani.Block {
	return append(slices.Clone(v.sealed), v.tail...)
}

func runStream(t *testing.T, src []byte, chunks [][]byte, generation string) ([]marksani.Block, []marksani.Patch) {
	t.Helper()
	return runChunks(t, src, chunks, false, generation)
}

func runStreamPreviewed(t *testing.T, src []byte, chunks [][]byte, generation string) ([]marksani.Block, []marksani.Patch) {
	t.Helper()
	return runChunks(t, src, chunks, true, generation)
}

func runChunks(t *testing.T, src []byte, chunks [][]byte, previewEach bool, generation string) ([]marksani.Block, []marksani.Patch) {
	t.Helper()
	var patches []marksani.Patch
	stream := marksani.NewStream(generation, bytes.NewReader(src), func(p marksani.Patch) error {
		patches = append(patches, p)
		return nil
	})
	call := func(name string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for _, chunk := range chunks {
		call("Feed", stream.Feed(chunk))
		if previewEach {
			call("Preview", stream.Preview())
		}
	}
	call("Finish", stream.Finish())
	view := &clientView{generation: generation}
	for _, p := range patches {
		if err := view.apply(p); err != nil {
			t.Fatalf("applying delivered patch: %v", err)
		}
	}
	if !view.final || view.through != len(src) || len(view.tail) != 0 {
		t.Fatalf("final view through=%d final=%v tail=%d, source %d bytes", view.through, view.final, len(view.tail), len(src))
	}
	return view.sealed, patches
}

func canonicalString(blocks []marksani.Block) string {
	var b strings.Builder
	writeBlocks(&b, blocks)
	return b.String()
}

func writeBlocks(b *strings.Builder, blocks []marksani.Block) {
	for _, block := range blocks {
		writeBlock(b, block)
	}
}

func writeBlock(b *strings.Builder, block marksani.Block) {
	fmt.Fprintf(b, "%s(id=%q span=%d:%d level=%d start=%d tight=%v task=%q lang=%q fence=%q align=%q forced=%v diag=[",
		block.Kind, block.ID, block.Span.Start, block.Span.End, block.Level, block.StartNumber,
		block.Tight, block.Task, block.Language, block.Fence, block.Align, forced(block))
	for _, d := range block.Diagnostics {
		fmt.Fprintf(b, "%d:%d=%q;", d.Span.Start, d.Span.End, d.Reason)
	}
	b.WriteString("] runs=[")
	for _, r := range block.Runs {
		writeRun(b, r)
	}
	b.WriteString("] children=[")
	writeBlocks(b, block.Children)
	b.WriteString("])")
}

func writeRun(b *strings.Builder, r marksani.Run) {
	fmt.Fprintf(b, "(%s span=%d:%d body=%v text=%q style=%d link=%q title=%q img=%q lstart=%d disp=%v grade=%d reason=%q)",
		r.Kind, r.Span.Start, r.Span.End, r.Body, r.Text, r.Style, r.Link, r.Title, r.ImageURL, r.LinkStart, r.Display, r.Grade, r.Reason)
}

func forced(block marksani.Block) bool {
	for _, d := range block.Diagnostics {
		if d.Reason == marksani.ReasonRegionLimit {
			return true
		}
	}
	return false
}

func contentBlocks(blocks []marksani.Block) []marksani.Block {
	var out []marksani.Block
	for _, b := range blocks {
		if b.Kind != marksani.Trivia {
			out = append(out, b)
		}
	}
	return out
}

func projectedText(block marksani.Block) string {
	var b strings.Builder
	writeProjected(&b, block)
	return b.String()
}

func writeProjected(b *strings.Builder, block marksani.Block) {
	for _, r := range block.Runs {
		b.WriteString(r.Text)
	}
	for _, c := range block.Children {
		writeProjected(b, c)
	}
}

func walkRuns(blocks []marksani.Block, visit func(marksani.Run)) {
	for _, b := range blocks {
		for _, r := range b.Runs {
			visit(r)
		}
		walkRuns(b.Children, visit)
	}
}

func walkBlocks(blocks []marksani.Block, visit func(marksani.Block)) {
	for _, b := range blocks {
		visit(b)
		walkBlocks(b.Children, visit)
	}
}

func TestCanonicalDistinguishesFields(t *testing.T) {
	base := []marksani.Block{{
		ID: "g#0", Kind: marksani.Paragraph, Span: marksani.Span{Start: 0, End: 9},
		Runs: []marksani.Run{{
			Kind: marksani.Text, Span: marksani.Span{Start: 1, End: 4}, Text: "see",
			Style: marksani.Linked, Link: "https://example.org/page", LinkStart: 0,
			Grade: marksani.Exact,
		}},
	}}
	want := canonicalString(base)
	variants := map[string]func([]marksani.Block){
		"link": func(bs []marksani.Block) { bs[0].Runs[0].Link = "https://example.org/other" },
		"title": func(bs []marksani.Block) {
			bs[0].Runs[0].Title = "T"
		},
		"span": func(bs []marksani.Block) { bs[0].Span.End = 10 },
		"runspan": func(bs []marksani.Block) {
			bs[0].Runs[0].Span.End = 5
		},
		"id":    func(bs []marksani.Block) { bs[0].ID = "g#1" },
		"grade": func(bs []marksani.Block) { bs[0].Runs[0].Grade = marksani.High },
		"reason": func(bs []marksani.Block) {
			bs[0].Runs[0].Reason = marksani.ReasonIncompleteLink
		},
		"text": func(bs []marksani.Block) { bs[0].Runs[0].Text = "sea" },
		"style": func(bs []marksani.Block) {
			bs[0].Runs[0].Style = marksani.Linked | marksani.Strong
		},
		"kind": func(bs []marksani.Block) { bs[0].Kind = marksani.Heading },
		"forced": func(bs []marksani.Block) {
			bs[0].Diagnostics = []marksani.Diagnostic{{Span: marksani.Span{Start: 0, End: 9}, Reason: marksani.ReasonRegionLimit}}
		},
		"linkstart": func(bs []marksani.Block) { bs[0].Runs[0].LinkStart = 3 },
	}
	for name, mutate := range variants {
		t.Run(name, func(t *testing.T) {
			clone := []marksani.Block{{
				ID: base[0].ID, Kind: base[0].Kind, Span: base[0].Span,
				Runs: append([]marksani.Run{}, base[0].Runs...),
			}}
			mutate(clone)
			if got := canonicalString(clone); got == want {
				t.Fatalf("canonical comparison ignores %s:\n%s", name, got)
			}
		})
	}
}
