package math

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type Match struct {
	Span, Body    Span
	Display, Open bool
}

type delimiter struct {
	open, close string
	display     bool
}

var delimiters = [...]delimiter{{"$$", "$$", true}, {"$", "$", false}, {`\(`, `\)`, false}, {`\[`, `\]`, true}}

func Scan(source string) []Match {
	var matches []Match
	start := 0
	for pos := 0; pos < len(source); {
		line, next := nextLine(source, pos)
		if strings.TrimSpace(line) == "" {
			matches = scanParagraph(matches, source, start, pos)
			pos, start = next, next
			continue
		}
		marker, info := fenceMarker(line)
		if marker == "" || marker[0] == '`' && strings.Contains(info, "`") {
			pos = next
			continue
		}
		matches = scanParagraph(matches, source, start, pos)
		bodyEnd, end, open := fenceEnd(source, next, marker)
		if info == "math" {
			matches = append(matches, Match{Span{pos, end}, Span{next, bodyEnd}, true, open})
		}
		pos, start = end, end
	}
	return scanParagraph(matches, source, start, len(source))
}

func nextLine(source string, pos int) (string, int) {
	offset := strings.IndexAny(source[pos:], "\r\n")
	if offset < 0 {
		return source[pos:], len(source)
	}
	end := pos + offset
	next := end + 1
	if strings.HasPrefix(source[end:], "\r\n") {
		next++
	}
	return source[pos:end], next
}

func fenceMarker(line string) (string, string) {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 || len(trimmed) < 3 || trimmed[0] != '`' && trimmed[0] != '~' {
		return "", ""
	}
	n := runLength(trimmed)
	if n < 3 {
		return "", ""
	}
	return trimmed[:n], strings.TrimSpace(trimmed[n:])
}

func runLength(s string) int {
	n := 1
	for n < len(s) && s[n] == s[0] {
		n++
	}
	return n
}

func fenceEnd(source string, pos int, marker string) (int, int, bool) {
	for pos < len(source) {
		line, next := nextLine(source, pos)
		close, rest := fenceMarker(line)
		if rest == "" && strings.HasPrefix(close, marker) {
			return pos, next, false
		}
		pos = next
	}
	return pos, pos, true
}

func scanParagraph(matches []Match, source string, pos, end int) []Match {
	source = source[:end]
	for indentedCode(source[pos:]) {
		_, pos = nextLine(source, pos)
	}
	// Both openers and closers must fit in the same stretch of prose.
	var closers codeSpans
	for i := pos; i < end; {
		switch source[i] {
		case '\\':
			i += 2
		case '`':
			next, matched := closers.skip(source, i)
			if matched {
				matches = scanProse(matches, source, pos, i)
				pos = next
			}
			i = next
		default:
			i++
		}
	}
	return scanProse(matches, source, pos, end)
}

func indentedCode(source string) bool {
	// A tab in the first four columns reaches the first tab stop.
	trimmed := strings.TrimLeft(source, " ")
	return len(source)-len(trimmed) >= 4 || strings.HasPrefix(trimmed, "\t")
}

func scanProse(matches []Match, source string, pos, end int) []Match {
	beforeCode := end < len(source)
	source = source[:end]
	for pos < end {
		d, ok := opening(source[pos:])
		if !ok {
			if source[pos] == '\\' {
				pos++
			}
			pos++
			continue
		}
		m, next, keep := scanFormula(source, pos, d)
		if keep && (!beforeCode || !m.Open) {
			matches = append(matches, m)
		}
		pos = next
	}
	return matches
}

type codeSpans map[int][]int

func (spans *codeSpans) skip(source string, pos int) (int, bool) {
	width := runLength(source[pos:])
	end := pos + width
	if *spans == nil {
		*spans = codeClosers(source, end)
	}
	runs := (*spans)[width]
	for i, close := range runs {
		if close > end {
			(*spans)[width] = runs[i+1:]
			return close, true
		}
	}
	delete(*spans, width)
	return end, false
}

func codeClosers(source string, pos int) codeSpans {
	spans := make(codeSpans)
	for pos < len(source) {
		offset := strings.IndexByte(source[pos:], '`')
		if offset < 0 {
			break
		}
		pos += offset
		width := runLength(source[pos:])
		pos += width
		spans[width] = append(spans[width], pos)
	}
	return spans
}

func opening(source string) (delimiter, bool) {
	for _, d := range delimiters {
		if !strings.HasPrefix(source, d.open) {
			continue
		}
		first, _ := utf8.DecodeRuneInString(source[1:])
		if d.open == "$" && (len(source) == 1 || unicode.IsSpace(first) || first == '(' || first == '{') {
			break
		}
		return d, true
	}
	return delimiter{}, false
}

func scanFormula(source string, pos int, d delimiter) (Match, int, bool) {
	start := pos + len(d.open)
	first, _ := utf8.DecodeRuneInString(source[start:])
	if d.open == "$" && unicode.IsDigit(first) {
		return scanPriceOrFormula(source, pos)
	}
	stop, restart := closing(source, start, d.close)
	if restart {
		return Match{}, stop, false
	}
	m := Match{Span{pos, stop}, Span{start, stop}, d.display, stop == len(source)}
	if m.Open {
		return m, stop, true
	}
	m.Span.End += len(d.close)
	body := source[start:stop]
	keep := strings.TrimSpace(body) != "" && (d.open != "$" || !shellName(body))
	return m, m.Span.End, keep
}

func scanPriceOrFormula(source string, pos int) (Match, int, bool) {
	start := pos + 1
	stop := nextInlineDollar(source, start)
	if stop < 0 || spaceBefore(source, stop) {
		return Match{}, start, false
	}
	body := source[start:stop]
	if numericProseBoundary(body) {
		return Match{}, stop, false
	}
	keep := body == "0" || strings.ContainsAny(body, `\^_=+-*/<>`)
	if currencySafe(source, stop) {
		return Match{Span: Span{pos, stop + 1}, Body: Span{start, stop}}, stop + 1, keep
	}
	if keep {
		return Match{}, stop + 1, false
	}
	return Match{}, stop, false
}

func numericProseBoundary(body string) bool {
	before, _ := utf8.DecodeLastRuneInString(body)
	return (before == ':' || before == '：' || unicode.Is(unicode.Ps, before)) && !strings.Contains(body, `\`)
}

func nextInlineDollar(source string, start int) int {
	for i := start; i < len(source); i++ {
		switch source[i] {
		case '\\':
			if i+1 < len(source) && source[i+1] != '\n' && source[i+1] != '\r' {
				i++
			}
		case '`', '\r', '\n':
			return -1
		case '$':
			return i
		}
	}
	return -1
}

func closing(source string, start int, close string) (int, bool) {
	// A dollar after whitespace may open a new formula. For an attached
	// invalid closer like $x$3, wait for the next unescaped dollar.
	invalidDollar := false
	for i := start; i < len(source); i++ {
		if strings.HasPrefix(source[i:], close) {
			if invalidDollar || close != "$" || currencySafe(source, i) {
				return i, invalidDollar
			}
			if _, ok := opening(source[i:]); ok && spaceBefore(source, i) {
				return i, true
			}
			invalidDollar = true
		}
		if source[i] == '\\' {
			i++
		}
	}
	return len(source), false
}

func shellName(body string) bool {
	return len(body) > 1 && strings.Trim(body, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") == ""
}

func spaceBefore(source string, i int) bool {
	before, _ := utf8.DecodeLastRuneInString(source[:i])
	return unicode.IsSpace(before)
}

func currencySafe(source string, i int) bool {
	after, _ := utf8.DecodeRuneInString(source[i+1:])
	return !spaceBefore(source, i) && !unicode.IsDigit(after) && !unicode.IsLetter(after)
}
