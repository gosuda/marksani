package commit

import (
	"unicode/utf8"

	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

func (s *Scanner) record(cut Cut, facts grammar.Facts, parsed Parsed) {
	if s.definitions == nil {
		s.definitions = make(map[string]grammar.Definition)
	}
	for _, d := range facts.Definitions {
		if _, exists := s.definitions[d.Label]; exists {
			continue
		}
		size := len(d.Label) + len(d.Destination) + len(d.Title)
		if len(s.definitions) >= MaxDefinitions || s.definitionBytes+size > MaxDefinitionBytes {
			cut.Diagnostic, parsed.Excess = DefinitionLimit, d.End
			break
		}
		d.End += s.base + s.start
		s.definitions[d.Label] = d
		s.definitionBytes += size
	}
	for i := range facts.References {
		facts.References[i].Start += s.base + s.start
	}
	s.queue = append(s.queue, candidate{cut, facts.References, parsed})
}

func (s *Scanner) resolve(c *candidate, known int, final bool) bool {
	for len(c.refs) != 0 {
		ref := c.refs[0]
		d, ok := s.definitions[ref.Label]
		if !ok && !final && known < ref.Start+Window {
			return false
		}
		if ok && d.End <= ref.Start+Window {
			c.cut.Bindings = append(c.cut.Bindings, Binding{ref.Start, d})
		}
		c.refs = c.refs[1:]
	}
	return true
}

func unresolvedRef(c candidate, definitions map[string]grammar.Definition) bool {
	for _, ref := range c.refs {
		d, ok := definitions[ref.Label]
		if !ok || !d.Settled || d.End > ref.Start+Window {
			return true
		}
	}
	return false
}

func (s *Scanner) release(known int, emit func(Cut)) {
	s.releaseFinal(known, false, emit)
}

func (s *Scanner) releaseAtEOF(emit func(Cut)) {
	s.releaseFinal(s.through+Window, true, emit)
}

func (s *Scanner) releaseLimit(eof bool, last Proof) int {
	if eof || last == EOF {
		for i := range s.queue {
			if unresolvedRef(s.queue[i], s.definitions) {
				return i
			}
		}
	}
	return len(s.queue)
}

func (s *Scanner) releaseFinal(known int, eof bool, emit func(Cut)) {
	if len(s.queue) == 0 {
		return
	}
	last := s.queue[len(s.queue)-1].cut.Proof
	merge := eof || last == EOF
	final := merge || last == Forced
	limit := s.releaseLimit(eof, last)
	emitted := 0
	for emitted < limit && s.emitHead(known, final, last, emit) {
		emitted++
	}
	if merge && emitted == limit {
		s.emitDeferredTail(known, final, last, emit)
	}
}

func (s *Scanner) emitDeferredTail(known int, final bool, last Proof, emit func(Cut)) {
	for len(s.queue) > 1 {
		s.emitHeadDeferred(known, final, last, emit)
	}
	if len(s.queue) != 0 {
		s.emitHead(known, final, last, emit)
	}
}

func (s *Scanner) emitHead(known int, final bool, last Proof, emit func(Cut)) bool {
	return s.popHead(known, final, last, false, emit)
}

func (s *Scanner) emitHeadDeferred(known int, final bool, last Proof, emit func(Cut)) bool {
	return s.popHead(known, final, last, true, emit)
}

func (s *Scanner) popHead(known int, final bool, last Proof, deferred bool, emit func(Cut)) bool {
	if len(s.queue) == 0 || !s.resolve(&s.queue[0], known, final) {
		return false
	}
	cut := s.queue[0].cut
	cut.Through = s.through
	cut.Deferred = deferred || s.disputed && last != EOF
	s.released = s.queue[0].parsed
	emit(cut)
	s.released = Parsed{}
	s.queue[0] = candidate{}
	s.queue = s.queue[1:]
	n := cut.End - s.base
	s.pending = s.pending[n:]
	s.line -= n
	s.blank = max(0, s.blank-n)
	if s.opaqueUntil > 0 {
		s.opaqueUntil -= n
	}
	s.start -= n
	s.base = cut.End
	return true
}

func (s *Scanner) force(emit func(Cut)) {
	end := s.line
	if end == 0 {
		end = scalarEnd(s.pending)
		s.line = end
		s.mode.Literal = true
	}
	s.mode.Fence.Split = s.mode.Fence.Mark != 0
	if end == s.start && len(s.queue) != 0 {
		last := &s.queue[len(s.queue)-1].cut
		last.Proof, last.Diagnostic = Forced, string(work.RegionLimit)
		s.release(s.base+end, emit)
	} else {
		s.collect(end, Forced, emit)
	}
	s.blank = 0
	s.definitions = nil
	s.definitionBytes = 0
}

func scalarEnd(raw []byte) int {
	end := len(raw) - 1
	if raw[end] == '\r' {
		return end
	}
	for end > len(raw)-utf8.UTFMax && !utf8.RuneStart(raw[end]) {
		end--
	}
	if !utf8.FullRune(raw[end:]) {
		return end
	}
	return len(raw)
}
