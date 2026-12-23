package work

const (
	MaxRegionBytes  = 64 << 10
	MaxPreviewBytes = 8 << 10
	MaxDepth        = 32
	MaxNodes        = 16384
	MaxColumns      = 256
	MaxCells        = 4096
	MaxDiagnostics  = 256
	MaxCandidates   = 4
	RepairReserve   = 8
	StepsPerByte    = 128
	BaseSteps       = 1024
)

type Reason string

const (
	Running         Reason = ""
	Closed          Reason = "closed"
	NegativeCount   Reason = "negative-count"
	BudgetReset     Reason = "budget-reset"
	RegionLimit     Reason = "region-limit"
	PreviewLimit    Reason = "preview-limit"
	StepLimit       Reason = "step-limit"
	DepthLimit      Reason = "depth-limit"
	NodeLimit       Reason = "node-limit"
	ColumnLimit     Reason = "column-limit"
	CellLimit       Reason = "cell-limit"
	DiagnosticLimit Reason = "diagnostic-limit"
)

type Meter struct{ region *region }

type region struct {
	budget                    *Budget
	through                   int
	spent, earned             uint64
	nodes, cells, diagnostics int
	preview                   bool
	reason                    Reason
	candidates                int
}

type Budget struct {
	live    *region
	spent   uint64
	allowed uint64
	bytes   int
	regions int
}

func (b *Budget) Region() Meter { return b.start(&region{budget: b}) }

func Preview() Meter {
	var b Budget
	return b.start(&region{budget: &b, preview: true})
}

func (b *Budget) start(r *region) Meter {
	if b.live != nil && b.live.reason == Running {
		r.reason = BudgetReset
	} else {
		b.live = r
		b.regions++
		b.allowed += BaseSteps
	}
	return Meter{r}
}

func (b *Budget) Spent() uint64 { return b.spent }

func (b *Budget) Allowed() uint64 { return b.allowed }

func (b *Budget) Bytes() int { return b.bytes }

func (b *Budget) Regions() int { return b.regions }

func (m Meter) Reason() Reason {
	if m.region == nil {
		return BudgetReset
	}
	return m.region.reason
}

func (m Meter) Through() int {
	if m.region == nil {
		return 0
	}
	return m.region.through
}

func (m Meter) Spent() uint64 {
	if m.region == nil {
		return 0
	}
	return m.region.spent
}

func (m Meter) Close() {
	if m.running() {
		m.region.reason = Closed
	}
}

func (m Meter) Detach() Meter {
	if m.region == nil {
		return m
	}
	rest := *m.region
	m.Close()
	return Meter{&rest}
}

func (m Meter) Yield(bytes, steps int) bool {
	if !m.running() {
		return false
	}
	r := m.region
	if bytes < 0 || steps < 0 || bytes > r.through {
		return m.stop(NegativeCount)
	}
	earned := uint64(bytes) * StepsPerByte
	refund := min(uint64(steps), r.spent)
	r.through -= bytes
	r.earned -= earned
	r.spent -= refund
	r.budget.bytes -= bytes
	r.budget.allowed -= earned
	r.budget.spent -= refund
	if r.spent > BaseSteps+r.earned {
		return m.stop(StepLimit)
	}
	return true
}

func (m Meter) running() bool {
	return m.region != nil && m.region.reason == Running
}

func (m Meter) stop(reason Reason) bool {
	m.region.reason = reason
	return false
}

func (m Meter) Advance() bool {
	if !m.running() {
		return false
	}
	r := m.region
	switch {
	case r.preview && r.through == MaxPreviewBytes:
		return m.stop(PreviewLimit)
	case r.through == MaxRegionBytes:
		return m.stop(RegionLimit)
	}
	r.through++
	r.earned += StepsPerByte
	r.budget.bytes++
	r.budget.allowed += StepsPerByte
	return true
}

func (m Meter) Charge(steps int) bool {
	if !m.running() {
		return false
	}
	r := m.region
	if steps < 0 {
		return m.stop(NegativeCount)
	}
	if uint64(steps) > BaseSteps+r.earned-r.spent {
		return m.stop(StepLimit)
	}
	r.spent += uint64(steps)
	r.budget.spent += uint64(steps)
	return true
}

func (m Meter) Fits(steps int) bool {
	return m.running() && steps >= 0 && uint64(steps) <= BaseSteps+m.region.earned-m.region.spent
}

func (m Meter) Credit(steps int) bool {
	if !m.running() {
		return false
	}
	if steps < 0 {
		return m.stop(NegativeCount)
	}
	m.region.earned += uint64(steps)
	m.region.budget.allowed += uint64(steps)
	return true
}

func (m Meter) Spare(steps int) bool {
	return m.running() && m.Fits(steps+RepairReserve*m.region.through)
}

func (m Meter) Candidate() bool {
	if !m.running() || m.region.candidates == MaxCandidates {
		return false
	}
	m.region.candidates++
	return true
}

func (m Meter) Depth(depth int) bool {
	if !m.running() {
		return false
	}
	if depth < 0 {
		return m.stop(NegativeCount)
	}
	if depth > MaxDepth {
		return m.stop(DepthLimit)
	}
	return true
}

func (m Meter) reserve(used *int, count, limit int, reason Reason) bool {
	if count > limit-*used {
		return m.stop(reason)
	}
	if !m.Charge(count) {
		return false
	}
	*used += count
	return true
}

func (m Meter) Nodes(count int) bool {
	if !m.running() {
		return false
	}
	return m.reserve(&m.region.nodes, count, MaxNodes, NodeLimit)
}

func (m Meter) Diagnostics(count int) bool {
	if !m.running() {
		return false
	}
	return m.reserve(&m.region.diagnostics, count, MaxDiagnostics-1, DiagnosticLimit)
}

func (m Meter) Cells(rows, columns int) bool {
	if !m.running() {
		return false
	}
	r := m.region
	if rows < 0 || columns < 0 {
		return m.stop(NegativeCount)
	}
	if columns > MaxColumns {
		return m.stop(ColumnLimit)
	}
	if columns != 0 && rows > (MaxCells-r.cells)/columns {
		return m.stop(CellLimit)
	}
	return m.reserve(&r.cells, rows*columns, MaxCells, CellLimit)
}
