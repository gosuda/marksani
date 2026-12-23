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

// defaultTierDepth is used when MARKSANI_BOUNDARY_DEPTH is unset.
const defaultTierDepth = 3

// maxTierDepth is the largest accepted MARKSANI_BOUNDARY_DEPTH value.
const maxTierDepth = 6

// tierBatchSize is the most sessions forEachTierBatch passes to one Check at a time.
const tierBatchSize = 65536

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
	set, ok := os.LookupEnv("MARKSANI_BOUNDARY_DEPTH")
	if !ok {
		return defaultTierDepth
	}
	depth, err := strconv.Atoi(set)
	if err != nil {
		t.Fatalf("MARKSANI_BOUNDARY_DEPTH %q: %v", set, err)
	}
	if depth < 0 || depth > maxTierDepth {
		t.Fatalf("MARKSANI_BOUNDARY_DEPTH %q: outside 0..%d", set, maxTierDepth)
	}
	return depth
}

func judgeRegistered(t *testing.T, options CheckOptions, depth int) {
	t.Helper()
	for _, c := range registered() {
		var totalSessions, totalCuts, totalCost, totalIdeal, totalWorst int
		var totalFailures int
		var firstFailure *Witness
		forEachTierBatch(depth, func(batch []Session) {
			rep := unlimited.Check(c.New, batch, options)
			totalSessions += rep.Sessions
			totalCuts += rep.Cuts
			totalCost += rep.Cost
			totalIdeal += rep.Ideal
			totalWorst += rep.Worst
			totalFailures += len(rep.Failures)
			if firstFailure == nil && len(rep.Failures) > 0 {
				first := rep.Failures[0]
				firstFailure = &first
			}
		})
		if totalCost < totalIdeal {
			t.Errorf("%s: cost %d undercuts the ideal %d", c.Name, totalCost, totalIdeal)
		}
		if firstFailure == nil {
			t.Logf("%s: depth %d, %d sessions, %d cuts, cost %d, ideal %d, worst %d", c.Name, depth, totalSessions, totalCuts, totalCost, totalIdeal, totalWorst)
			continue
		}
		w, err := Shrink(unlimited, c.New, *firstFailure)
		if err != nil {
			t.Fatalf("%s: %d failures, first %#v does not replay: %v", c.Name, totalFailures, *firstFailure, err)
		}
		t.Errorf("%s: %d failures, first minimized %#v", c.Name, totalFailures, w)
	}
}

// forEachTierBatch calls fn with successive batches of at most tierBatchSize
// sessions from TierSessions(depth), preserving its order.
func forEachTierBatch(depth int, fn func(batch []Session)) {
	batch := make([]Session, 0, tierBatchSize)
	add := func(d Document, endings ...Ending) {
		for _, s := range Sessions(d, endings...) {
			batch = append(batch, s)
			if len(batch) == tierBatchSize {
				fn(batch)
				batch = make([]Session, 0, tierBatchSize)
			}
		}
	}
	for d := range Sequences(depth, Templates()) {
		add(d, LF, CRLF)
		if depth == 1 {
			add(d, CR, Mixed, Open)
		}
	}
	for d := range Sequences(1, slices.Concat(Templates(), Constructs())) {
		add(d, LF, CRLF)
		for _, w := range everyWrapper[1:] {
			add(d.Nest(w), LF)
		}
	}
	if len(batch) > 0 {
		fn(batch)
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

// TestTierSessionCounts pins the exact session totals of every tier depth so
// a generator change cannot silently shrink coverage. Depth 6 is the plan
// requirement: 12,204,241 documents of zero to six template lines, giving
// 489,738,761 LF-only sessions and 1,051,835,164 sessions in TierSessions.
func TestTierSessionCounts(t *testing.T) {
	want := []int{4508, 11014, 161539, 3138289, 58572664, 1051835164}
	for depth := 1; depth <= maxTierDepth; depth++ {
		if got := countTierSessions(depth); got != want[depth-1] {
			t.Errorf("depth %d: %d sessions, want %d", depth, got, want[depth-1])
		}
	}
	for depth := 1; depth <= 2; depth++ {
		if got, built := countTierSessions(depth), len(TierSessions(depth)); got != built {
			t.Errorf("depth %d: counted %d sessions, TierSessions builds %d", depth, got, built)
		}
	}
}

// countTierSessions counts TierSessions(depth) without materializing it: for
// each ending it convolves template line lengths by line count, then applies
// the byte length Document.Bytes gives that ending.
func countTierSessions(depth int) int {
	endings := []Ending{LF, CRLF}
	if depth == 1 {
		endings = append(endings, CR, Mixed, Open)
	}
	return countTemplateSessions(depth, endings) + countConstructSessions()
}

func countTemplateSessions(depth int, endings []Ending) int {
	byLines := []map[int]int{{0: 1}}
	for k := 1; k <= depth; k++ {
		next := map[int]int{}
		for sum, count := range byLines[k-1] {
			for _, tpl := range Templates() {
				next[sum+len(tpl.Line)] += count
			}
		}
		byLines = append(byLines, next)
	}
	total := 0
	for _, e := range endings {
		for k, sums := range byLines {
			for sum, count := range sums {
				total += count * everySplitCount(tierByteLen(sum, k, e))
			}
		}
	}
	return total
}

func tierByteLen(sum, lines int, e Ending) int {
	n := sum
	for i := 0; i < lines-1; i++ {
		n += len(e.terminator(i))
	}
	if lines > 0 && e != Open {
		n += len(e.terminator(lines - 1))
	}
	return n
}

func countConstructSessions() int {
	total := 0
	for d := range Sequences(1, slices.Concat(Templates(), Constructs())) {
		total += everySplitCount(len(d.Bytes(LF))) + everySplitCount(len(d.Bytes(CRLF)))
		for _, w := range everyWrapper[1:] {
			total += everySplitCount(len(d.Nest(w).Bytes(LF)))
		}
	}
	return total
}

// everySplitCount is len(EverySplit(src)) for a source of n bytes.
func everySplitCount(n int) int {
	if n == 0 {
		return 2
	}
	return n + 1
}
