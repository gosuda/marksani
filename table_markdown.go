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

type tableRowSplit struct {
	cells          []text.Segment
	hasCodePipe    bool
	pipeFramedHead bool
	startsWithPipe bool
}

type bracketOpen struct {
	openStart  int
	labelStart int
	isImage    bool
}

type inlineRangeScan struct {
	code         [][2]int
	links        [][2]int
	linksByStart [][2]int
	linkTails    [][2]int
	angles       [][2]int
}

const (
	closerGT = iota
	closerPI
	closerComment
	closerCDATA
	closerRParen
	numCachedClosers
)

type codeScanner struct {
	line         []byte
	offsets      []int
	offset       int
	tableRow     bool
	fc           *fragmentContext
	brackets     []bracketOpen
	failed       map[int]bool
	deadTagTail  map[int]bool
	matched      [][2]int
	links        [][2]int
	linkTails    [][2]int
	angles       [][2]int
	nextCloser   [numCachedClosers]int
	cellEnd      int
	cellEndValid bool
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

func matchedBacktickRanges(line []byte, offset int) [][2]int {
	return scanCodeRanges(line, offset, false, nil)
}

func scanCodeRanges(line []byte, offset int, tableRow bool, fc *fragmentContext) [][2]int {
	if bytes.IndexByte(line, '`') < 0 {
		return nil
	}
	return scanInlineRanges(line, nil, offset, tableRow, fc).code
}

func scanInlineRanges(line []byte, offsets []int, offset int, tableRow bool, fc *fragmentContext) inlineRangeScan {
	if !hasInlineRangeTrigger(line, tableRow) {
		return inlineRangeScan{}
	}
	s := codeScanner{line: line, offsets: offsets, offset: offset, tableRow: tableRow, fc: fc}
	for pos := 0; pos < len(line); {
		pos = s.step(pos)
	}
	return inlineRangeScan{
		code:         s.matched,
		links:        s.links,
		linksByStart: orderSpansByStart(s.links),
		linkTails:    s.linkTails,
		angles:       s.angles,
	}
}

func hasInlineRangeTrigger(line []byte, tableRow bool) bool {
	if bytes.IndexByte(line, '`') >= 0 {
		return true
	}
	return !tableRow && bytes.ContainsAny(line, "[<")
}

func orderSpansByStart(spans [][2]int) [][2]int {
	for i := 1; i < len(spans); i++ {
		if spans[i][0] < spans[i-1][0] {
			sorted := slices.Clone(spans)
			slices.SortFunc(sorted, func(a, b [2]int) int { return a[0] - b[0] })
			return sorted
		}
	}
	return spans
}

func (s *codeScanner) srcSpan(start, end int) [2]int {
	if s.offsets == nil {
		return [2]int{s.offset + start, s.offset + end}
	}
	return [2]int{s.offsets[start], s.offsets[end-1] + 1}
}

func (s *codeScanner) step(pos int) int {
	switch s.line[pos] {
	case '\\':
		return stepBackslash(s.line, pos)
	case '`':
		return s.stepBacktickRun(pos)
	case '<':
		return s.stepAngleSpan(pos)
	case '|', '!', '[', ']':
		return s.stepBracketOrPipe(pos)
	default:
		return pos + 1
	}
}

func stepBackslash(line []byte, pos int) int {
	if hasEscapedPunct(line, pos, len(line)) {
		return pos + 2
	}
	return pos + 1
}

func (s *codeScanner) stepBracketOrPipe(pos int) int {
	switch s.line[pos] {
	case '|':
		if s.tableRow {
			s.brackets = s.brackets[:0]
			s.cellEndValid = false
		}
		return pos + 1
	case '!':
		if pos+1 < len(s.line) && s.line[pos+1] == '[' {
			s.brackets = append(s.brackets, bracketOpen{openStart: pos, labelStart: pos + 2, isImage: true})
			return pos + 2
		}
		return pos + 1
	case '[':
		s.brackets = append(s.brackets, bracketOpen{openStart: pos, labelStart: pos + 1})
		return pos + 1
	default:
		return s.stepCloseBracket(pos)
	}
}

func (s *codeScanner) stepCloseBracket(pos int) int {
	if len(s.brackets) == 0 {
		return pos + 1
	}
	open := s.brackets[len(s.brackets)-1]
	s.brackets = s.brackets[:len(s.brackets)-1]
	if end, ok := s.tryInlineLinkTail(pos, open); ok {
		return end
	}
	return s.tryReferenceLinkTail(pos, open)
}

func (s *codeScanner) tryInlineLinkTail(pos int, open bracketOpen) (int, bool) {
	if pos+1 >= len(s.line) || s.line[pos+1] != '(' {
		return 0, false
	}
	limit := s.cellLimit(pos + 1)
	if s.indexBeforeLimit(closerRParen, pos+2, limit, ")") < 0 {
		return 0, false
	}
	end, ok := closedInlineDestEnd(s.line, pos+2, limit)
	if !ok {
		return 0, false
	}
	s.recordLink(open, pos+1, end)
	return end, true
}

func (s *codeScanner) tryReferenceLinkTail(pos int, open bracketOpen) int {
	if s.fc == nil {
		return pos + 1
	}
	limit := s.cellLimit(pos + 1)
	if pos+1 < limit && s.line[pos+1] == '[' {
		if refEnd, ok := findRefLabelClose(s.line[:limit], pos+2); ok {
			return s.finishExplicitRefTail(pos, refEnd, open)
		}
	}
	if hasDefinedRef(s.line[open.labelStart:pos], s.fc) {
		s.recordLink(open, -1, pos+1)
	}
	return pos + 1
}

func (s *codeScanner) finishExplicitRefTail(pos, refEnd int, open bracketOpen) int {
	raw := s.line[pos+2 : refEnd]
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = s.line[open.labelStart:pos]
	}
	if !hasDefinedRef(raw, s.fc) {
		return pos + 1
	}
	s.recordLink(open, pos+1, refEnd+1)
	return refEnd + 1
}

func (s *codeScanner) recordLink(open bracketOpen, tailStart, end int) {
	s.links = append(s.links, s.srcSpan(open.openStart, end))
	if tailStart >= 0 {
		s.linkTails = append(s.linkTails, s.srcSpan(tailStart, end))
	}
	if !open.isImage {
		s.dropLinkBrackets()
	}
}

func (s *codeScanner) dropLinkBrackets() {
	kept := s.brackets[:0]
	for _, b := range s.brackets {
		if b.isImage {
			kept = append(kept, b)
		}
	}
	s.brackets = kept
}

func (s *codeScanner) cellLimit(from int) int {
	if !s.tableRow {
		return len(s.line)
	}
	if s.cellEndValid && s.cellEnd >= from {
		return s.cellEnd
	}
	for i := from; i < len(s.line); i++ {
		if s.line[i] == '\\' && i+1 < len(s.line) {
			i++
			continue
		}
		if s.line[i] == '|' {
			s.cellEnd = i
			s.cellEndValid = true
			return i
		}
	}
	s.cellEnd = len(s.line)
	s.cellEndValid = true
	return s.cellEnd
}

func closedInlineDestEnd(buf []byte, from, limit int) (int, bool) {
	pos := skipInlineSpaces(buf, from, limit)
	if pos >= limit {
		return 0, false
	}
	if buf[pos] == ')' {
		return pos + 1, true
	}
	next, closedByParen, ok := stepClosedDestTarget(buf, pos, limit)
	if !ok {
		return 0, false
	}
	if closedByParen {
		return next, true
	}
	return closedTitleParenEnd(buf, next, limit)
}

func closedTitleParenEnd(buf []byte, pos, limit int) (int, bool) {
	next := skipInlineSpaces(buf, pos, limit)
	if next >= limit {
		return 0, false
	}
	if buf[next] == ')' {
		return next + 1, true
	}
	if next == pos {
		return 0, false
	}
	closer, ok := titleCloserByte(buf[next])
	if !ok {
		return 0, false
	}
	return scanTitleCloseParen(buf, next+1, limit, closer)
}

func scanTitleCloseParen(buf []byte, pos, limit int, closer byte) (int, bool) {
	for pos < limit {
		if hasEscapedPunct(buf, pos, limit) {
			pos += 2
			continue
		}
		if closer == ')' && buf[pos] == '(' {
			return 0, false
		}
		if buf[pos] == closer {
			return parenAfterTitle(buf, pos+1, limit)
		}
		pos++
	}
	return 0, false
}

func parenAfterTitle(buf []byte, pos, limit int) (int, bool) {
	rest := skipInlineSpaces(buf, pos, limit)
	if rest < limit && buf[rest] == ')' {
		return rest + 1, true
	}
	return 0, false
}

func (s *codeScanner) stepAngleSpan(pos int) int {
	limit := s.cellLimit(pos)
	if s.indexBeforeLimit(closerGT, pos+2, limit, ">") < 0 {
		return pos + 1
	}
	if n := s.closedAngleSpanLen(pos, limit); n > 0 {
		if !s.tableRow {
			s.angles = append(s.angles, s.srcSpan(pos, pos+n))
		}
		return pos + n
	}
	return pos + 1
}

func (s *codeScanner) closedAngleSpanLen(pos, limit int) int {
	sub := s.line[pos:limit]
	if len(sub) < 3 {
		return 0
	}
	if isEmailLocalByte(sub[1]) {
		if n := closedAutolinkLen(sub); n > 0 {
			s.dropLinkBrackets()
			return n
		}
	}
	return s.closedHTMLLen(pos, limit)
}

func (s *codeScanner) closedHTMLLen(pos, limit int) int {
	sub := s.line[pos:limit]
	switch sub[1] {
	case '?':
		return s.suffixSpanLen(pos, limit, 2, closerPI, "?>")
	case '!':
		return s.closedBangHTMLLen(pos, limit)
	case '/':
		return closedCloseTagLen(sub)
	default:
		if !isASCIIAlpha(sub[1]) {
			return 0
		}
		return s.closedOpenTagLen(pos, limit)
	}
}

func closedCloseTagLen(sub []byte) int {
	if len(sub) < 4 || !isASCIIAlpha(sub[2]) {
		return 0
	}
	i := 3
	for i < len(sub) && isTagNameByte(sub[i]) {
		i++
	}
	ws := skipInlineSpaces(sub, i, len(sub))
	if ws < len(sub) && sub[ws] == '>' {
		return ws + 1
	}
	return 0
}

func (s *codeScanner) indexBeforeLimit(slot, from, limit int, pat string) int {
	if from >= limit {
		return -1
	}
	idx := s.nextCloser[slot]
	if idx < from {
		rel := bytes.Index(s.line[from:], []byte(pat))
		if rel < 0 {
			idx = len(s.line)
		} else {
			idx = from + rel
		}
		s.nextCloser[slot] = idx
	}
	if idx+len(pat) > limit {
		return -1
	}
	return idx
}

func (s *codeScanner) suffixSpanLen(pos, limit, head, slot int, closer string) int {
	idx := s.indexBeforeLimit(slot, pos+head, limit, closer)
	if idx < 0 {
		return 0
	}
	return idx - pos + len(closer)
}

func (s *codeScanner) closedBangHTMLLen(pos, limit int) int {
	sub := s.line[pos:limit]
	switch {
	case bytes.HasPrefix(sub, []byte("<!-->")):
		return 5
	case bytes.HasPrefix(sub, []byte("<!--->")):
		return 6
	case bytes.HasPrefix(sub, []byte("<!--")):
		return s.suffixSpanLen(pos, limit, 4, closerComment, "-->")
	case bytes.HasPrefix(sub, []byte("<![CDATA[")):
		return s.suffixSpanLen(pos, limit, 9, closerCDATA, "]]>")
	case isASCIIAlpha(sub[2]):
		return s.suffixSpanLen(pos, limit, 2, closerGT, ">")
	default:
		return 0
	}
}

func (s *codeScanner) closedOpenTagLen(pos, limit int) int {
	sub := s.line[pos:limit]
	i := 2
	for i < len(sub) && isTagNameByte(sub[i]) {
		i++
	}
	var visited []int
	for i < len(sub) {
		if s.deadTagTail[pos+i] {
			s.markDeadTagTails(visited)
			return 0
		}
		ws := skipInlineSpaces(sub, i, len(sub))
		if end := openTagCloseLen(sub, ws); end > 0 {
			return end
		}
		visited = append(visited, pos+i)
		next, ok := stepClosedTagAttr(sub, i, ws)
		if !ok {
			s.markDeadTagTails(visited)
			return 0
		}
		i = next
	}
	s.markDeadTagTails(visited)
	return 0
}

func (s *codeScanner) markDeadTagTails(visited []int) {
	if len(visited) == 0 {
		return
	}
	if s.deadTagTail == nil {
		s.deadTagTail = make(map[int]bool, len(visited))
	}
	for _, idx := range visited {
		s.deadTagTail[idx] = true
	}
}

func openTagCloseLen(sub []byte, pos int) int {
	if pos < len(sub) && sub[pos] == '>' {
		return pos + 1
	}
	if pos+1 < len(sub) && sub[pos] == '/' && sub[pos+1] == '>' {
		return pos + 2
	}
	return 0
}

func stepClosedTagAttr(sub []byte, beforeWS, pos int) (int, bool) {
	if pos == beforeWS || pos >= len(sub) || !isAttrNameStart(sub[pos]) {
		return 0, false
	}
	i := pos + 1
	for i < len(sub) && isAttrNameByte(sub[i]) {
		i++
	}
	eq := skipInlineSpaces(sub, i, len(sub))
	if eq >= len(sub) || sub[eq] != '=' {
		return i, true
	}
	return consumeClosedAttrVal(sub, skipInlineSpaces(sub, eq+1, len(sub)))
}

func consumeClosedAttrVal(sub []byte, pos int) (int, bool) {
	if pos >= len(sub) {
		return 0, false
	}
	if sub[pos] == '"' || sub[pos] == '\'' {
		end := bytes.IndexByte(sub[pos+1:], sub[pos])
		if end < 0 {
			return 0, false
		}
		return pos + end + 2, true
	}
	i := pos
	for i < len(sub) && isUnquotedAttrByte(sub[i]) {
		i++
	}
	return i, i > pos
}

func closedAutolinkLen(sub []byte) int {
	stop := parser.ScanEmail(sub[1:])
	if stop < 0 {
		stop = parser.ScanURL(sub[1:])
	}
	if stop < 0 || 1+stop >= len(sub) || sub[1+stop] != '>' {
		return 0
	}
	return stop + 2
}

func (s *codeScanner) stepBacktickRun(pos int) int {
	n := backtickRunLen(s.line, pos)
	if s.failed[n] {
		return pos + n
	}
	closePos := findNextBacktickRun(s.line, pos+n, n)
	if closePos < 0 {
		if s.failed == nil {
			s.failed = make(map[int]bool)
		}
		s.failed[n] = true
		return pos + n
	}
	end := closePos + n
	s.matched = append(s.matched, s.srcSpan(pos, end))
	return end
}

func backtickRunLen(line []byte, pos int) int {
	i := pos
	for i < len(line) && line[i] == '`' {
		i++
	}
	return i - pos
}

func findNextBacktickRun(line []byte, from, width int) int {
	for i := from; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		n := backtickRunLen(line, i)
		if n == width {
			return i
		}
		i += n
	}
	return -1
}

func insideCodeRange(ranges [][2]int, pos int) (int, bool) {
	idx := firstSpanEndAfter(ranges, pos)
	if idx < len(ranges) && pos >= ranges[idx][0] {
		return ranges[idx][1], true
	}
	return 0, false
}

func lastCodeEndBefore(ranges [][2]int, minIdx, pos int) int {
	idx := firstSpanEndAfter(ranges, pos)
	if idx > 0 && ranges[idx-1][1] > minIdx {
		return ranges[idx-1][1]
	}
	return minIdx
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

func splitTableRow(src []byte, seg text.Segment, fc *fragmentContext) tableRowSplit {
	start, stop := trimWhitespaceSpan(src, seg.Start, seg.Stop)
	if start >= stop {
		return tableRowSplit{}
	}
	code := scanCodeRanges(src[start:stop], start, true, fc)
	leadPipe := isStructuralPipe(src, start, start, code)
	trailPipe := stop-1 > start && isStructuralPipe(src, start, stop-1, code)
	out := tableRowSplit{
		hasCodePipe:    hasPipeInsideCode(src, code),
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
		head := splitTableRow(src, lines[i-1], fc)
		if !validDelimiterHeader(head, len(aligns)) {
			return true
		}
		fc.addTableCells(len(aligns) * (len(lines) - i))
		rows := collectBodySplits(src, lines[i+1:], fc)
		table := buildTableAST(lines[i-1:], head.cells, rows, aligns)
		fc.customTables = append(fc.customTables, table)
		replaceParagraphTail(p, lines, i-1, table)
		return true
	}
	return false
}

func validDelimiterHeader(head tableRowSplit, columns int) bool {
	if head.hasCodePipe {
		return len(head.cells) == columns
	}
	return len(head.cells) > 0 && len(head.cells) <= columns
}

func collectBodySplits(src []byte, bodyLines []text.Segment, fc *fragmentContext) [][]text.Segment {
	rows := make([][]text.Segment, len(bodyLines))
	for i, seg := range bodyLines {
		rows[i] = splitTableRow(src, seg, fc).cells
	}
	return rows
}

func tryFrontierPartialTable(p *ast.Paragraph, src []byte, fc *fragmentContext) {
	lines := p.Source()
	if len(lines) < 2 || !segmentReachesFrontier(src, lines[len(lines)-1], fc.frontier) {
		return
	}
	startIdx := findPipeTableStart(src, lines, fc)
	if startIdx < 0 {
		return
	}
	head := splitTableRow(src, lines[startIdx], fc)
	columns := len(head.cells)
	rows, ok := collectPartialBodyRows(src, lines[startIdx+1:], columns, fc)
	if !ok {
		return
	}
	fc.addTableCells(columns * (len(lines) - startIdx))
	aligns := slices.Repeat([]extast.Alignment{extast.AlignNone}, columns)
	table := buildTableAST(lines[startIdx:], head.cells, rows, aligns)
	fc.customTables = append(fc.customTables, table)
	replaceParagraphTail(p, lines, startIdx, table)
}

func findPipeTableStart(src []byte, lines []text.Segment, fc *fragmentContext) int {
	for i := 0; i+1 < len(lines); i++ {
		if width, _ := util.IndentWidth(lines[i].Bytes(src), 0); width > 3 {
			continue
		}
		head := splitTableRow(src, lines[i], fc)
		if head.pipeFramedHead && len(head.cells) >= 2 {
			return i
		}
	}
	return -1
}

func collectPartialBodyRows(src []byte, bodyLines []text.Segment, columns int, fc *fragmentContext) ([][]text.Segment, bool) {
	rows := make([][]text.Segment, len(bodyLines))
	for i, seg := range bodyLines {
		if width, _ := util.IndentWidth(seg.Bytes(src), 0); width > 3 {
			return nil, false
		}
		split := splitTableRow(src, seg, fc)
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
	if tableStart == 0 {
		table.SetBlankPreviousLines(p.HasBlankPreviousLines())
	}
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
