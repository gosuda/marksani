package heal

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/text"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/inline"
	"github.com/gosuda/marksani/internal/work"
)

type BodyLine struct {
	Span    block.Span
	Padding int
}

type FencedCode struct {
	Open, Diagram bool
	Body          []BodyLine
	Tentative     block.Span
	Edits         Edits
}

func Fence(m work.Meter, lines []block.Line) (FencedCode, bool) {
	if len(lines) == 0 {
		return FencedCode{}, false
	}
	opener := lines[0]
	opener.Partial = false
	fence, ok := block.OpenFence(m, opener)
	if !ok {
		return FencedCode{}, false
	}
	for i, l := range lines[1:] {
		if fence.Closes(m, l) {
			return FencedCode{Diagram: fence.Diagram(m, l), Body: body(fence, lines[1:i+1])}, true
		}
	}
	return openFence(m, fence, lines), true
}

func openFence(m work.Meter, fence block.Fence, lines []block.Line) FencedCode {
	code := FencedCode{Open: true}
	whole := block.Span{Start: lines[0].Start, End: lineEnd(lines[len(lines)-1])}
	code.Edits = Edits{{Input: whole, Projected: whole, Grade: High, Rule: RuleFence}}
	content := lines[1:]
	if n := len(content); n > 0 && fence.MayClose(m, content[n-1]) {
		code.Tentative = block.Span{Start: content[n-1].Start, End: lineEnd(content[n-1])}
		content = content[:n-1]
	}
	code.Body = body(fence, content)
	return code
}

func lineEnd(l block.Line) int {
	return l.Start + len(l.Text)
}

func body(fence block.Fence, lines []block.Line) []BodyLine {
	out := make([]BodyLine, len(lines))
	for i, l := range lines {
		out[i].Span, out[i].Padding = fence.Body(l)
	}
	return out
}

type Grid struct {
	Rows      []block.Row
	Tentative bool
	Edits     Edits
}

func Table(m work.Meter, lines []block.Line) (Grid, bool) {
	complete := lines
	if n := len(lines); n > 0 && lines[n-1].Partial {
		complete = lines[:n-1]
	}
	table, ok := evidence(m, complete)
	if !ok {
		return Grid{}, false
	}
	grid := Grid{Rows: table.Rows}
	if len(complete) < len(lines) {
		row, ok := table.Tentative(m, lines[len(lines)-1])
		if !ok {
			return Grid{}, false
		}
		grid.Rows, grid.Tentative = append(grid.Rows, row), true
	}
	at := lines[1].Start
	separator := len("|\n") + len(" --- |")*len(table.Rows[0].Cells)
	grid.Edits = Edits{{Input: block.Span{Start: at, End: at}, Projected: block.Span{Start: at, End: at + separator}, Grade: Medium, Rule: RuleTable}}
	return grid, true
}

func evidence(m work.Meter, lines []block.Line) (*block.Table, bool) {
	table := &block.Table{}
	for _, l := range lines {
		if !table.Add(m, l) || splitsFormula(m, l) {
			return nil, false
		}
	}
	return table, table.Inferred && len(table.Rows) == len(lines)
}

func splitsFormula(m work.Meter, l block.Line) bool {
	if !strings.ContainsAny(l.Text, `$\`) {
		return false
	}
	line := []byte(l.Text)
	if !m.Charge(grammar.ParseCost * len(line)) {
		return true
	}
	found := false
	_ = ast.Walk(grammar.ParseInline(line, nil), func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if f, ok := n.(*inline.Formula); ok && entering {
			found = found || slices.ContainsFunc(f.Body, func(r text.Index) bool { return bytes.IndexByte(line[r.Start:r.Stop], '|') >= 0 })
		}
		return ast.WalkContinue, nil
	})
	return found
}
