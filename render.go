package marksani

import (
	"bytes"
	"errors"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/gosuda/marksani/internal/inline"
	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	gmhtml "github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/util"
)

const (
	maxDepth          = 128
	maxTableCells     = 16 << 10
	maxReferenceBytes = 256 << 10
	tableSpace        = " \t\r\n"
)

var (
	errFragmentLimit = errors.New("marksani: fragment expansion limit")
	refScanParser    = parser.New(
		parser.WithBlockParsers(util.Prioritized[parser.BlockParser](displayMathBlockParser{}, 550)),
	)
	fragmentParser = parser.New(
		parser.WithExtensions(inline.NewParser()),
		parser.WithBlockParsers(util.Prioritized[parser.BlockParser](displayMathBlockParser{}, 550)),
		parser.WithInlineParsers(
			util.Prioritized[parser.InlineParser](paragraphTaskParser{}, 0),
			util.Prioritized[parser.InlineParser](tableCodeParser{parser.NewCodeSpanParser()}, 99),
			util.Prioritized[parser.InlineParser](pendingLinkParser{}, 199),
			util.Prioritized[parser.InlineParser](incompleteHTMLParser{}, 301),
			util.Prioritized[parser.InlineParser](inlineMathParser{}, 350),
			util.Prioritized[parser.InlineParser](healDelimiterParser{}, 498),
		),
		parser.WithParagraphTransformers(
			util.Prioritized[parser.ParagraphTransformer](codePipeTableTransformer{}, 200),
		),
	)
	fragmentRenderer = gmhtml.New(
		gmhtml.WithExtensions(
			extension.NewTableHTMLRenderer(),
			extension.NewTaskListItemHTMLRenderer(),
			extension.NewStrikethroughHTMLRenderer(),
		),
		gmhtml.WithNodeRenderers(customNodeRenderers()),
	)
)

func (r region) parse() ([]byte, ast.Node) {
	src := r.raw
	if r.continuesInvalid {
		src = skipInvalid(src)
	}
	if !utf8.Valid(src) {
		src = bytes.ToValidUTF8(src, []byte("\ufffd"))
	}
	if bytes.IndexByte(src, '\r') >= 0 {
		src = bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
		src = bytes.ReplaceAll(src, []byte("\r"), []byte("\n"))
	}
	if len(src) == 0 || r.literal || len(src) > window {
		return src, nil
	}
	return src, parseFragment(src, r.heal)
}

func skipInvalid(src []byte) []byte {
	for len(src) > 0 {
		r, width := utf8.DecodeRune(src)
		if r != utf8.RuneError || width > 1 {
			break
		}
		src = src[1:]
	}
	return src
}

func (r region) html() string {
	src, doc := r.parse()
	if len(src) == 0 {
		return ""
	}
	if doc != nil {
		var buf strings.Builder
		if prepareImageLabels(src, doc) == nil && fragmentRenderer.Render(&buf, src, doc) == nil {
			return buf.String()
		}
	}
	// HTML consumes a newline immediately after the pre start tag.
	prefix := "<pre>"
	if src[0] == '\n' {
		prefix += "<span></span>"
	}
	value := strings.ReplaceAll(string(src), "\x00", "\ufffd")
	return prefix + html.EscapeString(value) + "</pre>\n"
}

func parseFragment(src []byte, heal bool) ast.Node {
	defer func() {
		if cause := recover(); cause != nil {
			if err, ok := cause.(error); !ok || !errors.Is(err, errFragmentLimit) {
				panic(cause)
			}
		}
	}()
	pc := newFragmentContext(src, heal)
	doc := fragmentParser.Parse(src, parser.WithContext(pc))
	postProcessFragment(src, doc, pc)
	depth := 0
	err := ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering {
			depth++
			retainTerminalBytes(src, node)
		} else {
			depth--
		}
		if depth > maxDepth {
			return ast.WalkStop, errFragmentLimit
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		return nil
	}
	return doc
}

func postProcessFragment(src []byte, doc ast.Node, pc *fragmentContext) {
	unescapeCustomTableCode(src, pc.customTables)
	revertMathInLinks(doc)
	finalizeDisplayMath(src, doc, pc)
	promoteMathFences(src, doc, pc)
	if pc.heal {
		applyFrontierRepairs(src, doc, pc)
	}
}

type fragmentContext struct {
	parser.Context
	src               []byte
	forwardRefs       parser.Context
	forwardRefsReady  bool
	tableCells        int
	referenceBytes    int
	heal              bool
	frontier          int
	activePending     *pendingOpen
	closedLabelParent ast.Node
	closedLabelEnd    int
	pendingTails      map[ast.Node]pendingTail
	customTables      []*extast.Table
	delimRuns         map[ast.Node]int
	pushedDelims      map[ast.Node][]delimRecord
	missingCloser     map[string]bool
	inlineRanges      map[ast.Node]inlineRangeScan
	invalidDollars    map[int]bool
	lookaheadMath     map[int]uint8
}

func newFragmentContext(src []byte, heal bool) *fragmentContext {
	fc := &fragmentContext{Context: parser.NewContext(), src: src, heal: heal}
	if heal && !endsWithBlankLine(src) {
		fc.frontier = len(bytes.TrimRight(src, " \t\n"))
	}
	return fc
}

func (pc *fragmentContext) hasDefinedRef(label string) bool {
	if _, ok := pc.Context.LinkDefinition(label); ok {
		return true
	}
	if !pc.forwardRefsReady {
		pc.forwardRefsReady = true
		if len(pc.src) > 0 {
			sub := newFragmentContext(pc.src, pc.heal)
			_ = refScanParser.Parse(pc.src, parser.WithContext(sub))
			pc.forwardRefs = sub.Context
		}
	}
	if pc.forwardRefs == nil {
		return false
	}
	_, ok := pc.forwardRefs.LinkDefinition(label)
	return ok
}

func (pc *fragmentContext) SetOpenedBlocks(blocks []parser.Block) {
	if len(blocks) > maxDepth {
		panic(errFragmentLimit)
	}
	pc.Context.SetOpenedBlocks(blocks)
}

func (pc *fragmentContext) LinkDefinition(label string) (parser.LinkDefinition, bool) {
	def, ok := pc.Context.LinkDefinition(label)
	if ok {
		pc.referenceBytes += len(def.Destination()) + len(def.Title())
		if pc.referenceBytes > maxReferenceBytes {
			panic(errFragmentLimit)
		}
	}
	return def, ok
}

func delimiterColumns(line []byte) int {
	if width, _ := util.IndentWidth(line, 0); width > 3 || bytes.IndexByte(line, '-') < 0 || len(bytes.Trim(line, "-")) == 0 {
		return 0
	}
	line = bytes.Trim(line, tableSpace)
	line = bytes.TrimSuffix(bytes.TrimPrefix(line, []byte("|")), []byte("|"))
	columns := 0
	for cell := range bytes.SplitSeq(line, []byte("|")) {
		cell = bytes.Trim(cell, tableSpace)
		cell = bytes.TrimSuffix(bytes.TrimPrefix(cell, []byte(":")), []byte(":"))
		if len(cell) == 0 || len(bytes.Trim(cell, "-")) != 0 {
			return 0
		}
		columns++
	}
	return columns
}

func (pc *fragmentContext) addTableCells(cells int) {
	pc.tableCells += cells
	if pc.tableCells > maxTableCells {
		panic(errFragmentLimit)
	}
}
