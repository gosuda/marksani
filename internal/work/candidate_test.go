package work_test

import (
	"testing"

	"github.com/gosuda/marksani/internal/work"
)

func TestFitsNeverStopsTheRegion(t *testing.T) {
	m := single()
	if !m.Fits(work.BaseSteps) || m.Fits(work.BaseSteps+1) || m.Fits(-1) {
		t.Errorf("fits disagrees with the %d step allowance", work.BaseSteps)
	}
	verdict(t, "after probing", m.Charge(work.BaseSteps), m, work.Running)
	if m.Fits(1) || m.Reason() != work.Running {
		t.Errorf("spent region fits a step or stopped: %q", m.Reason())
	}
}

func TestCandidatesCapPerRegionWithoutStopping(t *testing.T) {
	var b work.Budget
	for region := range 2 {
		m := b.Region()
		for i := range work.MaxCandidates + 1 {
			if got := m.Candidate(); got != (i < work.MaxCandidates) {
				t.Errorf("region %d candidate %d: %v", region, i, got)
			}
		}
		verdict(t, "after the cap", m.Charge(1), m, work.Running)
		m.Close()
		if m.Candidate() || m.Fits(0) {
			t.Error("closed region offered work")
		}
	}
}

func TestDetachedRegionKeepsOnlyItsAllowance(t *testing.T) {
	var b work.Budget
	scan := b.Region()
	scan.Advance()
	verdict(t, "scan", scan.Charge(work.BaseSteps), scan, work.Running)
	rest := scan.Detach()
	if scan.Charge(1) || scan.Reason() != work.Closed {
		t.Errorf("the handed off region still accepts work: %q", scan.Reason())
	}
	next := b.Region()
	verdict(t, "next region", next.Charge(1), next, work.Running)
	verdict(t, "remaining", rest.Charge(work.StepsPerByte), rest, work.Running)
	verdict(t, "beyond the allowance", rest.Charge(1), rest, work.StepLimit)
	if got, want := b.Spent(), uint64(work.BaseSteps+work.StepsPerByte+1); got != want {
		t.Errorf("spent %d, want %d", got, want)
	}
}
