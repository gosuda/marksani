package marksani

import (
	"bytes"
	"errors"
	"html"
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
	source    []byte
	committed strings.Builder
	start     int
	line      int
	hold      bool
	literal   bool
	final     bool
}

func Render(src []byte) string {
	s := Stream{source: src}
	s.scan(0)
	return s.Finish().Committed
}

func (s *Stream) Write(p []byte) (int, error) {
	if s.final {
		return 0, ErrClosed
	}
	from := len(s.source)
	s.source = append(s.source, p...)
	s.scan(from)
	return len(p), nil
}

func (s *Stream) Source() []byte {
	return bytes.Clone(s.source)
}

func (s *Stream) Snapshot() Snapshot {
	return Snapshot{Committed: s.committed.String(), Tail: s.fragment(len(s.source)), Final: s.final}
}

func (s *Stream) Finish() Snapshot {
	s.commit(len(s.source))
	s.final = true
	return s.Snapshot()
}

func (s *Stream) scan(from int) {
	for i := from; i < len(s.source); i++ {
		if i-s.start == window {
			s.spill(i)
		}
		if s.source[i] == '\n' {
			s.endLine(i + 1)
		}
	}
}

func (s *Stream) endLine(end int) {
	line := bytes.TrimSuffix(s.source[s.line:end-1], []byte{'\r'})
	if len(line) == 0 {
		if s.literal || !s.hold {
			s.commit(end)
			s.literal = false
			s.hold = false
		}
	} else if !s.literal && !s.hold {
		s.hold = mayContinue(line)
	}
	s.line = end
}

func mayContinue(line []byte) bool {
	if bytes.ContainsAny(line, "[<\r") {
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

func (s *Stream) spill(end int) {
	s.literal = true
	start := end
	for start > end-utf8.UTFMax+1 && !utf8.RuneStart(s.source[start]) {
		start--
	}
	if start < end && !utf8.FullRune(s.source[start:end]) {
		end = start
	}
	s.commit(end)
}

func (s *Stream) commit(end int) {
	s.committed.WriteString(s.fragment(end))
	s.start = end
}

func (s *Stream) fragment(end int) string {
	if s.start == end {
		return ""
	}
	part := s.source[s.start:end]
	if s.literal {
		text := strings.ToValidUTF8(string(part), "\ufffd")
		return "<pre>" + html.EscapeString(text) + "</pre>\n"
	}
	return renderFragment(part)
}
