package grammar

import (
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/inline"
)

const ParseCost = 48

var inlineDialect = parser.New(
	parser.WithDefaultParsers(false),
	parser.WithBlockParsers(util.Prioritized(parser.NewParagraphParser(), 1000)),
	parser.WithInlineParsers(
		util.Prioritized(parser.NewCodeSpanParser(), 100),
		util.Prioritized(parser.NewLinkParser(), 200),
		util.Prioritized(parser.NewAutoLinkParser(), 300),
		util.Prioritized(parser.NewRawHTMLParser(), 400),
		util.Prioritized(parser.NewEmphasisParser(), 500),
	),
	parser.WithExtensions(inline.NewParser(), inline.NewMathParser()),
)

func Parse(source []byte) ast.Node {
	return dialect.Parse(normalizeLines(source))
}

func ParseInline(content []byte, definitions []parser.LinkDefinition) ast.Node {
	context := parser.NewContext()
	for _, d := range definitions {
		context.AddLinkDefinition(d)
	}
	return inlineDialect.Parse(normalizeLines(content), parser.WithContext(context))
}

func Content(node ast.Node) []block.Span {
	lines, ok := node.(ast.BlockNode)
	if !ok || node.FirstChild() == nil {
		return nil
	}
	segments := lines.Source()
	spans := make([]block.Span, 0, len(segments))
	for _, s := range segments {
		spans = append(spans, block.Span{Start: s.Start, End: s.Stop})
	}
	return skipCheckbox(node, segments, spans)
}

func skipCheckbox(node ast.Node, segments []text.Segment, spans []block.Span) []block.Span {
	item := node.Parent()
	if len(segments) == 0 || item == nil || item.FirstChild() != node || !extension.IsTask(item) {
		return spans
	}
	spans[0].Start += len("[x]")
	return spans
}
