package marksani

import (
	"bytes"
	"html"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani/internal/inline"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

const (
	maxHealedDelimiterRuns = 32
	tentativeSetextEnd     = "marksani-setext-end"
	taskStatusAttr         = "task-status"
)

var (
	kindPendingLink   = ast.NewNodeKind("MarksaniPendingLink")
	kindPendingImage  = ast.NewNodeKind("MarksaniPendingImage")
	kindPendingMarker = ast.NewNodeKind("MarksaniPendingMarker")
	kindHiddenInline  = ast.NewNodeKind("MarksaniHiddenInline")
)

type paragraphTaskParser struct{}

func (paragraphTaskParser) Trigger() []byte { return []byte{'['} }

func (paragraphTaskParser) Parse(parent ast.Node, block text.Reader, _ parser.Context) ast.Node {
	li, ok := taskParagraphListItem(parent)
	if !ok {
		return nil
	}
	line, _ := block.PeekLine()
	status, end, ok := scanTaskMarker(line)
	if !ok {
		return nil
	}
	block.Advance(end)
	li.SetAttribute(taskStatusAttr, text.NewMultiLineValueFromString(string(status), text.IdentityDecoder))
	return parser.Nil
}

func taskParagraphListItem(parent ast.Node) (*ast.ListItem, bool) {
	if parent.Kind() != ast.KindParagraph || parent.HasChildren() {
		return nil, false
	}
	li, ok := parent.Parent().(*ast.ListItem)
	if !ok || li.FirstChild() != parent || extension.IsTask(li) {
		return nil, false
	}
	return li, true
}

func scanTaskMarker(line []byte) (extension.TaskStatus, int, bool) {
	if len(line) < 3 || line[0] != '[' || line[2] != ']' {
		return "", 0, false
	}
	status, ok := taskMarkerStatus(line[1])
	if !ok {
		return "", 0, false
	}
	end := 3
	for end < len(line) && util.IsSpace(line[end]) {
		end++
	}
	return status, end, true
}

func taskMarkerStatus(mark byte) (extension.TaskStatus, bool) {
	if mark == 'x' || mark == 'X' {
		return extension.TaskStatusCompleted, true
	}
	if util.IsSpace(mark) {
		return extension.TaskStatusActive, true
	}
	return "", false
}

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
	buf        []byte
	base       int
	offsets    []int
	linkClose  []int
	imageClose []int
}

func (t pendingTail) relPos(pos int) (int, bool) {
	if t.offsets == nil {
		rel := pos - t.base
		return rel, rel >= 0 && rel <= len(t.buf)
	}
	return slices.BinarySearch(t.offsets, pos)
}

func (t pendingTail) srcPos(idx int) int {
	if t.offsets == nil {
		return t.base + idx
	}
	return t.offsets[idx]
}

func (t pendingTail) closeAt(openRel int, isImage bool) (int, bool) {
	closes := t.linkClose
	if isImage {
		closes = t.imageClose
	}
	if openRel < 0 || openRel >= len(closes) || closes[openRel] == 0 {
		return 0, false
	}
	return closes[openRel], true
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

func segmentReachesFrontier(_ []byte, seg text.Segment, frontier int) bool {
	return frontier > 0 && seg.Stop >= frontier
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
	fc, ok := activeHealContext(parent, block.Source(), pc)
	if !ok {
		return nil
	}
	line, seg := block.PeekLine()
	if fc.inProtectedLabel(parent, seg.Start) {
		return nil
	}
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

func (pc *fragmentContext) protectClosedLabel(parent ast.Node, closePos int) {
	if pc.closedLabelParent != parent {
		pc.closedLabelParent = parent
		pc.closedLabelEnd = closePos
		return
	}
	pc.closedLabelEnd = max(pc.closedLabelEnd, closePos)
}

func (pc *fragmentContext) inProtectedLabel(parent ast.Node, pos int) bool {
	if pc.inActivePendingLabel(parent, pos) {
		return true
	}
	return pc.closedLabelParent == parent && pos < pc.closedLabelEnd
}

func (pc *fragmentContext) blockPendingTail(parent ast.Node, src []byte) pendingTail {
	if cached, ok := pc.pendingTails[parent]; ok {
		return cached
	}
	if pc.pendingTails == nil {
		pc.pendingTails = make(map[ast.Node]pendingTail)
	}
	tail := buildPendingTail(nodeSource(parent), src, pc.frontier)
	tail.linkClose, tail.imageClose = indexPendingBrackets(tail.buf, pc)
	pc.pendingTails[parent] = tail
	return tail
}

func buildPendingTail(lines []text.Segment, src []byte, frontier int) pendingTail {
	if len(lines) == 0 {
		return pendingTail{buf: src[:frontier]}
	}
	if contiguousSegments(lines) {
		start := lines[0].Start
		stop := max(start, min(frontier, lines[len(lines)-1].Stop))
		return pendingTail{buf: src[start:stop], base: start}
	}
	var tail pendingTail
	for _, seg := range lines {
		hi := min(frontier, seg.Stop)
		for i := seg.Start; i < hi; i++ {
			tail.buf = append(tail.buf, src[i])
			tail.offsets = append(tail.offsets, i)
		}
	}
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
	closeBracket, closedLink, ok := inspectFrontierLinkTail(parent, block.Source(), startPos+openLen-1, isImage, fc)
	if !ok {
		if closedLink {
			fc.protectClosedLabel(parent, closeBracket)
		}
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

func inspectFrontierLinkTail(parent ast.Node, src []byte, bracketPos int, isImage bool, fc *fragmentContext) (int, bool, bool) {
	tail := fc.blockPendingTail(parent, src)
	openRel, ok := tail.relPos(bracketPos)
	if !ok {
		return 0, false, false
	}
	closeRel, ok := tail.closeAt(openRel, isImage)
	if !ok {
		return 0, false, false
	}
	closeSrc := tail.srcPos(closeRel)
	if scanPendingDestination(tail.buf, closeRel+1, len(tail.buf)) {
		return closeSrc, false, true
	}
	if hasClosedLinkTail(tail.buf, openRel+1, closeRel, fc) {
		return closeSrc, true, false
	}
	return 0, false, false
}

func hasClosedLinkTail(buf []byte, labelStart, closeRel int, fc *fragmentContext) bool {
	after := closeRel + 1
	if after < len(buf) {
		if buf[after] == '(' {
			return hasClosedInlineDest(buf, after+1)
		}
		if buf[after] == '[' {
			return hasClosedRefTail(buf, labelStart, closeRel, after+1, fc)
		}
	}
	return hasDefinedRef(buf[labelStart:closeRel], fc)
}

func hasDefinedRef(raw []byte, fc *fragmentContext) bool {
	if len(bytes.TrimSpace(raw)) == 0 {
		return false
	}
	return fc.hasDefinedRef(util.ToLinkReference(raw))
}

func hasClosedRefTail(buf []byte, labelStart, closeRel, from int, fc *fragmentContext) bool {
	refEnd, ok := findRefLabelClose(buf, from)
	if !ok {
		return false
	}
	if refEnd == from {
		return hasDefinedRef(buf[labelStart:closeRel], fc)
	}
	return hasDefinedRef(buf[from:refEnd], fc)
}

func findRefLabelClose(buf []byte, from int) (int, bool) {
	for i := from; i < len(buf); i++ {
		if hasEscapedPunct(buf, i, len(buf)) {
			i++
			continue
		}
		if buf[i] == '[' {
			return 0, false
		}
		if buf[i] == ']' {
			return i, true
		}
	}
	return 0, false
}

func hasClosedInlineDest(buf []byte, from int) bool {
	_, ok := closedInlineDestEnd(buf, from, len(buf))
	return ok
}

func stepClosedDestTarget(buf []byte, pos, limit int) (int, bool, bool) {
	if buf[pos] == '<' {
		next, bad := scanAngleDestination(buf, pos+1, limit)
		if bad || next > limit || next <= pos+1 || buf[next-1] != '>' {
			return 0, false, false
		}
		return next, false, true
	}
	next, closed := scanBareDestination(buf, pos, limit)
	if closed {
		ok := next > pos && buf[next-1] == ')'
		return next, ok, ok
	}
	return next, false, true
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

type bracketIndexer struct {
	linkClose  []int
	imageClose []int
	imgStack   []int
	linkOpen   int
}

func indexPendingBrackets(buf []byte, fc *fragmentContext) ([]int, []int) {
	if bytes.IndexByte(buf, ']') < 0 {
		return nil, nil
	}
	code := scanCodeRanges(buf, 0, false, fc)
	idx := bracketIndexer{
		linkClose:  make([]int, len(buf)),
		imageClose: make([]int, len(buf)),
		linkOpen:   -1,
	}
	for i := 0; i < len(buf); i++ {
		if end, skipped := skipCodeOrEscape(buf, code, i); skipped {
			i = end
			continue
		}
		idx.step(buf[i], i)
	}
	return idx.linkClose, idx.imageClose
}

func skipCodeOrEscape(buf []byte, code [][2]int, pos int) (int, bool) {
	if buf[pos] == '`' {
		if end, inCode := insideCodeRange(code, pos); inCode {
			return end - 1, true
		}
	}
	if hasEscapedPunct(buf, pos, len(buf)) {
		return pos + 1, true
	}
	return pos, false
}

func (b *bracketIndexer) step(ch byte, pos int) {
	switch ch {
	case '[':
		b.linkOpen = pos
		b.imgStack = append(b.imgStack, pos)
	case ']':
		if b.linkOpen >= 0 {
			b.linkClose[b.linkOpen] = pos
			b.linkOpen = -1
		}
		if n := len(b.imgStack); n > 0 {
			b.imageClose[b.imgStack[n-1]] = pos
			b.imgStack = b.imgStack[:n-1]
		}
	}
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
		// Match goldmark/v2 parser.parseLinkDestination, which ends bare targets on space regardless of open parens.
		if util.IsSpace(src[pos]) {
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
	if fc.inProtectedLabel(parent, seg.Start) {
		return nil
	}
	rest := bytes.TrimRight(line, "\r\n")
	if !isPlausibleIncompleteHTML(rest, block.PrecedingCharacter()) {
		return nil
	}
	if len(bytes.TrimRight(block.Source()[:seg.Start+len(rest)], " \t\n")) != fc.frontier {
		return nil
	}
	block.Advance(len(line))
	return newHiddenInlineNode()
}

func isPlausibleIncompleteHTML(raw []byte, before rune) bool {
	if len(raw) < 2 || bytes.IndexByte(raw, '>') >= 0 {
		return false
	}
	switch raw[1] {
	case '?':
		return true
	case '!':
		return isPlausibleBangHTML(raw[2:])
	case '/':
		return isPlausibleCloseTag(raw[2:])
	default:
		return isASCIIAlpha(raw[1]) && (isPlausibleOpenTag(raw[1:]) || isPlausibleAutolink(raw[1:], before))
	}
}

func isPlausibleBangHTML(rest []byte) bool {
	if len(rest) == 0 {
		return true
	}
	switch rest[0] {
	case '-':
		return len(rest) == 1 || rest[1] == '-'
	case '[':
		const cdata = "[CDATA["
		return bytes.HasPrefix([]byte(cdata), rest) || bytes.HasPrefix(rest, []byte(cdata))
	default:
		return isPlausibleDecl(rest)
	}
}

func isPlausibleDecl(rest []byte) bool {
	if !isASCIIAlpha(rest[0]) {
		return false
	}
	i := 1
	for i < len(rest) && isASCIIAlpha(rest[i]) {
		i++
	}
	return i == len(rest) || isHTMLSpace(rest[i])
}

func isPlausibleCloseTag(rest []byte) bool {
	if len(rest) == 0 {
		return true
	}
	if !isASCIIAlpha(rest[0]) {
		return false
	}
	i := 1
	for i < len(rest) && isTagNameByte(rest[i]) {
		i++
	}
	return skipHTMLSpaces(rest, i) == len(rest)
}

func isPlausibleOpenTag(rest []byte) bool {
	i := 1
	for i < len(rest) && isTagNameByte(rest[i]) {
		i++
	}
	for i < len(rest) {
		next, done, ok := stepOpenTagAttr(rest, i)
		if !ok || done {
			return ok
		}
		i = next
	}
	return true
}

func stepOpenTagAttr(rest []byte, pos int) (int, bool, bool) {
	if rest[pos] == '/' {
		return 0, true, pos+1 == len(rest)
	}
	if !isHTMLSpace(rest[pos]) {
		return 0, false, false
	}
	i := skipHTMLSpaces(rest, pos)
	if i == len(rest) || rest[i] == '/' {
		return 0, true, i == len(rest) || i+1 == len(rest)
	}
	return consumeAttrNameAndValue(rest, i)
}

func consumeAttrNameAndValue(rest []byte, pos int) (int, bool, bool) {
	if !isAttrNameStart(rest[pos]) {
		return 0, false, false
	}
	i := pos + 1
	for i < len(rest) && isAttrNameByte(rest[i]) {
		i++
	}
	return stepOpenTagAttrValue(rest, i)
}

func stepOpenTagAttrValue(rest []byte, afterName int) (int, bool, bool) {
	if afterName == len(rest) {
		return 0, true, true
	}
	eq := skipHTMLSpaces(rest, afterName)
	if eq == len(rest) {
		return 0, true, true
	}
	if rest[eq] != '=' {
		return afterName, false, true
	}
	val := skipHTMLSpaces(rest, eq+1)
	if val == len(rest) {
		return 0, true, true
	}
	return consumeOpenTagValue(rest, val)
}

func consumeOpenTagValue(rest []byte, pos int) (int, bool, bool) {
	if rest[pos] == '"' || rest[pos] == '\'' {
		end := bytes.IndexByte(rest[pos+1:], rest[pos])
		if end < 0 {
			return 0, true, true
		}
		return pos + end + 2, false, true
	}
	i := pos
	for i < len(rest) && isUnquotedAttrByte(rest[i]) {
		i++
	}
	if i == pos {
		return 0, false, false
	}
	return i, i == len(rest), true
}

func isPlausibleAutolink(rest []byte, before rune) bool {
	if hasAutolinkDisallowedByte(rest) {
		return false
	}
	if colon := bytes.IndexByte(rest, ':'); colon >= 0 {
		return isPlausibleURIScheme(rest[:colon])
	}
	if at := bytes.IndexByte(rest, '@'); at >= 0 {
		return isPlausibleEmailAutolink(rest[:at], rest[at+1:])
	}
	return !isOperandBeforeAngle(before) && allBytes(rest, isEmailLocalByte)
}

func isOperandBeforeAngle(r rune) bool {
	if r == utf8.RuneError {
		return false
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || strings.ContainsRune("_)]}", r)
}

func isPlausibleURIScheme(scheme []byte) bool {
	return len(scheme) >= 2 && len(scheme) <= 32 && isASCIIAlpha(scheme[0]) && allBytes(scheme[1:], isSchemeByte)
}

func isPlausibleEmailAutolink(local, domain []byte) bool {
	if len(local) == 0 || !allBytes(local, isEmailLocalByte) {
		return false
	}
	if bytes.HasPrefix(domain, []byte("-")) || bytes.HasPrefix(domain, []byte(".")) || bytes.Contains(domain, []byte("..")) {
		return false
	}
	return allBytes(domain, isEmailDomainByte)
}

func hasAutolinkDisallowedByte(rest []byte) bool {
	for _, b := range rest {
		if b <= ' ' || b == '<' {
			return true
		}
	}
	return false
}

func allBytes(data []byte, pred func(byte) bool) bool {
	for _, b := range data {
		if !pred(b) {
			return false
		}
	}
	return true
}

func skipHTMLSpaces(data []byte, pos int) int {
	for pos < len(data) && isHTMLSpace(data[pos]) {
		pos++
	}
	return pos
}

func isHTMLSpace(b byte) bool {
	return b == ' ' || b == '\t'
}

func isASCIIAlpha(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func isASCIIDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isTagNameByte(b byte) bool {
	return isASCIIAlpha(b) || isASCIIDigit(b) || b == '-'
}

func isAttrNameStart(b byte) bool {
	return isASCIIAlpha(b) || b == '_' || b == ':'
}

func isAttrNameByte(b byte) bool {
	return isAttrNameStart(b) || isASCIIDigit(b) || b == '.' || b == '-'
}

func isUnquotedAttrByte(b byte) bool {
	return b > ' ' && bytes.IndexByte([]byte("\"'=<>`"), b) < 0
}

func isSchemeByte(b byte) bool {
	return isTagNameByte(b) || b == '+' || b == '.'
}

func isEmailDomainByte(b byte) bool {
	return isTagNameByte(b) || b == '.'
}

func isEmailLocalByte(b byte) bool {
	return isASCIIAlpha(b) || isASCIIDigit(b) || bytes.IndexByte([]byte(".!#$%&'*+/=?^_`{|}~-"), b) >= 0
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
