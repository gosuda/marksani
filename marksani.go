package marksani

import (
	"bytes"
	"errors"
	"strings"
	"unicode/utf8"
)

const window = 32 << 10

var ErrClosed = errors.New("marksani: stream already finished")

type Snapshot struct {
	Committed string
	Tail      string
	Final     bool
}

type Stream struct {
	input
	committed strings.Builder
}

func Render(src []byte) string {
	s := Stream{source: src}
	s.scan(0, s.commit)
	return s.Finish().Committed
}

func Preview(src []byte) string {
	s := Stream{source: src}
	s.scan(0, s.commit)
	view := s.Snapshot()
	return view.Committed + view.Tail
}

func (s *Stream) Write(p []byte) (int, error) {
	return s.write(p, s.commit)
}

func (s *Stream) Snapshot() Snapshot {
	return Snapshot{Committed: s.committed.String(), Tail: s.tail().html(), Final: s.final}
}

func (s *Stream) Finish() Snapshot {
	s.finish(s.commit)
	return s.Snapshot()
}

func (s *Stream) commit(part region) {
	s.committed.WriteString(part.html())
}

type input struct {
	source  []byte
	start   int
	line    int
	hold    bool
	literal bool
	final   bool
}

type region struct {
	raw              []byte
	base             int
	literal          bool
	continuesInvalid bool
	heal             bool
}

type seal func(region)

func (s *input) Source() []byte {
	return bytes.Clone(s.source)
}

func (s *input) write(p []byte, emit seal) (int, error) {
	if s.final {
		return 0, ErrClosed
	}
	from := len(s.source)
	s.source = append(s.source, p...)
	s.scan(from, emit)
	return len(p), nil
}

func (s *input) finish(emit seal) {
	s.flush(len(s.source), emit)
	s.final = true
}

func (s *input) scan(from int, emit seal) {
	for i := from; i < len(s.source); i++ {
		// A final CR stays provisional until a following byte rules out CRLF.
		if i > 0 && s.source[i-1] == '\r' && s.source[i] != '\n' {
			s.endLine(i, emit)
		}
		if i-s.start == window {
			s.spill(i, emit)
		}
		if s.source[i] == '\n' {
			s.endLine(i+1, emit)
		}
	}
}

func (s *input) endLine(end int, emit seal) {
	line := bytes.TrimSuffix(s.source[s.line:end-1], []byte{'\r'})
	if len(bytes.TrimLeft(line, " \t")) == 0 {
		if s.literal || !s.hold {
			s.flush(end, emit)
			s.literal = false
			s.hold = false
		}
	} else if !s.literal && !s.hold {
		s.hold = mayContinue(line)
	}
	s.line = end
}

func mayContinue(line []byte) bool {
	if bytes.IndexByte(line, '[') >= 0 || possibleTag(line) || possibleMathBlock(line) {
		return true
	}
	switch line[0] {
	case ' ', '\t', '>':
		return true
	case '*', '-', '+':
		return markerSpace(line)
	case '~', '`':
		return fenceStart(line)
	}
	return orderedItem(line)
}

func possibleMathBlock(line []byte) bool {
	return bytes.Contains(line, []byte("$$")) || bytes.Contains(line, []byte(`\begin{`))
}

func possibleTag(line []byte) bool {
	for {
		pos := bytes.IndexByte(line, '<')
		if pos < 0 {
			return false
		}
		line = line[pos+1:]
		if len(line) == 0 || line[0] != ' ' && line[0] != '\t' {
			return true
		}
	}
}

func fenceStart(line []byte) bool {
	return len(line) >= 3 && line[1] == line[0] && line[2] == line[0]
}

func markerSpace(line []byte) bool {
	return len(line) == 1 || line[1] == ' ' || line[1] == '\t'
}

func orderedItem(line []byte) bool {
	i := 0
	for i < len(line) && i < 9 && line[i] >= '0' && line[i] <= '9' {
		i++
	}
	return i > 0 && i < len(line) && (line[i] == '.' || line[i] == ')') && markerSpace(line[i:])
}

func (s *input) spill(end int, emit seal) {
	s.literal = true
	if s.source[end-1] == '\r' && s.source[end] == '\n' {
		s.flush(end-1, emit)
		return
	}
	start := end
	for start > end-utf8.UTFMax+1 && !utf8.RuneStart(s.source[start]) {
		start--
	}
	if start < end && !utf8.FullRune(s.source[start:end]) {
		end = start
	}
	s.flush(end, emit)
}

func (s *input) pending(end int) region {
	part := region{raw: s.source[s.start:end], base: s.start, literal: s.literal}
	// A literal cut never splits a valid scalar. Look back at most UTFMax
	// bytes to tell whether the preceding piece already emitted U+FFFD.
	if s.literal && s.start > 0 {
		r, size := utf8.DecodeLastRune(s.source[:s.start])
		part.continuesInvalid = r == utf8.RuneError && size == 1
	}
	return part
}

func (s *input) tail() region {
	part := s.pending(len(s.source))
	part.heal = !s.final && !s.literal
	return part
}

func (s *input) flush(end int, emit seal) {
	if s.start != end {
		emit(s.pending(end))
		s.start = end
	}
}
