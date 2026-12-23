package heal

import (
	"bytes"
	"cmp"
	"slices"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

const scanCost = 4

type fix struct {
	closer string
	grade  Grade
	rule   Rule
	kind   Kind
	open   run
	half   *run
}

type plan struct {
	fixes  []fix
	doubts []run
}

type healer struct {
	m           work.Meter
	view        view
	text        []byte
	values      []Value
	definitions []parser.LinkDefinition
	a           *analysis
}

func Inline(m work.Meter, source []byte, node ast.Node) Reading {
	spans := grammar.Content(node)
	if len(spans) == 0 {
		return Reading{Reason: m.Reason()}
	}
	h := &healer{m: m, view: newView(spans)}
	if !m.Charge(scanCost * h.view.size) {
		return literalReading(m, spans)
	}
	h.text = h.view.buffer(source)
	c := &converter{admit: func(depth int) bool { return m.Depth(depth) && m.Charge(1) }, tree: source, text: h.text, view: h.view, locate: h.view.locate}
	values, _, ok := c.children(node, 1)
	if !ok {
		return literalReading(m, spans)
	}
	h.values, h.definitions = values, c.definitions
	h.a = analyze(m, h.text, h.marks(values))
	return h.read()
}

func literalReading(m work.Meter, spans []block.Span) Reading {
	values := make([]Value, len(spans))
	for i, s := range spans {
		values[i] = Value{Kind: Text, Input: s, Projected: s, Body: []block.Span{s}, Grade: Exact}
	}
	return Reading{Values: values, Reason: m.Reason()}
}

func (h *healer) marks(values []Value) []uint8 {
	state := make([]uint8, len(h.text))
	h.mark(state, values)
	return state
}

func (h *healer) fill(state []uint8, from, to int, s uint8) {
	lo, hi := h.view.locate(from), h.view.locate(to)
	for i := lo; i < hi; i++ {
		state[i] = s
	}
}

func (h *healer) mark(state []uint8, values []Value) {
	for _, v := range values {
		if v.Kind == Text {
			for _, b := range v.Body {
				h.fill(state, b.Start, b.End, literal)
			}
		}
		if binds(v.Kind) {
			width := 2
			if v.Kind == Emphasis {
				width = 1
			}
			h.fill(state, v.Input.Start, v.Input.Start+width, delimiter)
			h.fill(state, v.Input.End-width, v.Input.End, delimiter)
		}
		h.mark(state, v.Children)
	}
}

func (h *healer) wrapper() (fix, bool) {
	code, hasCode := h.a.codeFix()
	link, hasLink := h.a.linkFix()
	if hasCode && (!hasLink || code.open.at < link.open.at) {
		return code, true
	}
	return link, hasLink
}

func (h *healer) emphasis(limit int) (fixes []fix, half *fix, doubts []run) {
	openers := h.a.openers(limit)
	if f, ok := h.a.halfFix(); ok && f.half.end() <= limit {
		half = &f
		openers = slices.DeleteFunc(openers, func(r run) bool { return r.at == f.open.at })
		openers = append(openers, f.open)
	}
	kept, doubts := h.a.competing(openers, limit)
	if half != nil {
		at := half.open.at
		if slices.Contains(doubts, half.open) {
			half = nil
		}
		kept = slices.DeleteFunc(kept, func(r run) bool { return r.at == at })
	}
	for _, r := range kept {
		fixes = append(fixes, emphasisFix(r, r.n))
	}
	if half != nil {
		fixes = append(fixes, *half)
	}
	slices.SortFunc(fixes, func(x, y fix) int { return cmp.Compare(y.open.at, x.open.at) })
	return fixes, half, doubts
}

func (h *healer) math(fixes []fix) []fix {
	if len(fixes) == 0 || len(h.values) == 0 {
		return fixes
	}
	f := h.values[len(h.values)-1]
	if f.Kind != Formula || !f.Pending {
		return fixes
	}
	at := h.view.locate(f.Input.Start)
	if !slices.ContainsFunc(fixes, func(x fix) bool { return x.open.at < at }) {
		return fixes
	}
	body := h.text[at:h.a.end]
	closer := closerFor(body)
	closer = closer[partialCloser(body[len(closer):], closer):]
	m := fix{closer: closer, grade: f.Grade, rule: RuleMath, kind: Formula, open: run{at: at, n: 1}}
	return append([]fix{m}, fixes...)
}

func (h *healer) plans() (plans []plan, doubts []run) {
	if h.a.html < h.a.end {
		code, ok := h.a.codeFix()
		if !ok || code.open.at > h.a.html {
			return nil, []run{{at: h.a.html, n: h.a.end - h.a.html}}
		}
	}
	w, wrapped := h.wrapper()
	if !wrapped {
		fixes, half, dropped := h.emphasis(h.a.end)
		return variants(nil, h.math(fixes), half, dropped), dropped
	}
	fixes, half, dropped := h.emphasis(w.open.at)
	plans = variants([]fix{w}, fixes, half, dropped)
	if w.rule == RuleCode {
		alone, half, others := h.emphasis(h.a.end)
		plans = append(plans, variants(nil, alone, half, others)...)
	}
	return plans, dropped
}

func variants(wrap, fixes []fix, half *fix, doubts []run) []plan {
	var out []plan
	if full := slices.Concat(wrap, fixes); len(full) > 0 {
		out = append(out, plan{full, doubts})
	}
	if half != nil && len(fixes) > 1 {
		out = append(out, plan{append(slices.Clone(wrap), *half), doubts})
	}
	if len(wrap) > 0 && len(fixes) > 0 {
		out = append(out, plan{wrap, doubts})
	}
	return out
}

func (h *healer) read() Reading {
	plans, doubts := h.plans()
	for _, p := range plans {
		if values, edits, ok := h.try(p.fixes); ok {
			return h.finish(values, edits, p.doubts)
		}
	}
	if len(plans) > 0 {
		for _, f := range plans[0].fixes {
			doubts = append(doubts, f.open)
		}
	}
	return h.finish(h.values, nil, doubts)
}

func (h *healer) finish(values []Value, edits Edits, doubts []run) Reading {
	inserted := edits[:len(edits):len(edits)]
	edits = append(edits, pendingMath(values)...)
	slices.SortFunc(doubts, func(x, y run) int { return cmp.Compare(x.at, y.at) })
	for _, r := range slices.CompactFunc(doubts, func(x, y run) bool { return x.at == y.at }) {
		input := h.sourceSpan(r)
		projected := block.Span{Start: inserted.Project(input.Start, After), End: inserted.Project(input.End, Before)}
		edits = append(edits, Edit{Input: input, Projected: projected, Grade: Unsure, Rule: RuleStop})
	}
	slices.SortStableFunc(edits, func(x, y Edit) int { return cmp.Compare(x.Input.Start, y.Input.Start) })
	return Reading{Values: values, Edits: edits, Reason: h.m.Reason()}
}

func pendingMath(values []Value) Edits {
	var out Edits
	for _, v := range values {
		if v.Kind == Formula && v.Pending {
			out = append(out, Edit{Input: v.Input, Projected: v.Projected, Grade: v.Grade, Rule: RuleMath})
		}
		out = append(out, pendingMath(v.Children)...)
	}
	return out
}

func (h *healer) try(fixes []fix) ([]Value, Edits, bool) {
	at := h.a.escaped
	if fixes[0].rule != RuleEmphasis {
		at = h.a.end
	}
	var closers bytes.Buffer
	for _, f := range fixes {
		closers.WriteString(f.closer)
	}
	values, ok := h.reparse(at, closers.Bytes())
	if !ok || !h.verify(values, fixes) {
		return nil, nil, false
	}
	h.decorate(values, h.targets(fixes))
	return values, h.edits(fixes, at), true
}

func (h *healer) reparse(at int, closers []byte) ([]Value, bool) {
	cost := grammar.ParseCost * (len(h.text) + len(closers))
	if !h.m.Spare(cost) || !h.m.Candidate() || !h.m.Charge(cost) {
		return nil, false
	}
	projected := slices.Concat(h.text[:at], closers, h.text[at:])
	root := grammar.ParseInline(projected, h.definitions).FirstChild()
	if root == nil || root.Kind() != ast.KindParagraph || root.NextSibling() != nil {
		return nil, false
	}
	v := h.view
	v.at, v.added = at, len(closers)
	c := &converter{admit: func(depth int) bool { return depth <= work.MaxDepth }, tree: projected, text: projected, view: v, locate: func(i int) int { return i }}
	values, _, ok := c.children(root, 1)
	return values, ok && !c.leaked
}

func (h *healer) edits(fixes []fix, at int) Edits {
	source := h.view.backward(at)
	edits := make(Edits, 0, len(fixes))
	offset := source
	for _, f := range fixes {
		projected := block.Span{Start: offset, End: offset + len(f.closer)}
		edits = append(edits, Edit{Input: block.Span{Start: source, End: source}, Projected: projected, Grade: f.grade, Rule: f.rule})
		offset = projected.End
	}
	return edits
}
