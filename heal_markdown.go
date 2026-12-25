package marksani

import (
	"bytes"
	"html"
	"io"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gosuda/marksani/internal/inline"
	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

const (
	maxHealedDelimiterRuns = 32
	tentativeSetextEnd     = "marksani-setext-end"
)

var (
	kindPendingLink   = ast.NewNodeKind("MarksaniPendingLink")
	kindPendingImage  = ast.NewNodeKind("MarksaniPendingImage")
	kindPendingMarker = ast.NewNodeKind("MarksaniPendingMarker")
	kindHiddenInline  = ast.NewNodeKind("MarksaniHiddenInline")
)

type pendingLinkNode struct {
	ast.BaseInline
	startPos int
}

func newPendingLinkNode(start int) *pendingLinkNode {
	n := &pendingLinkNode{startPos: start}
	n.Init(n)
	n.SetPos(start)
	return n
}

func (*pendingLinkNode) Kind() ast.NodeKind { return kindPendingLink }

func (n *pendingLinkNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type pendingImageNode struct {
	ast.BaseInline
	startPos int
	closePos int
}

func newPendingImageNode(start, closePos int) *pendingImageNode {
	n := &pendingImageNode{startPos: start, closePos: closePos}
	n.Init(n)
	n.SetPos(start)
	return n
}

func (*pendingImageNode) Kind() ast.NodeKind { return kindPendingImage }

func (n *pendingImageNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type pendingMarkerNode struct {
	ast.BaseInline
}

func newPendingMarkerNode() *pendingMarkerNode {
	n := &pendingMarkerNode{}
	n.Init(n)
	return n
}

func (*pendingMarkerNode) Kind() ast.NodeKind { return kindPendingMarker }

func (n *pendingMarkerNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type hiddenInlineNode struct {
	ast.BaseInline
}

func newHiddenInlineNode() *hiddenInlineNode {
	n := &hiddenInlineNode{}
	n.Init(n)
	return n
}

func (*hiddenInlineNode) Kind() ast.NodeKind { return kindHiddenInline }

func (n *hiddenInlineNode) Dump(_ []byte) *ast.NodeDump { return ast.NewNodeDump(n, nil) }

type pendingOpen struct {
	isImage  bool
	startPos int
	openLen  int
	closePos int
	bottom   *parser.Delimiter
	marker   *pendingMarkerNode
}

type pendingTail struct {
	buf     []byte
	offsets []int
}

func (t pendingTail) relPos(pos int) (int, bool) {
	if t.offsets == nil {
		return pos, pos <= len(t.buf)
	}
	return slices.BinarySearch(t.offsets, pos)
}

func (t pendingTail) srcPos(idx int) int {
	if t.offsets == nil {
		return idx
	}
	return t.offsets[idx]
}

type delimRecord struct {
	delim       *parser.Delimiter
	start       int
	origLen     int
	char        byte
	escapedPrev bool
	intraword   bool
}

func endsWithBlankLine(src []byte) bool {
	nl := bytes.LastIndexByte(src, '\n')
	if nl < 0 || len(bytes.Trim(src[nl+1:], " \t")) != 0 {
		return false
	}
	prev := bytes.LastIndexByte(src[:nl], '\n')
	return len(bytes.Trim(src[prev+1:nl], " \t")) == 0
}

func nodeSource(node ast.Node) []text.Segment {
	if b, ok := node.(interface{ Source() []text.Segment }); ok {
		return b.Source()
	}
	return nil
}

func segmentReachesFrontier(src []byte, seg text.Segment, frontier int) bool {
	return frontier > 0 && len(bytes.TrimRight(src[:seg.Stop], " \t\n")) == frontier
}

func blockReachesFrontier(parent ast.Node, src []byte, frontier int) bool {
	lines := nodeSource(parent)
	if len(lines) == 0 {
		return false
	}
	return segmentReachesFrontier(src, lines[len(lines)-1], frontier)
}

func activeHealContext(parent ast.Node, src []byte, pc parser.Context) (*fragmentContext, bool) {
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || !blockReachesFrontier(parent, src, fc.frontier) {
		return nil, false
	}
	return fc, true
}

func healFrontierCodeSpan(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	if _, ok := activeHealContext(parent, block.Source(), pc); !ok {
		return nil
	}
	line, seg := block.PeekLine()
	n := 0
	for n < len(line) && line[n] == '`' {
		n++
	}
	if n == 0 {
		return nil
	}
	bodyStart, bodyStop, raw := collectFrontierCodeBody(parent, block.Source(), seg.Start+n, n)
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	advanceToBlockEnd(block)
	normalized := normalizeCodeSpanValue(string(raw))
	cs := ast.NewCodeSpan(text.NewMultiLineValueFromString(normalized, text.IdentityDecoder))
	cs.SetAttribute(tableCodeSource, text.NewMultiLineValueFromIndex(text.NewIndex(bodyStart, bodyStop), text.IdentityDecoder))
	return cs
}

func collectFrontierCodeBody(parent ast.Node, src []byte, start, openLen int) (int, int, []byte) {
	lines := nodeSource(parent)
	var buf bytes.Buffer
	stop := start
	for _, seg := range lines {
		if seg.Stop <= start {
			continue
		}
		from := max(start, seg.Start)
		buf.Write(src[from:seg.Stop])
		stop = seg.Stop
	}
	raw := bytes.TrimRight(buf.Bytes(), "\n")
	if buf.Len() > len(raw) {
		stop -= buf.Len() - len(raw)
	}
	trailing := len(raw) - len(bytes.TrimRight(raw, "`"))
	if trailing > 0 && trailing < openLen {
		raw = raw[:len(raw)-trailing]
		stop -= trailing
	}
	return start, stop, raw
}

func normalizeCodeSpanValue(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) >= 2 && s[0] == ' ' && s[len(s)-1] == ' ' && strings.Trim(s, " ") != "" {
		return s[1 : len(s)-1]
	}
	return s
}

func advanceToBlockEnd(block text.Reader) {
	for block.Peek() != text.EOF {
		line, _ := block.PeekLine()
		if len(line) == 0 {
			break
		}
		block.Advance(len(line))
	}
}

type pendingLinkParser struct{}

func (pendingLinkParser) Trigger() []byte { return []byte{'!', '[', ']'} }

func (pendingLinkParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := activeHealContext(parent, block.Source(), pc)
	if !ok {
		return nil
	}
	line, seg := block.PeekLine()
	if line[0] == ']' {
		return finishPendingLinkOrImage(parent, block, seg.Start, fc)
	}
	return openPendingLinkOrImage(parent, line, seg.Start, block, fc)
}

func (pc *fragmentContext) revertActivePending() {
	open := pc.activePending
	if open == nil {
		return
	}
	pc.activePending = nil
	if parent := open.marker.Parent(); parent != nil {
		idx := text.NewIndex(open.startPos, open.startPos+open.openLen)
		raw := ast.NewText(text.NewSingleLineValueFromIndex(idx, text.NewDecoder()))
		parent.ReplaceChild(open.marker, raw)
	}
}

func (pc *fragmentContext) inActivePendingLabel(parent ast.Node, pos int) bool {
	open := pc.activePending
	return open != nil && open.marker.Parent() == parent && pos < open.closePos
}

func (pc *fragmentContext) blockPendingTail(parent ast.Node, src []byte) pendingTail {
	lines := nodeSource(parent)
	if len(lines) <= 1 {
		return pendingTail{buf: src[:pc.frontier]}
	}
	if cached, ok := pc.pendingTails[parent]; ok {
		return cached
	}
	if pc.pendingTails == nil {
		pc.pendingTails = make(map[ast.Node]pendingTail)
	}
	var tail pendingTail
	for _, seg := range lines {
		hi := min(pc.frontier, seg.Stop)
		for i := seg.Start; i < hi; i++ {
			tail.buf = append(tail.buf, src[i])
			tail.offsets = append(tail.offsets, i)
		}
	}
	pc.pendingTails[parent] = tail
	return tail
}

func openPendingLinkOrImage(parent ast.Node, line []byte, startPos int, block text.Reader, fc *fragmentContext) ast.Node {
	isImage := line[0] == '!'
	if isImage && (len(line) < 2 || line[1] != '[') {
		return nil
	}
	if fc.activePending != nil {
		if fc.inActivePendingLabel(parent, startPos) {
			return nil
		}
		fc.revertActivePending()
	}
	openLen := 1
	if isImage {
		openLen = 2
	}
	closeBracket, ok := matchPendingLinkTail(parent, block.Source(), startPos+openLen, isImage, fc)
	if !ok {
		return nil
	}
	marker := newPendingMarkerNode()
	fc.activePending = &pendingOpen{
		isImage:  isImage,
		startPos: startPos,
		openLen:  openLen,
		closePos: closeBracket,
		bottom:   fc.LastDelimiter(),
		marker:   marker,
	}
	block.Advance(openLen)
	return marker
}

func matchPendingLinkTail(parent ast.Node, src []byte, from int, isImage bool, fc *fragmentContext) (int, bool) {
	tail := fc.blockPendingTail(parent, src)
	relFrom, ok := tail.relPos(from)
	if !ok {
		return 0, false
	}
	closeRel, ok := findPendingLabelClose(tail.buf, relFrom, len(tail.buf), isImage)
	if !ok || !scanPendingDestination(tail.buf, closeRel+1, len(tail.buf)) {
		return 0, false
	}
	return tail.srcPos(closeRel), true
}

func finishPendingLinkOrImage(parent ast.Node, block text.Reader, pos int, fc *fragmentContext) ast.Node {
	open := fc.activePending
	if open == nil || open.closePos != pos || open.marker.Parent() != parent {
		return nil
	}
	fc.activePending = nil
	parser.ProcessDelimiters(open.bottom, fc)
	var target ast.Node
	if open.isImage {
		target = newPendingImageNode(open.startPos, open.closePos)
	} else {
		target = newPendingLinkNode(open.startPos)
	}
	moveSiblingsAfter(parent, open.marker, target)
	parent.RemoveChild(open.marker)
	advanceToBlockEnd(block)
	return target
}

func moveSiblingsAfter(parent, after, dst ast.Node) {
	for child := after.NextSibling(); child != nil; {
		next := child.NextSibling()
		parent.RemoveChild(child)
		dst.AppendChild(child)
		child = next
	}
}

func hasEscapedPunct(src []byte, pos, limit int) bool {
	return src[pos] == '\\' && pos+1 < limit && util.IsPunct(src[pos+1])
}

func findPendingLabelClose(src []byte, from, frontier int, isImage bool) (int, bool) {
	if from >= frontier || bytes.IndexByte(src[from:frontier], ']') < 0 {
		return 0, false
	}
	code := matchedBacktickRanges(src[from:frontier], from)
	depth := 0
	for i := from; i < frontier; i++ {
		if end, inCode := insideCodeRange(code, i); inCode {
			i = end - 1
			continue
		}
		if hasEscapedPunct(src, i, frontier) {
			i++
			continue
		}
		var matched, abort bool
		depth, matched, abort = stepLabelBracket(src[i], depth, isImage)
		if abort {
			return 0, false
		}
		if matched {
			return i, true
		}
	}
	return 0, false
}

func stepLabelBracket(b byte, depth int, isImage bool) (int, bool, bool) {
	switch b {
	case '[':
		if !isImage {
			return 0, false, true
		}
		return depth + 1, false, false
	case ']':
		if depth == 0 {
			return 0, true, false
		}
		return depth - 1, false, false
	}
	return depth, false, false
}

func scanPendingDestination(src []byte, openParen, frontier int) bool {
	if openParen >= frontier || src[openParen] != '(' {
		return false
	}
	pos := skipInlineSpaces(src, openParen+1, frontier)
	if pos >= frontier {
		return true
	}
	var closed bool
	if src[pos] == '<' {
		pos, closed = scanAngleDestination(src, pos+1, frontier)
	} else {
		pos, closed = scanBareDestination(src, pos, frontier)
	}
	if closed {
		return false
	}
	if pos >= frontier {
		return true
	}
	return scanPendingTitleTail(src, pos, frontier)
}

func skipInlineSpaces(src []byte, pos, limit int) int {
	for pos < limit && (src[pos] == ' ' || src[pos] == '\t' || src[pos] == '\n') {
		pos++
	}
	return pos
}

func scanAngleDestination(src []byte, pos, frontier int) (int, bool) {
	for pos < frontier {
		if hasEscapedPunct(src, pos, frontier) {
			pos += 2
			continue
		}
		switch src[pos] {
		case '\n', '<':
			return pos, true
		case '>':
			return pos + 1, false
		}
		pos++
	}
	return frontier, false
}

type bareStep struct {
	next   int
	parens int
	stop   bool
	closed bool
}

func scanBareDestination(src []byte, pos, frontier int) (int, bool) {
	parens := 0
	for pos < frontier {
		if src[pos] <= ' ' {
			return pos, false
		}
		step := stepBareByte(src, pos, frontier, parens)
		if step.stop {
			return step.next, step.closed
		}
		pos, parens = step.next, step.parens
	}
	return frontier, false
}

func stepBareByte(src []byte, pos, limit, parens int) bareStep {
	if hasEscapedPunct(src, pos, limit) {
		return bareStep{next: pos + 2, parens: parens}
	}
	switch src[pos] {
	case '(':
		if parens >= 32 {
			return bareStep{next: pos, parens: parens, stop: true, closed: true}
		}
		return bareStep{next: pos + 1, parens: parens + 1}
	case ')':
		if parens == 0 {
			return bareStep{next: pos + 1, stop: true, closed: true}
		}
		return bareStep{next: pos + 1, parens: parens - 1}
	}
	return bareStep{next: pos + 1, parens: parens}
}

func scanPendingTitleTail(src []byte, pos, frontier int) bool {
	next := skipInlineSpaces(src, pos, frontier)
	if next >= frontier {
		return true
	}
	if next == pos || src[next] == ')' {
		return false
	}
	closer, ok := titleCloserByte(src[next])
	if !ok {
		return false
	}
	return scanUnclosedTitle(src, next+1, frontier, closer)
}

func titleCloserByte(b byte) (byte, bool) {
	switch b {
	case '"', '\'':
		return b, true
	case '(':
		return ')', true
	}
	return 0, false
}

func scanUnclosedTitle(src []byte, pos, frontier int, closer byte) bool {
	for pos < frontier {
		if hasEscapedPunct(src, pos, frontier) {
			pos += 2
			continue
		}
		if closer == ')' && src[pos] == '(' {
			return false
		}
		if src[pos] == closer {
			rest := skipInlineSpaces(src, pos+1, frontier)
			return rest >= frontier
		}
		pos++
	}
	return true
}

type incompleteHTMLParser struct{}

func (incompleteHTMLParser) Trigger() []byte { return []byte{'<'} }

func (incompleteHTMLParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := activeHealContext(parent, block.Source(), pc)
	if !ok {
		return nil
	}
	line, seg := block.PeekLine()
	rest := bytes.TrimRight(line, "\r\n")
	if len(rest) < 2 || !isHTMLTagLead(rest[1]) || bytes.IndexByte(rest, '>') >= 0 {
		return nil
	}
	if len(bytes.TrimRight(block.Source()[:seg.Start+len(rest)], " \t\n")) != fc.frontier {
		return nil
	}
	block.Advance(len(line))
	return newHiddenInlineNode()
}

func isHTMLTagLead(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b == '/' || b == '!' || b == '?'
}

type healDelimiterParser struct{}

func (healDelimiterParser) Trigger() []byte { return []byte{'*', '_', '~'} }

type delimScan struct {
	src    []byte
	start  int
	n      int
	mark   byte
	before rune
	after  rune
	val    text.SingleLineValue
}

func newDelimScan(block text.Reader) delimScan {
	line, seg := block.PeekLine()
	mark := line[0]
	n := 1
	for n < len(line) && line[n] == mark {
		n++
	}
	after := ' '
	if n < len(line) {
		after, _ = utf8.DecodeRune(line[n:])
	}
	return delimScan{
		src:    block.Source(),
		start:  seg.Start,
		n:      n,
		mark:   mark,
		before: block.PrecedingCharacter(),
		after:  after,
		val:    text.NewSingleLineValueFromSegment(seg.WithStop(seg.Start+n), block.Decoder()),
	}
}

func (healDelimiterParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := activeHealContext(parent, block.Source(), pc)
	if !ok {
		return nil
	}
	fc.countDelimRun(parent)
	scan := newDelimScan(block)
	if closer := scan.partialTrailingCloser(parent, fc); closer != nil {
		block.Advance(scan.n)
		fc.PushDelimiter(closer)
		return closer
	}
	block.Advance(scan.n)
	return scan.emitDelimiter(parent, fc)
}

func (s delimScan) emitDelimiter(parent ast.Node, fc *fragmentContext) ast.Node {
	if s.mark == '~' && s.n != 2 {
		return ast.NewText(s.val)
	}
	open, closeRun := s.resolveFlanking(parent, fc)
	if !open && !closeRun {
		return ast.NewText(s.val)
	}
	d := inline.NewDelimiter(open, closeRun, s.n, s.mark)
	d.Value = s.val
	fc.PushDelimiter(d)
	if open {
		s.recordOpener(parent, fc, d)
	}
	return d
}

func (s delimScan) resolveFlanking(parent ast.Node, fc *fragmentContext) (bool, bool) {
	open, closeRun := s.flanking()
	if open && !closeRun && fc.delimRuns[parent] <= maxHealedDelimiterRuns && s.punctuationCloser(parent, fc) {
		return false, true
	}
	return open, closeRun
}

func (pc *fragmentContext) countDelimRun(parent ast.Node) {
	if pc.delimRuns == nil {
		pc.delimRuns = make(map[ast.Node]int)
	}
	pc.delimRuns[parent]++
}

func (pc *fragmentContext) openFloor() int {
	if pc.activePending != nil {
		return pc.activePending.startPos + 1
	}
	return 0
}

func activeOpenerRecord(rec delimRecord, parent ast.Node, mark byte, floor int) bool {
	return rec.char == mark && rec.start >= floor && rec.delim.Parent() == parent && rec.delim.CanOpen && rec.delim.Length > 0
}

func (s delimScan) partialTrailingCloser(parent ast.Node, fc *fragmentContext) *parser.Delimiter {
	if fc.delimRuns[parent] > maxHealedDelimiterRuns || !s.eligiblePartialCloser(fc.frontier) {
		return nil
	}
	floor := fc.openFloor()
	records := fc.pushedDelims[parent]
	for i := len(records) - 1; i >= 0; i-- {
		rec := records[i]
		if !activeOpenerRecord(rec, parent, s.mark, floor) {
			continue
		}
		if rec.delim.OriginalLength != 2 || rec.delim.NextSibling() == nil {
			return nil
		}
		closer := inline.NewDelimiter(false, true, 2, s.mark)
		closer.Value = s.val
		return closer
	}
	return nil
}

func (s delimScan) eligiblePartialCloser(frontier int) bool {
	return s.n == 1 && s.mark != '_' && s.start+1 == frontier && !util.IsSpaceRune(s.before)
}

func (s delimScan) flanking() (bool, bool) {
	if s.mark == '_' {
		leftFlank := commonMarkFlanks(s.before, s.after)
		rightFlank := commonMarkFlanks(s.after, s.before)
		open := leftFlank && (!rightFlank || util.IsPunctRune(s.before))
		closeRun := rightFlank && (!leftFlank || util.IsPunctRune(s.after))
		return open, closeRun
	}
	left := inline.Preceding(s.src[:s.start], s.before)
	return inline.Flanks(left, s.after), inline.Flanks(s.after, left)
}

func commonMarkFlanks(outside, inside rune) bool {
	if util.IsSpaceRune(inside) {
		return false
	}
	return !util.IsPunctRune(inside) || util.IsSpaceRune(outside) || util.IsPunctRune(outside)
}

func (s delimScan) punctuationCloser(parent ast.Node, fc *fragmentContext) bool {
	if s.n > 2 || !util.IsPunctRune(s.before) || bytes.IndexByte(s.src[s.start+s.n:fc.frontier], s.mark) >= 0 {
		return false
	}
	floor := fc.openFloor()
	for _, rec := range fc.pushedDelims[parent] {
		if activeOpenerRecord(rec, parent, s.mark, floor) && rec.delim.Length == s.n && rec.delim.NextSibling() != nil {
			return true
		}
	}
	return false
}

func (s delimScan) recordOpener(parent ast.Node, fc *fragmentContext, d *parser.Delimiter) {
	if fc.pushedDelims == nil {
		fc.pushedDelims = make(map[ast.Node][]delimRecord)
	}
	left := inline.Preceding(s.src[:s.start], s.before)
	escapedPrev := s.start >= 2 && s.src[s.start-1] == s.mark && oddBackslashesBefore(s.src, s.start-1)
	fc.pushedDelims[parent] = append(fc.pushedDelims[parent], delimRecord{
		delim:       d,
		start:       s.start,
		origLen:     s.n,
		char:        s.mark,
		escapedPrev: escapedPrev,
		intraword:   isIntrawordOpener(s.mark, left, s.after),
	})
}

func isIntrawordOpener(mark byte, left, after rune) bool {
	if mark != '*' && mark != '~' {
		return false
	}
	return !util.IsSpaceRune(left) && !util.IsPunctRune(left) && !inline.IsCJK(left) && !inline.IsCJK(after)
}

func applyFrontierRepairs(src []byte, doc ast.Node, fc *fragmentContext) {
	fc.revertActivePending()
	if fc.frontier <= 0 {
		return
	}
	healFrontierDelimiters(src, fc)
	if len(src) > 0 && src[len(src)-1] != '\n' {
		healTentativeSetext(src, doc)
	}
	healListComparison(src, doc, fc.frontier)
}

func healFrontierDelimiters(src []byte, fc *fragmentContext) {
	for parent, records := range fc.pushedDelims {
		if fc.delimRuns[parent] > maxHealedDelimiterRuns {
			continue
		}
		healBlockDelimiters(parent, src, records)
	}
}

func healBlockDelimiters(parent ast.Node, src []byte, records []delimRecord) {
	type key struct {
		ch  byte
		rem int
	}
	counts := make(map[key]int)
	for _, rec := range records {
		if validUnclosedOpener(rec) {
			counts[key{rec.char, rec.delim.Length}]++
		}
	}
	for i := len(records) - 1; i >= 0; i-- {
		rec := records[i]
		if !validUnclosedOpener(rec) || counts[key{rec.char, rec.delim.Length}] >= 2 {
			continue
		}
		wrapUnclosedOpener(parent, src, rec)
	}
}

func validUnclosedOpener(rec delimRecord) bool {
	rem := rec.delim.Length
	if rem <= 0 || rem > 3 || rec.escapedPrev || rec.intraword {
		return false
	}
	return rec.char != '~' || rem == 2
}

func wrapUnclosedOpener(parent ast.Node, src []byte, rec delimRecord) {
	opener := findOpenerNode(parent, rec)
	if opener == nil || !hasVisibleTail(opener.NextSibling(), src) {
		return
	}
	outer, inner := buildEmphasisWrapper(rec.char, rec.delim.Length)
	moveSiblingsAfter(parent, opener, inner)
	trimTrailingSpaces(inner, src)
	if inner.FirstChild() == nil {
		return
	}
	parent.RemoveChild(opener)
	parent.AppendChild(outer)
}

func findOpenerNode(parent ast.Node, rec delimRecord) ast.Node {
	if rec.delim.Parent() == parent {
		return rec.delim
	}
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if txt, ok := child.(*ast.Text); ok && txt.Value.Index().Start == rec.start {
			return child
		}
	}
	return nil
}

func hasVisibleTail(first ast.Node, src []byte) bool {
	for c := first; c != nil; c = c.NextSibling() {
		txt, ok := c.(*ast.Text)
		if !ok {
			return true
		}
		idx := txt.Value.Index()
		if len(bytes.Trim(src[idx.Start:idx.Stop], " \t")) > 0 {
			return true
		}
	}
	return false
}

func buildEmphasisWrapper(ch byte, rem int) (ast.Node, ast.Node) {
	if ch == '~' {
		s := extast.NewStrikethrough()
		return s, s
	}
	if rem == 1 {
		em := ast.NewEmphasis()
		return em, em
	}
	strong := ast.NewStrong()
	if rem == 2 {
		return strong, strong
	}
	em := ast.NewEmphasis()
	strong.AppendChild(em)
	return strong, em
}

func trimTrailingSpaces(wrapper ast.Node, src []byte) {
	for last := wrapper.LastChild(); last != nil; last = wrapper.LastChild() {
		txt, ok := last.(*ast.Text)
		if !ok || txt.HardLineBreak() || txt.SoftLineBreak() {
			return
		}
		idx := txt.Value.Index()
		trimmed := bytes.TrimRight(src[idx.Start:idx.Stop], " \t")
		if len(trimmed) == 0 {
			wrapper.RemoveChild(txt)
			continue
		}
		if len(trimmed) < idx.Stop-idx.Start {
			txt.Value = txt.Value.WithStop(idx.Start + len(trimmed))
		}
		return
	}
}

func healTentativeSetext(src []byte, doc ast.Node) {
	node := doc.LastChild()
	for node != nil && node.LastChild() != nil {
		if h, ok := node.(*ast.Heading); ok {
			maybeConvertTentativeSetext(src, h)
			return
		}
		node = node.LastChild()
	}
	if h, ok := node.(*ast.Heading); ok {
		maybeConvertTentativeSetext(src, h)
	}
}

func maybeConvertTentativeSetext(src []byte, h *ast.Heading) {
	if h.HeadingKind != ast.HeadingKindSetext {
		return
	}
	lines := h.Source()
	if len(lines) == 0 {
		return
	}
	underlineStart := lineEndAt(src, lines[len(lines)-1].Start)
	underline := bytes.TrimLeft(src[underlineStart:], " \t>")
	underline = bytes.TrimRight(underline, " \t")
	if string(underline) != "-" && string(underline) != "--" {
		return
	}
	para := ast.NewParagraph()
	para.SetPos(h.Pos())
	para.SetSource(slices.Clone(lines))
	para.SetAttribute(tentativeSetextEnd, text.NewMultiLineValueFromIndex(text.NewIndex(h.Pos(), len(src)), text.IdentityDecoder))
	for c := h.FirstChild(); c != nil; {
		next := c.NextSibling()
		h.RemoveChild(c)
		para.AppendChild(c)
		c = next
	}
	h.Parent().ReplaceChild(h, para)
}

func healListComparison(src []byte, doc ast.Node, frontier int) {
	for node := doc.LastChild(); node != nil; node = node.LastChild() {
		if li, ok := node.(*ast.ListItem); ok && tryConvertListComparison(src, li, frontier) {
			return
		}
	}
}

func tryConvertListComparison(src []byte, li *ast.ListItem, frontier int) bool {
	bq, seg, ok := singleParagraphQuote(li, src)
	if !ok || !segmentReachesFrontier(src, seg, frontier) || !startsWithComparisonRHS(src[bq.Pos()+1:frontier]) {
		return false
	}
	para := bq.FirstChild().(*ast.Paragraph)
	bq.RemoveChild(para)
	para.SetPos(bq.Pos())
	para.SetSource([]text.Segment{text.NewSegment(bq.Pos(), seg.Stop)})
	prefix := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(bq.Pos(), seg.Start), text.NewDecoder()))
	para.InsertBefore(para.FirstChild(), prefix)
	li.ReplaceChild(bq, para)
	return true
}

func singleParagraphQuote(li *ast.ListItem, src []byte) (*ast.Blockquote, text.Segment, bool) {
	if li.ChildCount() != 1 {
		return nil, text.Segment{}, false
	}
	bq, ok := li.FirstChild().(*ast.Blockquote)
	if !ok || bq.ChildCount() != 1 || bytes.IndexByte(src[li.Pos():bq.Pos()], '\n') >= 0 {
		return nil, text.Segment{}, false
	}
	bqPara, ok := bq.FirstChild().(*ast.Paragraph)
	if !ok || len(bqPara.Source()) != 1 {
		return nil, text.Segment{}, false
	}
	return bq, bqPara.Source()[0], true
}

func startsWithComparisonRHS(afterGT []byte) bool {
	trimmed := bytes.TrimLeft(afterGT, " \t")
	if len(trimmed) == 0 {
		return false
	}
	if trimmed[0] == '=' {
		trimmed = bytes.TrimLeft(trimmed[1:], " \t")
	}
	return len(trimmed) > 0 && trimmed[0] >= '0' && trimmed[0] <= '9'
}

func renderPendingLinkHTML(w io.Writer, _ []byte, _ ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	tag := "</a>"
	if entering {
		tag = "<a>"
	}
	_, err := io.WriteString(w, tag)
	return ast.WalkContinue, err
}

func renderPendingImageHTML(w io.Writer, src []byte, node ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	pi := node.(*pendingImageNode)
	var alt strings.Builder
	p := projection{src: src}
	p.writeAlt(&alt, pi, pi.startPos+len("!["))
	_, err := io.WriteString(w, `<span class="pending-image">`+html.EscapeString(displayText(alt.String()))+"</span>")
	return ast.WalkSkipChildren, err
}

func renderHiddenInlineHTML(_ io.Writer, _ []byte, _ ast.Node, _ bool, _ renderer.Context) (ast.WalkStatus, error) {
	return ast.WalkSkipChildren, nil
}
