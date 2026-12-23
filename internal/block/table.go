package block

import (
	"strings"

	"github.com/gosuda/marksani/internal/work"
)

type Row struct {
	Cells  []Span
	Excess bool
}

type Table struct {
	Rows            []Row
	Align           []string
	Start           int
	Exact, Inferred bool

	pending   []fields
	tail      fields
	container int
	left      bool
	right     bool
	plain     bool
	closed    bool
}

type fields struct {
	text         string
	start, line  int
	count, pipes int
	left, right  bool
}

func (t *Table) Add(m work.Meter, l Line) bool {
	if l.Partial || t.closed || !t.enter(m, l) {
		return false
	}
	r := split(l)
	if r.text == "" && !r.left {
		t.closed = t.holding()
		return false
	}
	return t.take(m, r)
}

func (t *Table) Tentative(m work.Meter, l Line) (Row, bool) {
	if len(t.Rows) == 0 || l.Container != t.container || !m.Charge(16*len(l.Text)+4) {
		return Row{}, false
	}
	r, width := split(l), len(t.Rows[0].Cells)
	if r.text == "" && !r.left || r.left != t.left || r.width() > width || !m.Cells(1, width) {
		return Row{}, false
	}
	return Row{Cells: r.cells(width)}, true
}

func (t *Table) enter(m work.Meter, l Line) bool {
	if t.holding() && l.Container != t.container || !m.Charge(16*len(l.Text)+4) {
		t.closed = true
		return false
	}
	t.container = l.Container
	return true
}

func (t *Table) holding() bool {
	return len(t.pending) != 0 || len(t.Rows) != 0
}

func (t *Table) take(m work.Meter, r fields) bool {
	if t.Exact {
		return t.append(m, r)
	}
	if r.pipes > 0 {
		if align := r.delimiter(); align != nil {
			return t.delimited(m, r, align)
		}
	}
	if len(t.Rows) == 0 {
		return t.candidate(m, r)
	}
	return t.append(m, r)
}

func (t *Table) delimited(m work.Meter, r fields, align []string) bool {
	if t.holding() && t.tail.width() == r.width() {
		return t.establish(m, []fields{t.tail}, align)
	}
	t.restart(r)
	return true
}

func (t *Table) candidate(m work.Meter, r fields) bool {
	if t.keeps(r) {
		t.pending = append(t.pending, r)
	} else {
		t.restart(r)
	}
	t.tail = r
	if len(t.pending) < 3 {
		return true
	}
	return t.establish(m, t.pending, nil)
}

func (t *Table) restart(r fields) {
	t.pending, t.tail = append(t.pending[:0], r), r
	t.Rows, t.Inferred = nil, false
	t.plain = false
}

func (t *Table) keeps(r fields) bool {
	if len(t.pending) == 0 {
		return true
	}
	first := t.pending[0]
	if first.width() != r.width() || first.left != r.left || first.right != r.right {
		return false
	}
	if len(t.pending) == 1 {
		t.plain = !first.distinct()
	}
	return !t.plain
}

func (t *Table) establish(m work.Meter, rows []fields, align []string) bool {
	width := rows[0].width()
	if !m.Cells(len(rows), width) {
		t.closed = true
		return false
	}
	t.Rows = make([]Row, len(rows))
	for i, r := range rows {
		t.Rows[i].Cells = r.cells(width)
	}
	t.Align, t.Exact, t.Inferred, t.Start = align, align != nil, align == nil, rows[0].line
	t.left, t.right, t.tail = rows[0].left, rows[0].right, rows[len(rows)-1]
	t.pending = nil
	return true
}

func (t *Table) append(m work.Meter, r fields) bool {
	width, excess := r.width(), false
	if t.Exact {
		width, excess = max(width, len(t.Align)), width > len(t.Align)
	} else if r.width() != len(t.Rows[0].Cells) || r.left != t.left || r.right != t.right {
		t.closed, t.Inferred, t.Rows = true, false, nil
		return false
	}
	if excess && !m.Diagnostics(1) || !m.Cells(1, width) {
		t.closed = true
		return false
	}
	t.Rows, t.tail = append(t.Rows, Row{Cells: r.cells(width), Excess: excess}), r
	return true
}

func (r fields) width() int { return r.count + 1 }

func split(l Line) fields {
	raw := l.content()
	text := strings.TrimLeft(raw, " \t")
	r := fields{text: strings.TrimRight(text, " \t"), start: l.Start + len(raw) - len(text), line: l.Start}
	last := -1
	walk(r.text, func(p int) bool {
		r.left, r.count, r.pipes, last = r.left || p == 0, r.count+1, r.pipes+1, p
		return true
	})
	r.right = last >= 0 && last == len(r.text)-1
	if r.left {
		r.text, r.start, r.count = r.text[1:], r.start+1, r.count-1
	}
	if r.right && strings.HasSuffix(r.text, "|") {
		r.text, r.count = r.text[:len(r.text)-1], r.count-1
	}
	return r
}

func codeEnds(text string) map[int]int {
	var ends, next map[int]int
	for end := len(text); end > 0; {
		if text[end-1] != '`' {
			end--
			continue
		}
		if next == nil {
			next = make(map[int]int)
			ends = make(map[int]int)
		}
		start := end - 1
		for start > 0 && text[start-1] == '`' {
			start--
		}
		n := end - start
		ends[start] = next[n]
		if n > 1 {
			ends[start+1] = next[n-1]
		}
		next[n] = end
		end = start
	}
	return ends
}

func walk(text string, visit func(int) bool) {
	ends := codeEnds(text)
	for i := 0; i < len(text); {
		switch text[i] {
		case '\\':
			i += 2
		case '`':
			if end := ends[i]; end != 0 {
				i = end
			} else {
				i += marks(text[i:], '`')
			}
		case '|':
			if !visit(i) {
				return
			}
			i++
		default:
			i++
		}
	}
}

func (r fields) eachCell(visit func(a, b int) bool) bool {
	a, more := 0, true
	walk(r.text, func(p int) bool {
		more = visit(a, p)
		a = p + 1
		return more
	})
	if more {
		more = visit(a, len(r.text))
	}
	return more
}

func (r fields) cells(width int) []Span {
	cells := make([]Span, width)
	i := 0
	r.eachCell(func(a, b int) bool {
		part := strings.TrimLeft(r.text[a:b], " \t")
		at := r.start + b - len(part)
		cells[i] = Span{at, at + len(strings.TrimRight(part, " \t"))}
		i++
		return true
	})
	for ; i < width; i++ {
		at := r.start + len(r.text)
		cells[i] = Span{at, at}
	}
	return cells
}

func (r fields) delimiter() []string {
	if !r.eachCell(func(a, b int) bool { return aligned(r.text[a:b]) != "" }) {
		return nil
	}
	align := make([]string, 0, r.width())
	r.eachCell(func(a, b int) bool {
		align = append(align, aligned(r.text[a:b]))
		return true
	})
	return align
}

func (r fields) distinct() bool {
	if r.count == 0 {
		return false
	}
	var labels map[string]bool
	visit := func(a, b int) bool {
		label := strings.Trim(r.text[a:b], " \t")
		if labels == nil {
			labels = make(map[string]bool)
		}
		fresh := !labels[label]
		labels[label] = true
		return label != "" && fresh
	}
	return r.eachCell(visit) && len(labels) >= 2
}

func aligned(text string) string {
	text = strings.Trim(text, " \t")
	_, left := strings.CutPrefix(text, ":")
	core, right := strings.CutSuffix(text, ":")
	core, _ = strings.CutPrefix(core, ":")
	switch {
	case core == "" || strings.Trim(core, "-") != "":
		return ""
	case left && right:
		return "center"
	case left:
		return "left"
	case right:
		return "right"
	default:
		return "none"
	}
}
