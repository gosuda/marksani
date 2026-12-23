package commit

import (
	"strings"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/grammar"
	"github.com/gosuda/marksani/internal/work"
)

type Mode struct {
	Fence    block.Fence
	Opener   int
	HTML     int
	Math     string
	Embedded bool
	Literal  bool
}

type opening struct {
	embedded, fresh                bool
	container, listContent, quotes int
	indent                         int
	prefix                         []block.Prefix
}

func (m Mode) active() bool {
	return m.Literal || m.Fence.Mark != 0 || m.HTML != 0 || m.Math != ""
}

func (m Mode) interrupts() bool {
	return m.Fence.Mark != 0 || m.HTML > 0 && m.HTML < 7
}

func (m *Mode) open(meter work.Meter, l block.Line, math DisplayMath, o opening) {
	trim := strings.TrimLeft(l.Text, " ")
	markers := stripMarkers(l.Text, o.indent)
	if m.embeddedFence(meter, l, o, markers) {
		return
	}
	if m.embeddedComment(meter, o, markers) {
		return
	}
	if len(l.Text)-len(trim) > 3 || trim == "" {
		return
	}
	switch trim[0] {
	case '<':
		m.markup(meter, l.Text, o)
	case '$', '\\':
		m.formula(trim, math, o)
	}
}

func (m *Mode) embeddedFence(meter work.Meter, l block.Line, o opening, markers strippedMarkers) bool {
	stripped := markers.rest
	strim := strings.TrimLeft(stripped, " ")
	if len(stripped)-len(strim) <= 3 && strim != "" && (strim[0] == '`' || strim[0] == '~') {
		sl := l
		sl.Start += len(l.Text) - len(stripped)
		sl.Text = stripped
		o.container, o.listContent, o.quotes = markers.container, markers.listContent, markers.quotes
		o.prefix = markers.prefix
		m.fence(meter, sl, strim, o)
		return true
	}
	return false
}

func (m *Mode) embeddedComment(meter work.Meter, o opening, markers strippedMarkers) bool {
	if markers.container != 0 && commentOpen(markers.rest) {
		m.markup(meter, markers.rest, o)
		return true
	}
	return false
}

func commentOpen(s string) bool {
	return strings.HasPrefix(strings.TrimLeft(s, " "), "<!--")
}

func (m *Mode) fence(meter work.Meter, l block.Line, trim string, o opening) {
	fence, ok := block.OpenFence(meter, l)
	if ok {
		fence.Container, fence.ListContent, fence.Quotes = o.container, o.listContent, o.quotes
		fence.Prefix = o.prefix
		m.Fence, m.Opener, m.Embedded = fence, l.Start+len(l.Text)-len(trim), o.embedded
	}
}

type strippedMarker struct {
	rest                           string
	container, listContent, quotes int
	ok                             bool
}

type strippedMarkers struct {
	rest                           string
	container, listContent, quotes int
	column                         int
	listEnds                       []int
	prefix                         []block.Prefix
}

func stripMarkers(text string, indent int) strippedMarkers {
	markers := strippedMarkers{rest: text}
	for {
		if markers.column < indent {
			if rest, cols := stripListColumns(markers.rest, indent-markers.column); cols > 0 {
				markers.rest = rest
				markers.container |= block.ContainerList
				markers.listContent += cols
				markers.column += cols
				markers.prefix = append(markers.prefix, block.Prefix{Columns: cols})
				continue
			}
		}
		m := stripMarker(markers.rest)
		if !m.ok {
			break
		}
		if m.container&block.ContainerQuote != 0 {
			preCols, preBytes := leadingIndent(markers.rest, markers.column)
			markers.column += preCols + quoteStepCols(markers.rest[preBytes:], markers.column+preCols)
			markers.container |= m.container
			markers.quotes += m.quotes
			markers.rest = m.rest
			markers.prefix = append(markers.prefix, block.Prefix{Quote: true})
			continue
		}
		markers.container |= m.container
		markers.listContent += m.listContent
		markers.column += m.listContent
		markers.listEnds = append(markers.listEnds, markers.column)
		markers.rest = m.rest
		markers.prefix = append(markers.prefix, block.Prefix{Columns: m.listContent})
	}
	return markers
}

func leadingIndent(s string, col int) (cols int, bytes int) {
	for bytes < len(s) {
		switch s[bytes] {
		case ' ':
			bytes++
			cols++
		case '\t':
			bytes++
			cols += 4 - (col+cols)%4
		default:
			return cols, bytes
		}
	}
	return cols, bytes
}

func quoteStepCols(s string, col int) int {
	preCols, preBytes := leadingIndent(s, col)
	s = s[preBytes:]
	if len(s) == 0 || s[0] != '>' {
		return 0
	}
	col += preCols
	cols := 1
	if len(s) > 1 {
		switch s[1] {
		case ' ':
			cols++
		case '\t':
			cols += 4 - (col+cols)%4
		}
	}
	return cols
}

func stripMarker(s string) strippedMarker {
	trim := strings.TrimLeft(s, " ")
	indent := len(s) - len(trim)
	if indent > 3 {
		return strippedMarker{}
	}
	if strings.HasPrefix(trim, ">") {
		return stripQuoteMarker(trim)
	}
	marker := 0
	if len(trim) > 0 {
		marker = markerEnd(trim)
	}
	if marker == 0 {
		return strippedMarker{}
	}
	rest := trim[marker:]
	if len(rest) > 0 && rest[0] != ' ' && rest[0] != '\t' {
		return strippedMarker{}
	}
	b, cols := consumePadding(rest, indent+marker)
	return strippedMarker{rest: rest[b:], container: block.ContainerList, listContent: indent + marker + cols, ok: true}
}

func stripQuoteMarker(trim string) strippedMarker {
	rest := trim[1:]
	if len(rest) > 0 && (rest[0] == ' ' || rest[0] == '\t') {
		rest = rest[1:]
	}
	return strippedMarker{rest: rest, container: block.ContainerQuote, quotes: 1, ok: true}
}

func stripListColumns(s string, cols int) (string, int) {
	consumed := 0
	for consumed < cols && len(s) > 0 {
		switch s[0] {
		case ' ':
			consumed++
		case '\t':
			consumed += 4 - consumed%4
		default:
			return s, consumed
		}
		s = s[1:]
	}
	return s, consumed
}

func consumePadding(s string, column int) (int, int) {
	consumed, cols := 0, 0
	for consumed < len(s) {
		switch s[consumed] {
		case ' ':
			consumed++
			cols++
		case '\t':
			consumed++
			cols += 4 - (column+cols)%4
		default:
			return consumed, cols
		}
		if cols >= 5 {
			return 1, 1
		}
	}
	return consumed, cols
}

func (m *Mode) markup(meter work.Meter, text string, o opening) {
	meter.Charge(8*len(text) + 8)
	m.HTML = grammar.HTMLClass([]byte(text))
	if m.HTML == 7 && !o.fresh {
		m.HTML = 0
	}
	if m.HTML != 0 && m.htmlClosed(text, false) {
		m.HTML = 0
	}
	m.Embedded = m.HTML != 0 && o.embedded
}

func (m *Mode) formula(trim string, math DisplayMath, o opening) {
	if math == nil || !o.fresh {
		return
	}
	m.Math, _ = math.Opens(trim)
	m.Embedded = m.Math != "" && o.embedded
}

func (m *Mode) consume(meter work.Meter, l block.Line, blank bool, math DisplayMath) Proof {
	switch {
	case m.Literal:
		m.Literal = false
	case m.Fence.Mark != 0:
		if m.Fence.Closes(meter, m.Fence.StripContainer(l)) {
			m.end()
			return FenceClose
		}
	case m.HTML != 0:
		if m.htmlClosed(l.Text, blank) {
			m.end()
			if blank {
				return Separator
			}
		}
	case m.Math != "":
		if math.Closes(strings.TrimLeft(l.Text, " "), m.Math) {
			m.end()
		}
	}
	return ""
}

func (m *Mode) end() {
	*m = Mode{Opener: m.Opener, Literal: m.Literal}
}

func (m *Mode) abandon(content bool) bool {
	if !content && m.Embedded && m.active() {
		m.end()
		return true
	}
	return false
}

func (m Mode) htmlClosed(line string, blank bool) bool {
	switch m.HTML {
	case 1:
		lower := strings.ToLower(line)
		for _, closeTag := range []string{"</script>", "</style>", "</textarea>", "</pre>"} {
			if strings.Contains(lower, closeTag) {
				return true
			}
		}
		return false
	case 2, 3, 4, 5:
		return strings.Contains(line, [...]string{2: "-->", 3: "?>", 4: ">", 5: "]]>"}[m.HTML])
	default:
		return blank
	}
}
