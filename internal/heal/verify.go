package heal

import (
	"slices"

	"github.com/gosuda/marksani/internal/block"
)

type role struct {
	kind  Kind
	input block.Span
}

func (v Value) role() role {
	if v.Kind == Formula {
		return role{v.Kind, block.Span{Start: v.Input.Start, End: v.Input.Start}}
	}
	return role{v.Kind, v.Input}
}

func roles(values []Value) []role {
	var out []role
	for _, v := range values {
		if v.Kind != Text {
			out = append(out, v.role())
		}
		out = append(out, roles(v.Children)...)
	}
	return out
}

func set(rs []role) map[role]bool {
	out := make(map[role]bool, len(rs))
	for _, r := range rs {
		out[r] = true
	}
	return out
}

type target struct {
	fix
	opening block.Span
}

func (h *healer) sourceSpan(r run) block.Span {
	return block.Span{Start: h.view.forward(r.at), End: h.view.backward(r.end())}
}

func (h *healer) targets(plan []fix) []target {
	out := make([]target, len(plan))
	for i, f := range plan {
		out[i] = target{f, h.sourceSpan(f.open)}
	}
	return out
}

func binds(k Kind) bool {
	return k == Emphasis || k == Strong || k == Strike
}

func (t target) claims(r role) bool {
	within := r.input.Start >= t.opening.Start && r.input.Start < t.opening.End
	return within && (r.kind == t.kind || binds(t.kind) && binds(r.kind))
}

func (h *healer) rebound(plan []fix, r role) bool {
	for _, f := range plan {
		if f.half == nil || !binds(r.kind) {
			continue
		}
		opening, closing := h.sourceSpan(f.open), h.sourceSpan(*f.half)
		if r.input.Start >= opening.Start && r.input.Start < opening.End && r.input.End > closing.Start && r.input.End <= closing.End {
			return true
		}
	}
	return false
}

func (h *healer) absorbed(plan []fix, values []Value, r role) bool {
	if plan[0].rule != RuleCode && plan[0].rule != RuleLink {
		return false
	}
	start := h.view.forward(plan[0].open.at)
	return slices.ContainsFunc(values, func(v Value) bool {
		tentative := v.Kind == Formula && v.Pending && v.role() == r && r.input.Start > start
		return tentative || h.absorbed(plan, v.Children, r)
	})
}

func (h *healer) consumed(state []uint8, plan []fix) bool {
	return !slices.ContainsFunc(plan, func(f fix) bool {
		return slices.Contains(state[f.open.at:f.open.end()], literal)
	})
}

func (h *healer) verify(values []Value, plan []fix) bool {
	before, after := roles(h.values), roles(values)
	had, has := set(before), set(after)
	targets := h.targets(plan)
	for _, t := range targets {
		if !slices.ContainsFunc(after, t.claims) {
			return false
		}
	}
	for _, r := range before {
		if !has[r] && !h.rebound(plan, r) && !h.absorbed(plan, h.values, r) {
			return false
		}
	}
	unexplained := func(r role) bool {
		return !had[r] && !slices.ContainsFunc(targets, func(t target) bool { return t.claims(r) })
	}
	return !slices.ContainsFunc(after, unexplained) && h.consumed(h.marks(values), plan)
}

func (h *healer) decorate(values []Value, targets []target) {
	for i := range values {
		v := &values[i]
		h.decorate(v.Children, targets)
		if v.Kind == Text {
			continue
		}
		for _, t := range targets {
			if t.claims(v.role()) {
				v.repair(t.fix)
			}
		}
	}
}

func (v *Value) repair(f fix) {
	v.Grade, v.Rule = f.grade, f.rule
	v.Pending = f.rule != RuleEmphasis
	if f.rule == RuleLink {
		v.Destination, v.Title = "", ""
	}
}
