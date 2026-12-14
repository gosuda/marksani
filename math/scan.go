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
	line, _, more := strings.Cut(source[pos:], "\n")
	end := pos + len(line)
	if more {
		end++
	}
	return strings.TrimSuffix(line, "\r"), end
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
	for strings.HasPrefix(source[pos:], "    ") || strings.HasPrefix(source[pos:], "\t") {
		_, pos = nextLine(source, pos)
	}
	var closers codeSpans
	for pos < end {
		if source[pos] == '`' {
			pos = closers.skip(source, pos)
			continue
		}
		d, ok := opening(source[pos:])
		if !ok {
			if source[pos] == '\\' {
				pos++
			}
			pos++
			continue
		}
		m, next, keep := scanFormula(source, pos, d)
		if keep {
			matches = append(matches, m)
		}
		pos = next
	}
	return matches
}

type codeSpans map[int][]int

func (spans *codeSpans) skip(source string, pos int) int {
	width := runLength(source[pos:])
	end := pos + width
	if *spans == nil {
		*spans = codeClosers(source, end)
	}
	runs := (*spans)[width]
	for i, close := range runs {
		if close > end {
			(*spans)[width] = runs[i+1:]
			return close
		}
	}
	delete(*spans, width)
	return end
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
	stop := closing(source, start, d.close)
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
	for i := start; i < len(source) && source[i] != '\n'; i++ {
		switch source[i] {
		case '\\':
			if i+1 < len(source) && source[i+1] != '\n' {
				i++
			}
		case '`':
			return -1
		case '$':
			return i
		}
	}
	return -1
}

func closing(source string, start int, close string) int {
	for i := start; i < len(source); i++ {
		if strings.HasPrefix(source[i:], close) && (close != "$" || currencySafe(source, i)) {
			return i
		}
		if source[i] == '\\' {
			i++
		}
	}
	return len(source)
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
