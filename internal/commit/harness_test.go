package commit_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/proptest"
)

type dollars struct{}

func (dollars) Opens(line string) (string, bool) {
	switch line {
	case "$$":
		return "$$", true
	case `\[`:
		return `\]`, true
	}
	return "", false
}

func (dollars) Closes(line, closer string) bool { return line == closer }

func trace(math commit.DisplayMath, chunks [][]byte, emit func(proptest.Snapshot)) []commit.Cut {
	var s commit.Scanner
	s.Math = math
	var cuts []commit.Cut
	var snapshot proptest.Snapshot
	var source []byte
	start := 0
	block := func(end int, kind string) proptest.Block {
		return proptest.Block{ID: proptest.ID{Generation: 1, Offset: start}, Start: start, End: end, Copy: string(source[start:end]), Kind: kind}
	}
	record := func(c commit.Cut) {
		cuts = append(cuts, c)
		if !c.Deferred && c.End > start {
			snapshot.Committed = append(snapshot.Committed, block(c.End, fmt.Sprint(c)))
			start = c.End
		}
	}
	for i, chunk := range append(chunks, nil) {
		source = append(source, chunk...)
		final := i == len(chunks)
		if final {
			s.Finish(record)
		} else {
			s.Feed(chunk, record)
		}
		snapshot.Work = s.Work()
		snapshot.Tail = nil
		if start < len(source) {
			snapshot.Tail = []proptest.Block{block(len(source), "pending")}
		}
		snapshot.Patches = []proptest.Patch{{Generation: 1, Base: uint64(i), Revision: uint64(i + 1), Through: len(source), Final: final}}
		emit(snapshot)
	}
	return cuts
}

func verify(t *testing.T, math commit.DisplayMath, source string) []commit.Cut {
	t.Helper()
	var cuts []commit.Cut
	render := func(chunks [][]byte, emit func(proptest.Snapshot)) {
		got := trace(math, chunks, emit)
		if cuts != nil && !reflect.DeepEqual(got, cuts) {
			t.Fatalf("changed evidence: %v vs %v", got, cuts)
		}
		cuts = got
	}
	c := proptest.Case{Source: []byte(source), A: []byte{1}, B: []byte{0, 1, 0, 0, 0}}
	if len(source) > 4096 {
		c.A, c.B = make([]byte, 251), nil
		c.A[0] = 1
	}
	for _, property := range []proptest.Property{proptest.Convergence, proptest.Stability, proptest.Losslessness} {
		if err := property(render, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := proptest.Boundedness(128, uint64(1024*len(cuts)))(render, c); err != nil {
		t.Fatal(err)
	}
	return cuts
}

type seal struct {
	cut   commit.Cut
	final bool
}

func scan(math commit.DisplayMath, source string) []seal {
	var s commit.Scanner
	s.Math = math
	var seals []seal
	atEOF := false
	record := func(c commit.Cut) { seals = append(seals, seal{c, atEOF}) }
	s.Feed([]byte(source), record)
	atEOF = true
	s.Finish(record)
	return seals
}

func run(math commit.DisplayMath, source string) []commit.Cut {
	var cuts []commit.Cut
	for _, s := range scan(math, source) {
		cuts = append(cuts, s.cut)
	}
	return cuts
}
