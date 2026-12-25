package marksani

import (
	"bytes"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

const tableCodeSource = "marksani-source"

type tableCodeParser struct {
	parser.InlineParser
}

func (p tableCodeParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	savedLine, savedSeg := block.Position()
	node := p.InlineParser.Parse(parent, block, pc)
	if code, ok := node.(*ast.CodeSpan); ok {
		if parent.Kind() == extast.KindTableCell {
			code.SetAttribute(tableCodeSource, text.NewMultiLineValueFromIndex(code.Value.Index(), text.IdentityDecoder))
		}
		return node
	}
	endLine, endSeg := block.Position()
	block.SetPosition(savedLine, savedSeg)
	if healed := healFrontierCodeSpan(parent, block, pc); healed != nil {
		return healed
	}
	block.SetPosition(endLine, endSeg)
	return node
}

type inlineBuilder struct {
	projection
	runs []Run
}

func (p projection) inlines(parent ast.Node) []Run {
	b := inlineBuilder{projection: p}
	b.children(parent, Run{})
	return b.runs
}

func (b *inlineBuilder) children(parent ast.Node, run Run) {
	switch n := parent.(type) {
	case *ast.Strong:
		run.Style |= Strong
	case *ast.Emphasis:
		run.Style |= Emphasis
	case *extast.Strikethrough:
		run.Style |= Strike
	case *ast.Link:
		run = b.link(run, n.Destination.Value(b.src), n.Pos())
		run.Title = displayText(n.Title.Value(b.src))
	case *pendingLinkNode:
		run.PendingLink = true
		run.Link = ""
		run.LinkStart = b.span(n.startPos, n.startPos).Start
	}
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		b.node(child, run)
	}
}

func (b *inlineBuilder) node(node ast.Node, run Run) {
	switch n := node.(type) {
	case *ast.Text:
		b.textRuns(n, run)
	case *ast.CodeSpan:
		value, source := b.inlineCode(n)
		b.add(run, InlineCode, value, source)
	case *inlineMathNode:
		value := util.BytesToReadOnlyString(b.src[n.bodyStart:n.bodyStop])
		b.add(run, InlineMath, value, text.NewIndex(n.bodyStart, n.bodyStop))
	case *ast.AutoLink:
		run = b.link(run, n.Destination.Value(b.src), n.Pos())
		b.add(run, Text, n.Label.Value(b.src), n.Label.Index())
	case *ast.Image:
		b.imageRun(n, run)
	case *pendingImageNode:
		b.pendingImageRun(n, run)
	case *hiddenInlineNode:
		return
	default:
		b.children(node, run)
	}
}

func (b *inlineBuilder) imageRun(n *ast.Image, run Run) {
	run.ImageURL = inlineTarget(n.Destination.Value(b.src))
	if !n.Title.IsEmpty() {
		run.Title = displayText(n.Title.Value(b.src))
	}
	var alt strings.Builder
	start := n.Pos() + len("![")
	end := b.writeAlt(&alt, n, start)
	end += bytes.IndexByte(b.src[end:], ']')
	b.add(run, Image, alt.String(), text.NewIndex(start, end))
}

func (b *inlineBuilder) pendingImageRun(n *pendingImageNode, run Run) {
	var alt strings.Builder
	start := n.startPos + len("![")
	b.writeAlt(&alt, n, start)
	b.add(run, PendingImage, alt.String(), text.NewIndex(start, n.closePos))
}

func (b *inlineBuilder) add(run Run, kind RunKind, value string, source text.Index) {
	run.Kind = kind
	run.Text = displayText(value)
	run.Span = b.span(source.Start, source.Stop)
	b.runs = append(b.runs, run)
}

func (b *inlineBuilder) textRuns(n *ast.Text, run Run) {
	index := n.Value.Index()
	start := index.Start
	for i := start; i < index.Stop; i++ {
		if b.src[i] != '&' && b.src[i] != '\\' {
			continue
		}
		decoded, width := inlineUnit(b.src[i:index.Stop])
		if width == 0 {
			continue
		}
		b.literal(run, start, i)
		start = i + width
		b.add(run, Text, decoded, text.NewIndex(i, start))
		i = start - 1
	}
	b.literal(run, start, index.Stop)
	if n.SoftLineBreak() || n.HardLineBreak() {
		kind := SoftBreak
		if n.HardLineBreak() {
			kind = HardBreak
		}
		end := index.Stop + bytes.IndexByte(b.src[index.Stop:], '\n') + 1
		b.add(run, kind, "\n", text.NewIndex(index.Stop, end))
	}
}

func (b *inlineBuilder) literal(run Run, start, end int) {
	if start < end {
		b.add(run, Text, util.BytesToReadOnlyString(b.src[start:end]), text.NewIndex(start, end))
	}
}

func inlineUnit(src []byte) (string, int) {
	width := 2
	if src[0] == '&' {
		end := 1
		for end < len(src) && (util.IsAlphaNumeric(src[end]) || src[end] == '#') {
			end++
		}
		if end == len(src) || src[end] != ';' {
			return "", 0
		}
		width = end + 1
	}
	if width > len(src) {
		return "", 0
	}
	raw := src[:width]
	decoded := text.NewDecoder().Decode(raw)
	if bytes.Equal(raw, decoded) {
		return "", 0
	}
	return util.BytesToReadOnlyString(decoded), width
}

func (p projection) inlineCode(n *ast.CodeSpan) (string, text.Index) {
	v := n.Value
	if v.IsOwned() {
		original, _ := n.Attribute(tableCodeSource)
		return v.Value(p.src), original.Index()
	}
	indices := v.Indices()
	source := text.NewIndex(indices[0].Start, indices[len(indices)-1].Stop)
	return v.Value(p.src), source
}

func (p projection) writeAlt(alt *strings.Builder, parent ast.Node, end int) int {
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		end = p.altNode(alt, child, end)
	}
	return end
}

func (p projection) altNode(alt *strings.Builder, child ast.Node, end int) int {
	switch n := child.(type) {
	case *ast.Text:
		alt.WriteString(n.Value.Value(p.src))
		if n.SoftLineBreak() || n.HardLineBreak() {
			alt.WriteByte('\n')
		}
		return n.Value.Index().Stop
	case *ast.AutoLink:
		alt.WriteString(n.Label.Value(p.src))
		return n.Text.Index().Stop
	case *ast.CodeSpan:
		value, source := p.inlineCode(n)
		alt.WriteString(value)
		return source.Stop
	case *ast.RawHTML:
		return inlineValueEnd(n.Value, end)
	}
	end = p.writeAlt(alt, child, end)
	switch n := child.(type) {
	case *ast.Link:
		return p.afterAltLabel(end, n.Destination, n.Title, n.Reference)
	case *ast.Image:
		return p.afterAltLabel(end, n.Destination, n.Title, n.Reference)
	}
	return end
}

func (p projection) afterAltLabel(end int, dest text.SingleLineValue, title text.MultiLineValue, ref *ast.ReferenceLink) int {
	if ref == nil {
		if !title.IsEmpty() {
			return inlineValueEnd(title, end)
		}
		if !dest.IsOwned() {
			return dest.Index().Stop
		}
	}
	end += bytes.IndexByte(p.src[end:], ']') + 1
	if ref != nil && ref.ReferenceLinkKind != ast.ReferenceLinkKindShortcut {
		end = inlineValueEnd(ref.Value, end)
		end += bytes.IndexByte(p.src[end:], ']') + 1
	}
	return end
}

func inlineValueEnd(value text.MultiLineValue, end int) int {
	for _, index := range value.Indices() {
		end = index.Stop
	}
	return end
}

func inlineTarget(target string) string {
	if strings.IndexFunc(target, unicode.IsSpace) >= 0 || strings.ContainsRune(target, utf8.RuneError) || displayText(target) != target {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return target
}

func (b *inlineBuilder) link(run Run, destination string, start int) Run {
	run.Link = inlineTarget(destination)
	if run.Link != "" {
		run.LinkStart = b.span(start, start).Start
	}
	return run
}
