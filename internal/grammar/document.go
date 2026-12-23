package grammar

import (
	"bytes"
	"errors"
	"strings"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/inline"
	"github.com/gosuda/marksani/internal/work"
)

type Resolver func(label string, at int, known parser.Context) (parser.LinkDefinition, bool)

var dialect = parser.New(
	parser.WithExtensions(inline.NewParser(), inline.NewMathParser(), extension.NewTableParser(), extension.NewTaskListItemParser()),
	parser.WithInlineParsers(util.Prioritized[parser.InlineParser](openers{}, 50)),
	parser.WithParagraphTransformers(util.Prioritized[parser.ParagraphTransformer](tableGuard{}, 150)),
)

var errLimit = errors.New("grammar: nesting or table limit")

type reading struct {
	parser.Context
	resolve Resolver
	offsets Offsets
	m       work.Meter
	known   parser.Context
	open    []int
	at      int
}

func (r *reading) LinkDefinition(label string) (parser.LinkDefinition, bool) {
	return r.resolve(label, r.offsets.Original(r.at), r.known)
}

func (r *reading) SetOpenedBlocks(blocks []parser.Block) {
	if len(blocks) > work.MaxDepth {
		r.m.Depth(work.MaxDepth + 1)
		panic(errLimit)
	}
	r.Context.SetOpenedBlocks(blocks)
}

type openers struct{}

func (openers) Trigger() []byte { return []byte{'!', '[', ']'} }

func (openers) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	r, ok := pc.(*reading)
	if !ok {
		return nil
	}
	line, segment := block.PeekLine()
	switch {
	case len(line) == 0:
	case line[0] == '[', line[0] == '!' && len(line) > 1 && line[1] == '[':
		r.open = append(r.open, segment.Start)
	case line[0] == ']' && len(r.open) > 0:
		r.at = r.open[len(r.open)-1]
		r.open = r.open[:len(r.open)-1]
	}
	return nil
}

func (openers) CloseBlock(_ ast.Node, _ text.Reader, pc parser.Context) {
	if r, ok := pc.(*reading); ok {
		r.open = r.open[:0]
	}
}

func Document(m work.Meter, source []byte, resolve Resolver) (doc ast.Node, normalized []byte, offsets Offsets) {
	if len(bytes.TrimLeft(source, " \t\r\n")) == 0 {
		return nil, source, nil
	}
	if !m.Charge(ParseCost * len(source)) {
		return nil, source, nil
	}
	normalized, offsets = Normalize(source)
	defer func() {
		if cause := recover(); cause != nil {
			if err, ok := cause.(error); !ok || !errors.Is(err, errLimit) {
				panic(cause)
			}
			doc = nil
		}
	}()
	context := parser.NewContext()
	known := ended{context, normalized}
	return dialect.Parse(normalized, parser.WithContext(&reading{Context: context, known: known, resolve: resolve, m: m, offsets: offsets})), normalized, offsets
}

type ended struct {
	parser.Context
	source []byte
}

func (e ended) LinkDefinition(label string) (parser.LinkDefinition, bool) {
	d, ok := e.Context.LinkDefinition(label)
	if !ok || !lineEnded(e.source, d.Destination()) {
		return nil, false
	}
	return d, true
}

func lineEnded(source, part []byte) bool {
	if len(part) == 0 {
		return true
	}
	at := cap(source) - cap(part)
	return at >= 0 && at+len(part) <= len(source) && &source[at] == &part[0] && bytes.IndexByte(source[at+len(part):], '\n') >= 0
}

type DisplayMath struct{}

func (DisplayMath) Opens(line string) (string, bool) {
	switch strings.TrimRight(line, " \t\r") {
	case "$$":
		return "$$", true
	case `\[`:
		return `\]`, true
	}
	return "", false
}

func (DisplayMath) Closes(line, closer string) bool {
	for i := 0; i+len(closer) <= len(line); i++ {
		if strings.HasPrefix(line[i:], closer) {
			return true
		}
		if line[i] == '\\' {
			i++
		}
	}
	return false
}

type tableGuard struct{}

func (tableGuard) Transform(p *ast.Paragraph, reader text.Reader, pc parser.Context) {
	r, ok := pc.(*reading)
	if !ok {
		return
	}
	lines := p.Source()
	for i := 1; i < len(lines); i++ {
		columns := delimiterColumns(lines[i].Bytes(reader.Source()))
		if columns == 0 {
			continue
		}
		if !headerTooWide(lines[i-1].Bytes(reader.Source()), columns) && !r.m.Cells(len(lines)-i, columns) {
			panic(errLimit)
		}
		return
	}
}

func delimiterColumns(line []byte) int {
	if width, _ := util.IndentWidth(line, 0); width > 3 || bytes.IndexByte(line, '-') < 0 || len(bytes.Trim(line, "-")) == 0 {
		return 0
	}
	const space = " \t\r\n"
	line = bytes.TrimSuffix(bytes.TrimPrefix(bytes.Trim(line, space), []byte("|")), []byte("|"))
	columns := 0
	for cell := range bytes.SplitSeq(line, []byte("|")) {
		cell = bytes.TrimSuffix(bytes.TrimPrefix(bytes.Trim(cell, space), []byte(":")), []byte(":"))
		if len(cell) == 0 || len(bytes.Trim(cell, "-")) != 0 {
			return 0
		}
		columns++
	}
	return columns
}

func headerTooWide(line []byte, columns int) bool {
	line = bytes.TrimSuffix(bytes.TrimPrefix(bytes.Trim(line, " \t\r\n"), []byte("|")), []byte("|"))
	cells, start := 0, 0
	for i, b := range line {
		if b == '|' && (i == 0 || line[i-1] != '\\') {
			cells++
			start = i + 1
		}
	}
	if start < len(line) {
		cells++
	}
	return cells > columns
}
