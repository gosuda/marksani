package marksani

import (
	"bytes"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

type piece struct {
	cut    commit.Cut
	parsed commit.Parsed
}

func (s *stream) collect(cut commit.Cut) {
	if cut.Diagnostic == commit.Disagreement {
		s.disputed = true
		return
	}
	s.held = append(s.held, piece{cut, s.scanner.Parsed()})
	if !cut.Deferred {
		s.seal()
	}
}

func (s *stream) seal() {
	for _, p := range s.held {
		if s.broken == nil && p.cut.End > s.sealed {
			var blocks []Block
			blocks, s.broken = s.final(p)
			if s.disputed && len(blocks) > 0 {
				blocks[0].Diagnostics = append(blocks[0].Diagnostics, Diagnostic{blocks[0].Span, ReasonBoundaryDisagreement})
				s.disputed = false
			}
			s.out = append(s.out, blocks...)
			s.sealed = p.cut.End
		}
		s.carry = p.cut.Carry
	}
	clear(s.held)
	s.held = s.held[:0]
}

func (s *stream) drain() ([]Block, error) {
	out := s.out
	s.out = nil
	if s.broken != nil {
		return nil, s.broken
	}
	return s.identify(out), nil
}

type region struct {
	raw    []byte
	base   int
	opaque int
	carry  commit.Mode
	m      work.Meter
	live   bool
}

type parsing func(body []byte) (ast.Node, []byte, grammar.Offsets)

func (s *stream) final(p piece) ([]Block, error) {
	raw, err := s.read(s.sealed, p.cut.End)
	if err != nil {
		return nil, err
	}
	r := region{raw: raw, base: s.sealed, opaque: min(p.parsed.Opaque, len(raw)), carry: s.carry, m: p.parsed.Meter}
	blocks := s.project(r, p.parsed.Excess, reuse(r.m, p))
	if p.cut.Diagnostic == string(work.RegionLimit) && len(blocks) > 0 {
		last := &blocks[len(blocks)-1]
		if !slices.ContainsFunc(last.Diagnostics, func(d Diagnostic) bool { return d.Reason == ReasonRegionLimit }) {
			last.Diagnostics = append(last.Diagnostics, Diagnostic{last.Span, ReasonRegionLimit})
		}
	}
	return blocks, nil
}

func reuse(m work.Meter, p piece) parsing {
	return func(body []byte) (ast.Node, []byte, grammar.Offsets) {
		parsed := p.parsed
		if len(p.cut.Bindings) == 0 && parsed.Doc != nil {
			normalized, offsets := grammar.Normalize(body)
			if bytes.HasPrefix(parsed.Source, normalized) {
				return parsed.Doc, normalized, offsets
			}
		}
		if len(p.cut.Bindings) != 0 {
			m.Credit(grammar.ParseCost * len(body))
		}
		return grammar.Document(m, body, bound(m, p.cut.Bindings, p.cut.End-len(body)))
	}
}

func bound(m work.Meter, bindings []commit.Binding, base int) grammar.Resolver {
	byStart := make(map[int]grammar.Definition, len(bindings))
	for _, b := range bindings {
		byStart[b.Start-base] = b.Definition
	}
	return func(label string, at int, _ parser.Context) (parser.LinkDefinition, bool) {
		d, ok := byStart[at]
		if !ok || d.Label != label {
			return nil, false
		}
		return definition(m, d)
	}
}

func definition(m work.Meter, d grammar.Definition) (parser.LinkDefinition, bool) {
	if !m.Charge(len(d.Destination) + len(d.Title)) {
		return nil, false
	}
	return parser.NewLinkDefinition([]byte(d.Label), []byte(d.Destination), []byte(d.Title)), true
}

func (s *stream) project(r region, excess int, parse parsing) []Block {
	var blocks []Block
	if r.opaque > 0 {
		blocks = append(blocks, continuation(r.m, r.raw[:r.opaque], r.base, r.carry, r.live))
	}
	if body := r.raw[r.opaque:]; len(body) > 0 {
		doc, src, offsets := parse(body)
		if doc != nil {
			p := projection{src: src, offsets: offsets, base: r.base + r.opaque, m: r.m, options: s.options, live: r.live, excess: excess}
			blocks = p.roots(blocks, doc)
		}
	}
	whole := Span{Start: r.base, End: r.base + len(r.raw)}
	if reason := r.m.Reason(); reason != work.Running {
		return []Block{literalBlock(whole, r.raw, limitReasons[reason])}
	}
	return cover(blocks, whole)
}

var limitReasons = map[work.Reason]Reason{
	work.StepLimit:       ReasonStepLimit,
	work.DepthLimit:      ReasonDepthLimit,
	work.NodeLimit:       ReasonNodeLimit,
	work.ColumnLimit:     ReasonColumnLimit,
	work.CellLimit:       ReasonCellLimit,
	work.DiagnosticLimit: ReasonDiagnosticLimit,
	work.RegionLimit:     ReasonRegionLimit,
	work.PreviewLimit:    ReasonPreviewLimit,
}

var lineEndings = strings.NewReplacer("\r\n", "\n", "\r", "\n")

func sourceText(src []byte) string {
	return displayText(lineEndings.Replace(string(src)))
}

func literalBlock(span Span, src []byte, reason Reason) Block {
	b := Block{Kind: Literal, Span: span, Runs: []Run{{Kind: Text, Span: span, Text: sourceText(src), Reason: reason}}}
	if reason != "" {
		b.Diagnostics = []Diagnostic{{span, reason}}
	}
	return b
}

func cover(blocks []Block, whole Span) []Block {
	out := make([]Block, 0, 2*len(blocks)+1)
	at := whole.Start
	for _, b := range blocks {
		if b.Span.Start > at {
			out = append(out, Block{Kind: Trivia, Span: Span{at, b.Span.Start}})
		}
		out = append(out, b)
		at = b.Span.End
	}
	if at < whole.End {
		out = append(out, Block{Kind: Trivia, Span: Span{at, whole.End}})
	}
	return out
}

func continuation(m work.Meter, raw []byte, base int, carry commit.Mode, live bool) Block {
	whole := Span{Start: base, End: base + len(raw)}
	if carry.Fence.Mark == 0 {
		return literalBlock(whole, raw, ReasonRegionLimit)
	}
	language, _, _ := strings.Cut(carry.Fence.Info, " ")
	b := Block{Kind: CodeBlock, Span: whole, Language: displayText(language), Fence: OpenFence, Diagnostics: []Diagnostic{{whole, ReasonRegionLimit}}}
	body, closed := fenceBody(raw, carry.Fence, live)
	if closed {
		b.Fence = ClosedFence
	}
	if carry.Fence.Container != 0 || carry.Fence.Indent != 0 {
		b.Runs = containerRuns(body, base, carry.Fence)
	} else if len(body) > 0 {
		b.Runs = []Run{{Kind: Text, Span: Span{base, base + len(body)}, Text: sourceText(body), Reason: ReasonRegionLimit}}
	}
	return b
}

func lineBounds(raw []byte, start int) (int, int, bool) {
	for i := start; i < len(raw); i++ {
		if raw[i] == '\r' {
			if i+1 < len(raw) && raw[i+1] == '\n' {
				return i, i + 2, true
			}
			return i, i + 1, true
		}
		if raw[i] == '\n' {
			return i, i + 1, true
		}
	}
	return len(raw), len(raw), false
}

func fenceBody(raw []byte, fence block.Fence, live bool) ([]byte, bool) {
	scan := work.Preview()
	scan.Credit(4*len(raw) + 1024)
	start := 0
	for start < len(raw) {
		lineEnd, next, hasNL := lineBounds(raw, start)
		text := string(raw[start:lineEnd])
		stripped := fence.StripContainer(block.Line{Text: text, Container: fence.Container})
		if fence.Closes(scan, stripped) {
			if live && !hasNL {
				return raw[:start], false
			}
			return raw[:start], true
		}
		if live && !hasNL {
			partial := stripped
			partial.Partial = true
			if fence.MayClose(scan, partial) {
				return raw[:start], false
			}
		}
		start = next
	}
	return raw, false
}

func paddedTabText(body []byte, base, contentStart, end int, line block.Line) (string, int, bool) {
	if line.Padding <= 0 || contentStart != line.Start {
		return "", 0, false
	}
	rest, ok := strings.CutPrefix(sourceText(body[contentStart-1-base:end-base]), "\t")
	if !ok {
		return "", 0, false
	}
	return strings.Repeat(" ", line.Padding) + rest, contentStart - 1, true
}

func containerRuns(body []byte, base int, fence block.Fence) []Run {
	var runs []Run
	start := 0
	for start < len(body) {
		lineEnd, next, _ := lineBounds(body, start)
		text := string(body[start:lineEnd])
		line := fence.StripContainer(block.Line{Text: text, Start: base + start, Container: fence.Container})
		text2 := stripFrontColumns(line.Text, fence.Indent)
		contentStart := line.Start + len(line.Text) - len(text2)
		end := base + next
		if contentStart < end {
			text := sourceText(body[contentStart-base : end-base])
			if paddedText, paddedStart, ok := paddedTabText(body, base, contentStart, end, line); ok {
				text, contentStart = paddedText, paddedStart
			}
			runs = append(runs, Run{Kind: Text, Span: Span{contentStart, end}, Text: text, Reason: ReasonRegionLimit})
		}
		start = next
	}
	return runs
}

func stripFrontColumns(s string, cols int) string {
	col := 0
	i := 0
	for i < len(s) && col < cols {
		switch s[i] {
		case ' ':
			col++
			i++
		case '\t':
			width := 4 - col%4
			if col+width > cols {
				return s[i:]
			}
			col += width
			i++
		default:
			return s[i:]
		}
	}
	return s[i:]
}

func (s *stream) readTail(from, to int) ([]byte, error) {
	if s.tailBase == from && len(s.tailCache) <= to-from {
		if len(s.tailCache) < to-from {
			missing, err := s.read(from+len(s.tailCache), to)
			if err != nil {
				return nil, err
			}
			s.tailCache = append(s.tailCache, missing...)
		}
		return s.tailCache, nil
	}
	raw, err := s.read(from, to)
	if err != nil {
		return nil, err
	}
	s.tailBase = from
	s.tailCache = raw
	return s.tailCache, nil
}

func (s *stream) tail(end int) ([]Block, error) {
	if s.sealed >= end {
		return nil, nil
	}
	raw, err := s.readTail(s.sealed, end)
	if err != nil {
		return nil, err
	}
	opaque := s.scanner.Continuation()
	if len(s.held) != 0 {
		opaque = s.held[0].parsed.Opaque
	}
	opaque = min(opaque, len(raw))
	rich := opaque + richLength(raw[opaque:])
	m := work.Preview()
	for range rich - opaque {
		m.Advance()
	}
	r := region{raw: raw[:rich], base: s.sealed, opaque: opaque, carry: s.carry, m: m, live: true}
	blocks := s.project(r, -1, func(body []byte) (ast.Node, []byte, grammar.Offsets) {
		return grammar.Document(m, body, s.tentative(m, end, s.sealed+opaque))
	})
	if rich < len(raw) {
		blocks = append(blocks, literalBlock(Span{s.sealed + rich, end}, raw[rich:], ReasonPreviewLimit))
	}
	return s.identify(blocks), nil
}

func (s *stream) tentative(m work.Meter, through, base int) grammar.Resolver {
	held, heldEnd := s.heldResolver(m, base)
	return func(label string, at int, known parser.Context) (parser.LinkDefinition, bool) {
		if base+at < heldEnd {
			return held(label, at, known)
		}
		if d, ok := s.scanner.Definition(label); ok {
			if d.End > min(through, base+at+commit.Window) {
				return nil, false
			}
			return definition(m, d)
		}
		if d, ok := known.LinkDefinition(label); ok {
			return d, m.Charge(len(d.Destination()) + len(d.Title()))
		}
		return nil, false
	}
}

func (s *stream) heldResolver(m work.Meter, base int) (grammar.Resolver, int) {
	if len(s.held) == 0 {
		return nil, 0
	}
	var bindings []commit.Binding
	for _, p := range s.held {
		bindings = append(bindings, p.cut.Bindings...)
	}
	return bound(m, bindings, base), s.held[len(s.held)-1].cut.End
}

func richLength(b []byte) int {
	if len(b) <= work.MaxPreviewBytes {
		return len(b)
	}
	if i := bytes.LastIndexByte(b[:work.MaxPreviewBytes], '\n'); i >= 0 {
		return i + 1
	}
	end := work.MaxPreviewBytes
	for end > work.MaxPreviewBytes-utf8.UTFMax && !utf8.RuneStart(b[end]) {
		end--
	}
	if b[end-1] == '\r' && b[end] == '\n' {
		end--
	}
	return end
}
