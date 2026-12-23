package marksani

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/heal"
)

func (p *projection) paragraph(n *ast.Paragraph) Block {
	lines := n.Source()
	start, end := n.Pos(), p.lineEnd(lines[len(lines)-1].Start)
	span := p.span(start, end)
	if table, ok := p.inferredTable(lines, span); ok {
		return table
	}
	reading := heal.Inline(p.m, p.src, n)
	if v := reading.Values; len(v) == 1 && v[0].Kind == heal.Formula && v[0].Display {
		return p.formulaBlock(v[0], start, end)
	}
	return Block{Kind: Paragraph, Span: span, Runs: p.proseRuns(reading)}
}

func (p *projection) formulaBlock(v heal.Value, start, end int) Block {
	span := p.span(start, end)
	size := 0
	for _, piece := range v.Body {
		size += piece.End - piece.Start
	}
	if size > block.MaxDiagramBytes {
		b := literalBlock(span, p.src[start:end], "")
		p.diagnose(&b, span, ReasonSourceLimit)
		return b
	}
	b := Block{Kind: Formula, Span: span, Fence: ClosedFence}
	grade, reason := Exact, Reason("")
	if v.Pending {
		b.Fence, grade, reason = OpenFence, Grade(v.Grade-heal.Exact), ReasonUnclosedFormula
	}
	body := trimDelimiterBreaks(p.src, slices.Clone(v.Body))
	for _, piece := range body {
		b.Runs = append(b.Runs, Run{Kind: Text, Span: p.span(piece.Start, piece.End), Text: displayText(string(p.src[piece.Start:piece.End])), Grade: grade, Reason: reason})
	}
	return b
}

func trimDelimiterBreaks(src []byte, body []block.Span) []block.Span {
	if len(body) == 0 {
		return body
	}
	first := &body[0]
	s := src[first.Start:first.End]
	first.Start += len(s) - len(bytes.TrimLeft(s, "\r\n"))
	last := &body[len(body)-1]
	s = src[last.Start:last.End]
	last.End -= len(s) - len(bytes.TrimRight(s, "\r\n"))
	return slices.DeleteFunc(body, func(s block.Span) bool { return s.Start >= s.End })
}

func (p *projection) contentLine(parent ast.Node, pos int) block.Line {
	start, end := p.containerContentStart(parent, pos), p.lineEnd(pos)
	line := p.src[start:end]
	trimmed := bytes.TrimRight(line, "\r\n")
	return block.Line{Text: string(trimmed), Start: start, Partial: p.live && len(trimmed) == len(line)}
}

func (p *projection) codeBlock(node *ast.CodeBlock, limit int) Block {
	lines := node.Value.Segments()
	b := Block{Kind: CodeBlock}
	start := node.Pos()
	end := p.lineEnd(start)
	if len(lines) != 0 {
		end = lines[len(lines)-1].Stop
	}
	if node.CodeBlockKind == ast.CodeBlockKindIndented {
		start = max(p.codeIndentStart(lines[0]), p.containerContentStart(node.Parent(), lines[0].Start))
		b.Runs, b.Span = p.codeRuns(lines), p.span(start, end)
		return b
	}
	language, _ := node.Language(p.src)
	b.Language, b.Fence = displayText(language), OpenFence
	width := util.TrimLeftLength(p.src[start:], p.src[start:start+1])
	closer := bytes.TrimLeft(p.src[end:limit], " \t>")
	fence := []block.Line{p.contentLine(node.Parent(), start)}
	switch {
	case bytes.HasPrefix(closer, p.src[start:start+width]):
		at := limit - len(closer)
		fence = append(fence, p.contentLine(node.Parent(), at))
		b.Fence, end = ClosedFence, p.lineEnd(end)
	case len(lines) != 0:
		fence = append(fence, p.contentLine(node.Parent(), lines[len(lines)-1].Start))
	}
	b.Span = p.span(start, end)
	return p.fenced(b, fence, lines)
}

func (p *projection) fenced(b Block, fence []block.Line, body []text.Segment) Block {
	code, ok := heal.Fence(p.m, fence)
	if ok && code.Tentative.End > code.Tentative.Start && len(body) > 0 && b.Fence != ClosedFence {
		body = body[:len(body)-1]
	}
	b.Runs = p.codeRuns(body)
	if ok && code.Open {
		b.Fence = OpenFence
	}
	if b.Fence == OpenFence {
		unclosed(b.Runs)
		return b
	}
	p.figure(&b, code)
	return b
}

func unclosed(runs []Run) {
	for i := range runs {
		runs[i].Grade, runs[i].Reason = High, ReasonUnclosedFence
	}
}

func (p *projection) figure(b *Block, code heal.FencedCode) {
	if b.Language != "mermaid" && b.Language != "d2" {
		return
	}
	if !code.Diagram {
		p.diagnose(b, b.Span, ReasonSourceLimit)
		return
	}
	p.diagram(b)
}

func (p *projection) diagram(b *Block) {
	b.Kind = Diagram
	switch {
	case b.Language == "d2" && !p.options.D2, b.Language == "mermaid" && !p.options.Mermaid:
		p.diagnose(b, b.Span, ReasonEngineAbsent)
	case b.Language == "d2" && !p.options.Images:
		p.diagnose(b, b.Span, ReasonImagesAbsent)
	}
}

func advanceColumn(col int, b byte) int {
	if b == '\t' {
		return col + util.TabWidth(col)
	}
	return col + 1
}

func (p *projection) codeIndentStart(segment text.Segment) int {
	first := bytes.LastIndexByte(p.src[:segment.Start], '\n') + 1
	column := 0
	for _, b := range p.src[first:segment.Start] {
		column = advanceColumn(column, b)
	}
	target := column - segment.Padding - 4
	pos := first
	for n := 0; n < target; pos++ {
		n = advanceColumn(n, p.src[pos])
	}
	return pos
}

func (p *projection) table(node *extast.Table) Block {
	header := node.FirstChild()
	headerEnd := p.lineEnd(header.Pos())
	b := Block{Kind: Table}
	b.Children = []Block{p.tableRow(&b, header, TableHeader, headerEnd)}
	end := p.lineEnd(headerEnd)
	if body := header.NextSibling(); body != nil {
		for row := range body.Children() {
			end = p.lineEnd(row.Pos())
			b.Children = append(b.Children, p.tableRow(&b, row, TableRow, end))
		}
	}
	b.Span = p.span(node.Pos(), end)
	return b
}

func (p *projection) tableRow(table *Block, node ast.Node, kind BlockKind, end int) Block {
	cells := make([]Block, 0, node.ChildCount())
	contentEnd := len(bytes.TrimRight(p.src[:end], "\r\n"))
	stop := contentEnd
	for child := range node.Children() {
		cell := child.(*extast.TableCell)
		seg := text.NewSegment(contentEnd, contentEnd)
		if lines := cell.Source(); len(lines) != 0 {
			seg = lines[0]
		}
		stop = seg.Stop
		var align Alignment
		if cell.Alignment != extast.AlignNone {
			align = Alignment(cell.Alignment.String())
		}
		cells = append(cells, Block{Kind: TableCell, Span: p.span(seg.Start, seg.Stop), Align: align, Runs: p.tableRuns(heal.Inline(p.m, p.src, cell))})
	}
	row := Block{Kind: kind, Span: p.span(node.Pos(), end), Children: cells}
	excess := excessCells(p.src, stop, contentEnd)
	if len(excess) == 0 || p.m.Cells(1, len(excess)) {
		for _, c := range excess {
			row.Children = append(row.Children, Block{Kind: TableCell, Span: p.span(c.Start, c.End), Runs: p.cellRuns(c)})
		}
	}
	if len(excess) != 0 {
		p.diagnose(table, p.span(excess[0].Start, excess[len(excess)-1].End), ReasonExcessCells)
	}
	return row
}

func excessCells(src []byte, stop, end int) []block.Span {
	rest, found := bytes.CutPrefix(bytes.TrimLeft(src[stop:end], " \t"), []byte("|"))
	if !found {
		return nil
	}
	var cells []block.Span
	at := end - len(rest)
	for i := at; i <= end; i++ {
		if i < end && (src[i] != '|' || src[i-1] == '\\') {
			continue
		}
		part := bytes.TrimLeft(src[at:i], " \t")
		from := i - len(part)
		if size := len(bytes.TrimRight(part, " \t")); i < end || size > 0 {
			cells = append(cells, block.Span{Start: from, End: from + size})
		}
		at = i + 1
	}
	return cells
}

func (p *projection) cellRuns(at block.Span) []Run {
	content := p.src[at.Start:at.End:at.End]
	if len(content) == 0 || !p.m.Charge(grammar.ParseCost*len(content)) {
		return nil
	}
	sub := *p
	sub.src, sub.base, sub.offsets = content, p.span(at.Start, at.Start).Start, nil
	return sub.tableRuns(heal.Inline(p.m, content, grammar.ParseInline(content, nil).FirstChild()))
}

func (p *projection) inferredTable(lines []text.Segment, span Span) (Block, bool) {
	rows, cost := p.tableLines(lines)
	if rows == nil || !p.m.Fits(cost) {
		return Block{}, false
	}
	grid, ok := heal.Table(p.m, rows)
	if !ok {
		return Block{}, false
	}
	b := Block{Kind: Table, Span: span}
	kind := TableHeader
	for i, row := range grid.Rows {
		out := Block{Kind: kind, Span: p.span(rows[i].Start, p.lineEnd(rows[i].Start))}
		for _, c := range row.Cells {
			at := block.Span{Start: c.Start, End: c.End}
			out.Children = append(out.Children, Block{Kind: TableCell, Span: p.span(at.Start, at.End), Runs: inferred(p.cellRuns(at))})
		}
		b.Children = append(b.Children, out)
		kind = TableRow
	}
	p.diagnose(&b, span, ReasonMissingSeparator)
	return b, true
}

func (p *projection) tableLines(lines []text.Segment) ([]block.Line, int) {
	if len(lines) < 3 {
		return nil, 0
	}
	rows := make([]block.Line, len(lines))
	cost := 0
	for i, s := range lines {
		end := p.lineEnd(s.Start)
		raw := string(p.src[s.Start:end])
		trimmed := strings.TrimRight(raw, "\r\n")
		if !strings.Contains(trimmed, "|") {
			return nil, 0
		}
		rows[i] = block.Line{Text: trimmed, Start: s.Start, Partial: p.live && len(trimmed) == len(raw)}
		cost += 2 * grammar.ParseCost * len(raw)
	}
	return rows, cost
}

func inferred(runs []Run) []Run {
	for i := range runs {
		if runs[i].Grade < Medium {
			runs[i].Grade, runs[i].Reason = Medium, ReasonMissingSeparator
		}
	}
	return runs
}
