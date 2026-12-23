package inline

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

type sign uint8

const (
	dollar sign = iota
	dollars
	paren
	bracket
	signCount
)

const scripts = `\^_=+-*/<>`

var memoKey = parser.NewContextKey()

type mathParser struct {
	examined *int
}

func NewMathParser() parser.Extension {
	return mathParser{}
}

func (mathParser) ParserOptions(*parser.Config) []parser.Option {
	return []parser.Option{parser.WithInlineParsers(util.Prioritized[parser.InlineParser](mathParser{}, 150))}
}

func (mathParser) Trigger() []byte {
	return []byte{'$', '\\'}
}

func (m mathParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, segment := block.PeekLine()
	g, ok := opener(line)
	if !ok {
		return nil
	}
	at, _ := block.Position()
	s := scan{src: block.Source(), segs: parent.(ast.BlockNode).Source(), pc: pc, owner: parent, line: at, pos: segment.Start}
	var node ast.Node
	if g == dollar {
		node = s.dollar(block)
	} else {
		node = s.explicit(block, segment, g)
	}
	if m.examined != nil {
		*m.examined += s.examined
	}
	return node
}

func opener(line []byte) (sign, bool) {
	switch line[0] {
	case '$':
		if len(line) > 1 && line[1] == '$' {
			return dollars, true
		}
		return dollar, true
	case '\\':
		switch {
		case len(line) > 1 && line[1] == '(':
			return paren, true
		case len(line) > 1 && line[1] == '[':
			return bracket, true
		}
	}
	return 0, false
}

func (g sign) width() int {
	if g == dollar {
		return 1
	}
	return 2
}

func (g sign) kind() FormulaKind {
	if g == dollar || g == paren {
		return Inline
	}
	return Display
}

func (g sign) tail() byte {
	if g == paren {
		return ')'
	}
	return ']'
}

func newFormula(g sign, state FormulaState, span text.Index, body []text.Index) *Formula {
	grade := Exact
	if state == Open {
		grade = High
		if g == dollar {
			grade = Medium
		}
	}
	n := &Formula{FormulaKind: g.kind(), State: state, Grade: grade, Span: span, Body: body}
	n.Init(n)
	return n
}

type scan struct {
	src      []byte
	segs     []text.Segment
	pc       parser.Context
	owner    ast.Node
	cache    *mathMemo
	line     int
	pos      int
	examined int
}

func (s *scan) dollar(block text.Reader) ast.Node {
	p := s.pos
	seg := s.segs[s.line]
	if p+1 >= seg.Stop || s.known().spent(p) {
		return nil
	}
	first, _ := utf8.DecodeRune(s.src[p+1:])
	if unicode.IsSpace(first) || first == '(' || first == '{' {
		return nil
	}
	q, barrier := s.find(p+1, dollar)
	if barrier > 0 {
		return nil
	}
	if q < 0 {
		return s.pending(block, s.lineRest())
	}
	if !s.shut(q, seg.Stop) {
		return nil
	}
	return s.emit(block, newFormula(dollar, Closed, text.Index{Start: p, Stop: q + 1}, s.ranges(p+1, q)), q+1)
}

func (s *scan) pending(block text.Reader, end int) ast.Node {
	p := s.pos
	if !convincing(s.src[p+1 : end]) {
		return nil
	}
	return s.emit(block, newFormula(dollar, Open, text.Index{Start: p, Stop: end}, s.ranges(p+1, end)), end)
}

func (s *scan) explicit(block text.Reader, segment text.Segment, g sign) ast.Node {
	p := s.pos
	width := g.width()
	switch n := s.known(); {
	case n.spent(p):
		return nil
	case n.dead(g, p):
		return literal(block, segment, width)
	}
	q, barrier := s.find(p+width, g)
	switch {
	case barrier > 0:
		s.record().blocked[g] = barrier
		return literal(block, segment, width)
	case q < 0:
		stop := max(p+width, s.lineEnd(len(s.segs)-1))
		return s.emit(block, newFormula(g, Open, text.Index{Start: p, Stop: stop}, s.ranges(p+width, stop)), stop)
	}
	body := s.ranges(p+width, q)
	if s.blank(body) {
		s.record().literal = q + width
		return literal(block, segment, width)
	}
	return s.emit(block, newFormula(g, Closed, text.Index{Start: p, Stop: q + width}, body), q+width)
}

func (s *scan) emit(block text.Reader, n *Formula, stop int) *Formula {
	line, at := s.line, s.pos
	for s.segs[line].Stop < stop {
		block.AdvanceLine()
		line, at = line+1, s.segs[line+1].Start
	}
	block.Advance(s.segs[line].Padding + stop - at)
	return n
}

func literal(block text.Reader, segment text.Segment, n int) ast.Node {
	block.Advance(n)
	return ast.NewText(text.NewSingleLineValueFromSegment(segment.WithStop(segment.Start+n), block.Decoder()))
}

func (s *scan) find(from int, g sign) (int, int) {
	if g == dollar {
		return s.search(from, s.segs[s.line].Stop, g)
	}
	for line := s.line; line < len(s.segs); line++ {
		seg := s.segs[line]
		if q, barrier := s.search(max(from, seg.Start), seg.Stop, g); q >= 0 || barrier > 0 {
			return q, barrier
		}
	}
	return -1, 0
}

func (s *scan) search(from, stop int, g sign) (int, int) {
	for i := from; i < stop; {
		if s.at(g, i, stop) {
			s.examined += i - from
			return i, 0
		}
		next, barrier := s.stride(g, i, stop)
		if barrier > 0 {
			s.examined += i - from
			return -1, barrier
		}
		i = next
	}
	s.examined += stop - from
	return -1, 0
}

func (s *scan) stride(g sign, i, stop int) (int, int) {
	switch c := s.src[i]; {
	case c == '\\':
		return i + 2, 0
	case c == '`':
		return s.ticks(i, stop)
	case g == dollar && (c == '\r' || c == '\n'):
		return stop, 0
	default:
		return i + 1, 0
	}
}

func (s *scan) at(g sign, i, stop int) bool {
	if g == dollar || g == dollars {
		return s.src[i] == '$' && (g == dollar || i+1 < stop && s.src[i+1] == '$')
	}
	return i+1 < stop && s.src[i] == '\\' && s.src[i+1] == g.tail()
}

func (s *scan) ticks(i, stop int) (int, int) {
	width := runWidth(s.src[i:stop])
	if s.record().barrier(s, i, width) {
		return 0, i
	}
	return i + width, 0
}

func runWidth(b []byte) int {
	n := 1
	for n < len(b) && b[n] == '`' {
		n++
	}
	return n
}

func (s *scan) shut(q, stop int) bool {
	p := s.pos
	before, _ := utf8.DecodeLastRune(s.src[p+1 : q])
	after, size := utf8.DecodeRune(s.src[q+1 : min(q+1+utf8.UTFMax, stop)])
	if unicode.IsSpace(before) || after == utf8.RuneError && size == 1 {
		return false
	}
	first, _ := utf8.DecodeRune(s.src[p+1:])
	if unicode.IsDigit(first) {
		return s.price(q, after)
	}
	return !unicode.IsDigit(after) && !shellName(s.src[p+1:q])
}

func alnum(r rune) bool {
	return unicode.IsDigit(r) || unicode.IsLetter(r)
}

func (s *scan) price(q int, after rune) bool {
	attached := alnum(after)
	body := s.src[s.pos+1 : q]
	if proseEdge(body) {
		return false
	}
	if !numeric(body) {
		if !attached {
			s.record().literal = q + 1
		}
		return false
	}
	if attached {
		s.record().literal = q + 1
	}
	return !attached
}

func proseEdge(body []byte) bool {
	if bytes.IndexByte(body, '\\') >= 0 {
		return false
	}
	last, _ := utf8.DecodeLastRune(body)
	return last == ':' || last == '：' || unicode.Is(unicode.Ps, last)
}

func numeric(body []byte) bool {
	if len(body) == 1 && body[0] == '0' {
		return true
	}
	for _, c := range body {
		if strings.IndexByte(scripts, c) >= 0 {
			return true
		}
	}
	return false
}

func shellName(body []byte) bool {
	if len(body) < 2 {
		return false
	}
	for _, c := range body {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

func convincing(body []byte) bool {
	first, _ := utf8.DecodeRune(body)
	digitLed := unicode.IsDigit(first)
	for i, c := range body {
		switch c {
		case '\\':
			if i+1 < len(body) && unicode.IsLetter(rune(body[i+1])) {
				return true
			}
		case '^', '_':
			return true
		case '=', '+', '-', '/', '<', '>':
			if !digitLed {
				return true
			}
		}
	}
	return false
}

func (s *scan) blank(body []text.Index) bool {
	for _, r := range body {
		if !util.IsBlank(s.src[r.Start:r.Stop]) {
			return false
		}
	}
	return true
}

func (s *scan) ranges(from, to int) []text.Index {
	if from == to {
		return nil
	}
	var out []text.Index
	for line := s.line; ; line++ {
		seg := s.segs[line]
		end := min(to, seg.Stop)
		if n := len(out); n > 0 && out[n-1].Stop == seg.Start {
			out[n-1].Stop = end
		} else {
			out = append(out, text.Index{Start: from, Stop: end})
		}
		if to <= seg.Stop {
			return out
		}
		from = s.segs[line+1].Start
	}
}

func (s *scan) lineRest() int {
	seg := s.segs[s.line]
	s.examined += seg.Stop - s.pos
	end := bytes.IndexAny(s.src[s.pos:seg.Stop], "\r\n")
	if end < 0 {
		end = seg.Stop - s.pos
	}
	for end > 1 && (s.src[s.pos+end-1] == ' ' || s.src[s.pos+end-1] == '\t') {
		end--
	}
	return s.pos + end
}

func (s *scan) lineEnd(line int) int {
	stop := s.segs[line].Stop
	if stop <= s.pos || s.src[stop-1] != '\n' {
		return stop
	}
	if stop-s.pos > 1 && s.src[stop-2] == '\r' {
		return stop - 2
	}
	return stop - 1
}

type mathMemo struct {
	owner   ast.Node
	last    map[int]int
	literal int
	blocked [signCount]int
}

func (n *mathMemo) spent(p int) bool {
	return n != nil && p < n.literal
}

func (n *mathMemo) dead(g sign, p int) bool {
	return n != nil && p < n.blocked[g]
}

func (s *scan) known() *mathMemo {
	if s.cache == nil {
		n, _ := s.pc.Get(memoKey).(*mathMemo)
		if n == nil || n.owner != s.owner {
			return nil
		}
		s.cache = n
	}
	return s.cache
}

func (s *scan) record() *mathMemo {
	if n := s.known(); n != nil {
		return n
	}
	s.cache = &mathMemo{owner: s.owner}
	s.pc.Set(memoKey, s.cache)
	return s.cache
}

func (n *mathMemo) barrier(s *scan, at, width int) bool {
	if n.last == nil {
		n.index(s)
	}
	return n.last[width] > at+width
}

func (n *mathMemo) index(s *scan) {
	n.last = map[int]int{}
	for _, seg := range s.segs {
		for i := seg.Start; i < seg.Stop; {
			switch s.src[i] {
			case '\\':
				i += 2
			case '`':
				stop := i + runWidth(s.src[i:seg.Stop])
				n.last[stop-i] = stop
				i = stop
			default:
				i++
			}
		}
		s.examined += seg.Stop - seg.Start
	}
}
