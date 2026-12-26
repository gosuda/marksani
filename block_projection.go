package marksani

import (
	"bytes"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

func sourceGroupEnd(node ast.Node) ast.Node {
	for next := node.NextSibling(); next != nil && next.Pos() < node.Pos(); next = next.NextSibling() {
		node = next
	}
	return node
}

func (p projection) appendChildren(blocks []Block, parent ast.Node, end int) []Block {
	for node := parent.FirstChild(); node != nil; node = node.NextSibling() {
		last := sourceGroupEnd(node)
		limit := end
		if next := last.NextSibling(); next != nil {
			start := sourceGroupEnd(next).Pos()
			limit = bytes.LastIndexByte(p.src[:start], '\n') + 1
		}
		if node != last {
			start := p.containerContentStart(parent, last.Pos())
			stop := p.containerEnd(node, limit)
			blocks = append(blocks, literalBlock(p.span(start, stop), p.src[start:stop]))
			node = last
			continue
		}
		if block := p.block(node, limit); block.Kind != "" {
			blocks = append(blocks, block)
		}
	}
	return blocks
}

func (p projection) containerContentStart(parent ast.Node, content int) int {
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
	}
	return true
}

func (p projection) lineEnd(start int) int {
	if i := bytes.IndexByte(p.src[start:], '\n'); i >= 0 {
		return start + i + 1
	}
	return len(p.src)
}

func (p projection) block(node ast.Node, limit int) Block {
	start := node.Pos()
	switch n := node.(type) {
	case *ast.Paragraph:
		return p.paragraphBlock(n, start)
	case *ast.Heading:
		return p.headingBlock(n, start)
	case *ast.ThematicBreak:
		return Block{Kind: Rule, Span: p.span(start, p.lineEnd(start))}
	case *ast.CodeBlock:
		return p.codeBlock(n, limit)
	case *displayMathNode:
		return Block{Kind: DisplayMath, Span: p.span(n.spanStart, n.spanEnd), Runs: p.codeRuns(n.segments)}
	case *extast.Table:
		return p.table(n)
	case *ast.Blockquote, *ast.List, *ast.ListItem:
		return p.containerBlock(n, limit)
	}
	return Block{}
}

func (p projection) headingBlock(n *ast.Heading, start int) Block {
	lastLine := start
	if n.HeadingKind == ast.HeadingKindSetext {
		lines := n.Source()
		lastLine = p.lineEnd(lines[len(lines)-1].Start)
	}
	return Block{Kind: Heading, Level: n.Level, Span: p.span(start, p.lineEnd(lastLine)), Runs: p.inlines(n)}
}

func (p projection) paragraphBlock(n *ast.Paragraph, start int) Block {
	lines := n.Source()
	end := p.lineEnd(lines[len(lines)-1].Start)
	if extra, ok := n.Attribute(tentativeSetextEnd); ok {
		end = extra.Index().Stop
	}
	return Block{Kind: Paragraph, Span: p.span(start, end), Runs: p.inlines(n)}
}

func (p projection) containerEnd(node ast.Node, limit int) int {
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

func (p projection) containerBlock(node ast.Node, limit int) Block {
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
		block.Start, block.Tight = n.Start, n.IsTight
	case *ast.ListItem:
		block.Kind = ListItem
		status, _ := extension.TaskStatusOf(n)
		switch status {
		case extension.TaskStatusActive:
			block.Task = TaskOpen
		case extension.TaskStatusCompleted:
			block.Task = TaskDone
		default:
		}
	}
	return block
}

func (p projection) codeBlock(node *ast.CodeBlock, limit int) Block {
	lines := node.Value.Segments()
	block := Block{Kind: CodeBlock, Runs: p.codeRuns(lines)}
	start := node.Pos()
	var end int
	if len(lines) == 0 {
		end = p.lineEnd(start)
	} else {
		end = lines[len(lines)-1].Stop
	}
	if node.CodeBlockKind == ast.CodeBlockKindIndented {
		start = max(p.codeIndentStart(lines[0]), p.containerContentStart(node.Parent(), lines[0].Start))
	} else {
		width := util.TrimLeftLength(p.src[start:], p.src[start:start+1])
		language, _ := node.Language(p.src)
		block.Language = displayText(language)
		block.Fence = OpenFence
		if end < limit && hasClosingFence(p.src[end:limit], p.src[start], width) {
			block.Fence = ClosedFence
			end = p.lineEnd(end)
		}
	}
	block.Span = p.span(start, end)
	return block
}

func advanceColumn(col int, b byte) int {
	if b == '\t' {
		return col + util.TabWidth(col)
	}
	return col + 1
}

func (p projection) codeIndentStart(segment text.Segment) int {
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

func (p projection) codeRuns(lines []text.Segment) []Run {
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
		if start == seg.Stop && seg.Padding == 0 {
			continue
		}
		runs = append(runs, Run{Kind: Text, Span: p.span(start, seg.Stop), Text: displayText(seg.Str(p.src))})
	}
	return runs
}

func (p projection) table(node *extast.Table) Block {
	header := node.FirstChild()
	headerEnd := p.lineEnd(header.Pos())
	rows := []Block{p.tableRow(header, TableHeader, headerEnd)}
	end := p.lineEnd(headerEnd)
	if body := header.NextSibling(); body != nil {
		for row := range body.Children() {
			end = p.lineEnd(row.Pos())
			rows = append(rows, p.tableRow(row, TableRow, end))
		}
	}
	return Block{Kind: Table, Span: p.span(node.Pos(), end), Children: rows}
}

func (p projection) tableRow(node ast.Node, kind BlockKind, end int) Block {
	cells := make([]Block, 0, node.ChildCount())
	contentEnd := len(bytes.TrimRight(p.src[:end], "\r\n"))
	for child := range node.Children() {
		cell := child.(*extast.TableCell)
		seg := text.NewSegment(contentEnd, contentEnd)
		if lines := cell.Source(); len(lines) != 0 {
			seg = lines[0]
		}
		var align Alignment
		if cell.Alignment != extast.AlignNone {
			align = Alignment(cell.Alignment.String())
		}
		cells = append(cells, Block{Kind: TableCell, Span: p.span(seg.Start, seg.Stop), Align: align, Runs: p.inlines(cell)})
	}
	return Block{Kind: kind, Span: p.span(node.Pos(), end), Children: cells}
}
