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

const maxInlineMathBytes = 4096

var (
	kindDisplayMath = ast.NewNodeKind("MarksaniDisplayMath")
	kindInlineMath  = ast.NewNodeKind("MarksaniInlineMath")
)

type displayMathNode struct {
	ast.BaseBlock
	spanStart int
	spanEnd   int
	closer    string
	openLine  text.Segment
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

func (displayMathBlockParser) Open(_ ast.Node, reader text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := reader.PeekLine()
	width, pos := util.IndentWidth(line, reader.LineOffset())
	if width > 3 || pos >= len(line) {
		return nil, parser.NoChildren
	}
	src := reader.Source()
	if single := trySingleLineDisplayMath(src, seg, pos); single != nil {
		reader.Advance(len(line))
		return single, parser.NoChildren
	}
	fc := pc.(*fragmentContext)
	if multi := tryMultilineDisplayMath(src, seg, pos, fc); multi != nil {
		reader.Advance(len(line))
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
		reader.Advance(len(line))
		n.closed = true
		n.spanEnd = seg.Stop
		return parser.Continue | parser.NoChildren
	}
	n.segments = append(n.segments, seg)
	n.spanEnd = seg.Stop
	reader.Advance(len(line))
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
	if !validSingleLineMathBody(src[bodyStart:bodyStop], closer) {
		return nil
	}
	n := newDisplayMathNode(start, seg.Stop, closer)
	n.closed = true
	n.segments = []text.Segment{text.NewSegment(bodyStart, bodyStop)}
	return n
}

func validSingleLineMathBody(body []byte, closer string) bool {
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
	}
	return "", false
}

func tryMultilineDisplayMath(src []byte, seg text.Segment, pos int, fc *fragmentContext) *displayMathNode {
	start := seg.Start + pos
	trimmed := bytes.TrimRight(src[start:seg.Stop], " \t\n")
	openLen, closer := singleLineMathPair(trimmed)
	if openLen == 0 || len(trimmed) != openLen {
		return nil
	}
	if !fc.heal && !fc.hasCloserLine(src, seg.Stop, quoteDepthOnLine(src, seg.Start), closer) {
		return nil
	}
	n := newDisplayMathNode(start, seg.Stop, closer)
	n.openLine = text.NewSegment(start, seg.Stop)
	return n
}

func quoteDepthOnLine(src []byte, pos int) int {
	lineStart := bytes.LastIndexByte(src[:pos], '\n') + 1
	return bytes.Count(src[lineStart:pos], []byte{'>'})
}

func (fc *fragmentContext) hasCloserLine(src []byte, from, quotes int, closer string) bool {
	if fc.missingCloser[closer] && quotes == 0 {
		return false
	}
	target := []byte(closer)
	for pos := from; pos < len(src); {
		end := lineEndAt(src, pos)
		if matchesCloserLine(src[pos:end], quotes, target) {
			return true
		}
		pos = end
	}
	fc.rememberMissingCloser(quotes, closer)
	return false
}

func (fc *fragmentContext) rememberMissingCloser(quotes int, closer string) {
	if quotes != 0 {
		return
	}
	if fc.missingCloser == nil {
		fc.missingCloser = make(map[string]bool)
	}
	fc.missingCloser[closer] = true
}

func matchesCloserLine(line []byte, quotes int, target []byte) bool {
	for range quotes {
		line = bytes.TrimLeft(line, " \t")
		if len(line) == 0 || line[0] != '>' {
			return false
		}
		line = line[1:]
	}
	width, pos := util.IndentWidth(line, 0)
	return width <= 3 && bytes.Equal(bytes.TrimRight(line[pos:], " \t\n"), target)
}

func finalizeDisplayMath(src []byte, doc ast.Node, heal bool) {
	var nodes []*displayMathNode
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if dm, ok := node.(*displayMathNode); entering && ok {
			nodes = append(nodes, dm)
		}
		return ast.WalkContinue, nil
	})
	for _, dm := range nodes {
		normalizeDisplayMath(src, dm, heal)
	}
}

func normalizeDisplayMath(src []byte, dm *displayMathNode, heal bool) {
	if !dm.closed && !heal {
		revertDisplayMathToParagraph(src, dm)
		return
	}
	trimTrailingMathNewline(src, dm)
	if !dm.closed && dm.closer == "$$" {
		stripPartialClosingDollar(src, dm)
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
	para := ast.NewParagraph()
	para.SetPos(dm.spanStart)
	all := append([]text.Segment{dm.openLine}, dm.segments...)
	para.SetSource(all)
	for i, seg := range all {
		stop := len(bytes.TrimRight(src[seg.Start:seg.Stop], "\n")) + seg.Start
		leaf := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(seg.Start, stop), text.IdentityDecoder))
		leaf.SetSoftLineBreak(i+1 < len(all))
		para.AppendChild(leaf)
	}
	dm.Parent().ReplaceChild(dm, para)
}

func promoteMathFences(src []byte, doc ast.Node, heal bool) {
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
		convertMathFence(src, cb, heal)
	}
}

func isMathLanguage(lang string) bool {
	switch strings.ToLower(lang) {
	case "math", "latex", "tex", "katex":
		return true
	}
	return false
}

func convertMathFence(src []byte, cb *ast.CodeBlock, heal bool) {
	start := cb.Pos()
	lines := slices.Clone(cb.Value.Segments())
	end := lineEndAt(src, start)
	if len(lines) > 0 {
		end = lines[len(lines)-1].Stop
	}
	width := util.TrimLeftLength(src[start:], src[start:start+1])
	limit := fenceCloseLimit(src, cb)
	closer := bytes.TrimLeft(src[end:limit], " \t>")
	closed := bytes.HasPrefix(closer, src[start:start+width])
	if !closed && !heal {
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

func fenceCloseLimit(src []byte, cb *ast.CodeBlock) int {
	if next := sourceGroupEnd(cb).NextSibling(); next != nil {
		pos := sourceGroupEnd(next).Pos()
		return bytes.LastIndexByte(src[:pos], '\n') + 1
	}
	return len(src)
}

func lineEndAt(src []byte, start int) int {
	if i := bytes.IndexByte(src[start:], '\n'); i >= 0 {
		return start + i + 1
	}
	return len(src)
}

type inlineMathParser struct{}

func (inlineMathParser) Trigger() []byte { return []byte{'$', '\\'} }

func (inlineMathParser) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	if line[0] == '\\' {
		return parseParenInlineMath(line, seg.Start, block)
	}
	return parseDollarInlineMath(line, seg, block, pc)
}

func parseParenInlineMath(line []byte, base int, block text.Reader) ast.Node {
	content := bytes.TrimRight(line, "\r\n")
	if len(content) < 5 || content[1] != '(' {
		return nil
	}
	closeIdx := findParenMathClose(content)
	if closeIdx < 0 {
		return nil
	}
	body := content[2:closeIdx]
	if len(bytes.TrimSpace(body)) == 0 || len(body) > maxInlineMathBytes {
		return nil
	}
	block.Advance(closeIdx + 2)
	return newInlineMathNode(base, base+closeIdx+2, base+2, base+closeIdx)
}

func findParenMathClose(content []byte) int {
	for i := 2; i < len(content); i++ {
		if content[i] == '`' {
			return -1
		}
		if content[i] != '\\' {
			continue
		}
		if i+1 < len(content) && content[i+1] == ')' {
			return i
		}
		i++
	}
	return -1
}

func parseDollarInlineMath(line []byte, seg text.Segment, block text.Reader, pc parser.Context) ast.Node {
	if multi := consumeMultiDollar(line, seg, block); multi != nil {
		return multi
	}
	content := bytes.TrimRight(line, "\r\n")
	first, ok := eligibleDollarFirst(content, block.PrecedingCharacter())
	if !ok {
		return nil
	}
	if unicode.IsDigit(first) {
		return parseDigitInlineMath(content, seg.Start, block)
	}
	return parseAlphaInlineMath(content, seg.Start, block, pc)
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

func parseDigitInlineMath(content []byte, base int, block text.Reader) ast.Node {
	closeIdx := nextUnescapedDollar(content, 1)
	if closeIdx < 0 {
		return nil
	}
	body := content[1:closeIdx]
	if !validClosedInlineBody(content, closeIdx, body) || numericProseBoundary(body) {
		return nil
	}
	if string(body) != "0" && !bytes.ContainsAny(body, `\^_=+-*/<>`) {
		return nil
	}
	block.Advance(closeIdx + 1)
	return newInlineMathNode(base, base+closeIdx+1, base+1, base+closeIdx)
}

func parseAlphaInlineMath(content []byte, base int, block text.Reader, pc parser.Context) ast.Node {
	for i := 1; i < len(content); i++ {
		switch content[i] {
		case '`':
			return nil
		case '\\':
			i++
		case '$':
			return finishClosedAlphaMath(content, i, base, block)
		}
	}
	return healOpenAlphaMath(content, base, block, pc)
}

func finishClosedAlphaMath(content []byte, closeIdx, base int, block text.Reader) ast.Node {
	body := content[1:closeIdx]
	if !validClosedInlineBody(content, closeIdx, body) || isShellVariable(body) {
		return nil
	}
	block.Advance(closeIdx + 1)
	return newInlineMathNode(base, base+closeIdx+1, base+1, base+closeIdx)
}

func healOpenAlphaMath(content []byte, base int, block text.Reader, pc parser.Context) ast.Node {
	fc, ok := pc.(*fragmentContext)
	if !ok || !fc.heal || fc.frontier <= 0 {
		return nil
	}
	trimmed := bytes.TrimRight(content[1:], " \t")
	if !validOpenAlphaBody(trimmed) || base+1+len(trimmed) != fc.frontier {
		return nil
	}
	block.Advance(len(content))
	return newInlineMathNode(base, base+len(content), base+1, base+1+len(trimmed))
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

func nextUnescapedDollar(content []byte, from int) int {
	for i := from; i < len(content); i++ {
		switch content[i] {
		case '`':
			return -1
		case '\\':
			i++
		case '$':
			return i
		}
	}
	return -1
}

func hasUnescapedDollar(body []byte) bool {
	for i := 0; i < len(body); i++ {
		if body[i] == '\\' {
			i++
			continue
		}
		if body[i] == '$' {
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
	r, _ := utf8.DecodeLastRune(body)
	return (r == ':' || r == '：' || unicode.Is(unicode.Ps, r)) && bytes.IndexByte(body, '\\') < 0
}

func isShellVariable(body []byte) bool {
	if len(body) < 2 {
		return false
	}
	for _, b := range body {
		if b < 'A' || b > 'Z' {
			return false
		}
	}
	return true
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
		raw := ast.NewText(text.NewSingleLineValueFromIndex(text.NewIndex(im.rawStart, im.rawStop), text.IdentityDecoder))
		im.Parent().ReplaceChild(im, raw)
	}
}

func insideLinkOrImage(node ast.Node) bool {
	for p := node.Parent(); p != nil; p = p.Parent() {
		switch p.(type) {
		case *ast.Link, *ast.Image, *pendingLinkNode, *pendingImageNode:
			return true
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
	text := displayText(string(src[im.bodyStart:im.bodyStop]))
	_, err := io.WriteString(w, `<span class="math-inline">`+html.EscapeString(text)+"</span>")
	return ast.WalkSkipChildren, err
}
