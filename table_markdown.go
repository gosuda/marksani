package marksani

import (
	"bytes"
	"slices"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

type backtickRun struct {
	start  int
	length int
}

type tableRowSplit struct {
	cells          []text.Segment
	needsCustom    bool
	pipeFramedHead bool
	startsWithPipe bool
}

func collectBacktickRuns(line []byte) []backtickRun {
	var runs []backtickRun
	for i := 0; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		start := i
		for i < len(line) && line[i] == '`' {
			i++
		}
		runs = append(runs, backtickRun{start: start, length: i - start})
	}
	return runs
}

func backslashesBefore(line []byte, minIdx, pos int) int {
	count := 0
	for i := pos - 1; i >= minIdx && line[i] == '\\'; i-- {
		count++
	}
	return count
}

func isEscapedOutside(line []byte, minIdx, pos int) bool {
	return backslashesBefore(line, minIdx, pos)%2 == 1
}

func findClosingRun(runs []backtickRun, from, width int) int {
	for i := from; i < len(runs); i++ {
		if runs[i].length == width {
			return i
		}
	}
	return -1
}

func matchedBacktickRanges(line []byte, offset int) [][2]int {
	runs := collectBacktickRuns(line)
	if len(runs) < 2 {
		return nil
	}
	var matched [][2]int
	failed := make(map[int]bool)
	outsideStart := 0
	for r := 0; r < len(runs); {
		run := runs[r]
		if isEscapedOutside(line, outsideStart, run.start) || failed[run.length] {
			r++
			continue
		}
		closeIdx := findClosingRun(runs, r+1, run.length)
		if closeIdx < 0 {
			failed[run.length] = true
			r++
			continue
		}
		end := runs[closeIdx].start + run.length
		matched = append(matched, [2]int{offset + run.start, offset + end})
		outsideStart = end
		r = closeIdx + 1
	}
	return matched
}

func insideCodeRange(ranges [][2]int, pos int) (int, bool) {
	for _, r := range ranges {
		if pos < r[0] {
			return 0, false
		}
		if pos < r[1] {
			return r[1], true
		}
	}
	return 0, false
}

func lastCodeEndBefore(ranges [][2]int, minIdx, pos int) int {
	bound := minIdx
	for _, r := range ranges {
		if r[1] <= pos && r[1] > bound {
			bound = r[1]
		}
	}
	return bound
}

func isStructuralPipe(src []byte, minIdx, pos int, code [][2]int) bool {
	if src[pos] != '|' {
		return false
	}
	if _, inCode := insideCodeRange(code, pos); inCode {
		return false
	}
	bound := lastCodeEndBefore(code, minIdx, pos)
	return !isEscapedOutside(src, bound, pos)
}

func hasPipeInsideCode(src []byte, code [][2]int) bool {
	for _, r := range code {
		for i := r[0]; i < r[1]; i++ {
			if src[i] == '|' && !isEscapedOutside(src, r[0], i) {
				return true
			}
		}
	}
	return false
}

func hasEvenBackslashPipe(src []byte, start, stop int, code [][2]int) bool {
	for pos := start; pos < stop; pos++ {
		if src[pos] != '|' {
			continue
		}
		if _, inCode := insideCodeRange(code, pos); inCode {
			continue
		}
		slashes := backslashesBefore(src, lastCodeEndBefore(code, start, pos), pos)
		if slashes > 0 && slashes%2 == 0 {
			return true
		}
	}
	return false
}

func isRowSpace(b byte) bool {
	return util.IsSpace(b)
}

func trimWhitespaceSpan(src []byte, start, stop int) (int, int) {
	for start < stop && isRowSpace(src[start]) {
		start++
	}
	for stop > start && isRowSpace(src[stop-1]) {
		stop--
	}
	return start, stop
}

func splitTableRow(src []byte, seg text.Segment) tableRowSplit {
	start, stop := trimWhitespaceSpan(src, seg.Start, seg.Stop)
	if start >= stop {
		return tableRowSplit{}
	}
	code := matchedBacktickRanges(src[start:stop], start)
	leadPipe := isStructuralPipe(src, start, start, code)
	trailPipe := stop-1 > start && isStructuralPipe(src, start, stop-1, code)
	evenPipe := hasEvenBackslashPipe(src, start, stop, code)
	out := tableRowSplit{
		needsCustom:    hasPipeInsideCode(src, code) || evenPipe,
		startsWithPipe: leadPipe,
		pipeFramedHead: leadPipe && trailPipe,
	}
	if leadPipe {
		start++
	}
	if trailPipe {
		stop--
	}
	out.cells = collectRowCells(src, start, stop, leadPipe || trailPipe, code)
	return out
}

func collectRowCells(src []byte, start, stop int, framed bool, code [][2]int) []text.Segment {
	var cells []text.Segment
	cellStart := start
	for pos := start; pos < stop; pos++ {
		if isStructuralPipe(src, start, pos, code) {
			cStart, cStop := trimWhitespaceSpan(src, cellStart, pos)
			cells = append(cells, text.NewSegment(cStart, cStop))
			cellStart = pos + 1
		}
	}
	if cellStart <= stop && (len(cells) > 0 || framed || cellStart < stop) {
		cStart, cStop := trimWhitespaceSpan(src, cellStart, stop)
		cells = append(cells, text.NewSegment(cStart, cStop))
	}
	return cells
}

func countTableRowCells(line []byte) int {
	return len(splitTableRow(line, text.NewSegment(0, len(line))).cells)
}

func goldmarkRowCells(line []byte) int {
	line = util.TrimRightSpace(util.TrimLeftSpace(line))
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	cells := 0
	for pos := 0; pos < len(line); cells++ {
		pos = nextGoldmarkCellEnd(line, pos) + 1
	}
	return cells
}

func nextGoldmarkCellEnd(line []byte, pos int) int {
	for pos < len(line) && (line[pos] != '|' || pos > 0 && line[pos-1] == '\\') {
		pos++
	}
	return pos
}

func parseTableAlignments(line []byte) []extast.Alignment {
	if delimiterColumns(line) == 0 {
		return nil
	}
	line = bytes.Trim(line, tableSpace)
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	var aligns []extast.Alignment
	for cell := range bytes.SplitSeq(line, []byte("|")) {
		cell = bytes.Trim(cell, tableSpace)
		left := bytes.HasPrefix(cell, []byte(":"))
		right := bytes.HasSuffix(cell, []byte(":"))
		aligns = append(aligns, cellAlignment(left, right))
	}
	return aligns
}

func cellAlignment(left, right bool) extast.Alignment {
	switch {
	case left && right:
		return extast.AlignCenter
	case left:
		return extast.AlignLeft
	case right:
		return extast.AlignRight
	default:
		return extast.AlignNone
	}
}

type codePipeTableTransformer struct{}

func (codePipeTableTransformer) Transform(p *ast.Paragraph, reader text.Reader, context parser.Context) {
	src := reader.Source()
	fc := context.(*fragmentContext)
	if tryDelimiterCodePipeTable(p, src, fc) {
		return
	}
	if fc.heal && fc.frontier > 0 {
		tryFrontierPartialTable(p, src, fc)
	}
}

func tryDelimiterCodePipeTable(p *ast.Paragraph, src []byte, fc *fragmentContext) bool {
	lines := p.Source()
	if len(lines) < 2 {
		return false
	}
	for i := 1; i < len(lines); i++ {
		aligns := parseTableAlignments(lines[i].Bytes(src))
		if len(aligns) == 0 {
			continue
		}
		head := splitTableRow(src, lines[i-1])
		if len(head.cells) == 0 || len(head.cells) > len(aligns) {
			return true
		}
		rows, needsCustom := collectBodySplits(src, lines[i+1:], head.needsCustom)
		if !needsCustom {
			return true
		}
		table := buildTableAST(lines[i-1:], head.cells, rows, aligns)
		fc.customTables = append(fc.customTables, table)
		replaceParagraphTail(p, lines, i-1, table)
		return true
	}
	return false
}

func collectBodySplits(src []byte, bodyLines []text.Segment, initial bool) ([][]text.Segment, bool) {
	rows := make([][]text.Segment, len(bodyLines))
	needsCustom := initial
	for i, seg := range bodyLines {
		split := splitTableRow(src, seg)
		rows[i] = split.cells
		needsCustom = needsCustom || split.needsCustom
	}
	return rows, needsCustom
}

func tryFrontierPartialTable(p *ast.Paragraph, src []byte, fc *fragmentContext) {
	lines := p.Source()
	if len(lines) < 2 || !segmentReachesFrontier(src, lines[len(lines)-1], fc.frontier) {
		return
	}
	startIdx := findPipeTableStart(src, lines)
	if startIdx < 0 {
		return
	}
	head := splitTableRow(src, lines[startIdx])
	columns := len(head.cells)
	rows, ok := collectPartialBodyRows(src, lines[startIdx+1:], columns)
	if !ok {
		return
	}
	fc.addTableCells(columns * (len(lines) - startIdx))
	aligns := slices.Repeat([]extast.Alignment{extast.AlignNone}, columns)
	table := buildTableAST(lines[startIdx:], head.cells, rows, aligns)
	fc.customTables = append(fc.customTables, table)
	replaceParagraphTail(p, lines, startIdx, table)
}

func findPipeTableStart(src []byte, lines []text.Segment) int {
	for i := 0; i+1 < len(lines); i++ {
		if width, _ := util.IndentWidth(lines[i].Bytes(src), 0); width > 3 {
			continue
		}
		head := splitTableRow(src, lines[i])
		if head.pipeFramedHead && len(head.cells) >= 2 {
			return i
		}
	}
	return -1
}

func collectPartialBodyRows(src []byte, bodyLines []text.Segment, columns int) ([][]text.Segment, bool) {
	rows := make([][]text.Segment, len(bodyLines))
	for i, seg := range bodyLines {
		if width, _ := util.IndentWidth(seg.Bytes(src), 0); width > 3 {
			return nil, false
		}
		split := splitTableRow(src, seg)
		if !split.startsWithPipe || len(split.cells) == 0 || len(split.cells) > columns {
			return nil, false
		}
		rows[i] = split.cells
	}
	return rows, true
}

func buildTableAST(tableLines, headCells []text.Segment, bodyRows [][]text.Segment, aligns []extast.Alignment) *extast.Table {
	table := extast.NewTable()
	table.SetPos(tableLines[0].Start)
	header := extast.NewTableHeader()
	header.SetPos(tableLines[0].Start)
	populateRowCells(header, headCells, aligns)
	table.AppendChild(header)
	if len(bodyRows) > 0 {
		body := extast.NewTableBody()
		body.SetPos(tableLines[1].Start)
		offset := len(tableLines) - len(bodyRows)
		for i, cells := range bodyRows {
			row := extast.NewTableRow()
			row.SetPos(tableLines[offset+i].Start)
			populateRowCells(row, cells, aligns)
			body.AppendChild(row)
		}
		table.AppendChild(body)
	}
	return table
}

func populateRowCells(row ast.Node, cells []text.Segment, aligns []extast.Alignment) {
	for col, align := range aligns {
		cell := extast.NewTableCell(align)
		if col < len(cells) {
			cell.SetPos(cells[col].Start)
			cell.AppendSource(cells[col])
		}
		row.AppendChild(cell)
	}
}

func replaceParagraphTail(p *ast.Paragraph, lines []text.Segment, tableStart int, table *extast.Table) {
	p.SetSource(lines[:tableStart])
	p.Parent().InsertAfter(p, table)
	if tableStart == 0 {
		p.Parent().RemoveChild(p)
		return
	}
	trimmed := p.Source()
	last := trimmed[tableStart-1]
	if last.Stop > last.Start {
		last.Stop--
		trimmed[tableStart-1] = last
	}
}

func unescapeCustomTableCode(src []byte, tables []*extast.Table) {
	for _, table := range tables {
		_ = ast.Walk(table, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
			cs, ok := node.(*ast.CodeSpan)
			if entering && ok {
				raw := cs.Value.Value(src)
				if next := unescapeOddTablePipes(raw); next != raw {
					cs.Value = text.NewMultiLineValueFromString(next, text.IdentityDecoder)
				}
			}
			return ast.WalkContinue, nil
		})
	}
}

func unescapeOddTablePipes(s string) string {
	if !strings.Contains(s, `\|`) {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	raw := []byte(s)
	for i := range len(raw) {
		if raw[i] == '\\' && i+1 < len(raw) && raw[i+1] == '|' && !isEscapedOutside(raw, 0, i) {
			continue
		}
		out.WriteByte(raw[i])
	}
	return out.String()
}
