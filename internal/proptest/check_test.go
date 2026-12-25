// Copyright 2026 The Marksani Authors
// SPDX-License-Identifier: Apache-2.0

package proptest

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const window = 32

func lines(chunks [][]byte, emit func(Snapshot)) {
	var source []byte
	var s Snapshot
	var revision uint64
	start := 0
	block := func(end int, kind string) Block {
		raw := string(source[start:end])
		return Block{ID{1, start}, start, end, kind, string(bytes.ToValidUTF8(source[start:end], []byte("\ufffd"))), raw}
	}
	commit := func(end int) {
		s.Committed = append(s.Committed, block(end, "line"))
		start = end
	}
	patch := func(end int, final bool) {
		s.Patches = append(s.Patches, Patch{1, revision, revision + 1, end, final})
		revision++
	}
	for _, chunk := range chunks {
		s.Patches = nil
		base := len(source)
		source = append(source, chunk...)
		for i, b := range chunk {
			s.Work++
			end := base + i + 1
			if b == '\n' || end-start == window {
				commit(end)
				patch(end, false)
			}
		}
		s.Tail = nil
		if start < len(source) {
			s.Tail = []Block{block(len(source), "preview")}
			patch(len(source), false)
		}
		emit(s)
	}
	if start < len(source) {
		commit(len(source))
	}
	s.Tail = nil
	s.Patches = nil
	patch(len(source), true)
	emit(s)
}

func buffered(chunks [][]byte, emit func(Snapshot)) {
	lines(chunks, func(s Snapshot) {
		if len(s.Patches) > 0 && s.Patches[len(s.Patches)-1].Final {
			emit(s)
			return
		}
		s.Tail = slices.Concat(s.Committed, s.Tail)
		s.Committed = nil
		emit(s)
	})
}

func mutate(change func(*Snapshot)) Render {
	return func(chunks [][]byte, emit func(Snapshot)) {
		lines(chunks, func(s Snapshot) {
			change(&s)
			emit(s)
		})
	}
}

func delayed(chunks [][]byte, emit func(Snapshot)) {
	if len(chunks) > 1 {
		buffered(chunks, emit)
		return
	}
	lines(chunks, emit)
}

func incomplete(chunks [][]byte, emit func(Snapshot)) {
	lines(chunks, func(s Snapshot) {
		if len(s.Patches) == 0 || !s.Patches[len(s.Patches)-1].Final {
			emit(s)
		}
	})
}

var lineValues = Values(func(raw, _ string) string { return strings.ToValidUTF8(raw, "\ufffd") })

var properties = map[string]Property{
	"determinism":  Determinism,
	"stability":    Stability,
	"convergence":  Convergence,
	"totality":     Totality,
	"losslessness": Losslessness,
	"boundedness":  Boundedness(4, 8),
	"progress":     Progress(window),
	"values":       lineValues,
}

func TestLines(t *testing.T) {
	CheckProgress(t, lines, window)
	for name, p := range properties {
		t.Run(name, func(t *testing.T) { Check(t, lines, p) })
	}
}

func TestRejectsFaults(t *testing.T) {
	faults := map[string]struct {
		property Property
		render   Render
	}{
		"multiple tails": {Losslessness, buffered},
		"wrong value": {lineValues, mutate(func(s *Snapshot) {
			for i := range s.Committed {
				s.Committed[i].Value = "wrong"
			}
		})},
		"cut":         {Determinism, delayed},
		"whole":       {Convergence, delayed},
		"missing EOF": {Totality, incomplete},
		"panic": {Totality, func(chunks [][]byte, emit func(Snapshot)) {
			if bytes.Contains(bytes.Join(chunks, nil), []byte{0}) {
				panic("NUL")
			}
			lines(chunks, emit)
		}},
		"buffer to EOF": {Progress(window), buffered},
		"quadratic":     {Boundedness(4, 8), mutate(func(s *Snapshot) { s.Work *= s.Work })},
		"uncounted":     {Boundedness(4, 8), mutate(func(s *Snapshot) { s.Work = 0 })},
		"stale base": {Losslessness, mutate(func(s *Snapshot) {
			if len(s.Patches) > 0 {
				s.Patches[0].Base = 0
			}
		})},
	}
	for name, f := range faults {
		t.Run(name, func(t *testing.T) { reject(t, f.property, f.render) })
	}
}

func reject(t *testing.T, p Property, r Render) {
	t.Helper()
	for _, prefix := range []string{"a\n\nb\n", "```\n雪\n```\n"} {
		c := Case{[]byte(prefix + "\x00\xff" + "abcdefghijklmnopqrstuvwxyz0123456789"), []byte{1}, nil}
		if err := p(r, c); err == nil {
			t.Fatal("fault escaped detection")
		} else {
			t.Log(err)
		}
		reduced := Shrink(p, r, c)
		if len(reduced.Source) >= len(c.Source) || p(r, reduced) == nil {
			t.Fatalf("failed to reduce counterexample: %#v", reduced)
		}
	}
}

func TestPreviewAtSharedBoundary(t *testing.T) {
	render := func(chunks [][]byte, emit func(Snapshot)) {
		lines(chunks, func(s Snapshot) {
			if len(chunks[0]) == 1 && len(s.Tail) > 0 && s.Tail[0].End == 2 {
				s.Tail[0].Value = "wrong"
			}
			emit(s)
		})
	}
	for _, source := range []string{"ab", "abc"} {
		c := Case{Source: []byte(source), A: []byte{0, 1, 1}, B: []byte{0, 0, 1}}
		if err := Determinism(render, c); err == nil || !strings.Contains(err.Error(), "preview at byte 2") {
			t.Fatalf("%q: expected preview mismatch, got %v", source, err)
		}
	}
}

func TestShrinkRevisitsSource(t *testing.T) {
	mutant := func(chunks [][]byte, emit func(Snapshot)) {
		if len(chunks) == 1 && bytes.Contains(chunks[0], []byte("z")) || len(chunks) > 1 && bytes.Equal(bytes.Join(chunks, nil), []byte("xz")) {
			return
		}
		lines(chunks, emit)
	}
	c := Shrink(Totality, mutant, Case{Source: []byte("xz"), A: []byte{1}})
	if string(c.Source) != "z" || len(c.A) != 0 || Totality(mutant, c) == nil {
		t.Fatalf("not minimal: %#v", c)
	}
}

func TestHiddenAllocation(t *testing.T) {
	mutant := func(chunks [][]byte, emit func(Snapshot)) {
		scratch := make([]byte, 16<<20)
		lines(chunks, emit)
		runtime.KeepAlive(scratch)
	}
	err := Boundedness(4, 8)(mutant, Case{Source: []byte("x")})
	if err == nil || !strings.Contains(err.Error(), "allocation budget") {
		t.Fatalf("hidden allocation: %v", err)
	}
}

func TestLoopDeadline(t *testing.T) {
	if os.Getenv("MARKSANI_LOOP_CHILD") == "1" {
		_ = Totality(func([][]byte, func(Snapshot)) {
			for {
				runtime.Gosched()
			}
		}, Case{})
		return
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "test", "-count=1", "-timeout=6s", "-run=^TestLoopDeadline$", ".")
	cmd.Env = append(os.Environ(), "MARKSANI_LOOP_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err == nil || !bytes.Contains(out, []byte("renderer deadline exceeded")) {
		t.Fatalf("watchdog failed: %v: %s", err, out)
	}
}

func TestSealedFaults(t *testing.T) {
	for name, change := range map[string]func(*Snapshot){
		"shrink":  func(s *Snapshot) { s.Committed = nil },
		"reorder": func(s *Snapshot) { slices.Reverse(s.Committed) },
		"rewrite": func(s *Snapshot) { s.Committed[0].Value += "!" },
	} {
		t.Run(name, func(t *testing.T) {
			reject(t, Stability, mutate(func(s *Snapshot) {
				if len(s.Committed) >= 2 && len(s.Tail) > 0 {
					change(s)
				}
			}))
		})
	}
}

func TestCoverageFaults(t *testing.T) {
	for name, change := range map[string]func(*Block){
		"gap":          func(b *Block) { b.Start++ },
		"overlap":      func(b *Block) { b.Start-- },
		"empty":        func(b *Block) { b.End = b.Start },
		"display copy": func(b *Block) { b.Copy = b.Value },
		"identity":     func(b *Block) { b.ID.Generation++ },
	} {
		t.Run(name, func(t *testing.T) {
			reject(t, Losslessness, mutate(func(s *Snapshot) {
				if len(s.Tail) > 0 && s.Tail[0].Start > 0 && s.Tail[0].End-s.Tail[0].Start > 1 {
					change(&s.Tail[0])
				}
			}))
		})
	}
}

func FuzzLines(f *testing.F) {
	Fuzz(f, lines, Determinism, Stability, Convergence, Totality, Losslessness, Boundedness(4, 8), lineValues, Progress(window))
}
