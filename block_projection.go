package marksani

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

type projection struct {
	src     []byte
	offsets grammar.Offsets
	base    int
	m       work.Meter
	options Options
	live    bool
	excess  int
}

func (p *projection) span(start, end int) Span {
	return Span{Start: p.base + p.offsets.Original(start), End: p.base + p.offsets.Original(end)}
}

func (p *projection) diagnose(b *Block, span Span, reason Reason) {
	if p.m.Diagnostics(1) {
		b.Diagnostics = append(b.Diagnostics, Diagnostic{span, reason})
	}
}

func displayText(s string) string {
	s = strings.ReplaceAll(strings.ToValidUTF8(s, "\ufffd"), "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return utf8.RuneError
		}
		return r
	}, s)
}

func (p *projection) roots(blocks []Block, doc ast.Node) []Block {
	for node := range doc.Children() {
		if node.Pos() >= len(p.src) {
			break
		}
		p.restore(node)
	}
	return p.appendChildren(blocks, doc, len(p.src))
}

func (p *projection) restore(root ast.Node) {
	_ = ast.Walk(root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			restoreDroppedBytes(p.src, node)
		}
		return ast.WalkContinue, nil
	})
}

func sourceGroupEnd(node ast.Node) ast.Node {
	for next := node.NextSibling(); next != nil && next.Pos() < node.Pos(); next = node.NextSibling() {
		node = next
	}
	return node
}

func (p *projection) appendChildren(blocks []Block, parent ast.Node, end int) []Block {
	for node := parent.FirstChild(); node != nil && node.Pos() < len(p.src); node = node.NextSibling() {
		last := sourceGroupEnd(node)
		limit := p.limit(last, end)
		if node != last {
			start := p.containerContentStart(parent, last.Pos())
			stop := p.containerEnd(node, limit)
			blocks = append(blocks, literalBlock(p.span(start, stop), p.src[start:stop], ReasonUnorderedBlocks))
			node = last
			continue
		}
		if block := p.block(node, limit); block.Kind != "" {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func (p *projection) limit(node ast.Node, end int) int {
	next := node.NextSibling()
	if next == nil || next.Pos() >= len(p.src) {
		return end
	}
	start := sourceGroupEnd(next).Pos()
	return bytes.LastIndexByte(p.src[:start], '\n') + 1
}

func (p *projection) containerContentStart(parent ast.Node, content int) int {
	line := bytes.LastIndexByte(p.src[:content], '\n') + 1
	if parent.Kind() == ast.KindDocument {
		return line
	}
	reader := text.NewReader(p.src[line:p.lineEnd(content)], text.IdentityDecoder)
	consumePrefix(parent, reader, line)
	_, segment := reader.Position()
	return line + segment.Start
}

func consumePrefix(parent ast.Node, reader text.Reader, line int) bool {
	if parent == nil {
		return true
	}
	if parent.Pos() >= line {
		reader.SetPosition(0, text.NewSegment(parent.Pos()-line, len(reader.Source())))
	} else if !consumePrefix(parent.Parent(), reader, line) {
		return false
	}
	switch n := parent.(type) {
	case *ast.Blockquote:
		return parser.NewBlockquoteParser().Continue(n, reader, nil)&parser.Continue != 0
	case *ast.ListItem:
		return consumeItem(n, reader, line)
	}
	return true
}

func consumeItem(n *ast.ListItem, reader text.Reader, line int) bool {
	if n.Pos() >= line {
		marker := n.Pos() - line
		offset := bytes.IndexAny(reader.Source()[marker:], " \t")
		if offset < 0 {
			return false
		}
		reader.SetPosition(0, text.NewSegment(marker+offset+1, len(reader.Source())))
		return true
	}
	rest, _ := reader.PeekLine()
	pos, padding := util.IndentPosition(rest, reader.LineOffset(), n.Offset())
	if pos < 0 {
		return false
	}
	reader.AdvanceAndSetPadding(pos, padding)
	return true
}

func (p *projection) lineEnd(start int) int {
	if i := bytes.IndexByte(p.src[start:], '\n'); i >= 0 {
		return start + i + 1
	}
	return len(p.src)
}

func (p *projection) block(node ast.Node, limit int) Block {
	start := node.Pos()
	switch n := node.(type) {
	case *ast.Paragraph:
		return p.paragraph(n)
	case *ast.Heading:
		return p.heading(n)
	case *ast.ThematicBreak:
		return Block{Kind: Rule, Span: p.span(start, p.lineEnd(start))}
	case *ast.CodeBlock:
		return p.codeBlock(n, limit)
	case *ast.HTMLBlock:
		runs := p.codeRuns(n.Value.Segments())
		return Block{Kind: Literal, Span: Span{Start: runs[0].Span.Start, End: runs[len(runs)-1].Span.End}, Runs: runs}
	case *extast.Table:
		return p.table(n)
	case *ast.Blockquote, *ast.List, *ast.ListItem:
		return p.containerBlock(n, limit)
	case *ast.LinkReferenceDefinition:
		return p.definition(n)
	}
	return Block{}
}

func (p *projection) heading(n *ast.Heading) Block {
	lastLine := n.Pos()
	if n.HeadingKind == ast.HeadingKindSetext {
		lines := n.Source()
		lastLine = p.lineEnd(lines[len(lines)-1].Start)
	}
	return Block{Kind: Heading, Level: n.Level, Span: p.span(n.Pos(), p.lineEnd(lastLine)), Runs: p.inlines(n)}
}

func (p *projection) definition(n *ast.LinkReferenceDefinition) Block {
	end := grammar.DefinitionEnd(n, p.src)
	if p.excess < 0 || p.offsets.Original(end) < p.excess {
		return Block{}
	}
	start := bytes.LastIndexByte(p.src[:n.Pos()], '\n') + 1
	stop := p.lineEnd(end - 1)
	b := literalBlock(p.span(start, stop), p.src[start:stop], "")
	p.diagnose(&b, b.Span, ReasonDefinitionLimit)
	return b
}

func (p *projection) containerEnd(node ast.Node, limit int) int {
	start := node.Pos()
	content := bytes.TrimRight(p.src[start:limit], " \t\r\n")
	ancestors := 0
	for parent := node.Parent(); parent != nil; parent = parent.Parent() {
		if parent.Kind() == ast.KindBlockquote {
			ancestors++
		}
	}
	for ancestors > 0 {
		head, suffix, found := bytes.CutLast(content, []byte{'\n'})
		if !found || len(bytes.Trim(suffix, " \t>")) != 0 || bytes.Count(suffix, []byte{'>'}) > ancestors {
			break
		}
		content = bytes.TrimRight(head, " \t\r\n")
	}
	return p.lineEnd(start + len(content))
}

func (p *projection) containerBlock(node ast.Node, limit int) Block {
	span := p.span(node.Pos(), p.containerEnd(node, limit))
	children := p.appendChildren(nil, node, limit)
	if len(children) != 0 {
		span.End = max(span.End, children[len(children)-1].Span.End)
	}
	block := Block{Span: span, Children: children}
	switch n := node.(type) {
	case *ast.Blockquote:
		block.Kind = Quote
	case *ast.List:
		block.Kind = UnorderedList
		if n.IsOrdered() {
			block.Kind = OrderedList
		}
		block.StartNumber, block.Tight = n.Start, n.IsTight
	case *ast.ListItem:
		block.Kind = ListItem
		status, _ := extension.TaskStatusOf(n)
		switch status {
		case extension.TaskStatusActive:
			block.Task = TaskOpen
		case extension.TaskStatusCompleted:
			block.Task = TaskDone
		}
	}
	return block
}

func (p *projection) codeRuns(lines []text.Segment) []Run {
	var runs []Run
	for len(lines) != 0 {
		seg := lines[0]
		seg.ForceNewline = false
		lines = lines[1:]
		for len(lines) != 0 && lines[0].Start == seg.Stop && lines[0].Padding == 0 {
			seg.Stop = lines[0].Stop
			lines = lines[1:]
		}
		start := seg.Start
		if seg.Padding > 0 {
			start--
		}
		runs = append(runs, Run{Kind: Text, Span: p.span(start, seg.Stop), Text: displayText(seg.Str(p.src))})
	}
	return runs
}

func restoreDroppedBytes(src []byte, node ast.Node) {
	switch n := node.(type) {
	case *ast.CodeBlock:
		if n.CodeBlockKind == ast.CodeBlockKindFenced && n.Info.IsEmpty() {
			start := n.Pos()
			start += util.TrimLeftLength(src[start:], src[start:start+1])
			if start == len(src)-1 && !bytes.ContainsAny(src[start:], " \t\r\n\v\f") {
				n.Info = text.NewSingleLineValueFromIndex(text.NewIndex(start, len(src)), text.IdentityDecoder)
			}
		}
	case *extast.TableCell:
		retainEscapedPipe(src, n)
	}
}

func retainEscapedPipe(src []byte, cell *extast.TableCell) {
	last, ok := cell.LastChild().(*ast.Text)
	if !ok || len(cell.Source()) == 0 {
		return
	}
	segment := &cell.Source()[0]
	stop := segment.Stop
	if stop >= len(src) || src[stop] != '|' || last.Value.Index().Stop != stop {
		return
	}
	tail := src[segment.Start:stop]
	if (len(tail)-len(bytes.TrimRight(tail, "\\")))%2 == 0 {
		return
	}
	segment.Stop++
	last.Value = last.Value.WithStop(segment.Stop)
}
