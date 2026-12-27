package marksani

import (
	"bytes"
	"html"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	gmhtml "github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

const (
	maxInlineMathBytes = 4096
	bareMathFuncs      = "|sin|cos|tan|cot|sec|csc|sinh|cosh|tanh|coth|sech|csch|arcsin|arccos|arctan|arccot|arcsec|arccsc|arsinh|arcosh|artanh|arcsinh|arccosh|arctanh|log|ln|lg|exp|arg|deg|dim|ker|hom|det|gcd|lcm|mod|bmod|pmod|Pr|lim|limsup|liminf|sup|inf|max|min|argmax|argmin|sgn|"
)

var (
	kindDisplayMath = ast.NewNodeKind("MarksaniDisplayMath")
	kindInlineMath  = ast.NewNodeKind("MarksaniInlineMath")
	shellBridge     = bridgeSpec{leadFn: leadingShellPathLen, shellLead: true}
	amountBridge    = bridgeSpec{leadFn: leadingAmountLen, shellLead: false}
)

type bridgeSpec struct {
	leadFn       func([]byte) int
	shellLead    bool
	explicitStop bool
	cjkStop      bool
	proseLink    bool
	introBridge  bool
}

type displayMathNode struct {
	ast.BaseBlock
	spanStart int
	spanEnd   int
	closer    string
	openLine  text.Segment
	closeLine text.Segment
	segments  []text.Segment
	closed    bool
}

func newDisplayMathNode(start, end int, closer string) *displayMathNode {
	n := &displayMathNode{spanStart: start, spanEnd: end, closer: closer}
	n.Init(n)
	n.SetPos(start)
	return n
}

func (*displayMathNode) Kind() ast.NodeKind { return kindDisplayMath }

func (n *displayMathNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

func (*displayMathNode) IsRaw() bool { return true }

type inlineMathNode struct {
	ast.BaseInline
	rawStart  int
	rawStop   int
	bodyStart int
	bodyStop  int
}

func newInlineMathNode(rawStart, rawStop, bodyStart, bodyStop int) *inlineMathNode {
	n := &inlineMathNode{rawStart: rawStart, rawStop: rawStop, bodyStart: bodyStart, bodyStop: bodyStop}
	n.Init(n)
	n.SetPos(rawStart)
	return n
}

func (*inlineMathNode) Kind() ast.NodeKind { return kindInlineMath }

func (n *inlineMathNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type displayMathBlockParser struct{}

func (displayMathBlockParser) Trigger() []byte { return []byte{'$', '\\'} }

func (displayMathBlockParser) CanInterruptParagraph() bool { return true }

func (displayMathBlockParser) CanAcceptIndentedLine() bool { return false }

func (displayMathBlockParser) Open(parent ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	width, pos := util.IndentWidth(line, reader.LineOffset())
	if width > 3 || pos >= len(line) {
		return nil, parser.NoChildren
	}
	src := reader.Source()
	if single := trySingleLineDisplayMath(src, seg, pos); single != nil {
		return single, parser.NoChildren
	}
	fc := pc.(*fragmentContext)
	if multi := tryMultilineDisplayMath(parent, src, seg, pos, fc); multi != nil {
		return multi, parser.NoChildren
	}
	return nil, parser.NoChildren
}

func (displayMathBlockParser) Continue(node ast.Node, reader text.Reader, _ parser.Context) parser.State {
	n := node.(*displayMathNode)
	if n.closed {
		return parser.Close
	}
	line, seg := reader.PeekLine()
	width, pos := util.IndentWidth(line, reader.LineOffset())
	if width <= 3 && bytes.Equal(bytes.TrimRight(line[pos:], " \t\n"), []byte(n.closer)) {
		n.closed = true
		n.spanEnd = seg.Stop
		n.closeLine = text.NewSegment(seg.Start+pos, seg.Stop)
		reader.AdvanceToEOL()
		return parser.Close
	}
	n.segments = append(n.segments, seg)
	n.spanEnd = seg.Stop
	reader.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (displayMathBlockParser) Close(_ ast.Node, _ text.Reader, _ parser.Context) {}

func trySingleLineDisplayMath(src []byte, seg text.Segment, pos int) *displayMathNode {
	start := seg.Start + pos
	trimmed := bytes.TrimRight(src[start:seg.Stop], " \t\n")
	openLen, closer := singleLineMathPair(trimmed)
	if openLen == 0 || len(trimmed) <= openLen+len(closer) || !bytes.HasSuffix(trimmed, []byte(closer)) {
		return nil
	}
	if closer == `\]` && !oddBackslashesBefore(trimmed, len(trimmed)-1) {
		return nil
	}
	bodyStart := start + openLen
	bodyStop := start + len(trimmed) - len(closer)
	if !validSingleLineMathBody(trimmed, src[bodyStart:bodyStop], closer) {
		return nil
	}
	n := newDisplayMathNode(start, seg.Stop, closer)
	n.closed = true
	n.segments = []text.Segment{text.NewSegment(bodyStart, bodyStop)}
	return n
}

func validSingleLineMathBody(trimmed, body []byte, closer string) bool {
	if len(matchedBacktickRanges(trimmed, 0)) > 0 {
		return false
	}
	if closer == "$$" && hasUnescapedDollar(body) {
		return false
	}
	return len(bytes.TrimSpace(body)) > 0
}

func singleLineMathPair(trimmed []byte) (int, string) {
	switch {
	case bytes.HasPrefix(trimmed, []byte("$$")):
		return 2, "$$"
	case bytes.HasPrefix(trimmed, []byte(`\[`)):
		return 2, `\]`
	case bytes.HasPrefix(trimmed, []byte(`\begin{`)):
		env, ok := displayMathEnvName(trimmed)
		if ok {
			return len(`\begin{`) + len(env) + 1, `\end{` + env + `}`
		}
	}
	return 0, ""
}

func displayMathEnvName(trimmed []byte) (string, bool) {
	rest := trimmed[len(`\begin{`):]
	end := bytes.IndexByte(rest, '}')
	if end <= 0 {
		return "", false
	}
	name := string(rest[:end])
	switch name {
	case "equation", "equation*", "align", "align*", "gather", "gather*":
		return name, true
	default:
		return "", false
	}
}

func tryMultilineDisplayMath(parent ast.Node, src []byte, seg text.Segment, pos int, fc *fragmentContext) *displayMathNode {
	start := seg.Start + pos
	trimmed := bytes.TrimRight(src[start:seg.Stop], " \t\n")
	openLen, closer := singleLineMathPair(trimmed)
	if openLen == 0 || len(trimmed) != openLen || !fc.canOpenMultilineMath(parent, src, seg.Stop, closer) {
		return nil
	}
	n := newDisplayMathNode(start, seg.Stop, closer)
	n.openLine = text.NewSegment(start, seg.Stop)
	return n
}

func (pc *fragmentContext) canOpenMultilineMath(parent ast.Node, src []byte, from int, closer string) bool {
	docRoot := parent.Kind() == ast.KindDocument
	if !pc.heal && docRoot && pc.missingCloser[closer] {
		return false
	}
	matched, ended, hasBody := scanMultilineMathCloser(parent, src, from, []byte(closer))
	if matched || ended {
		return matched
	}
	pc.rememberMissingCloser(docRoot, closer)
	return pc.heal && pc.frontier > 0 && hasBody
}

func scanMultilineMathCloser(parent ast.Node, src []byte, from int, target []byte) (bool, bool, bool) {
	hasBody := false
	for pos := from; pos < len(src); {
		end := lineEndAt(src, pos)
		matched, ended, body := stepContainerCloser(parent, src[pos:end], pos, target)
		if matched || ended {
			return matched, ended, hasBody
		}
		hasBody = hasBody || body
		pos = end
	}
	return false, false, hasBody
}

func (pc *fragmentContext) rememberMissingCloser(docRoot bool, closer string) {
	if !docRoot {
		return
	}
	if pc.missingCloser == nil {
		pc.missingCloser = make(map[string]bool)
	}
	pc.missingCloser[closer] = true
}

func stepContainerCloser(parent ast.Node, line []byte, lineStart int, target []byte) (bool, bool, bool) {
	r := text.NewReader(line, text.IdentityDecoder)
	if !consumePrefix(parent, r, lineStart) {
		return false, !blankAfterQuotes(parent, line), false
	}
	rest, _ := r.PeekLine()
	width, pos := util.IndentWidth(rest, r.LineOffset())
	if width <= 3 && bytes.Equal(bytes.TrimRight(rest[pos:], " \t\n"), target) {
		return true, false, false
	}
	return false, false, hasProvisionalMathBody(rest, target)
}

func hasProvisionalMathBody(rest, target []byte) bool {
	trimmed := bytes.TrimSpace(rest)
	if len(trimmed) == 0 {
		return false
	}
	return string(target) != "$$" || string(trimmed) != "$"
}

func blankAfterQuotes(parent ast.Node, line []byte) bool {
	quotes := 0
	for p := parent; p != nil; p = p.Parent() {
		if p.Kind() == ast.KindBlockquote {
			quotes++
		}
	}
	for range quotes {
		width, pos := util.IndentWidth(line, 0)
		if width > 3 || pos >= len(line) || line[pos] != '>' {
			return false
		}
		line = line[pos+1:]
	}
	return len(bytes.Trim(line, " \t\n")) == 0
}

func (pc *fragmentContext) blockInlineRanges(parent ast.Node, src []byte) inlineRangeScan {
	if ranges, ok := pc.inlineRanges[parent]; ok {
		return ranges
	}
	if pc.inlineRanges == nil {
		pc.inlineRanges = make(map[ast.Node]inlineRangeScan)
	}
	buf, offsets, offset := collectBlockBytes(parent, src)
	ranges := scanInlineRanges(buf, offsets, offset, false, pc)
	pc.inlineRanges[parent] = ranges
	return ranges
}

func collectBlockBytes(parent ast.Node, src []byte) ([]byte, []int, int) {
	lines := nodeSource(parent)
	if len(lines) == 0 {
		return nil, nil, 0
	}
	if contiguousSegments(lines) {
		return src[lines[0].Start:lines[len(lines)-1].Stop], nil, lines[0].Start
	}
	var buf []byte
	var offsets []int
	for _, seg := range lines {
		for i := seg.Start; i < seg.Stop; i++ {
			buf = append(buf, src[i])
			offsets = append(offsets, i)
		}
	}
	return buf, offsets, 0
}

func contiguousSegments(lines []text.Segment) bool {
	for i := 1; i < len(lines); i++ {
		if lines[i].Start != lines[i-1].Stop {
			return false
		}
	}
	return true
}

func codeWindowFrom(code [][2]int, base, lineLen int) (int, bool) {
	idx := firstSpanEndAfter(code, base)
	if idx < len(code) {
		return max(0, min(code[idx][0], base+lineLen)-base), true
	}
	return lineLen, false
}

func firstSpanStartAfter(spans [][2]int, pos int) int {
	idx, _ := slices.BinarySearchFunc(spans, pos, func(r [2]int, target int) int {
		if r[0] <= target {
			return -1
		}
		return 1
	})
	return idx
}

func firstSpanEndAfter(spans [][2]int, pos int) int {
	idx, _ := slices.BinarySearchFunc(spans, pos, func(r [2]int, target int) int {
		if r[1] <= target {
			return -1
		}
		return 1
	})
	return idx
}

type spanCursor struct {
	spans [][2]int
	base  int
	idx   int
}

func newFollowingSpanCursor(spans [][2]int, base int) spanCursor {
	return spanCursor{spans: spans, base: base, idx: firstSpanEndAfter(spans, base)}
}

func (c *spanCursor) skipEndAt(pos int) (int, bool) {
	for c.idx < len(c.spans) && c.spans[c.idx][1] <= pos {
		c.idx++
	}
	if c.idx < len(c.spans) && c.spans[c.idx][0] > c.base && pos >= c.spans[c.idx][0] {
		return c.spans[c.idx][1], true
	}
	return 0, false
}

func (pc *fragmentContext) markInvalidDollar(pos int) {
	if pc.invalidDollars == nil {
		pc.invalidDollars = make(map[int]bool)
	}
	pc.invalidDollars[pos] = true
}

func (pc *fragmentContext) isInvalidDollar(pos int) bool {
	return pc.invalidDollars[pos]
}

func (pc *fragmentContext) cachedLookaheadMath(pos int) (bool, bool) {
	v := pc.lookaheadMath[pos]
	return v == 2, v != 0
}

func (pc *fragmentContext) setLookaheadMath(pos int, ok bool) {
	if pc.lookaheadMath == nil {
		pc.lookaheadMath = make(map[int]uint8)
	}
	if ok {
		pc.lookaheadMath[pos] = 2
		return
	}
	pc.lookaheadMath[pos] = 1
}

func finalizeDisplayMath(src []byte, doc ast.Node, pc *fragmentContext) {
	var nodes []*displayMathNode
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if dm, ok := node.(*displayMathNode); entering && ok {
			nodes = append(nodes, dm)
		}
		return ast.WalkContinue, nil
	})
	for _, dm := range nodes {
		normalizeDisplayMath(src, dm, pc.canHealSpan(src, dm.spanStart, dm.spanEnd))
	}
}

func (pc *fragmentContext) canHealSpan(src []byte, start, stop int) bool {
	return pc.heal && segmentReachesFrontier(src, text.NewSegment(start, stop), pc.frontier)
}

func normalizeDisplayMath(src []byte, dm *displayMathNode, heal bool) {
	if !dm.closed && !heal {
		revertDisplayMathToParagraph(src, dm)
		return
	}
	trimTrailingMathNewline(src, dm)
	if !dm.closed && dm.closer == "$$" {
		stripPartialClosingDollar(src, dm)
		trimTrailingMathNewline(src, dm)
	}
	if !hasVisibleSegments(src, dm.segments) {
		revertDisplayMathToParagraph(src, dm)
	}
}

func trimTrailingMathNewline(src []byte, dm *displayMathNode) {
	if len(dm.segments) == 0 {
		return
	}
	last := &dm.segments[len(dm.segments)-1]
	if last.Stop > last.Start && src[last.Stop-1] == '\n' {
		last.Stop--
	}
	dropEmptyLastSegment(dm)
}

func stripPartialClosingDollar(src []byte, dm *displayMathNode) {
	if len(dm.segments) == 0 {
		return
	}
	last := &dm.segments[len(dm.segments)-1]
	body := src[last.Start:last.Stop]
	if len(body) > 0 && body[len(body)-1] == '$' && !oddBackslashesBefore(body, len(body)-1) {
		if len(body) < 2 || body[len(body)-2] != '$' {
			last.Stop--
		}
	}
	dropEmptyLastSegment(dm)
}

func dropEmptyLastSegment(dm *displayMathNode) {
	if n := len(dm.segments); n > 0 && dm.segments[n-1].Start == dm.segments[n-1].Stop {
		dm.segments = dm.segments[:n-1]
	}
}

func hasVisibleSegments(src []byte, segs []text.Segment) bool {
	for _, seg := range segs {
		if len(bytes.TrimSpace(src[seg.Start:seg.Stop])) > 0 {
			return true
		}
	}
	return false
}

func revertDisplayMathToParagraph(src []byte, dm *displayMathNode) {
	all := append([]text.Segment{dm.openLine}, dm.segments...)
	if dm.closed && dm.closeLine.Stop > 0 {
		all = append(all, dm.closeLine)
	}
	if prev := adjacentPrevParagraph(src, dm); prev != nil {
		appendLinesToParagraph(src, prev, all)
		dm.Parent().RemoveChild(dm)
		return
	}
	para := ast.NewParagraph()
	para.SetPos(dm.spanStart)
	para.SetSource(all)
	appendTextLeaves(src, para, all)
	dm.Parent().ReplaceChild(dm, para)
}

func adjacentPrevParagraph(src []byte, dm *displayMathNode) *ast.Paragraph {
	prev, ok := dm.PreviousSibling().(*ast.Paragraph)
	if !ok {
		return nil
	}
	lines := prev.Source()
	if len(lines) == 0 {
		return nil
	}
	stop := lines[len(lines)-1].Stop
	if stop == 0 || stop > dm.spanStart || src[stop-1] != '\n' || bytes.IndexByte(src[stop:dm.spanStart], '\n') >= 0 {
		return nil
	}
	return prev
}

func appendLinesToParagraph(src []byte, para *ast.Paragraph, extra []text.Segment) {
	lines := slices.Clone(para.Source())
	prevStop := lines[len(lines)-1].Stop
	ensureParagraphSoftBreak(para, prevStop-1)
	para.SetSource(append(lines, extra...))
	appendTextLeaves(src, para, extra)
}

func ensureParagraphSoftBreak(para *ast.Paragraph, nlPos int) {
	if last, ok := para.LastChild().(*ast.Text); ok {
		last.SetSoftLineBreak(true)
		return
	}
	br := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(nlPos, nlPos), text.IdentityDecoder))
	br.SetSoftLineBreak(true)
	para.AppendChild(br)
}

func appendTextLeaves(src []byte, para *ast.Paragraph, segs []text.Segment) {
	for i, seg := range segs {
		stop := len(bytes.TrimRight(src[seg.Start:seg.Stop], "\n")) + seg.Start
		leaf := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(seg.Start, stop), text.NewDecoder()))
		leaf.SetSoftLineBreak(i+1 < len(segs))
		para.AppendChild(leaf)
	}
}

func promoteMathFences(src []byte, doc ast.Node, pc *fragmentContext) {
	var fences []*ast.CodeBlock
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if cb, ok := node.(*ast.CodeBlock); entering && ok && cb.CodeBlockKind == ast.CodeBlockKindFenced {
			if lang, _ := cb.Language(src); isMathLanguage(lang) {
				fences = append(fences, cb)
			}
		}
		return ast.WalkContinue, nil
	})
	for _, cb := range fences {
		convertMathFence(src, cb, pc)
	}
}

func isMathLanguage(lang string) bool {
	switch strings.ToLower(lang) {
	case "math", "latex", "tex", "katex":
		return true
	default:
		return false
	}
}

func convertMathFence(src []byte, cb *ast.CodeBlock, pc *fragmentContext) {
	start := cb.Pos()
	lines := slices.Clone(cb.Value.Segments())
	end := lineEndAt(src, start)
	if len(lines) > 0 {
		end = lines[len(lines)-1].Stop
	}
	width := util.TrimLeftLength(src[start:], src[start:start+1])
	limit := fenceCloseLimit(src, cb)
	closed := end < limit && hasClosingFence(src[end:limit], src[start], width)
	if !closed && !pc.canHealSpan(src, start, end) {
		return
	}
	if closed {
		end = lineEndAt(src, end)
	}
	dm := newDisplayMathNode(start, end, "")
	dm.closed = closed
	dm.segments = lines
	trimTrailingMathNewline(src, dm)
	cb.Parent().ReplaceChild(cb, dm)
}

func hasClosingFence(region []byte, ch byte, width int) bool {
	line := region[:lineEndAt(region, 0)]
	closer := bytes.TrimLeft(line, " \t>")
	if len(closer) < width {
		return false
	}
	rest := closer[util.TrimLeftLength(closer, []byte{ch}):]
	return len(closer)-len(rest) >= width && len(bytes.Trim(rest, " \t\r\n")) == 0
}

func fenceCloseLimit(src []byte, cb *ast.CodeBlock) int {
	limit := len(src)
	for cur := ast.Node(cb); cur != nil; cur = cur.Parent() {
		if next := sourceGroupEnd(cur).NextSibling(); next != nil {
			pos := sourceGroupEnd(next).Pos()
			limit = min(limit, bytes.LastIndexByte(src[:pos], '\n')+1)
		}
	}
	return limit
}

func lineEndAt(src []byte, start int) int {
	if i := bytes.IndexByte(src[start:], '\n'); i >= 0 {
		return start + i + 1
	}
	return len(src)
}

type inlineMathParser struct{}

type inlineMathScan struct {
	parent     ast.Node
	src        []byte
	content    []byte
	scanLen    int
	beforeCode bool
	ranges     inlineRangeScan
	seg        text.Segment
	block      text.Reader
	fc         *fragmentContext
}

func (inlineMathParser) Trigger() []byte { return []byte{'$', '\\'} }

func (inlineMathParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	fc := pc.(*fragmentContext)
	src := block.Source()
	content := bytes.TrimRight(line, "\r\n")
	ranges := fc.blockInlineRanges(parent, src)
	scanLen, blocked := codeWindowFrom(ranges.code, seg.Start, len(content))
	if line[0] == '\\' {
		return parseParenInlineMath(content[:scanLen], seg.Start, block)
	}
	scan := inlineMathScan{
		parent:     parent,
		src:        src,
		content:    content,
		scanLen:    scanLen,
		beforeCode: blocked,
		ranges:     ranges,
		seg:        seg,
		block:      block,
		fc:         fc,
	}
	return scan.parseDollar(line)
}

func parseParenInlineMath(window []byte, base int, block text.Reader) ast.Node {
	if len(window) < 5 || window[1] != '(' {
		return nil
	}
	closeIdx := findParenMathClose(window)
	if closeIdx < 0 {
		return nil
	}
	body := window[2:closeIdx]
	if len(bytes.TrimSpace(body)) == 0 || len(body) > maxInlineMathBytes {
		return nil
	}
	block.Advance(closeIdx + 2)
	return newInlineMathNode(base, base+closeIdx+2, base+2, base+closeIdx)
}

func findParenMathClose(window []byte) int {
	for i := 2; i < len(window); i++ {
		if window[i] == '\\' {
			if i+1 < len(window) && window[i+1] == ')' {
				return i
			}
			i++
		}
	}
	return -1
}

func (s inlineMathScan) parseDollar(line []byte) ast.Node {
	if multi := consumeMultiDollar(line, s.seg, s.block); multi != nil {
		return multi
	}
	if s.fc.isInvalidDollar(s.seg.Start) {
		return nil
	}
	window := s.content[:s.scanLen]
	first, ok := eligibleDollarFirst(window, s.block.PrecedingCharacter())
	if !ok {
		return nil
	}
	if unicode.IsDigit(first) {
		return s.parseDigit(window)
	}
	return s.parseAlpha(window)
}

func consumeMultiDollar(line []byte, seg text.Segment, block text.Reader) ast.Node {
	n := 1
	for n < len(line) && line[n] == '$' {
		n++
	}
	if n < 2 {
		return nil
	}
	val := text.NewSingleLineValueFromSegment(seg.WithStop(seg.Start+n), block.Decoder())
	block.Advance(n)
	return ast.NewText(val)
}

func eligibleDollarFirst(content []byte, before rune) (rune, bool) {
	if len(content) <= 1 || unicode.IsLetter(before) || unicode.IsNumber(before) {
		return 0, false
	}
	first, _ := utf8.DecodeRune(content[1:])
	if unicode.IsSpace(first) || first == '(' || first == '{' {
		return 0, false
	}
	return first, true
}

func (s inlineMathScan) parseDigit(window []byte) ast.Node {
	closeIdx := s.nextCloser(window)
	if closeIdx < 0 {
		return nil
	}
	return s.finishClosedDigit(closeIdx, window[1:closeIdx])
}

func (s inlineMathScan) finishClosedDigit(closeIdx int, body []byte) ast.Node {
	if !withinInlineMathLimit(body) {
		return nil
	}
	base := s.seg.Start
	stop := base + closeIdx
	hasOp := hasDigitMathOp(body)
	if !spaceBefore(s.content, closeIdx) && !currencySafeAfter(s.content, closeIdx) {
		s.maybeRejectDigitCloser(base, stop, body, hasOp)
		return nil
	}
	if !hasOp || s.crossedDigitProseLink(base, stop) || !validClosedDigitBody(s.content, closeIdx, body) {
		return nil
	}
	s.block.Advance(closeIdx + 1)
	return newInlineMathNode(base, stop+1, base+1, stop)
}

func withinInlineMathLimit(body []byte) bool {
	return len(body) > 0 && len(body) <= maxInlineMathBytes
}

func (s inlineMathScan) maybeRejectDigitCloser(base, stop int, body []byte, hasOp bool) {
	if hasOp && validRejectedDigitBody(body) && !s.crossedRejectedLink(base, stop, amountBridge) {
		s.fc.markInvalidDollar(stop)
	}
}

func validRejectedDigitBody(body []byte) bool {
	return withinInlineMathLimit(body) && !numericProseBoundary(body)
}

func hasDigitMathOp(body []byte) bool {
	return string(body) == "0" || bytes.ContainsAny(body, `\^_=+-*/<>`)
}

func validClosedDigitBody(content []byte, closeIdx int, body []byte) bool {
	return validClosedInlineBody(content, closeIdx, body) && !numericProseBoundary(body)
}

func (s inlineMathScan) parseAlpha(window []byte) ast.Node {
	if closeIdx := s.nextCloser(window); closeIdx >= 0 {
		return s.finishClosedAlpha(closeIdx)
	}
	trimmed, ok := openAlphaCandidate(s.content, s.seg.Start, s.fc)
	if !ok || s.beforeCode || s.fc.inProtectedLabel(s.parent, s.seg.Start) || s.hasOpenProseLink(s.seg.Start) {
		return nil
	}
	s.block.Advance(len(s.content))
	return newInlineMathNode(s.seg.Start, s.seg.Start+len(s.content), s.seg.Start+1, s.seg.Start+1+len(trimmed))
}

func (s inlineMathScan) finishClosedAlpha(closeIdx int) ast.Node {
	body := s.content[1:closeIdx]
	if !withinInlineMathLimit(body) {
		return nil
	}
	base := s.seg.Start
	stop := base + closeIdx
	if !spaceBefore(s.content, closeIdx) && !currencySafeAfter(s.content, closeIdx) {
		s.maybeRejectAlphaCloser(base, stop, body)
		return nil
	}
	if s.crossedClosedProseLink(base, stop) || !s.validClosedAlpha(closeIdx, stop, body) {
		return nil
	}
	s.block.Advance(closeIdx + 1)
	return newInlineMathNode(base, stop+1, base+1, stop)
}

func (s inlineMathScan) validClosedAlpha(closeIdx, stop int, body []byte) bool {
	if !validClosedInlineBody(s.content, closeIdx, body) || isShellVariable(body) || hasShellOpenIntroBridge(body) {
		return false
	}
	if hasShellCJKStopBridge(body) || hasShellTrailingCJKNote(body) {
		return !s.startsSeparateFormula(stop)
	}
	return true
}

func (s inlineMathScan) maybeRejectAlphaCloser(base, stop int, body []byte) {
	if len(body) > maxInlineMathBytes || s.crossedRejectedLink(base, stop, shellBridge) {
		return
	}
	if hasShellFormulaIntroBridge(body) || hasShellTrailingCJKNote(body) {
		return
	}
	s.fc.markInvalidDollar(stop)
}

func hasShellTrailingCJKNote(body []byte) bool {
	prefix, inner, ok := splitTrailingParenNote(body)
	if !ok || !hasCJKPair(inner) || !isClosedGroupProseSafe(inner, true) {
		return false
	}
	n := shellBridge.leadFn(prefix)
	if n == 0 || n >= len(prefix) {
		return false
	}
	return validShellCJKNoteTail(prefix[n:])
}

func splitTrailingParenNote(body []byte) ([]byte, []byte, bool) {
	if len(body) < 4 {
		return nil, nil, false
	}
	opener, closerLen, ok := trailingNoteOpener(body)
	if !ok {
		return nil, nil, false
	}
	openPos := findMatchingTrailingNoteStart(body[:len(body)-closerLen], opener)
	if openPos <= 0 {
		return nil, nil, false
	}
	prefix := bytes.TrimRight(body[:openPos], " \t")
	return prefix, body[openPos+len(opener) : len(body)-closerLen], len(prefix) > 0
}

func trailingNoteOpener(body []byte) (string, int, bool) {
	if body[len(body)-1] == ')' && !oddBackslashesBefore(body, len(body)-1) {
		return "(", 1, true
	}
	if r, size := utf8.DecodeLastRune(body); r == '）' {
		return "（", size, true
	}
	return "", 0, false
}

func findMatchingTrailingNoteStart(prefix []byte, opener string) int {
	closer := ")"
	if opener == "（" {
		closer = "）"
	}
	escaped := escapedBytes(prefix)
	depth := 1
	for i := len(prefix); i > 0; {
		r, size := utf8.DecodeLastRune(prefix[:i])
		i -= size
		if size == 1 && escaped[i] {
			continue
		}
		depth += noteRuneDepthDelta(string(r), opener, closer)
		if depth == 0 {
			return i
		}
	}
	return -1
}

func noteRuneDepthDelta(ch, opener, closer string) int {
	switch ch {
	case closer:
		return 1
	case opener:
		return -1
	default:
		return 0
	}
}

func validShellCJKNoteTail(tail []byte) bool {
	spec := shellBridge
	spec.explicitStop = !isHTMLSpace(tail[0])
	spec.cjkStop = allowsSingleCJKCue(tail, true)
	spec.introBridge = true
	rest, ok := trimBridgeStart(tail)
	if !ok || !isBridgeSafe(rest, spec) {
		return false
	}
	return hasCJKPair(rest) || hasExplicitCJKCue(rest, spec.cjkStop)
}

func hasShellFormulaIntroBridge(body []byte) bool {
	return hasShellOpenIntroBridge(body) || hasShellCJKStopBridge(body)
}

func hasShellOpenIntroBridge(body []byte) bool {
	if !endsAtFormulaIntro(body) {
		return false
	}
	before, cjkStopIntro := splitFormulaIntro(body)
	if cjkStopIntro {
		return false
	}
	n := shellBridge.leadFn(before)
	if n == 0 || n >= len(before) {
		return false
	}
	return validShellIntroTail(before[n:])
}

func hasShellCJKStopBridge(body []byte) bool {
	before, cjkStopIntro := splitFormulaIntro(body)
	if !cjkStopIntro {
		return false
	}
	n := shellBridge.leadFn(before)
	if n == 0 || n > len(before) {
		return false
	}
	return n == len(before) || validShellIntroTail(before[n:])
}

func splitFormulaIntro(body []byte) ([]byte, bool) {
	r, size := utf8.DecodeLastRune(body)
	cjkStop := r >= 0x3000 && strings.ContainsRune("：；，、", r)
	return body[:len(body)-size], cjkStop
}

func validShellIntroTail(tail []byte) bool {
	spec := shellBridge
	spec.explicitStop = !isHTMLSpace(tail[0])
	spec.cjkStop = allowsSingleCJKCue(tail, false)
	spec.introBridge = true
	rest, ok := trimBridgeStart(tail)
	if !ok || !isBridgeSafe(rest, spec) {
		return false
	}
	return isBlankOrProseDash(rest) || hasProseWord(rest) || hasExplicitCJKCue(rest, spec.cjkStop)
}

func isBlankOrProseDash(rest []byte) bool {
	trimmed := bytes.TrimSpace(rest)
	if len(trimmed) == 0 {
		return true
	}
	switch string(trimmed) {
	case "-", "--", "—", "–":
		return true
	default:
		return false
	}
}

func openAlphaCandidate(content []byte, base int, fc *fragmentContext) ([]byte, bool) {
	if !fc.heal || fc.frontier <= 0 {
		return nil, false
	}
	trimmed := bytes.TrimRight(content[1:], " \t")
	if !validOpenAlphaBody(trimmed) || base+1+len(trimmed) != fc.frontier {
		return nil, false
	}
	return trimmed, true
}

func validOpenAlphaBody(trimmed []byte) bool {
	return len(trimmed) > 0 && len(trimmed) <= maxInlineMathBytes && !isShellVariable(trimmed)
}

func validClosedInlineBody(content []byte, closeIdx int, body []byte) bool {
	if len(body) == 0 || len(body) > maxInlineMathBytes || spaceBefore(content, closeIdx) {
		return false
	}
	return currencySafeAfter(content, closeIdx)
}

func (s inlineMathScan) nextCloser(window []byte) int {
	return s.nextCloserAt(s.seg.Start, window)
}

func (s inlineMathScan) nextCloserAt(base int, window []byte) int {
	tails := newFollowingSpanCursor(s.ranges.linkTails, base)
	for i := 1; i < len(window); i++ {
		if window[i] == '\\' {
			i++
			continue
		}
		if window[i] != '$' {
			continue
		}
		endPos, blocked := tails.skipEndAt(base + i)
		if !blocked {
			return i
		}
		i = max(i, endPos-base-1)
	}
	return -1
}

func isAttachedLinkStart(src []byte, pos int) bool {
	if pos <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRune(src[:pos])
	return unicode.IsLetter(r) || unicode.IsNumber(r) || isMathCloseRune(r)
}

func isCJKRune(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul)
}

func endsWithCJKRune(data []byte) bool {
	r, _ := utf8.DecodeLastRune(data)
	return isCJKRune(r)
}

func endsWithCJKWord(data []byte) bool {
	r1, n1 := utf8.DecodeLastRune(data)
	if !isCJKRune(r1) {
		return false
	}
	r2, _ := utf8.DecodeLastRune(data[:len(data)-n1])
	return isCJKRune(r2)
}

func isMathCloseRune(r rune) bool {
	return r == '_' || r == ']' || r == ')' || r == '}'
}

func (s inlineMathScan) crossedProseLinkTail(base, stop int) bool {
	tails := s.ranges.linkTails
	for i := firstSpanStartAfter(tails, base); i < len(tails) && tails[i][0] < stop; i++ {
		if tails[i][1] <= stop && s.isProseTailSpan(tails[i]) {
			return true
		}
	}
	return false
}

func (s inlineMathScan) isProseTailSpan(tail [2]int) bool {
	raw := s.src[tail[0]:tail[1]]
	if isProseLinkTail(raw) {
		return true
	}
	return hasBareFilenameTail(raw) && !s.isAttachedLinkEnd(tail[1])
}

func (s inlineMathScan) isAttachedLinkEnd(end int) bool {
	links := s.ranges.links
	idx := firstSpanEndAfter(links, end-1)
	return idx < len(links) && links[idx][1] == end && isAttachedLinkStart(s.src, links[idx][0])
}

func (s inlineMathScan) crossedRejectedLink(base, stop int, spec bridgeSpec) bool {
	if s.crossedProseLinkTail(base, stop) {
		return true
	}
	return s.crossedPrefixedLink(base, stop, spec, true)
}

func (s inlineMathScan) crossedDigitProseLink(base, stop int) bool {
	if s.crossedProseLinkTail(base, stop) {
		return true
	}
	return s.crossedPrefixedLink(base, stop, amountBridge, false)
}

func (s inlineMathScan) crossedClosedProseLink(base, stop int) bool {
	if s.crossedProseLinkTail(base, stop) {
		return true
	}
	return s.crossedPrefixedLink(base, stop, shellBridge, false)
}

func (s inlineMathScan) hasOpenProseLink(base int) bool {
	return s.hasOpenProseLinkAt(base, s.seg.Start+len(s.content))
}

func (s inlineMathScan) hasOpenProseLinkAt(base, stop int) bool {
	if s.crossedProseLinkTail(base, stop) {
		return true
	}
	return s.crossedPrefixedLink(base, stop, shellBridge, true)
}

func (s inlineMathScan) crossedPrefixedLink(base, stop int, spec bridgeSpec, allowPunctOnly bool) bool {
	limit := prefixedLinkScanLimit(s.src, base, stop, spec)
	if limit <= base+1 {
		return false
	}
	links := s.ranges.linksByStart
	for i := firstSpanStartAfter(links, base); i < len(links) && links[i][0] <= limit; i++ {
		r := links[i]
		if r[1] <= stop && s.matchesPrefixedLink(r, stop, s.src[base+1:r[0]], spec, allowPunctOnly) {
			return true
		}
	}
	return false
}

func prefixedLinkScanLimit(src []byte, base, stop int, spec bridgeSpec) int {
	if base+1 >= stop {
		return base
	}
	body := src[base+1 : stop]
	n := spec.leadFn(body)
	if n == 0 || n >= len(body) {
		return base
	}
	if bad := bytes.IndexAny(body[n:], "\\^_=+*<>`"); bad >= 0 {
		return base + 1 + n + bad
	}
	return stop - 1
}

func (s inlineMathScan) matchesPrefixedLink(r [2]int, stop int, prefix []byte, spec bridgeSpec, allowPunctOnly bool) bool {
	attached := isAttachedLinkStart(s.src, r[0])
	if !hasPrefixedLinkLead(prefix, spec, attached) {
		return false
	}
	linkSpec := spec
	linkSpec.proseLink = s.isProseStyledLink(r, stop)
	if attached && !canAttachCJKLink(prefix, linkSpec) {
		return false
	}
	open := !attached && (allowPunctOnly || endsAtFormulaIntro(s.src[r[1]:stop]))
	return hasTokenProseBridge(prefix, linkSpec, open)
}

func hasPrefixedLinkLead(prefix []byte, spec bridgeSpec, attached bool) bool {
	if attached && !endsWithCJKRune(prefix) {
		return false
	}
	n := spec.leadFn(prefix)
	return n > 0 && n < len(prefix)
}

func (s inlineMathScan) isProseStyledLink(link [2]int, stop int) bool {
	if !s.hasProseLinkShape(link) {
		return false
	}
	after := s.src[link[1]:stop]
	hasCloser := stop < len(s.src) && s.src[stop] == '$'
	nextFormula := hasCloser && s.startsSeparateClosedFormula(stop)
	return validProseLinkAfter(after, hasCloser, nextFormula)
}

func (s inlineMathScan) hasProseLinkShape(link [2]int) bool {
	labelStart := link[0] + 1
	if s.src[link[0]] == '!' {
		labelStart++
	}
	tail, hasTail := s.linkTailEndingAt(link[1])
	if !hasTail {
		return labelStart < link[1]-1 && hasProseWord(s.src[labelStart:link[1]-1])
	}
	if labelStart >= tail[0]-1 || !hasProseWord(s.src[labelStart:tail[0]-1]) {
		return false
	}
	return isProseStyledLinkTail(s.src[tail[0]:tail[1]])
}

func (s inlineMathScan) startsSeparateFormula(stop int) bool {
	return s.startsSeparateClosedFormula(stop) || s.startsOpenFrontierFormula(stop)
}

func (s inlineMathScan) startsOpenFrontierFormula(stop int) bool {
	if !s.canOpenFrontierAt(stop) {
		return false
	}
	rel := stop - s.seg.Start
	if rel < 0 || rel >= len(s.content) {
		return false
	}
	tail := s.content[rel:]
	first, ok := validLookaheadOpen(tail, s.runeBefore(stop))
	if !ok || unicode.IsDigit(first) {
		return false
	}
	trimmed, ok := openAlphaCandidate(tail, stop, s.fc)
	if !ok || !s.validFrontierLookahead(stop, first, tail[:1+len(trimmed)]) {
		return false
	}
	return !s.hasOpenProseLinkAt(stop, s.seg.Start+len(s.content))
}

func (s inlineMathScan) validFrontierLookahead(stop int, first rune, window []byte) bool {
	if s.nextCloserAt(stop, window) >= 0 || s.hasFrontierIncompleteHTML(stop, window) {
		return false
	}
	trimmed := window[1:]
	if !canStartLookaheadFormula(first, trimmed) || !hasAlphaOrCommand(trimmed) {
		return false
	}
	if s.crossedAngleSpan(stop, s.seg.Start+len(s.content)) {
		return false
	}
	return validLookaheadBody(first, trimmed, false)
}

func (s inlineMathScan) hasFrontierIncompleteHTML(base int, window []byte) bool {
	for i := 1; i < len(window); i++ {
		if window[i] == '\\' {
			i++
			continue
		}
		if s.startsFrontierIncompleteHTML(base, window, i) {
			return true
		}
	}
	return false
}

func (s inlineMathScan) canOpenFrontierAt(stop int) bool {
	return s.fc.heal && !s.beforeCode && !s.fc.isInvalidDollar(stop) && !s.fc.inProtectedLabel(s.parent, stop)
}

func (s inlineMathScan) runeBefore(pos int) rune {
	if pos <= 0 {
		return 0
	}
	r, _ := utf8.DecodeLastRune(s.src[:pos])
	return r
}

func (s inlineMathScan) startsSeparateClosedFormula(stop int) bool {
	if s.fc.isInvalidDollar(stop) {
		return false
	}
	if cached, ok := s.fc.cachedLookaheadMath(stop); ok {
		return cached
	}
	return s.resolveLookaheadChain(stop)
}

func (s inlineMathScan) resolveLookaheadChain(stop int) bool {
	var chain []int
	cur := stop
	res := false
	for {
		if cached, ok := s.fc.cachedLookaheadMath(cur); ok {
			res = cached
			break
		}
		nextStop, ok := s.nextLookaheadFormulaStop(cur)
		if !ok {
			s.fc.setLookaheadMath(cur, false)
			break
		}
		chain = append(chain, cur)
		cur = nextStop
	}
	for i := len(chain) - 1; i >= 0; i-- {
		res = !res
		s.fc.setLookaheadMath(chain[i], res)
	}
	return res
}

func (s inlineMathScan) nextLookaheadFormulaStop(stop int) (int, bool) {
	if s.fc.isInvalidDollar(stop) {
		return 0, false
	}
	rel := stop - s.seg.Start
	end := min(len(s.content), s.scanLen)
	if rel < 0 || rel >= end {
		return 0, false
	}
	nextStop, ok := s.closedLookaheadStopAt(stop, s.content[rel:end], s.runeBefore(stop))
	if !ok || s.startsOpenFrontierFormula(nextStop) {
		return 0, false
	}
	return nextStop, true
}

func (s inlineMathScan) closedLookaheadStopAt(stop int, tail []byte, before rune) (int, bool) {
	first, ok := validLookaheadOpen(tail, before)
	if !ok {
		return falsePos()
	}
	closeIdx := s.nextFormulaCloser(stop, tail)
	if closeIdx < 2 || !validClosedInlineBody(tail, closeIdx, tail[1:closeIdx]) {
		return falsePos()
	}
	body := tail[1:closeIdx]
	if !canStartLookaheadFormula(first, body) || s.crossedLookaheadSpan(stop, stop+closeIdx) {
		return falsePos()
	}
	if !validLookaheadBody(first, body, true) {
		return falsePos()
	}
	return stop + closeIdx, true
}

func falsePos() (int, bool) {
	return 0, false
}

func (s inlineMathScan) crossedLookaheadSpan(base, stop int) bool {
	return s.crossedAngleSpan(base, stop) || s.crossedLookaheadLink(base, stop)
}

func (s inlineMathScan) crossedAngleSpan(base, stop int) bool {
	angles := s.ranges.angles
	idx := firstSpanStartAfter(angles, base)
	return idx < len(angles) && angles[idx][0] < stop
}

func validLookaheadOpen(tail []byte, before rune) (rune, bool) {
	if len(tail) < 3 || tail[1] == '$' {
		return 0, false
	}
	return eligibleDollarFirst(tail, before)
}

func canStartLookaheadFormula(first rune, body []byte) bool {
	if unicode.IsLetter(first) || unicode.IsNumber(first) {
		return true
	}
	if first >= 0x80 {
		return unicode.Is(unicode.Sm, first)
	}
	return canStartASCIIFormula(first, body)
}

func canStartASCIIFormula(first rune, body []byte) bool {
	if strings.ContainsRune(`\+`, first) {
		return true
	}
	switch first {
	case '-':
		return len(body) < 2 || body[1] != '-'
	case '.':
		return len(body) >= 2 && isASCIIDigit(body[1])
	case '[':
		return canStartBracketFormula(body)
	case '|':
		return bytes.IndexByte(body[1:], '|') > 0
	default:
		return false
	}
}

func canStartBracketFormula(body []byte) bool {
	end := closedGroupStop(body, 0)
	if end > 2 {
		return !hasNonMathProseWord(body[1 : end-1])
	}
	return isRightOpenInterval(body)
}

func (s inlineMathScan) crossedLookaheadLink(base, stop int) bool {
	if s.crossedProseLinkTail(base, stop) {
		return true
	}
	links := s.ranges.linksByStart
	for i := firstSpanStartAfter(links, base); i < len(links) && links[i][0] < stop; i++ {
		if s.blocksLookaheadLink(links[i], stop) {
			return true
		}
	}
	return false
}

func (s inlineMathScan) blocksLookaheadLink(r [2]int, stop int) bool {
	if r[1] > stop {
		return s.hasProseTailAt(r[1]) || s.hasProseLinkShape(r)
	}
	return !isAttachedLinkStart(s.src, r[0]) && s.hasProseLinkShape(r)
}

func (s inlineMathScan) hasProseTailAt(end int) bool {
	tail, ok := s.linkTailEndingAt(end)
	return ok && s.isProseTailSpan(tail)
}

const sizedDelimCommands = "|right|middle|left|big|Big|bigg|Bigg|bigl|Bigl|biggl|Biggl|bigr|Bigr|biggr|Biggr|bigm|Bigm|biggm|Biggm|"

func validLookaheadBody(first rune, body []byte, closed bool) bool {
	if !hasLetterOrDigit(body) || (closed && endsWithInfixMathOp(body)) {
		return false
	}
	if unicode.IsDigit(first) {
		return hasDigitMathOp(body) && !numericProseBoundary(body)
	}
	return !isShellVariable(body) && !hasShellFormulaIntroBridge(body) && !hasUnescapedLookaheadIntro(body)
}

func endsWithInfixMathOp(body []byte) bool {
	last := body[len(body)-1]
	if strings.IndexByte("+-*/=<>", last) < 0 || oddBackslashesBefore(body, len(body)-1) {
		return false
	}
	prev := bytes.TrimRight(body[:len(body)-1], " \t")
	return !endsWithScriptMarker(prev) && !isSizedDelimiterSuffix(prev, last)
}

func endsWithScriptMarker(prev []byte) bool {
	if len(prev) == 0 {
		return false
	}
	b := prev[len(prev)-1]
	return (b == '^' || b == '_') && !oddBackslashesBefore(prev, len(prev)-1)
}

func isSizedDelimiterSuffix(prev []byte, delim byte) bool {
	if delim != '<' && delim != '>' && delim != '/' {
		return false
	}
	cmd, ok := trailingTeXControlWord(prev)
	return ok && strings.Contains(sizedDelimCommands, "|"+string(cmd)+"|")
}

func trailingTeXControlWord(data []byte) ([]byte, bool) {
	i := len(data)
	for i > 0 && isASCIIAlpha(data[i-1]) {
		i--
	}
	if i == 0 || i == len(data) || data[i-1] != '\\' || oddBackslashesBefore(data, i-1) {
		return nil, false
	}
	return data[i:], true
}

func hasAlphaOrCommand(body []byte) bool {
	if bytes.IndexByte(body, '\\') >= 0 {
		return true
	}
	for len(body) > 0 {
		r, size := utf8.DecodeRune(body)
		if unicode.IsLetter(r) {
			return true
		}
		body = body[size:]
	}
	return false
}

func hasUnescapedLookaheadIntro(body []byte) bool {
	return bytes.IndexByte(body, '\\') < 0 && endsAtFormulaIntro(body)
}

func hasLetterOrDigit(body []byte) bool {
	for len(body) > 0 {
		r, size := utf8.DecodeRune(body)
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
		body = body[size:]
	}
	return false
}

func (s inlineMathScan) nextFormulaCloser(base int, tail []byte) int {
	limit := min(len(tail), maxInlineMathBytes+2)
	tails := newFollowingSpanCursor(s.ranges.linkTails, base)
	angles := newFollowingSpanCursor(s.ranges.angles, base)
	for i := 1; i < limit; i++ {
		if tail[i] == '\\' {
			i++
			continue
		}
		if s.startsFrontierIncompleteHTML(base, tail, i) {
			return -1
		}
		if tail[i] != '$' {
			continue
		}
		if endPos, blocked := skipProtectedLookaheadDollar(&tails, &angles, base+i); blocked {
			i = max(i, endPos-base-1)
			continue
		}
		return i
	}
	return -1
}

func skipProtectedLookaheadDollar(tails, angles *spanCursor, pos int) (int, bool) {
	if endPos, blocked := tails.skipEndAt(pos); blocked {
		return endPos, true
	}
	return angles.skipEndAt(pos)
}

func (s inlineMathScan) startsFrontierIncompleteHTML(base int, tail []byte, i int) bool {
	if !s.fc.heal || tail[i] != '<' || base+len(tail) != s.fc.frontier {
		return false
	}
	before, _ := utf8.DecodeLastRune(tail[:i])
	return isPlausibleIncompleteHTML(tail[i:], before)
}

func validProseLinkAfter(after []byte, hasCloser, nextFormula bool) bool {
	if len(after) > 0 && strings.IndexByte("^_'", after[0]) >= 0 {
		return false
	}
	if !hasCloser {
		return true
	}
	leadsToFormula := endsAtFormulaIntro(after) || nextFormula
	if len(after) == 0 || isMathGroupSuffix(after, leadsToFormula) {
		return false
	}
	return isPostLinkProseSafe(after, leadsToFormula)
}

func isMathGroupSuffix(after []byte, leadsToFormula bool) bool {
	trimmed := bytes.Trim(after, " \t")
	rest, allProse := consumeClosedGroups(trimmed, leadsToFormula)
	if len(rest) == len(trimmed) {
		return false
	}
	rem := bytes.Trim(rest, " \t")
	if len(rem) == 0 {
		return !allProse
	}
	if after[0] != '(' && after[0] != '[' {
		return false
	}
	return !allProse && !hasNonMathProseWord(rem) && !endsAtFormulaIntro(rem)
}

func consumeClosedGroups(data []byte, leadsToFormula bool) ([]byte, bool) {
	allProse := true
	consumed := false
	pos := 0
	for pos < len(data) && (data[pos] == '(' || data[pos] == '[') {
		end := closedGroupStop(data, pos)
		if end == 0 {
			break
		}
		allProse = allProse && isProseAnnotationGroup(data[pos+1:end-1], leadsToFormula)
		pos = skipHorizontalSpace(data, end)
		consumed = true
	}
	return data[pos:], consumed && allProse
}

func closedGroupStop(data []byte, start int) int {
	open := data[start]
	closeByte := byte(')')
	if open == '[' {
		closeByte = ']'
	}
	depth := 1
	for i := start + 1; i < len(data); i++ {
		if data[i] == '\\' {
			i++
			continue
		}
		depth += groupByteDelta(data[i], open, closeByte)
		if depth == 0 {
			return i + 1
		}
	}
	return 0
}

func groupByteDelta(b, open, closeByte byte) int {
	switch b {
	case open:
		return 1
	case closeByte:
		return -1
	default:
		return 0
	}
}

func skipHorizontalSpace(data []byte, pos int) int {
	for pos < len(data) && (data[pos] == ' ' || data[pos] == '\t') {
		pos++
	}
	return pos
}

func isProseAnnotationGroup(inner []byte, leadsToFormula bool) bool {
	if hasCJKPair(inner) {
		return isClosedGroupProseSafe(inner, leadsToFormula)
	}
	return leadsToFormula && hasNonMathProseWord(inner) && isClosedGroupProseSafe(inner, true)
}

func indexClosedGroups(data []byte) []int {
	ends := make([]int, len(data))
	var parens, brackets []int
	for i := 0; i < len(data); i++ {
		if data[i] == '\\' {
			i++
			continue
		}
		stepGroupStacks(data[i], i, &parens, &brackets, ends)
	}
	return ends
}

func stepGroupStacks(b byte, pos int, parens, brackets *[]int, ends []int) {
	switch b {
	case '(':
		*parens = append(*parens, pos)
	case ')':
		popGroupStack(parens, pos+1, ends)
	case '[':
		*brackets = append(*brackets, pos)
	case ']':
		popGroupStack(brackets, pos+1, ends)
	}
}

func popGroupStack(stack *[]int, stop int, ends []int) {
	n := len(*stack)
	if n == 0 {
		return
	}
	ends[(*stack)[n-1]] = stop
	*stack = (*stack)[:n-1]
}

func endsAtFormulaIntro(tail []byte) bool {
	if endsAtOpenGroup(tail) || isOpeningASCIIQuote(tail) {
		return true
	}
	r, _ := utf8.DecodeLastRune(tail)
	return unicode.Is(unicode.Pi, r) || (r >= 0x3000 && strings.ContainsRune("：；，、—", r))
}

func isOpeningASCIIQuote(tail []byte) bool {
	n := len(tail)
	if n == 0 || oddBackslashesBefore(tail, n-1) {
		return false
	}
	switch tail[n-1] {
	case '"':
		return isOpeningDoubleQuotePrefix(tail[:n-1])
	case '\'':
		return isOpeningSingleQuotePrefix(tail[:n-1])
	default:
		return false
	}
}

func isOpeningDoubleQuotePrefix(prefix []byte) bool {
	if len(prefix) == 0 {
		return true
	}
	r, _ := utf8.DecodeLastRune(prefix)
	return unicode.IsSpace(r) || unicode.Is(unicode.Ps, r) || strings.ContainsRune(":;,—–-/：；，、。！？", r) || isCJKRune(r)
}

func isOpeningSingleQuotePrefix(prefix []byte) bool {
	if len(prefix) == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRune(prefix)
	if unicode.IsSpace(r) {
		return validSpacedSingleQuoteLead(bytes.TrimRightFunc(prefix, unicode.IsSpace))
	}
	if isCJKRune(r) {
		return endsWithCJKWord(prefix)
	}
	return unicode.Is(unicode.Ps, r) || strings.ContainsRune(":;,—–：；，、。！？", r)
}

func validSpacedSingleQuoteLead(trimmed []byte) bool {
	if len(trimmed) == 0 || endsWithCJKWord(trimmed) {
		return true
	}
	r, _ := utf8.DecodeLastRune(trimmed)
	if unicode.Is(unicode.Ps, r) || strings.ContainsRune(":;,—–：；，、。！？", r) {
		return true
	}
	return hasProseQuoteLeadWord(trimmed)
}

func hasProseQuoteLeadWord(trimmed []byte) bool {
	word, start := letterRunBefore(trimmed, len(trimmed))
	if len(word) == 0 || hasIdentByteBefore(trimmed, start) {
		return false
	}
	if start > 0 && trimmed[start-1] == '\\' {
		return false
	}
	return isNonMathLowerRun(word) && !isDifferentialToken(word)
}

func isPostLinkProseSafe(after []byte, leadsToFormula bool) bool {
	if bytes.Contains(after, []byte(":=")) || hasUnicodeMathSymbol(after) {
		return false
	}
	var ends []int
	if bytes.ContainsAny(after, "([") {
		ends = indexClosedGroups(after)
	}
	for i := 0; i < len(after); i++ {
		if len(ends) > 0 && ends[i] > 0 {
			if !isClosedGroupProseSafe(after[i+1:ends[i]-1], leadsToFormula) {
				return false
			}
			i = ends[i] - 1
			continue
		}
		if !isPostLinkByteSafe(after, i, leadsToFormula) {
			return false
		}
	}
	return true
}

func isPostLinkByteSafe(data []byte, i int, leadsToFormula bool) bool {
	if data[i] == '`' {
		return true
	}
	if data[i] == '-' {
		return isAllowedPostLinkDash(data, i, leadsToFormula)
	}
	return !isDisallowedBridgeByte(data, i, shellBridge)
}

func isClosedGroupProseSafe(inner []byte, leadsToFormula bool) bool {
	if bytes.Contains(inner, []byte(":=")) || hasUnicodeMathSymbol(inner) {
		return false
	}
	for i := range len(inner) {
		if !isClosedGroupByteSafe(inner, i, leadsToFormula) {
			return false
		}
	}
	return true
}

func isClosedGroupByteSafe(inner []byte, i int, leadsToFormula bool) bool {
	if inner[i] == '`' {
		return true
	}
	if inner[i] == '-' {
		return leadsToFormula && isProseLetterHyphen(inner, i)
	}
	return !isDisallowedBridgeByte(inner, i, shellBridge)
}

func isAllowedPostLinkDash(data []byte, i int, leadsToFormula bool) bool {
	if isHyphenInPath(data, i, shellBridge) || isProseWordHyphen(data, i, leadsToFormula) {
		return true
	}
	return leadsToFormula && isSpacedDashByte(data, i)
}

func isProseWordHyphen(data []byte, i int, leadsToFormula bool) bool {
	if !leadsToFormula {
		return false
	}
	if isProseLetterHyphen(data, i) {
		return true
	}
	left, leftStart := letterRunBefore(data, i)
	if len(left) == 0 || hasIdentByteBefore(data, leftStart) {
		return false
	}
	return isProseAlphaDigitHyphen(data, left, i+1)
}

func isProseLetterHyphen(data []byte, i int) bool {
	left, leftStart := letterRunBefore(data, i)
	if len(left) == 0 || hasIdentByteBefore(data, leftStart) {
		return false
	}
	right, rightEnd := letterRunAfter(data, i+1)
	if len(right) == 0 || hasIdentByteAfter(data, rightEnd) || isDifferentialPair(left, right) {
		return false
	}
	return isNonMathLowerRun(left) || isNonMathLowerRun(right)
}

func letterRunBefore(data []byte, pos int) ([]byte, int) {
	start := pos
	for start > 0 {
		r, size := utf8.DecodeLastRune(data[:start])
		if !unicode.IsLetter(r) || isCJKRune(r) {
			break
		}
		start -= size
	}
	return data[start:pos], start
}

func letterRunAfter(data []byte, pos int) ([]byte, int) {
	if pos >= len(data) {
		return nil, pos
	}
	r, size := utf8.DecodeRune(data[pos:])
	if !unicode.IsLetter(r) || isCJKRune(r) {
		return nil, pos
	}
	end := scanNonCJKLetters(data, pos+size)
	return data[pos:end], end
}

func hasIdentByteBefore(data []byte, pos int) bool {
	return pos > 0 && (isASCIIDigit(data[pos-1]) || data[pos-1] == '_')
}

func hasIdentByteAfter(data []byte, pos int) bool {
	return pos < len(data) && (isASCIIDigit(data[pos]) || data[pos] == '_')
}

func isProseAlphaDigitHyphen(data, left []byte, from int) bool {
	end := scanDigits(data, from)
	if end == from || (end < len(data) && (isASCIIAlpha(data[end]) || data[end] == '_')) {
		return false
	}
	return utf8.RuneCount(left) >= 3 && !isBareMathFuncName(left)
}

func isDifferentialPair(left, right []byte) bool {
	if isDifferentialToken(left) {
		return isDifferentialToken(right) || len(right) == 1
	}
	return len(left) == 1 && isDifferentialToken(right)
}

func isDifferentialToken(word []byte) bool {
	return len(word) == 2 && word[0] == 'd' && isASCIIAlpha(word[1])
}

func isNonMathLowerRun(word []byte) bool {
	return isLowerProseRun(word) && !isBareMathFuncName(word)
}

func isSpacedDashByte(data []byte, i int) bool {
	if data[i] != '-' {
		return false
	}
	left := bytes.TrimRight(data[:i], "-")
	right := bytes.TrimLeft(data[i+1:], "-")
	return len(left) > 0 && isHTMLSpace(left[len(left)-1]) && len(right) > 0 && isHTMLSpace(right[0])
}

func (s inlineMathScan) linkTailEndingAt(end int) ([2]int, bool) {
	tails := s.ranges.linkTails
	idx := firstSpanEndAfter(tails, end-1)
	if idx < len(tails) && tails[idx][1] == end {
		return tails[idx], true
	}
	return [2]int{}, false
}

func isProseStyledLinkTail(raw []byte) bool {
	if len(raw) == 0 || raw[0] == '[' || isProseLinkTail(raw) || hasBareFilenameTail(raw) {
		return true
	}
	if len(raw) < 4 || raw[0] != '(' {
		return false
	}
	inner := bytes.Trim(raw[1:len(raw)-1], " \t\r\n")
	return allBytes(inner, isFilenameByte) && hasProseWord(inner)
}

func canAttachCJKLink(prefix []byte, spec bridgeSpec) bool {
	if endsWithCJKWord(prefix) {
		return true
	}
	if !endsWithCJKRune(prefix) {
		return false
	}
	n := spec.leadFn(prefix)
	if n == 0 || n >= len(prefix) {
		return false
	}
	return allowsSingleCJKCue(prefix[n:], spec.proseLink) || hasNonMathProseWord(prefix[n:])
}

func allowsSingleCJKCue(tail []byte, proseLink bool) bool {
	punct := tail[:skipProseStopPunct(tail)]
	for len(punct) > 0 {
		r, size := utf8.DecodeRune(punct)
		if r >= 0x3000 || (proseLink && strings.ContainsRune(":;.!?", r)) {
			return true
		}
		punct = punct[size:]
	}
	return false
}

func endsAtOpenGroup(tail []byte) bool {
	if len(tail) == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRune(tail)
	if !unicode.Is(unicode.Ps, r) || oddBackslashesBefore(tail, len(tail)-1) {
		return false
	}
	return r != '[' || !isRightOpenInterval(tail)
}

func isRightOpenInterval(tail []byte) bool {
	prefix := tail[:len(tail)-1]
	escaped := escapedBytes(prefix)
	closedRight := closedBracketEnds(prefix)
	depth := 0
	sawSep := false
	for i := len(prefix) - 1; i >= 0; i-- {
		if escaped[i] {
			continue
		}
		if closedRight[i] {
			depth++
			continue
		}
		done, ok := stepIntervalScan(prefix, i, &depth, &sawSep)
		if done {
			return ok
		}
	}
	return false
}

func escapedBytes(data []byte) []bool {
	escaped := make([]bool, len(data))
	for i := 0; i < len(data); i++ {
		if data[i] != '\\' {
			continue
		}
		if i+1 < len(data) {
			escaped[i+1] = true
		}
		i++
	}
	return escaped
}

func closedBracketEnds(data []byte) []bool {
	closed := make([]bool, len(data))
	openCount := 0
	for i := 0; i < len(data); i++ {
		if data[i] == '\\' {
			i++
			continue
		}
		switch data[i] {
		case '[':
			openCount++
		case ']':
			if openCount > 0 {
				closed[i] = true
				openCount--
			}
		}
	}
	return closed
}

func stepIntervalScan(prefix []byte, idx int, depth *int, sawSep *bool) (bool, bool) {
	switch prefix[idx] {
	case ')', '}':
		*depth++
	case '(', '{':
		return stepIntervalGroupOpen(depth)
	case '[', ']':
		return stepIntervalBracket(prefix, idx, depth, *sawSep)
	case ',', ';':
		*sawSep = *sawSep || *depth == 0
	}
	return false, false
}

func stepIntervalGroupOpen(depth *int) (bool, bool) {
	if *depth == 0 {
		return true, false
	}
	*depth--
	return false, false
}

func stepIntervalBracket(prefix []byte, idx int, depth *int, sawSep bool) (bool, bool) {
	if *depth > 0 {
		if prefix[idx] == '[' {
			*depth--
		}
		return false, false
	}
	return true, sawSep
}

func hasTokenProseBridge(prefix []byte, spec bridgeSpec, allowPunctOnly bool) bool {
	n := spec.leadFn(prefix)
	if n == 0 || n >= len(prefix) {
		return false
	}
	spec.explicitStop = !isHTMLSpace(prefix[n])
	spec.cjkStop = allowsSingleCJKCue(prefix[n:], spec.proseLink)
	rest, ok := trimBridgeStart(prefix[n:])
	if !ok || !isBridgeSafe(rest, spec) {
		return false
	}
	return allowPunctOnly || hasProseWord(rest) || hasExplicitCJKCue(rest, spec.cjkStop)
}

func hasExplicitCJKCue(rest []byte, cjkStop bool) bool {
	return cjkStop && endsWithCJKRune(bytes.TrimRight(rest, " \t"))
}

func trimBridgeStart(tail []byte) ([]byte, bool) {
	if isHTMLSpace(tail[0]) {
		return bytes.TrimLeft(tail, " \t"), true
	}
	j := skipProseStopPunct(tail)
	if j == 0 || (j < len(tail) && !canFollowStopPunct(tail[:j], tail[j:])) {
		return nil, false
	}
	return bytes.TrimLeft(tail[j:], " \t"), true
}

func canFollowStopPunct(punct, rest []byte) bool {
	if isHTMLSpace(rest[0]) {
		return true
	}
	last, _ := utf8.DecodeLastRune(punct)
	next, _ := utf8.DecodeRune(rest)
	return last >= 0x3000 || isCJKRune(next)
}

func skipProseStopPunct(tail []byte) int {
	i := 0
	for i < len(tail) {
		r, size := utf8.DecodeRune(tail[i:])
		if !strings.ContainsRune(`:;,.)]!?"”’：；，、。）】！？`, r) {
			break
		}
		i += size
	}
	return i
}

func isBridgeSafe(rest []byte, spec bridgeSpec) bool {
	if bytes.Contains(rest, []byte(":=")) || hasUnicodeMathSymbol(rest) {
		return false
	}
	for i := range len(rest) {
		if isDisallowedBridgeByte(rest, i, spec) {
			return false
		}
	}
	return true
}

func hasUnicodeMathSymbol(data []byte) bool {
	for i := 0; i < len(data); {
		r, size := utf8.DecodeRune(data[i:])
		if r >= 0x80 && unicode.Is(unicode.Sm, r) {
			if r == '×' && digitSurroundedRune(data, i, size) {
				i += size
				continue
			}
			return true
		}
		i += size
	}
	return false
}

func digitSurroundedRune(data []byte, i, size int) bool {
	if i == 0 || i+size >= len(data) {
		return false
	}
	before, _ := utf8.DecodeLastRune(data[:i])
	after, _ := utf8.DecodeRune(data[i+size:])
	return unicode.IsDigit(before) && unicode.IsDigit(after)
}

func isDisallowedBridgeByte(rest []byte, i int, spec bridgeSpec) bool {
	b := rest[i]
	if strings.IndexByte("\\^_=+*<>`", b) >= 0 {
		return true
	}
	if b == '/' {
		return !isSlashInPath(rest, i, spec)
	}
	if b != '-' {
		return false
	}
	if hasLetterBefore(rest, i) && hasLetterOrEndAfter(rest, i) {
		return false
	}
	if spec.introBridge && isProseWordHyphen(rest, i, true) {
		return false
	}
	return !isHyphenInPath(rest, i, spec)
}

func isHyphenInPath(rest []byte, i int, spec bridgeSpec) bool {
	start, end := pathTokenBounds(rest, i)
	slash := bytes.IndexByte(rest[start:end], '/')
	return slash >= 0 && isSlashInPath(rest, start+slash, spec)
}

func pathTokenBounds(rest []byte, i int) (int, int) {
	return scanPathBoundLeft(rest, i), scanPathBoundRight(rest, i)
}

func scanPathBoundLeft(rest []byte, pos int) int {
	for pos > 0 {
		r, size := utf8.DecodeLastRune(rest[:pos])
		if r == ' ' || r == '\t' || isCJKRune(r) {
			break
		}
		pos -= size
	}
	return pos
}

func scanPathBoundRight(rest []byte, pos int) int {
	for pos < len(rest) {
		r, size := utf8.DecodeRune(rest[pos:])
		if r == ' ' || r == '\t' || isCJKRune(r) {
			break
		}
		pos += size
	}
	return pos
}

func isSlashInPath(rest []byte, i int, spec bridgeSpec) bool {
	start, end := pathTokenBounds(rest, i)
	tok, dirSlash := trimPathToken(rest[start:end])
	if !isWellFormedPathToken(tok) {
		return false
	}
	if isUnambiguousPathToken(tok) {
		return true
	}
	return spec.shellLead && allowsContextualShellPath(rest[:start], tok, dirSlash, spec)
}

func trimPathToken(raw []byte) ([]byte, bool) {
	tok := bytes.TrimLeft(raw, "([\"'")
	tok = bytes.TrimRight(tok, ",;:.)]\"'")
	if len(tok) > 2 && tok[len(tok)-1] == '/' && tok[len(tok)-2] != '/' {
		return tok[:len(tok)-1], true
	}
	return tok, false
}

func isWellFormedPathToken(tok []byte) bool {
	if len(tok) < 2 || tok[len(tok)-1] == '/' || bytes.Contains(tok, []byte("//")) {
		return false
	}
	return allBytes(tok, isFilenameByte) && hasProseWord(tok)
}

func isUnambiguousPathToken(tok []byte) bool {
	return (tok[0] == '/' && bytes.IndexByte(tok[1:], '/') > 0) || hasRelativeDotPath(tok)
}

func allowsContextualShellPath(before, tok []byte, dirSlash bool, spec bridgeSpec) bool {
	hasLeadWord := hasNonMathProseWord(before) || hasExplicitCJKCue(before, spec.cjkStop)
	if tok[0] == '/' {
		return spec.explicitStop || hasLeadWord
	}
	return hasLeadWord && isBareRelativePath(tok) && (dirSlash || !isLeibnizQuotient(tok))
}

func isLeibnizQuotient(tok []byte) bool {
	return len(tok) == 5 && tok[0] == 'd' && isASCIIAlpha(tok[1]) && tok[2] == '/' && tok[3] == 'd' && isASCIIAlpha(tok[4])
}

func isBareRelativePath(tok []byte) bool {
	if bytes.IndexByte(tok, '/') <= 0 {
		return false
	}
	for seg := range bytes.SplitSeq(tok, []byte{'/'}) {
		if len(seg) < 2 {
			return false
		}
	}
	return true
}

func hasLetterBefore(data []byte, i int) bool {
	if i <= 0 {
		return false
	}
	r, _ := utf8.DecodeLastRune(data[:i])
	return unicode.IsLetter(r)
}

func hasLetterOrEndAfter(data []byte, i int) bool {
	if i+1 >= len(data) {
		return true
	}
	r, _ := utf8.DecodeRune(data[i+1:])
	return unicode.IsLetter(r)
}

func hasProseWord(rest []byte) bool {
	if hasCJKPair(rest) {
		return true
	}
	for len(rest) > 0 {
		word, tail := nextLetterRun(rest)
		rest = tail
		if isLowerProseRun(word) {
			return true
		}
	}
	return false
}

func hasNonMathProseWord(data []byte) bool {
	if hasCJKPair(data) {
		return true
	}
	for len(data) > 0 {
		word, tail := nextLetterRun(data)
		data = tail
		if isLowerProseRun(word) && !isBareMathFuncName(word) {
			return true
		}
	}
	return false
}

func hasCJKPair(data []byte) bool {
	prev := false
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		data = data[size:]
		cur := isCJKRune(r)
		if prev && cur {
			return true
		}
		prev = cur
	}
	return false
}

func nextLetterRun(data []byte) ([]byte, []byte) {
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if unicode.IsLetter(r) && !isCJKRune(r) {
			end := scanNonCJKLetters(data, size)
			return data[:end], data[end:]
		}
		data = data[size:]
	}
	return nil, nil
}

func scanNonCJKLetters(data []byte, start int) int {
	end := start
	for end < len(data) {
		r, size := utf8.DecodeRune(data[end:])
		if !unicode.IsLetter(r) || isCJKRune(r) {
			break
		}
		end += size
	}
	return end
}

func isLowerProseRun(word []byte) bool {
	letters := 0
	nonUpper := false
	for len(word) > 0 {
		r, size := utf8.DecodeRune(word)
		word = word[size:]
		letters++
		nonUpper = nonUpper || !unicode.IsUpper(r)
	}
	return letters >= 2 && nonUpper
}

func isBareMathFuncName(word []byte) bool {
	return strings.Contains(bareMathFuncs, "|"+string(word)+"|")
}

func leadingAmountLen(body []byte) int {
	i := scanDigits(body, 0)
	for i > 0 && i+1 < len(body) && (body[i] == '.' || body[i] == ',') && isASCIIDigit(body[i+1]) {
		i = scanDigits(body, i+1)
	}
	return i
}

func scanDigits(body []byte, from int) int {
	i := from
	for i < len(body) && isASCIIDigit(body[i]) {
		i++
	}
	return i
}

func leadingShellPathLen(body []byte) int {
	n := leadingShellLen(body)
	for n > 0 && n < len(body) && body[n] == '/' {
		seg := n + 1
		for seg < len(body) && isPathSegByte(body[seg]) {
			seg++
		}
		if seg == n+1 {
			break
		}
		n = seg
	}
	return n
}

func isPathSegByte(b byte) bool {
	return isTagNameByte(b) || b == '_' || b == '.'
}

func leadingShellLen(body []byte) int {
	i := 0
	for i < len(body) && isASCIIUpper(body[i]) {
		i++
	}
	if i < 2 {
		return 0
	}
	for i < len(body) && isShellTailByte(body[i]) {
		i++
	}
	return i
}

func isASCIIUpper(b byte) bool {
	return b >= 'A' && b <= 'Z'
}

func isShellTailByte(b byte) bool {
	return isASCIIUpper(b) || isASCIIDigit(b) || b == '_'
}

func isProseLinkTail(raw []byte) bool {
	if len(raw) < 2 || raw[0] != '(' {
		return false
	}
	inner := bytes.Trim(raw[1:len(raw)-1], " \t\r\n")
	return len(inner) == 0 || hasURLPathOrScheme(inner) || hasQuotedLinkTitle(inner)
}

func hasBareFilenameTail(raw []byte) bool {
	if len(raw) < 5 || raw[0] != '(' {
		return false
	}
	inner := bytes.Trim(raw[1:len(raw)-1], " \t\r\n")
	return isBareFilename(inner)
}

func isBareFilename(inner []byte) bool {
	dot := bytes.LastIndexByte(inner, '.')
	if dot <= 0 || inner[dot-1] == '.' || inner[dot-1] == '/' || !allBytes(inner, isFilenameByte) {
		return false
	}
	ext := inner[dot+1:]
	return len(ext) >= 2 && len(ext) <= 16 && allBytes(ext, isASCIIAlpha)
}

func isFilenameByte(b byte) bool {
	return isPathSegByte(b) || b == '/'
}

func hasURLPathOrScheme(inner []byte) bool {
	switch inner[0] {
	case '<', '/', '#':
		return true
	}
	return hasRelativeDotPath(inner) || bytes.Contains(inner, []byte("://")) || bytes.HasPrefix(inner, []byte("mailto:"))
}

func hasRelativeDotPath(inner []byte) bool {
	return bytes.HasPrefix(inner, []byte("./")) || bytes.HasPrefix(inner, []byte("../"))
}

func hasQuotedLinkTitle(inner []byte) bool {
	for i := 0; i < len(inner); i++ {
		if hasEscapedPunct(inner, i, len(inner)) {
			i++
			continue
		}
		if util.IsSpace(inner[i]) {
			j := skipInlineSpaces(inner, i+1, len(inner))
			return j < len(inner) && (inner[j] == '"' || inner[j] == '\'')
		}
	}
	return false
}

func hasUnescapedDollar(body []byte) bool {
	for i := 0; i < len(body); i++ {
		switch body[i] {
		case '\\':
			i++
		case '$':
			return true
		}
	}
	return false
}

func oddBackslashesBefore(data []byte, pos int) bool {
	count := 0
	for i := pos - 1; i >= 0 && data[i] == '\\'; i-- {
		count++
	}
	return count%2 == 1
}

func spaceBefore(data []byte, pos int) bool {
	r, _ := utf8.DecodeLastRune(data[:pos])
	return unicode.IsSpace(r)
}

func currencySafeAfter(data []byte, pos int) bool {
	if pos+1 >= len(data) {
		return true
	}
	if data[pos+1] == '$' {
		return false
	}
	r, _ := utf8.DecodeRune(data[pos+1:])
	return !unicode.IsLetter(r) && !unicode.IsNumber(r)
}

func numericProseBoundary(body []byte) bool {
	if bytes.IndexByte(body, '\\') >= 0 {
		return false
	}
	if isOpeningASCIIQuote(body) {
		return hasNumericQuoteBridge(body[:len(body)-1])
	}
	r, _ := utf8.DecodeLastRune(body)
	if r == ':' {
		return true
	}
	before, cjkStop := splitFormulaIntro(body)
	if cjkStop {
		return hasAmountProseBridge(before)
	}
	return endsAtFormulaIntro(body)
}

func hasAmountProseBridge(prefix []byte) bool {
	n := leadingAmountUnitLen(prefix)
	if n > 0 && n == len(prefix) {
		return true
	}
	return hasNumericQuoteBridge(prefix)
}

func hasNumericQuoteBridge(before []byte) bool {
	spec := bridgeSpec{leadFn: leadingAmountUnitLen, introBridge: true}
	if hasTokenProseBridge(before, spec, false) {
		return true
	}
	n := leadingAmountUnitLen(before)
	if n == 0 || n >= len(before) {
		return false
	}
	rest, ok := trimBridgeStart(before[n:])
	return ok && isBlankOrProseDash(rest)
}

func leadingAmountUnitLen(body []byte) int {
	n := leadingAmountLen(body)
	if n == 0 || n+2 >= len(body) || body[n] != '/' {
		return n
	}
	word, end := letterRunAfter(body, n+1)
	if isNonMathLowerRun(word) && !isDifferentialToken(word) && !hasIdentByteAfter(body, end) {
		return end
	}
	return n
}

func isShellVariable(body []byte) bool {
	return len(body) >= 2 && allBytes(body, isASCIIUpper)
}

func revertMathInLinks(doc ast.Node) {
	var revert []*inlineMathNode
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if im, ok := node.(*inlineMathNode); entering && ok && insideLinkOrImage(im) {
			revert = append(revert, im)
		}
		return ast.WalkContinue, nil
	})
	for _, im := range revert {
		raw := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(im.rawStart, im.rawStop), text.NewDecoder()))
		im.Parent().ReplaceChild(im, raw)
	}
}

func insideLinkOrImage(node ast.Node) bool {
	for p := node.Parent(); p != nil; p = p.Parent() {
		switch p.(type) {
		case *ast.Link, *ast.Image, *pendingLinkNode, *pendingImageNode:
			return true
		default:
		}
	}
	return false
}

func customNodeRenderers() map[ast.NodeKind]gmhtml.NodeRenderer {
	return map[ast.NodeKind]gmhtml.NodeRenderer{
		kindDisplayMath:  gmhtml.NodeRendererFunc(renderDisplayMathHTML),
		kindInlineMath:   gmhtml.NodeRendererFunc(renderInlineMathHTML),
		kindPendingLink:  gmhtml.NodeRendererFunc(renderPendingLinkHTML),
		kindPendingImage: gmhtml.NodeRendererFunc(renderPendingImageHTML),
		kindHiddenInline: gmhtml.NodeRendererFunc(renderHiddenInlineHTML),
	}
}

func renderDisplayMathHTML(w io.Writer, src []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	dm := node.(*displayMathNode)
	var body strings.Builder
	for _, seg := range dm.segments {
		seg.ForceNewline = false
		body.WriteString(displayText(seg.Str(src)))
	}
	_, err := io.WriteString(w, `<div class="math-display">`+html.EscapeString(body.String())+"</div>\n")
	return ast.WalkSkipChildren, err
}

func renderInlineMathHTML(w io.Writer, src []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	im := node.(*inlineMathNode)
	body := displayText(string(src[im.bodyStart:im.bodyStop]))
	_, err := io.WriteString(w, `<span class="math-inline">`+html.EscapeString(body)+"</span>")
	return ast.WalkSkipChildren, err
}
