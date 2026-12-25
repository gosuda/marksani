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
	closePos int
	bottom   *parser.Delimiter
	marker   *pendingMarkerNode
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

func segmentReachesFrontier(src []byte, seg text.Segment, frontier int) bool {
	return frontier > 0 && len(bytes.TrimRight(src[:seg.Stop], " \t\n")) == frontier
}

func blockReachesFrontier(parent ast.Node, src []byte, frontier int) bool {
	lines := parent.Source()
	if len(lines) == 0 {
		return false
	}
	return segmentReachesFrontier(src, lines[len(lines)-1], frontier)
}

func healFrontierCodeSpan(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || !blockReachesFrontier(parent, block.Source(), fc.frontier) {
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
	lines := parent.Source()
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
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || !blockReachesFrontier(parent, block.Source(), fc.frontier) {
		return nil
	}
	line, seg := block.PeekLine()
	if line[0] == ']' {
		return finishPendingLinkOrImage(parent, block, seg.Start, fc)
	}
	isImage := line[0] == '!'
	if isImage && (len(line) < 2 || line[1] != '[') {
		return nil
	}
	if fc.activePending != nil {
		return nil
	}
	openLen := 1
	if isImage {
		openLen = 2
	}
	closeBracket, ok := findPendingLabelClose(block.Source(), seg.Start+openLen, fc.frontier, isImage)
	if !ok || !scanPendingDestination(block.Source(), closeBracket+1, fc.frontier) {
		return nil
	}
	marker := newPendingMarkerNode()
	fc.activePending = &pendingOpen{
		isImage:  isImage,
		startPos: seg.Start,
		closePos: closeBracket,
		bottom:   pc.LastDelimiter(),
		marker:   marker,
	}
	block.Advance(openLen)
	return marker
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

func findPendingLabelClose(src []byte, from, frontier int, isImage bool) (int, bool) {
	code := matchedBacktickRanges(src[from:frontier], from)
	depth := 0
	for i := from; i < frontier; i++ {
		if end, inCode := insideCodeRange(code, i); inCode {
			i = end - 1
			continue
		}
		switch src[i] {
		case '\\':
			i++
		case '[':
			if !isImage {
				return 0, false
			}
			depth++
		case ']':
			if depth == 0 {
				return i, i+1 < frontier && src[i+1] == '('
			}
			depth--
		}
	}
	return 0, false
}

func scanPendingDestination(src []byte, openParen, frontier int) bool {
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
		switch src[pos] {
		case '\\':
			pos += 2
			continue
		case '\n', '<':
			return pos, true
		case '>':
			return pos + 1, false
		}
		pos++
	}
	return frontier, false
}

func scanBareDestination(src []byte, pos, frontier int) (int, bool) {
	parens := 0
	for pos < frontier {
		if src[pos] <= ' ' {
			return pos, false
		}
		var stop, closed bool
		pos, parens, stop, closed = stepBareByte(src, pos, parens)
		if stop {
			return pos, closed
		}
	}
	return frontier, false
}

func stepBareByte(src []byte, pos, parens int) (int, int, bool, bool) {
	switch src[pos] {
	case '\\':
		return pos + 2, parens, false, false
	case '(':
		if parens >= 32 {
			return pos, parens, true, true
		}
		return pos + 1, parens + 1, false, false
	case ')':
		if parens == 0 {
			return pos + 1, 0, true, true
		}
		return pos + 1, parens - 1, false, false
	}
	return pos + 1, parens, false, false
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
		if src[pos] == '\\' {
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
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || !blockReachesFrontier(parent, block.Source(), fc.frontier) {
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

func (healDelimiterParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || !blockReachesFrontier(parent, block.Source(), fc.frontier) {
		return nil
	}
	fc.countDelimRun(parent)
	line, seg := block.PeekLine()
	mark := line[0]
	n := 1
	for n < len(line) && line[n] == mark {
		n++
	}
	before := block.PrecedingCharacter()
	after := ' '
	if n < len(line) {
		after, _ = utf8.DecodeRune(line[n:])
	}
	val := text.NewSingleLineValueFromSegment(seg.WithStop(seg.Start+n), block.Decoder())
	src := block.Source()
	if closer := tryPartialTrailingCloser(mark, n, seg.Start, before, val, fc); closer != nil {
		block.Advance(n)
		fc.PushDelimiter(closer)
		return closer
	}
	block.Advance(n)
	if mark == '~' && n != 2 {
		return ast.NewText(val)
	}
	open, closeRun := computeFlanking(src, seg.Start, mark, before, after)
	if open && !closeRun && tryPunctuationCloser(src, mark, n, seg.Start, before, fc) {
		open, closeRun = false, true
	}
	if !open && !closeRun {
		return ast.NewText(val)
	}
	d := inline.NewDelimiter(open, closeRun, n, mark)
	d.Value = val
	fc.PushDelimiter(d)
	if open {
		fc.recordOpener(parent, src, seg.Start, n, mark, before, after, d)
	}
	return d
}

func (fc *fragmentContext) countDelimRun(parent ast.Node) {
	if fc.delimRuns == nil {
		fc.delimRuns = make(map[ast.Node]int)
	}
	fc.delimRuns[parent]++
}

func tryPartialTrailingCloser(mark byte, n, start int, before rune, val text.SingleLineValue, fc *fragmentContext) *parser.Delimiter {
	if n != 1 || mark == '_' || start+1 != fc.frontier || util.IsSpaceRune(before) {
		return nil
	}
	for d := fc.LastDelimiter(); d != nil; d = d.Previous() {
		if d.Char != mark || !d.CanOpen {
			continue
		}
		if d.OriginalLength != 2 || d.NextSibling() == nil {
			return nil
		}
		closer := inline.NewDelimiter(false, true, 2, mark)
		closer.Value = val
		return closer
	}
	return nil
}

func computeFlanking(src []byte, start int, mark byte, before, after rune) (bool, bool) {
	if mark == '_' {
		leftFlank := commonMarkFlanks(before, after)
		rightFlank := commonMarkFlanks(after, before)
		open := leftFlank && (!rightFlank || util.IsPunctRune(before))
		closeRun := rightFlank && (!leftFlank || util.IsPunctRune(after))
		return open, closeRun
	}
	left := inline.Preceding(src[:start], before)
	return inline.Flanks(left, after), inline.Flanks(after, left)
}

func commonMarkFlanks(outside, inside rune) bool {
	if util.IsSpaceRune(inside) {
		return false
	}
	return !util.IsPunctRune(inside) || util.IsSpaceRune(outside) || util.IsPunctRune(outside)
}

func tryPunctuationCloser(src []byte, mark byte, n, start int, before rune, fc *fragmentContext) bool {
	if n > 2 || !util.IsPunctRune(before) || bytes.IndexByte(src[start+n:fc.frontier], mark) >= 0 {
		return false
	}
	for d := fc.LastDelimiter(); d != nil; d = d.Previous() {
		if d.Char == mark && d.CanOpen && d.Length == n && d.NextSibling() != nil {
			return true
		}
	}
	return false
}

func (fc *fragmentContext) recordOpener(parent ast.Node, src []byte, start, n int, mark byte, before, after rune, d *parser.Delimiter) {
	if fc.pushedDelims == nil {
		fc.pushedDelims = make(map[ast.Node][]delimRecord)
	}
	left := inline.Preceding(src[:start], before)
	intraword := mark == '*' && !util.IsSpaceRune(left) && !util.IsPunctRune(left) && !inline.IsCJK(left) && !inline.IsCJK(after)
	escapedPrev := start >= 2 && src[start-1] == mark && oddBackslashesBefore(src, start-1)
	fc.pushedDelims[parent] = append(fc.pushedDelims[parent], delimRecord{
		delim:       d,
		start:       start,
		origLen:     n,
		char:        mark,
		escapedPrev: escapedPrev,
		intraword:   intraword,
	})
}

func applyFrontierRepairs(src []byte, doc ast.Node, fc *fragmentContext) {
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
	underline := bytes.TrimLeft(src[lines[len(lines)-1].Stop:], " \t>")
	underline = bytes.TrimRight(underline, " \t")
	if string(underline) != "-" && string(underline) != "--" {
		return
	}
	para := ast.NewParagraph()
	para.SetPos(h.Pos())
	para.SetSource(slices.Clone(lines))
	para.SetAttribute(tentativeSetextEnd, text.NewSingleLineValueFromIndex(text.NewIndex(h.Pos(), len(src)), text.IdentityDecoder))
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
	if li.ChildCount() != 1 {
		return false
	}
	bq, ok := li.FirstChild().(*ast.Blockquote)
	if !ok || bq.ChildCount() != 1 || bytes.IndexByte(src[li.Pos():bq.Pos()], '\n') >= 0 {
		return false
	}
	bqPara, ok := bq.FirstChild().(*ast.Paragraph)
	if !ok || len(bqPara.Source()) != 1 {
		return false
	}
	seg := bqPara.Source()[0]
	if !segmentReachesFrontier(src, seg, frontier) || !startsWithComparisonRHS(src[bq.Pos()+1:frontier]) {
		return false
	}
	para := ast.NewParagraph()
	para.SetPos(bq.Pos())
	para.SetSource([]text.Segment{text.NewSegment(bq.Pos(), seg.Stop)})
	para.AppendChild(ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(bq.Pos(), frontier), text.IdentityDecoder)))
	li.ReplaceChild(bq, para)
	return true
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
