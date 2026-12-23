// Package boundary judges where a commit scanner may seal a Markdown prefix.
//
// A cut is safe when no continuation can change the rendering of the bytes
// before it. The reference here never consults the scanner it judges: it reads
// the seen prefix as a complete document, extends it with the actual rest and
// with a fixed family of adversarial suffixes, and requires that no top-level
// block or link definition crosses the cut and that every block and definition
// before the cut renders the same. A wrong cut fails; too few cuts only raise
// the reported cost.
//
// A candidate implements Scanner. A test plugs the production scanner in with
// Register and runs TestTier1 and TestTier2; every other test here judges toy
// scanners, so the oracle itself is under test too. Failures are Witnesses
// that shrink and replay.
package boundary

import (
	"bytes"
	"cmp"
	"fmt"
	"html"
	"io"
	"slices"
	"strings"

	"github.com/gosuda/marksani/internal/inline"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer"
	gmhtml "github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

var dialect = parser.New(
	parser.WithExtensions(inline.NewParser(), inline.NewMathParser(), extension.NewTableParser(), extension.NewTaskListItemParser()),
	parser.WithInlineParsers(util.Prioritized[parser.InlineParser](referenceOpeners{}, 50)),
)

var printer = gmhtml.New(gmhtml.WithUnsafe(), gmhtml.WithExtensions(
	extension.NewTableHTMLRenderer(),
	extension.NewTaskListItemHTMLRenderer(),
	extension.NewStrikethroughHTMLRenderer(),
), gmhtml.WithNodeRenderer(inline.KindFormula, gmhtml.NodeRendererFunc(printFormula)))

func printFormula(w io.Writer, source []byte, n ast.Node, entering bool, _ renderer.Context) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	span := n.(*inline.Formula).Span
	_, err := io.WriteString(w, "<formula>"+html.EscapeString(string(source[span.Start:span.Stop]))+"</formula>")
	return ast.WalkSkipChildren, err
}

// A Block is one top-level block of a Model.
type Block struct {
	Start, End int
	HTML       string
}

// A Definition is one link reference definition of a Model. End is the byte
// after its title, or after its destination when it has no title.
type Definition struct {
	Start, End                int
	Label, Destination, Title string
}

// A Model is the whole-text interpretation of one byte string: its top-level
// blocks and every link definition in it, in source order.
type Model struct {
	Blocks      []Block
	Definitions []Definition
	pending     []string
}

type reading struct {
	parser.Context
	defs      []Definition
	window    int
	openers   []int
	reference int
	lookups   []lookup
}

type lookup struct {
	start int
	label string
	bound bool
}

func read(src []byte, known []Definition, window int) (ast.Node, *reading) {
	r := &reading{Context: parser.NewContext(), defs: known, window: window, reference: -1}
	return dialect.Parse(bareCarriageReturnsAsLineFeeds(src), parser.WithContext(r)), r
}

func bareCarriageReturnsAsLineFeeds(src []byte) []byte {
	if bytes.IndexByte(src, '\r') < 0 {
		return src
	}
	out := bytes.Clone(src)
	for i, c := range out {
		if c == '\r' && (i+1 == len(out) || out[i+1] != '\n') {
			out[i] = '\n'
		}
	}
	return out
}

func (r *reading) LinkDefinition(label string) (parser.LinkDefinition, bool) {
	def, ok := r.resolve(label)
	r.lookups = append(r.lookups, lookup{r.reference, label, ok})
	return def, ok
}

func (r *reading) resolve(label string) (parser.LinkDefinition, bool) {
	if r.window <= 0 {
		return r.Context.LinkDefinition(label)
	}
	for _, d := range r.defs {
		if d.Label == label && d.End <= r.reference+r.window {
			return parser.NewLinkDefinition([]byte(d.Label), []byte(d.Destination), []byte(d.Title)), true
		}
	}
	return nil, false
}

type referenceOpeners struct{}

func (referenceOpeners) Trigger() []byte { return []byte{'!', '[', ']'} }

func (referenceOpeners) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	r, ok := pc.(*reading)
	if !ok {
		return nil
	}
	line, segment := block.PeekLine()
	switch {
	case len(line) == 0:
	case line[0] == '[':
		r.openers = append(r.openers, segment.Start)
	case line[0] == '!' && len(line) > 1 && line[1] == '[':
		r.openers = append(r.openers, segment.Start+1)
	case line[0] == ']' && len(r.openers) > 0:
		r.reference = r.openers[len(r.openers)-1]
		r.openers = r.openers[:len(r.openers)-1]
	}
	return nil
}

func (referenceOpeners) CloseBlock(_ ast.Node, _ text.Reader, pc parser.Context) {
	if r, ok := pc.(*reading); ok {
		r.openers = r.openers[:0]
	}
}

func lineStart(src []byte, pos int) int {
	return bytes.LastIndexAny(src[:pos], "\r\n") + 1
}

func lineEnd(src []byte, pos int) int {
	i := bytes.IndexAny(src[pos:], "\r\n")
	if i < 0 {
		return len(src)
	}
	end := pos + i + 1
	if src[pos+i] == '\r' && end < len(src) && src[end] == '\n' {
		end++
	}
	return end
}

func lineOfLastByte(src []byte, index int) int {
	if index < 0 {
		return 0
	}
	return lineEnd(src, index)
}

func blankLine(line []byte) bool {
	return len(bytes.Trim(line, " \t\r\n")) == 0
}

func segments(n ast.Node) []text.Segment {
	switch b := n.(type) {
	case *ast.CodeBlock:
		return b.Value.Segments()
	case *ast.HTMLBlock:
		return b.Value.Segments()
	}
	if b, ok := n.(ast.BlockNode); ok {
		return b.Source()
	}
	return nil
}

func lastTouchedLineEnd(src []byte, n ast.Node) int {
	stop := 0
	if _, ok := n.(ast.BlockNode); ok && n.Pos() >= 0 {
		stop = lineEnd(src, n.Pos())
		for _, seg := range segments(n) {
			stop = max(stop, lineOfLastByte(src, seg.Stop-1))
		}
	}
	for c := range n.Children() {
		stop = max(stop, lastTouchedLineEnd(src, c))
	}
	return stop
}

func extendThroughNonBlankLines(src []byte, stop, bound int) int {
	for line := stop; line < bound; {
		end := lineEnd(src, line)
		if !blankLine(src[line:end]) {
			stop = end
		}
		line = end
	}
	return stop
}

func nextLineStart(src []byte, rest []ast.Node) int {
	if len(rest) == 0 {
		return 0
	}
	return lineStart(src, rest[0].Pos())
}

func definitions(raw []byte, doc ast.Node) []Definition {
	var defs []Definition
	src := bareCarriageReturnsAsLineFeeds(raw)
	for _, n := range allNodes(doc) {
		if d, ok := n.(*ast.LinkReferenceDefinition); ok {
			defs = append(defs, Definition{
				Start:       n.Pos(),
				Label:       util.ToLinkReference(d.Label.Bytes(src)),
				Destination: string(d.Destination.Bytes(src)),
				Title:       string(d.Title.Bytes(src)),
			})
		}
	}
	return defs
}

func allNodes(n ast.Node) []ast.Node {
	nodes := []ast.Node{n}
	for c := range n.Children() {
		nodes = append(nodes, allNodes(c)...)
	}
	return nodes
}

func project(src []byte, doc ast.Node, defs []Definition) Model {
	m := Model{Definitions: defs}
	view := bareCarriageReturnsAsLineFeeds(src)
	children := slices.Collect(doc.Children())
	for i, n := range children {
		if _, ok := n.(*ast.LinkReferenceDefinition); ok {
			continue
		}
		var html strings.Builder
		if err := printer.Render(&html, view, n); err != nil {
			panic(fmt.Errorf("boundary: goldmark failed to render a block it parsed: %w", err))
		}
		start := n.Pos()
		if code, ok := n.(*ast.CodeBlock); ok && code.CodeBlockKind == ast.CodeBlockKindIndented {
			start = lineStart(src, start)
		}
		stop := extendThroughNonBlankLines(src, lastTouchedLineEnd(src, n), cmp.Or(nextLineStart(src, children[i+1:]), len(src)))
		m.Blocks = append(m.Blocks, Block{start, stop, html.String()})
	}
	return m
}

func establishes(src []byte, d Definition) bool {
	doc, _ := read(src, nil, 0)
	return slices.Contains(definitions(src, doc), d)
}

func definitionEnd(src []byte, d Definition) int {
	for line := lineStart(src, d.Start); line < len(src); line = lineEnd(src, line) {
		end := lineEnd(src, line)
		last := line + len(bytes.TrimRight(src[line:end], " \t\r\n"))
		for _, candidate := range []int{last, end} {
			if candidate > d.Start && establishes(src[:candidate], d) {
				return candidate
			}
		}
	}
	panic(fmt.Errorf("boundary: no prefix of the source establishes the definition at byte %d", d.Start))
}

func interpret(src []byte, window int) Model {
	doc, final := read(src, nil, 0)
	defs := definitions(src, doc)
	for i := range defs {
		defs[i].End = definitionEnd(src, defs[i])
	}
	if window > 0 && len(defs) > 0 {
		doc, final = read(src, defs, window)
	}
	m := project(src, doc, defs)
	m.pending = pendingLabels(final.lookups)
	return m
}

func pendingLabels(lookups []lookup) []string {
	var pending []string
	for _, l := range lookups {
		if !l.bound && !slices.Contains(pending, l.label) && len(pending) < maxLabels {
			pending = append(pending, l.label)
		}
	}
	return pending
}
