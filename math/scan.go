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
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "\t") {
			matches = scanInline(matches, source, start, pos)
			pos, start = next, next
			continue
		}
		marker, info := fenceMarker(line)
		if marker == "" || marker[0] == '`' && strings.Contains(info, "`") {
			pos = next
			continue
		}
		matches = scanInline(matches, source, start, pos)
		bodyEnd, end, open := fenceEnd(source, next, marker)
		if info == "math" {
			matches = append(matches, Match{Span{pos, end}, Span{next, bodyEnd}, true, open})
		}
		pos, start = end, end
	}
	return scanInline(matches, source, start, len(source))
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

func scanInline(matches []Match, source string, pos, end int) []Match {
	for pos < end {
		if source[pos] == '`' {
			pos = skipCode(source[:end], pos)
			continue
		}
		d, ok := opening(source[pos:end])
		if !ok {
			if source[pos] == '\\' {
				pos++
			}
			pos++
			continue
		}
		start := pos + len(d.open)
		stop := closing(source[:end], start, d.close)
		m := Match{Span{pos, stop}, Span{start, stop}, d.display, stop == end}
		if !m.Open {
			m.Span.End += len(d.close)
		}
		if m.Open || strings.TrimSpace(source[start:stop]) != "" {
			matches = append(matches, m)
		}
		pos = m.Span.End
	}
	return matches
}

func skipCode(source string, pos int) int {
	n := runLength(source[pos:])
	pos += n
	for pos < len(source) {
		i := strings.IndexByte(source[pos:], '`')
		if i < 0 {
			return len(source)
		}
		pos += i
		width := runLength(source[pos:])
		pos += width
		if width == n {
			break
		}
	}
	return pos
}

func opening(source string) (delimiter, bool) {
	for _, d := range delimiters {
		if !strings.HasPrefix(source, d.open) {
			continue
		}
		first, _ := utf8.DecodeRuneInString(source[1:])
		if d.open == "$" && (len(source) == 1 || unicode.IsSpace(first)) {
			break
		}
		return d, true
	}
	return delimiter{}, false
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

func currencySafe(source string, i int) bool {
	before, _ := utf8.DecodeLastRuneInString(source[:i])
	after, _ := utf8.DecodeRuneInString(source[i+1:])
	return !unicode.IsSpace(before) && !unicode.IsDigit(after)
}
