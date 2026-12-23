package grammar

import (
	"bytes"
	"cmp"
	"slices"
	"sort"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/work"
)

type Definition struct {
	Label, Destination, Title string
	End                       int
	Settled                   bool
}

type Reference struct {
	Label string
	Start int
}

type Facts struct {
	Definitions []Definition
	References  []Reference
	Crossed     bool
	Fence       int
	OpaqueEnd   int
	Doc         ast.Node
	Source      []byte
	Offsets     Offsets
}

func HTMLClass(line []byte) int {
	reader := text.NewReader(line, text.NewDecoder())
	n, _ := parser.NewHTMLBlockParser().Open(nil, reader, parser.NewContext())
	if html, ok := n.(*ast.HTMLBlock); ok {
		return int(html.HTMLBlockKind)
	}
	return 0
}

func DefinitionEnd(n *ast.LinkReferenceDefinition, source []byte) int {
	end := n.Destination.Index().Stop
	if end < len(source) && source[end] == '>' {
		end++
	}
	for _, index := range n.Title.Indices() {
		end = index.Stop + 1
	}
	return end
}

func definition(n *ast.LinkReferenceDefinition, source []byte) Definition {
	return Definition{Label: util.ToLinkReference(n.Label.Bytes(source)), Destination: string(n.Destination.Bytes(source)), Title: string(n.Title.Bytes(source)), End: DefinitionEnd(n, source)}
}

func (f *Facts) visit(n ast.Node, source []byte, cut int) {
	switch v := n.(type) {
	case *ast.LinkReferenceDefinition:
		f.Definitions = append(f.Definitions, definition(v, source))
	case *ast.HTMLBlock:
		f.opaque(v.Value.Segments(), cut)
	case *ast.CodeBlock:
		f.opaque(v.Value.Segments(), cut)
		if v.CodeBlockKind == ast.CodeBlockKindFenced && v.Parent().Parent() == nil {
			f.Fence = v.Pos()
		}
	case ast.BlockNode:
		f.checkLines(v.Source(), cut)
	}
}

func (f *Facts) checkLines(lines []text.Segment, cut int) {
	if len(lines) != 0 && lines[len(lines)-1].Stop > cut {
		f.Crossed = true
	}
}

func (f *Facts) opaque(lines []text.Segment, cut int) {
	f.checkLines(lines, cut)
	if len(lines) != 0 {
		f.OpaqueEnd = max(f.OpaqueEnd, lines[len(lines)-1].Stop)
	}
}

func (f *Facts) walk(n ast.Node, source []byte, cut int, meter work.Meter) {
	depth := 1
	for n != nil && meter.Depth(depth) && meter.Nodes(1) {
		if n.Pos() >= cut {
			f.Crossed = true
		}
		f.visit(n, source, cut)
		if child := n.FirstChild(); child != nil {
			n = child
			depth++
			continue
		}
		for depth > 1 && n.NextSibling() == nil {
			n = n.Parent()
			depth--
		}
		if depth == 1 {
			return
		}
		n = n.NextSibling()
	}
}

func normalizeLines(source []byte) []byte {
	if bytes.IndexByte(source, '\r') < 0 {
		return source
	}
	source = bytes.Clone(source)
	for i, b := range source {
		if b == '\r' && (i+1 == len(source) || source[i+1] != '\n') {
			source[i] = '\n'
		}
	}
	return source
}

type Offsets []int

func (o Offsets) Original(i int) int {
	if o == nil {
		return i
	}
	return o[i]
}

func (o Offsets) Normalized(i int) int {
	if o == nil {
		return i
	}
	return sort.SearchInts(o, i)
}

func Normalize(source []byte) ([]byte, Offsets) {
	source = normalizeLines(source)
	if !bytes.Contains(source, []byte("\r\n")) {
		return source, nil
	}
	out := make([]byte, 0, len(source))
	offsets := make(Offsets, 0, len(source)+1)
	for i := 0; i < len(source); i++ {
		offsets = append(offsets, i)
		if source[i] == '\r' {
			i++
		}
		out = append(out, source[i])
	}
	return out, append(offsets, len(source))
}

func Inspect(m work.Meter, source []byte, cut int) Facts {
	facts := Facts{Fence: -1}
	var looked []Reference
	doc, normalized, offsets := Document(m, source, func(label string, at int, _ parser.Context) (parser.LinkDefinition, bool) {
		looked = append(looked, Reference{label, at})
		return nil, false
	})
	if doc == nil {
		return facts
	}
	facts.Doc, facts.Source, facts.Offsets = doc, normalized, offsets
	limit := offsets.Normalized(cut)
	for root := range doc.Children() {
		if root.Pos() >= limit {
			break
		}
		facts.walk(root, normalized, limit, m)
	}
	facts.restore(offsets)
	for i := range facts.Definitions {
		def := &facts.Definitions[i]
		def.Settled = settled(facts.Source, offsets.Normalized(def.End))
	}
	facts.References = bindable(looked, cut)
	return facts
}

func (f *Facts) restore(offsets Offsets) {
	for i := range f.Definitions {
		f.Definitions[i].End = offsets.Original(f.Definitions[i].End)
	}
	if f.Fence >= 0 {
		f.Fence = offsets.Original(f.Fence)
	}
	f.OpaqueEnd = offsets.Original(f.OpaqueEnd)
}

func bindable(looked []Reference, cut int) []Reference {
	refs := slices.DeleteFunc(looked, func(r Reference) bool { return r.Start >= cut || nested(r.Label) })
	slices.SortStableFunc(refs, func(x, y Reference) int { return cmp.Compare(x.Start, y.Start) })
	return refs
}

func nested(label string) bool {
	for i := 0; i < len(label); i++ {
		switch label[i] {
		case '\\':
			i++
		case '[':
			return true
		}
	}
	return false
}

func settled(source []byte, i int) bool {
	for k := 0; k < 2; k++ {
		for i < len(source) && (source[i] == ' ' || source[i] == '\t') {
			i++
		}
		if i >= len(source) || source[i] != '\n' {
			return false
		}
		i++
	}
	return true
}
