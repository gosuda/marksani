package work_test

import (
	"math"
	"math/bits"
	"slices"
	"testing"

	"github.com/gosuda/marksani/internal/proptest"
	"github.com/gosuda/marksani/internal/work"
)

type operation func(*work.Meter) bool

type witness struct {
	ops    []operation
	stop   int
	reason work.Reason
	spent  uint64
}

type sum struct {
	regions, through int
	spent, allowed   uint64
}

func charge(n int) operation {
	return func(m *work.Meter) bool { return m.Charge(n) }
}

func single() work.Meter {
	var b work.Budget
	return b.Region()
}

func verdict(t *testing.T, what string, got bool, m work.Meter, want work.Reason) {
	t.Helper()
	if got != (want == work.Running) || m.Reason() != want {
		t.Fatalf("%s: accepted %t with reason %v, want %v", what, got, m.Reason(), want)
	}
}

func totals(t *testing.T, b *work.Budget, want sum) {
	t.Helper()
	if b.Regions() != want.regions || b.Bytes() != want.through || b.Spent() != want.spent || b.Allowed() != want.allowed {
		t.Fatalf("budget regions=%d bytes=%d spent=%d allowed=%d, want %d %d %d %d", b.Regions(), b.Bytes(), b.Spent(), b.Allowed(), want.regions, want.through, want.spent, want.allowed)
	}
}

func (w witness) check(t *testing.T, m *work.Meter, n int, accepted bool) {
	t.Helper()
	if n < w.stop {
		if !accepted || m.Reason() != work.Running {
			t.Fatalf("unexpected stop at %d: %v", n, m.Reason())
		}
		return
	}
	w.checkStopped(t, m, n, accepted)
}

func (w witness) checkStopped(t *testing.T, m *work.Meter, n int, accepted bool) {
	t.Helper()
	if accepted || m.Reason() != w.reason || m.Through() != w.stop {
		t.Fatalf("after %d: accepted=%t reason=%v through=%d, want stop %v at %d", n, accepted, m.Reason(), m.Through(), w.reason, w.stop)
	}
	if m.Charge(1) || m.Nodes(math.MaxInt) || m.Reason() != w.reason {
		t.Fatal("retry changed stopped meter")
	}
}

func (w witness) partitions(t *testing.T) {
	t.Helper()
	render := func(chunks [][]byte, emit func(proptest.Snapshot)) {
		var b work.Budget
		m := b.Region()
		n := 0
		for _, chunk := range chunks {
			for range chunk {
				n++
				w.check(t, &m, n, m.Advance() && w.ops[n-1](&m))
			}
			emit(proptest.Snapshot{Work: b.Spent()})
		}
		totals(t, &b, sum{1, w.stop, w.spent, uint64(1024 + 128*max(w.stop, 0))})
		emit(proptest.Snapshot{Work: b.Spent()})
	}
	c := proptest.Case{Source: make([]byte, len(w.ops)), A: make([]byte, len(w.ops))}
	for mask := range 1 << min(5, len(w.ops)) {
		for i := range c.A {
			c.A[i] = byte(mask >> min(i, 4) & 1)
		}
		if err := proptest.Convergence(render, c); err != nil {
			t.Fatalf("mask %b: %v", mask, err)
		}
	}
}

func TestCarry(t *testing.T) {
	witness{[]operation{charge(1151), charge(128), charge(129), charge(129), charge(1)}, 4, work.StepLimit, 1408}.partitions(t)
	witness{[]operation{charge(1152), charge(math.MaxInt), charge(0)}, 2, work.StepLimit, 1152}.partitions(t)
}

func TestNegativeCounts(t *testing.T) {
	for name, reject := range map[string]operation{
		"steps":       charge(-1),
		"depth":       func(m *work.Meter) bool { return m.Depth(-1) },
		"nodes":       func(m *work.Meter) bool { return m.Nodes(-1) },
		"diagnostics": func(m *work.Meter) bool { return m.Diagnostics(-1) },
		"rows":        func(m *work.Meter) bool { return m.Cells(-1, 0) },
		"columns":     func(m *work.Meter) bool { return m.Cells(0, -1) },
	} {
		t.Run(name, func(t *testing.T) {
			witness{[]operation{charge(7), reject, charge(1)}, 2, "negative-count", 7}.partitions(t)
		})
	}
}

func TestReservations(t *testing.T) {
	for _, tc := range []struct {
		name   string
		limit  uint16
		reason work.Reason
		add    func(*work.Meter, int) bool
	}{
		{"nodes", 16384, work.NodeLimit, (*work.Meter).Nodes},
		{"cells", 4096, work.CellLimit, func(m *work.Meter, n int) bool { return m.Cells(n, 1) }},
		{"diagnostics", 255, work.DiagnosticLimit, (*work.Meter).Diagnostics},
	} {
		t.Run(tc.name, func(t *testing.T) {
			add := func(n int) operation { return func(m *work.Meter) bool { return tc.add(m, n) } }
			ops := slices.Repeat([]operation{charge(0)}, int(tc.limit)/128)
			ops = append(ops, add(int(tc.limit)-1), add(1), add(1), charge(1))
			witness{ops, len(ops) - 1, tc.reason, uint64(tc.limit)}.partitions(t)
			witness{[]operation{add(1), add(math.MaxInt), charge(1)}, 2, tc.reason, 1}.partitions(t)
		})
	}
}

func TestExpansion(t *testing.T) {
	cells := func(rows, columns int) operation { return func(m *work.Meter) bool { return m.Cells(rows, columns) } }
	depth := func(n int) operation { return func(m *work.Meter) bool { return m.Depth(n) } }
	witness{[]operation{depth(31), depth(32), depth(33), charge(1)}, 3, work.DepthLimit, 0}.partitions(t)
	witness{[]operation{cells(1, 255), cells(1, 256), cells(1, 257), charge(1)}, 3, work.ColumnLimit, 511}.partitions(t)
	ops := slices.Repeat([]operation{cells(1, 128)}, 32)
	witness{append(ops, cells(1, 1), charge(1)), 33, work.CellLimit, 4096}.partitions(t)
	witness{[]operation{cells(16, 256), charge(1)}, 1, work.StepLimit, 0}.partitions(t)
	witness{[]operation{cells(math.MaxInt/2+1, 4), charge(1)}, 1, work.CellLimit, 0}.partitions(t)
}

type sourceCase struct {
	limit  int
	reason work.Reason
	meter  func() work.Meter
	spent  uint64
}

func (tc sourceCase) render(t *testing.T) proptest.Render {
	return func(chunks [][]byte, emit func(proptest.Snapshot)) {
		m := tc.meter()
		n := 0
		for _, chunk := range chunks {
			for range chunk {
				n++
				tc.advance(t, &m, n)
			}
			emit(proptest.Snapshot{Work: m.Spent()})
		}
		if m.Reason() != tc.reason || m.Spent() != tc.spent {
			t.Fatalf("reason %v spent %d, want %v %d", m.Reason(), m.Spent(), tc.reason, tc.spent)
		}
		emit(proptest.Snapshot{Work: m.Spent()})
	}
}

func (tc sourceCase) advance(t *testing.T, m *work.Meter, n int) {
	t.Helper()
	accepted := m.Advance()
	if accepted != (n <= tc.limit) {
		t.Fatalf("advance at %d: accepted=%t, want %t", n, accepted, n <= tc.limit)
	}
	if m.Through() != min(n, tc.limit) {
		t.Fatalf("through at %d: %d, want %d", n, m.Through(), min(n, tc.limit))
	}
	if accepted && !m.Charge(128) {
		t.Fatalf("charge at %d: %v", n, m.Reason())
	}
}

func TestSourceBounds(t *testing.T) {
	for _, tc := range []sourceCase{
		{8192, "preview-limit", work.Preview, 8192 * 128},
		{65536, "region-limit", single, 65536 * 128},
	} {
		c := proptest.Case{Source: make([]byte, tc.limit+1), A: []byte{1, 0, 0, 0, 0, 0, 0, 0}}
		if err := proptest.Convergence(tc.render(t), c); err != nil {
			t.Fatalf("limit %d: %v", tc.limit, err)
		}
	}
}

func TestResetRefused(t *testing.T) {
	var b work.Budget
	var zero work.Meter
	verdict(t, "unissued meter", zero.Charge(1), zero, "budget-reset")
	first := b.Region()
	verdict(t, "first region", first.Advance() && first.Charge(5), first, work.Running)
	second := b.Region()
	verdict(t, "reset over a live region", second.Advance() || second.Charge(1), second, "budget-reset")
	verdict(t, "live region after a refused reset", first.Charge(1), first, work.Running)
	totals(t, &b, sum{1, 1, 6, 1152})
	first.Close()
	verdict(t, "closed region", first.Charge(1), first, "closed")
	third := b.Region()
	verdict(t, "region after a closed one", third.Advance() && third.Charge(1), third, work.Running)
	totals(t, &b, sum{2, 2, 7, 2304})
}

func TestResetAfterLimit(t *testing.T) {
	var b work.Budget
	capped := b.Region()
	for capped.Advance() {
	}
	verdict(t, "capped region", false, capped, "region-limit")
	if capped.Through() != 65536 {
		t.Fatalf("cap reached at byte %d", capped.Through())
	}
	forced := b.Region()
	verdict(t, "region after the cap", forced.Advance(), forced, work.Running)
	verdict(t, "last affordable steps", forced.Charge(1152), forced, work.Running)
	verdict(t, "step limit", forced.Charge(1), forced, work.StepLimit)
	resumed := b.Region()
	verdict(t, "region after exhaustion", resumed.Advance(), resumed, work.Running)
	again := b.Region()
	verdict(t, "reset over the resumed region", again.Advance(), again, "budget-reset")
	totals(t, &b, sum{3, 65538, 1152, 3*1024 + 65538*128})
}

type feeder func(*work.Budget, work.Meter) work.Meter

func budgeted(t *testing.T, start feeder, want func(int) work.Reason) proptest.Render {
	t.Helper()
	return func(chunks [][]byte, emit func(proptest.Snapshot)) {
		var b work.Budget
		m := work.Meter{}
		n := 0
		for i, chunk := range chunks {
			m = start(&b, m)
			for range chunk {
				n++
				if m.Advance() {
					m.Charge(64 + n%3)
				}
			}
			if m.Reason() != want(i) || want(i) != work.Running && m.Through() != 0 {
				t.Fatalf("feed %d: reason %v through %d, want %v", i, m.Reason(), m.Through(), want(i))
			}
			emit(proptest.Snapshot{Tail: []proptest.Block{{Value: string(m.Reason())}}, Work: b.Spent()})
		}
		emit(proptest.Snapshot{Committed: []proptest.Block{{Value: string(m.Reason())}}, Work: b.Spent()})
	}
}

type consumer struct {
	feeder feeder
	want   func(int) work.Reason
}

func (k consumer) render(t *testing.T) proptest.Render {
	t.Helper()
	return budgeted(t, k.feeder, k.want)
}

func always(reason work.Reason) func(int) work.Reason {
	return func(int) work.Reason { return reason }
}

func carry(b *work.Budget, m work.Meter) work.Meter {
	if m == (work.Meter{}) {
		return b.Region()
	}
	return m
}

func reopen(b *work.Budget, _ work.Meter) work.Meter { return b.Region() }

func renew(b *work.Budget, _ work.Meter) work.Meter {
	*b = work.Budget{}
	return b.Region()
}

func afterFirst(reason work.Reason) func(int) work.Reason {
	return func(i int) work.Reason {
		if i > 0 {
			return reason
		}
		return work.Running
	}
}

var (
	carried   = consumer{carry, always(work.Running)}
	resetting = consumer{reopen, afterFirst("budget-reset")}
	renewing  = consumer{renew, always(work.Running)}
)

func TestResetAtFeed(t *testing.T) {
	source := make([]byte, 9)
	for mask := range 1 << len(source) {
		a := make([]byte, len(source))
		for i := range a {
			a[i] = byte(mask >> i & 1)
		}
		c := proptest.Case{Source: source, A: a}
		if err := proptest.Convergence(carried.render(t), c); err != nil {
			t.Fatalf("mask %b: carried budget diverged: %v", mask, err)
		}
		err := proptest.Convergence(resetting.render(t), c)
		if feeds := 1 + bits.OnesCount(uint(mask)); (err != nil) != (feeds > 1) {
			t.Fatalf("mask %b with %d feeds: reset detected %t, error %v", mask, feeds, err != nil, err)
		}
	}
	c := proptest.Case{Source: make([]byte, 8), A: []byte{1, 0, 0, 0, 0}}
	if err := proptest.Boundedness(128, 1024)(carried.render(t), c); err != nil {
		t.Fatalf("carried budget left its formula: %v", err)
	}
	if err := proptest.Boundedness(128, 1024)(renewing.render(t), c); err == nil {
		t.Fatal("a fresh budget at every feed passed the work bound")
	}
}

const span = 4

type ledger struct {
	budget work.Budget
	meter  work.Meter
	spent  uint64
	n      int
}

func newLedger() *ledger {
	l := &ledger{}
	l.meter = l.budget.Region()
	return l
}

func (l *ledger) step() {
	if l.n > 1 && (l.n-1)%span == 0 {
		l.meter.Close()
		l.meter = l.budget.Region()
	}
	if l.meter.Advance() {
		l.meter.Charge(100)
	}
}

func (l *ledger) feed(t *testing.T, chunk []byte, emit func(proptest.Snapshot)) {
	t.Helper()
	for range chunk {
		l.n++
		l.step()
	}
	if l.budget.Spent() < l.spent {
		t.Fatalf("budget work fell to %d from %d at byte %d", l.budget.Spent(), l.spent, l.n)
	}
	l.spent = l.budget.Spent()
	emit(proptest.Snapshot{Work: l.spent})
}

func TestBudgetTotals(t *testing.T) {
	const size = 11
	render := func(chunks [][]byte, emit func(proptest.Snapshot)) {
		l := newLedger()
		for _, chunk := range chunks {
			l.feed(t, chunk, emit)
		}
		totals(t, &l.budget, sum{3, size, 1100, 4480})
		emit(proptest.Snapshot{Work: l.spent})
	}
	for _, a := range [][]byte{nil, {1}, {0, 1}, {1, 0, 0}, {0, 0, 1, 1, 0}} {
		err := proptest.Convergence(render, proptest.Case{Source: make([]byte, size), A: a})
		if err != nil {
			t.Fatalf("mask %b: %v", a, err)
		}
	}
}
