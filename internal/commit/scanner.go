package commit

import (
	"bytes"
	"strings"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

const (
	takeCost        = 1
	lineCost        = 7
	lookaheadPrefix = 8
)

type Scanner struct {
	pending             []byte
	base, line, start   int
	through             int
	budget              work.Budget
	meter               work.Meter
	mode                Mode
	container, disputed bool
	blank               int
	opaqueUntil         int
	width               int
	listWidths          []int
	text                bool
	potentialDefinition bool
	queue               []candidate
	definitions         map[string]grammar.Definition
	definitionBytes     int
	released            Parsed

	Math DisplayMath
}

func (s *Scanner) Parsed() Parsed { return s.released }

func (s *Scanner) Definition(label string) (grammar.Definition, bool) {
	d, ok := s.definitions[label]
	return d, ok
}

func (s *Scanner) Continuation() int {
	switch {
	case len(s.queue) != 0:
		return s.queue[0].parsed.Opaque
	case s.opaqueUntil < 0:
		return len(s.pending)
	}
	return max(s.opaqueUntil-s.start, 0)
}

func (s *Scanner) Work() uint64 { return s.budget.Spent() }

func (s *Scanner) region() work.Meter {
	if s.meter == (work.Meter{}) {
		s.meter = s.budget.Region()
		if !s.mode.active() {
			s.width = noWidth
		}
	}
	return s.meter
}

func (s *Scanner) Feed(chunk []byte, emit func(Cut)) {
	for _, b := range chunk {
		s.take(b, emit)
	}
}

func (s *Scanner) Finish(emit func(Cut)) {
	if endsWithCR(s.pending) {
		s.complete(emit)
	}
	if s.start < len(s.pending) || s.disputed {
		s.collect(len(s.pending), EOF, emit)
	}
	s.release(s.through+Window, emit)
}

func (s *Scanner) take(b byte, emit func(Cut)) {
	m := s.region()
	m.Advance()
	m.Charge(takeCost)
	if endsWithCR(s.pending) && b != '\n' {
		s.complete(emit)
	}
	s.pending = append(s.pending, b)
	s.through++
	s.expire(b, emit)
	if b == '\n' {
		s.complete(emit)
	}
	if len(s.pending) >= work.MaxRegionBytes {
		s.force(emit)
	}
}

func (s *Scanner) expire(b byte, emit func(Cut)) {
	if b == '[' {
		s.potentialDefinition = true
	}
	if !s.potentialDefinition && len(s.queue) != 0 && s.through >= s.queue[0].refs[0].Start+Window {
		s.release(s.through, emit)
	}
}

func (s *Scanner) complete(emit func(Cut)) {
	raw := bytes.TrimRight(s.pending[s.line:], "\r\n")
	text := string(raw)
	l := leadOf(text)
	blank := strings.Trim(text, " \t") == ""
	s.meter.Charge(lineCost * (len(s.pending) - s.line))
	line := block.Line{Text: text, Start: s.base + s.line}
	s.abandon(l, blank)
	s.lookahead(l, blank, emit)
	s.line = len(s.pending)
	proof := s.scan(line, l, blank)
	if s.opaqueUntil < 0 && !s.mode.active() {
		s.opaqueUntil = s.line
	}
	if proof != "" && !s.disputed && len(s.pending) < work.MaxRegionBytes {
		s.collect(s.line, proof, emit)
	}
}

func (s *Scanner) abandon(l lead, blank bool) {
	if blank || !s.mode.abandon(s.content(l)) {
		return
	}
	if s.opaqueUntil < 0 {
		s.opaqueUntil = s.line
	}
}

func (s *Scanner) lookahead(l lead, blank bool, emit func(Cut)) {
	at := s.blank
	s.blank = 0
	if blank || s.content(l) {
		return
	}
	if !s.disputed && at != 0 && len(s.pending) < work.MaxRegionBytes {
		s.collect(at, Separator, emit)
	}
}

func (s *Scanner) interrupts(line block.Line, l lead) bool {
	if l.quote || l.mark != 0 {
		return true
	}
	trim := strings.TrimLeft(line.Text, " ")
	if len(line.Text)-len(trim) > 3 || trim == "" {
		return false
	}
	switch trim[0] {
	case '#':
		return true
	case '`', '~':
		_, ok := block.OpenFence(s.region(), line)
		return ok
	case '<':
		s.region().Charge(8*len(line.Text) + 8)
		class := grammar.HTMLClass([]byte(line.Text))
		return class > 0 && class < 7
	}
	return false
}

func (s *Scanner) scan(line block.Line, l lead, blank bool) Proof {
	if s.mode.Math != "" && !blank && s.interrupts(line, l) {
		s.mode.end()
		s.text = false
	}
	if !s.mode.active() {
		return s.openLine(line, l, blank)
	}
	embedded := s.mode.Embedded
	proof := s.hold(s.mode.consume(s.region(), line, blank, s.Math), blank, embedded)
	if !s.mode.active() {
		s.text = false
	}
	return proof
}

func (s *Scanner) openLine(line block.Line, l lead, blank bool) Proof {
	if blank {
		s.text = false
		if s.container {
			s.blank = s.line
			return ""
		}
		return Separator
	}
	s.container = s.container || l.quote || l.width != 0
	if l.width != 0 {
		s.width = min(s.width, l.width)
	}
	hint := s.listHint(line.Text)
	s.mode.open(s.region(), line, s.Math, opening{embedded: s.content(l), fresh: !s.text, indent: hint})
	s.text = !s.mode.active()
	if s.mode.interrupts() && !s.mode.Embedded {
		s.container = false
	}
	return ""
}

func (s *Scanner) listHint(text string) int {
	markers := stripMarkers(text, s.topListWidth())
	cols, restBytes := leadingIndent(markers.rest, markers.column)
	limit := markers.column + cols
	if len(markers.listEnds) != 0 {
		limit = markers.listEnds[0]
	}
	if len(markers.listEnds) == 0 && restBytes == len(markers.rest) {
		return s.topListWidth()
	}
	for len(s.listWidths) != 0 && s.listWidths[len(s.listWidths)-1] > limit {
		s.listWidths = s.listWidths[:len(s.listWidths)-1]
	}
	s.listWidths = append(s.listWidths, markers.listEnds...)
	return s.topListWidth()
}

func (s *Scanner) topListWidth() int {
	if len(s.listWidths) == 0 {
		return 0
	}
	return s.listWidths[len(s.listWidths)-1]
}

func (s *Scanner) hold(proof Proof, blank, embedded bool) Proof {
	switch {
	case blank && embedded, proof != "" && s.container:
		s.blank = s.line
		return ""
	}
	return proof
}

type evidence struct {
	offset int
	facts  grammar.Facts
	ahead  bool
}

func (s *Scanner) inspect(end int, proof Proof) evidence {
	e := evidence{offset: max(s.start, s.opaqueUntil), ahead: len(s.pending) > end}
	if s.opaqueUntil < 0 {
		e.offset = end
	}
	e.facts = grammar.Facts{Fence: -1}
	if e.offset < end {
		limit := end + peek(s.pending[end:])
		if proof == Forced {
			limit, e.ahead = end, false
		}
		e.facts = grammar.Inspect(s.region(), s.pending[e.offset:limit], end-e.offset)
	}
	return e
}

func (s *Scanner) collect(end int, proof Proof, emit func(Cut)) {
	e := s.inspect(end, proof)
	cut := Cut{End: s.base + end, Proof: proof, Carry: s.mode}
	switch {
	case s.meter.Reason() != work.Running:
		cut.Diagnostic = string(s.meter.Reason())
	case s.disagrees(e, proof, end):
		s.disputed = true
		emit(Cut{End: cut.End, Through: s.through, Deferred: true, Diagnostic: Disagreement})
		return
	case proof == Forced:
		cut.Diagnostic = string(work.RegionLimit)
	}
	carried := len(s.pending) - end
	s.meter.Yield(carried, (takeCost+lineCost)*carried)
	parsed := Parsed{Start: s.base + s.start, Opaque: min(e.offset, end) - s.start, Excess: -1, Doc: e.facts.Doc, Source: e.facts.Source, Offsets: e.facts.Offsets, Meter: s.meter.Detach()}
	s.start = e.offset
	s.record(cut, e.facts, parsed)
	s.opaqueUntil = 0
	if s.mode.active() {
		s.opaqueUntil = -1
	}
	s.potentialDefinition = bytes.IndexByte(s.pending[end:], '[') >= 0
	s.meter = work.Meter{}
	s.start = end
	if !s.mode.active() {
		s.container = false
		s.width = noWidth
		s.listWidths = nil
	}
	s.text = false
	for range carried {
		s.region().Advance()
	}
	s.region().Charge((takeCost + lineCost) * carried)
	s.release(s.base+end, emit)
}

func (s *Scanner) disagrees(e evidence, proof Proof, end int) bool {
	if proof == Forced || proof == EOF || e.offset == end {
		return false
	}
	if e.facts.Crossed || e.facts.OpaqueEnd == end-e.offset && !e.ahead {
		return true
	}
	return proof == FenceClose && e.facts.Fence != s.mode.Opener-s.base-e.offset
}

func peek(line []byte) int {
	indent := len(line) - len(bytes.TrimLeft(line, " \t"))
	return min(len(line), indent+lookaheadPrefix)
}

func endsWithCR(raw []byte) bool {
	return len(raw) != 0 && raw[len(raw)-1] == '\r'
}
