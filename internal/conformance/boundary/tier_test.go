package boundary

import (
	"bytes"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
)

var unlimited = New(0)

func init() {
	Register(Candidate{Name: "reference", New: func() Scanner { return Reference(unlimited) }})
	Register(Candidate{Name: "never commits", New: func() Scanner { return &never{} }})
}

type never struct{ source []byte }

func (n *never) Feed(p []byte) ([]int, error) {
	n.source = append(n.source, p...)
	return nil, nil
}

func (n *never) Finish() ([]int, error) {
	if len(n.source) == 0 {
		return nil, nil
	}
	return []int{len(n.source)}, nil
}

func TestTier1(t *testing.T) {
	judgeRegistered(t, CheckOptions{Ideal: true}, tierDepth(t))
}

func TestTier2(t *testing.T) {
	judgeRegistered(t, CheckOptions{Adversarial: true, Ideal: true}, tierDepth(t))
}

func tierDepth(t *testing.T) int {
	t.Helper()
	set := os.Getenv("MARKSANI_BOUNDARY_DEPTH")
	depth, err := strconv.Atoi(set)
	if set != "" && err != nil {
		t.Fatalf("MARKSANI_BOUNDARY_DEPTH %q: %v", set, err)
	}
	return max(depth, 2)
}

func judgeRegistered(t *testing.T, options CheckOptions, depth int) {
	t.Helper()
	sessions := TierSessions(depth)
	for _, c := range registered() {
		rep := unlimited.Check(c.New, sessions, options)
		if rep.Cost < rep.Ideal {
			t.Errorf("%s: cost %d undercuts the ideal %d", c.Name, rep.Cost, rep.Ideal)
		}
		if len(rep.Failures) == 0 {
			t.Logf("%s: %d sessions, %d cuts, cost %d, ideal %d, worst %d", c.Name, rep.Sessions, rep.Cuts, rep.Cost, rep.Ideal, rep.Worst)
			continue
		}
		w, err := Shrink(unlimited, c.New, rep.Failures[0])
		if err != nil {
			t.Fatalf("%s: %d failures, first %#v does not replay: %v", c.Name, len(rep.Failures), rep.Failures[0], err)
		}
		t.Errorf("%s: %d failures, first minimized %#v", c.Name, len(rep.Failures), w)
	}
}

func TestNeverCommitsPassesWithTheWorstCost(t *testing.T) {
	rep := unlimited.Check(func() Scanner { return &never{} }, TierSessions(1), CheckOptions{Adversarial: true, Ideal: true})
	if len(rep.Failures) > 0 {
		t.Fatalf("a scanner that commits only at EOF fails: %#v", rep.Failures[0])
	}
	if rep.Cost != rep.Worst {
		t.Fatalf("cost %d, want the worst %d", rep.Cost, rep.Worst)
	}
	if rep.Cost <= rep.Ideal {
		t.Fatalf("worst cost %d does not exceed the ideal %d", rep.Cost, rep.Ideal)
	}
}

func TestCostsByHand(t *testing.T) {
	source := []byte("a\n\nb\n")
	for _, tc := range []struct {
		name    string
		session Session
		cost    int
	}{
		{"one byte at a time", ByteByByte(source), 4},
		{"one feed", Whole(source), 10},
		{"split after the blank line", SplitAt(source, 3), 4},
		{"split inside b", SplitAt(source, 4), 7},
	} {
		rep := unlimited.Check(func() Scanner { return Reference(unlimited) }, []Session{tc.session}, CheckOptions{Adversarial: true, Ideal: true})
		if rep.Cost != tc.cost || rep.Ideal != tc.cost || rep.Worst != 10 {
			t.Errorf("%s: cost %d, ideal %d, worst %d; want %d, %d, 10", tc.name, rep.Cost, rep.Ideal, rep.Worst, tc.cost, tc.cost)
		}
	}
}

func TestSlowScannerIsOnlyACost(t *testing.T) {
	sessions := EverySplit([]byte("[t](dest)\n\nprose line\n\nmore prose\n\n"))
	early := unlimited.Check(func() Scanner { return Reference(unlimited) }, sessions, CheckOptions{Adversarial: true, Ideal: true})
	late := unlimited.Check(func() Scanner { return &pinner{} }, sessions, CheckOptions{Adversarial: true, Ideal: true})
	if len(early.Failures) > 0 || len(late.Failures) > 0 {
		t.Fatalf("waiting for the window after an inline link fails: %#v", late.Failures)
	}
	if early.Cost != early.Ideal || late.Cost <= early.Cost {
		t.Fatalf("waiting for the window costs %d, committing early costs %d, ideal %d", late.Cost, early.Cost, early.Ideal)
	}
}

type pinner struct {
	lines
	last int
}

func (p *pinner) Feed(chunk []byte) ([]int, error) {
	if i := bytes.IndexByte(chunk, '['); i >= 0 {
		p.last = len(p.buf) + i
	}
	p.after = func(t *lines, line string) bool { return atBlank(line) && t.scanned-p.last >= 16 }
	return p.lines.Feed(chunk)
}

func TestFamilyRefutesEveryUnsafeCut(t *testing.T) {
	groups := slices.Concat(familyGroups(), [][]Session{TierSessions(tierDepth(t))})
	assertNoGaps(t, "every line end", func() Scanner { return &feedEnd{} }, groups)
	for residue := range probeStride {
		assertNoGaps(t, fmt.Sprintf("fed byte %d", residue), func() Scanner { return &everyByte{residue: residue} }, groups)
	}
}

func assertNoGaps(t *testing.T, name string, new func() Scanner, groups [][]Session) {
	t.Helper()
	for _, group := range groups {
		if gaps := restOnlyFailures(new, group); len(gaps) > 0 {
			t.Errorf("%s: only the rest of the document refutes a cut; the suffix family needs a member: %#v", name, gaps[0])
		}
	}
}

const probeStride = 16

type everyByte struct {
	seen    int
	residue int
}

func (e *everyByte) Feed(p []byte) ([]int, error) {
	e.seen += len(p)
	if e.seen == 0 || e.seen%probeStride != e.residue {
		return nil, nil
	}
	return []int{e.seen}, nil
}

func (e *everyByte) Finish() ([]int, error) { return nil, nil }

func restOnlyFailures(new func() Scanner, group []Session) []Witness {
	var gaps []Witness
	for _, w := range unlimited.Check(new, group, CheckOptions{Adversarial: true}).Failures {
		if w.Suffix == restName {
			gaps = append(gaps, w)
		}
	}
	return gaps
}

func familyGroups() [][]Session {
	var groups [][]Session
	for _, c := range HardCases() {
		groups = append(groups, Sessions(Document{Name: c.Name, Lines: strings.Split(strings.TrimSuffix(c.Source, "\n"), "\n")}, LF))
	}
	for d := range Sequences(2, Templates()) {
		groups = append(groups, Sessions(d, LF))
	}
	for d := range Sequences(1, Constructs()) {
		for _, w := range everyWrapper {
			groups = append(groups, Sessions(d.Nest(w), LF))
		}
	}
	return groups
}
