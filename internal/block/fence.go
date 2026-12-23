package block

import (
	"strings"

	"github.com/gosuda/marksani/internal/work"
)

const MaxDiagramBytes = 16 << 10

type Line struct {
	Text                              string
	Start, Column, Container, Padding int
	Partial                           bool
}

type Span struct{ Start, End int }

const (
	ContainerQuote = 1
	ContainerList  = 2
)

type Prefix struct {
	Quote   bool
	Columns int
}

type Fence struct {
	Mark                      byte
	Length, Indent, Container int
	ListContent, Quotes       int
	Prefix                    []Prefix
	Info                      string
	Split                     bool
	start                     int
}

func (l Line) content() string {
	return strings.TrimSuffix(l.Text, "\r")
}

func (l Line) indentation(limit int) (int, int) {
	i, width := 0, 0
	for i < len(l.Text) && width < limit {
		switch l.Text[i] {
		case ' ':
			width++
		case '\t':
			width += 4 - (l.Column+width)%4
		default:
			return i, width
		}
		i++
	}
	return i, width
}

func marks(text string, mark byte) int {
	n := 0
	for n < len(text) && text[n] == mark {
		n++
	}
	return n
}

func OpenFence(m work.Meter, l Line) (Fence, bool) {
	if l.Partial || !m.Charge(4*len(l.Text)+1) {
		return Fence{}, false
	}
	text := l.content()
	i, indent := l.indentation(4)
	if indent >= 4 || i == len(text) {
		return Fence{}, false
	}
	mark := text[i]
	if mark != '`' && mark != '~' {
		return Fence{}, false
	}
	n := marks(text[i:], mark)
	info := strings.Trim(text[i+n:], " \t")
	if n < 3 || invalidInfo(mark, info) {
		return Fence{}, false
	}
	return Fence{Mark: mark, Length: n, Indent: indent, Container: l.Container, Info: info, start: l.Start}, true
}

func invalidInfo(mark byte, info string) bool {
	return mark == '`' && strings.Contains(info, "`")
}

func (f Fence) Closes(m work.Meter, l Line) bool {
	if l.Partial || f.Length < 3 || f.Container != l.Container || !m.Charge(2*len(l.Text)+1) {
		return false
	}
	text := l.content()
	i, width := l.indentation(4)
	n := marks(text[i:], f.Mark)
	return width < 4 && n >= f.Length && strings.Trim(text[i+n:], " \t") == ""
}

// StripContainer returns l with the textual prefixes of f's containers
// removed, adjusting Start and Column to the first remaining byte.
// At most Quotes quote markers are removed, so code lines starting with `>` keep them;
// each marker is preceded by at most three columns of indentation and
// followed by at most one space or tab. List indentation is then stripped
// by up to ListContent columns.
func (f Fence) StripContainer(l Line) Line {
	if len(f.Prefix) > 0 {
		for _, step := range f.Prefix {
			if step.Quote {
				l = stripQuoteMarkers(l, 1)
			} else {
				i, width := l.indentation(step.Columns)
				l.Text = l.Text[i:]
				l.Start += i
				l.Column += width
			}
		}
	} else {
		if f.Container&ContainerQuote != 0 {
			l = stripQuoteMarkers(l, f.Quotes)
		}
		if f.Container&ContainerList != 0 && f.ListContent > 0 {
			i, width := l.indentation(f.ListContent)
			l.Text = l.Text[i:]
			l.Start += i
			l.Column += width
		}
	}
	l.Container = f.Container
	return l
}

func stripQuoteMarkers(l Line, count int) Line {
	for n := 0; n < count; n++ {
		i, width := l.indentation(3)
		text := l.content()
		if width > 3 || i >= len(text) || text[i] != '>' {
			break
		}
		l.Text = l.Text[i+1:]
		l.Start += i + 1
		l.Column += width + 1
		if len(l.Text) > 0 {
			l = consumeQuotePad(l)
		}
	}
	return l
}

func consumeQuotePad(l Line) Line {
	if len(l.Text) == 0 {
		return l
	}
	b := l.Text[0]
	if b != ' ' && b != '\t' {
		return l
	}
	pad := quotePadColumns(b, l.Column)
	if b == '\t' {
		l.Padding += pad - 1
	}
	l.Column += pad
	l.Text = l.Text[1:]
	l.Start++
	return l
}

func quotePadColumns(b byte, column int) int {
	switch b {
	case '\t':
		return 4 - column%4
	case ' ':
		return 1
	default:
		return 0
	}
}

func (f Fence) Diagram(m work.Meter, l Line) bool {
	if f.Split || !f.Closes(m, l) || l.Start-f.start+len(l.content()) > MaxDiagramBytes {
		return false
	}
	lang, _, _ := strings.Cut(f.Info, " ")
	lang, _, _ = strings.Cut(lang, "\t")
	return lang == "mermaid" || lang == "d2"
}

func (f Fence) Body(l Line) (Span, int) {
	i, width := l.indentation(f.Indent)
	return Span{Start: l.Start + i, End: l.Start + len(l.content())}, max(0, width-f.Indent)
}

func (f Fence) MayClose(m work.Meter, l Line) bool {
	if !l.Partial || f.Container != l.Container || !m.Charge(2*len(l.Text)+1) {
		return false
	}
	text := l.content()
	i, width := l.indentation(4)
	n := marks(text[i:], f.Mark)
	rest := text[i+n:]
	return width < 4 && n > 0 && strings.Trim(rest, " \t") == "" && (n >= f.Length || rest == "")
}
