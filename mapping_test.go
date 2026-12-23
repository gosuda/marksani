package marksani_test

import (
	"html"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func sourceOf(src string, r marksani.Run) string {
	if r.Body == nil {
		return src[r.Span.Start:r.Span.End]
	}
	var body strings.Builder
	for _, s := range r.Body {
		body.WriteString(src[s.Start:s.End])
	}
	return body.String()
}

func isASCIIPunct(c byte) bool {
	return strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", rune(c))
}

func isDigitByte(c byte) bool {
	return c >= '0' && c <= '9'
}

func isHexByte(c byte) bool {
	return isDigitByte(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func isAlphaNumByte(c byte) bool {
	return isDigitByte(c) || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isReplacedASCIIControl(c byte) bool {
	return c != '\t' && c != '\n' && (unicode.IsControl(rune(c)) || unicode.Is(unicode.Bidi_Control, rune(c)))
}

func isLetterByte(c byte) bool {
	return unicode.IsLetter(rune(c))
}

func hexEntityValid(body string) bool {
	if len(body) <= 2 || len(body) > 8 {
		return false
	}
	for i := 2; i < len(body); i++ {
		if !isHexByte(body[i]) {
			return false
		}
	}
	return true
}

func decimalEntityValid(body string) bool {
	if len(body) <= 1 || len(body) > 8 || body[0] != '#' {
		return false
	}
	for i := 1; i < len(body); i++ {
		if !isDigitByte(body[i]) {
			return false
		}
	}
	return true
}

func numericEntityValid(body string) bool {
	if len(body) > 1 && body[0] == '#' && (body[1] == 'x' || body[1] == 'X') {
		return hexEntityValid(body)
	}
	return decimalEntityValid(body)
}

func entityBodyValid(body string) bool {
	if len(body) > 1 && body[0] == '#' {
		return numericEntityValid(body)
	}
	if len(body) < 2 {
		return false
	}
	for i := 0; i < len(body); i++ {
		if i == 0 {
			if !isLetterByte(body[i]) {
				return false
			}
		} else if !isAlphaNumByte(body[i]) {
			return false
		}
	}
	return true
}

func decodeEntity(raw string) (string, int, bool) {
	semi := strings.IndexByte(raw, ';')
	if semi < 2 || semi > 34 {
		return "", 0, false
	}
	token := raw[:semi+1]
	body := token[1:semi]
	if !entityBodyValid(body) {
		return "", 0, false
	}
	decoded := html.UnescapeString(token)
	if decoded == token {
		return "", 0, false
	}
	if body[0] != '#' && body != "semi" && strings.Contains(decoded, ";") {
		return "", 0, false
	}
	return decoded, semi + 1, true
}

func sanitizeDecodedEntity(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for _, r := range s {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			out.WriteRune(utf8.RuneError)
		} else {
			out.WriteRune(r)
		}
	}
	return out.String()
}

func decodeSourceUnit(raw string, literal bool) (text string, consumed int) {
	if len(raw) == 0 {
		return "", 0
	}
	if raw[0] < utf8.RuneSelf {
		text, consumed, _ := decodeASCIIUnit(raw, literal)
		return text, consumed
	}
	return decodeRuneUnit(raw)
}

func decodeASCIIUnit(raw string, literal bool) (text string, consumed int, handled bool) {
	if len(raw) == 0 || raw[0] >= utf8.RuneSelf {
		return "", 0, false
	}
	if raw[0] == '\r' {
		if len(raw) > 1 && raw[1] == '\n' {
			return "\n", 2, true
		}
		return "\n", 1, true
	}
	if text, consumed, handled := decodeEscapeOrEntityUnit(raw, literal); handled {
		return text, consumed, true
	}
	c := raw[0]
	if isReplacedASCIIControl(c) {
		return string(utf8.RuneError), 1, true
	}
	return raw[:1], 1, true
}

func decodeEscapeOrEntityUnit(raw string, literal bool) (text string, consumed int, handled bool) {
	if len(raw) == 0 {
		return "", 0, false
	}
	switch raw[0] {
	case '\\':
		if !literal && len(raw) > 1 && isASCIIPunct(raw[1]) {
			return raw[1:2], 2, true
		}
	case '&':
		if !literal {
			if decoded, n, ok := decodeEntity(raw); ok {
				return sanitizeDecodedEntity(decoded), n, true
			}
		}
	}
	return "", 0, false
}

func decodeRuneUnit(raw string) (text string, consumed int) {
	if len(raw) == 0 {
		return "", 0
	}
	r, size := utf8.DecodeRuneInString(raw)
	if r == utf8.RuneError && size == 1 {
		return string(utf8.RuneError), invalidRunLength(raw)
	}
	if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
		return string(utf8.RuneError), size
	}
	return raw[:size], size
}

func invalidRunLength(raw string) int {
	n := 0
	for n < len(raw) {
		r, size := utf8.DecodeRuneInString(raw[n:])
		if r != utf8.RuneError || size != 1 {
			break
		}
		n++
	}
	return n
}

func decodeRunSource(raw string, literal bool) string {
	var out strings.Builder
	out.Grow(len(raw))
	for len(raw) > 0 {
		text, consumed := decodeSourceUnit(raw, literal)
		if consumed <= 0 {
			break
		}
		out.WriteString(text)
		raw = raw[consumed:]
	}
	return out.String()
}

func matchesDecodedText(raw, got string, literal bool) bool {
	want := decodeRunSource(raw, literal)
	if got == want {
		return true
	}
	wantLines := strings.SplitAfter(want, "\n")
	gotLines := strings.SplitAfter(got, "\n")
	if len(wantLines) != len(gotLines) {
		return false
	}
	for i := range wantLines {
		if !decodedLineMatches(wantLines[i], gotLines[i]) {
			return false
		}
	}
	return true
}

func decodedLineMatches(want, got string) bool {
	return matchLeading(want, got, 0, 0, make(map[[2]int]bool))
}

func matchLeading(want, got string, wi, gi int, failed map[[2]int]bool) bool {
	key := [2]int{wi, gi}
	if failed[key] {
		return false
	}
	result := matchLeadingInner(want, got, wi, gi, failed)
	if !result {
		failed[key] = true
	}
	return result
}

func matchLeadingInner(want, got string, wi, gi int, failed map[[2]int]bool) bool {
	for wi < len(want) && want[wi] == ' ' {
		if gi >= len(got) || got[gi] != ' ' {
			return false
		}
		wi++
		gi++
	}
	if wi < len(want) && want[wi] == '\t' {
		return matchTabAt(want, got, wi, gi, failed)
	}
	return want[wi:] == got[gi:]
}

func matchTabAt(want, got string, wi, gi int, failed map[[2]int]bool) bool {
	if gi < len(got) && got[gi] == '\t' && matchLeading(want, got, wi+1, gi+1, failed) {
		return true
	}
	for n := 1; n <= 4 && gi+n <= len(got) && got[gi+n-1] == ' '; n++ {
		if matchLeading(want, got, wi+1, gi+n, failed) {
			return true
		}
	}
	return false
}

func decodeCodeSpan(raw string) string {
	text := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(decodeRunSource(raw, true))
	if len(text) > 2 && text[0] == ' ' && text[len(text)-1] == ' ' && strings.TrimSpace(text) != "" {
		text = text[1 : len(text)-1]
	}
	return text
}

func isBreakCopy(raw string) bool {
	s := raw
	switch {
	case strings.HasSuffix(s, "\r\n"):
		s = s[:len(s)-2]
	case strings.HasSuffix(s, "\n"), strings.HasSuffix(s, "\r"):
		s = s[:len(s)-1]
	default:
		return false
	}
	s = strings.TrimSuffix(s, "\\")
	return strings.Trim(s, " \t") == ""
}

func checkMapping(t *testing.T, src string, blocks []marksani.Block) {
	t.Helper()
	checkMappingBlocks(t, src, blocks, false)
}

func checkMappingBlocks(t *testing.T, src string, blocks []marksani.Block, literal bool) {
	t.Helper()
	for _, b := range blocks {
		blockLiteral := literal || b.Kind == marksani.CodeBlock || b.Kind == marksani.Formula || b.Kind == marksani.Diagram || b.Kind == marksani.Literal
		for _, r := range b.Runs {
			requireRunMapping(t, src, b, r, blockLiteral)
		}
		checkMappingBlocks(t, src, b.Children, blockLiteral)
	}
}

func requireRunMapping(t *testing.T, src string, b marksani.Block, r marksani.Run, blockLiteral bool) {
	t.Helper()
	if !requireRunSpanInside(t, src, b, r) {
		return
	}
	raw := sourceOf(src, r)
	want, isBreakKind := expectedRunText(t, src, raw, r, blockLiteral)
	matched := r.Text == want
	if r.Kind == marksani.Text && !isBreakKind {
		matched = matchesDecodedText(raw, r.Text, blockLiteral)
	}
	if !matched {
		t.Errorf("%q: run %q in %s copies %q, want displayed %q", src, r.Text, b.Kind, raw, want)
	}
	if !utf8.ValidString(r.Text) {
		t.Errorf("%q: run text %q in %s is not valid UTF-8", src, r.Text, b.Kind)
	}
}

func requireRunSpanInside(t *testing.T, src string, b marksani.Block, r marksani.Run) bool {
	t.Helper()
	if r.Span.Start < 0 || r.Span.End < r.Span.Start || r.Span.End > len(src) {
		t.Errorf("%q: run %+v in %s has a span outside the source", src, r, b.Kind)
		return false
	}
	for _, s := range r.Body {
		if s.Start < r.Span.Start || s.End > r.Span.End || s.Start > s.End {
			t.Errorf("%q: run %+v in %s has a body range %+v outside its span", src, r, b.Kind, s)
		}
	}
	return true
}

func expectedRunText(t *testing.T, src, raw string, r marksani.Run, blockLiteral bool) (want string, isBreakKind bool) {
	t.Helper()
	switch r.Kind {
	case marksani.Text:
		return decodeRunSource(raw, blockLiteral), false
	case marksani.InlineFormula:
		return decodeRunSource(raw, true), false
	case marksani.InlineCode:
		return decodeCodeSpan(raw), false
	case marksani.SoftBreak, marksani.HardBreak:
		if !isBreakCopy(raw) {
			t.Errorf("%q: %s run copies %q, want its line ending or marker", src, r.Kind, raw)
		}
		return "\n", true
	case marksani.Image:
		return decodeRunSource(raw, blockLiteral), false
	default:
		return r.Text, false
	}
}

func FuzzRunsMapTheirSource(f *testing.F) {
	for _, seed := range []string{
		"- ~~~d2\r\n  a -> b\r\n  ~~~\r\n", "> $$\r\n> x\r\n> $$\r\n", "1. x\n\n   ~~~mermaid\n   graph\n   ~~~\n",
		"- [ ] **task\r\n", "| a |\r\n|---|\r\n| $x$ | y |\r\n", "![a](https://x.test/i.png", "<div>\r\n**x**\r\n</div>\r\n",
		"> a `b\r\n> c` d\r\n> e  \r\n> f\r\n", "| a | b |\n| c | d |\n| e | f |\n", "title $$y$$\r\n===\r\n",
		"[r] *x\r\n\r\n[r]: https://example.org\r\n", "~~~\r\ncode\r\n\r\n\tmore\r\n",
		"a &amp; &#65; &#x1F600; &copy; &unknown; \\* \\& \\\\\n", "a \xff\xfe\xc3\x28 b\r\rc\rd\n",
		"a\x00\x07\x1b[31m\u202e\u2060b\tt\n", "```\n&amp; \\* \xff\x00\n```\n", "`a\r\nb` &eacute;\n",
		"$$\r\nx &amp; \\alpha\r\n$$\r\n", "$x \\& y$ &#0; &#xD800; &#x110000;\n", "😀 𝄞 한국어\n",
		"> $a\n> b$\n", "- `a\n  b`\n", "**unclosed &amp; `code\r\n", "\r\r\n\r\n", "a\\\r\nb  \r\nc\n",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, src string) {
		var d delivery
		feedBlocks(t, &d, []byte(src))
		d.Preview()
		checkMapping(t, src, d.tail)
		d.Finish()
		checkMapping(t, src, d.sealed)
	})
}

func TestContainedFencesAreDiagrams(t *testing.T) {
	for _, src := range []string{
		"- ~~~d2\n  a -> b\n  ~~~\n", "> ~~~d2\r\n> a -> b\r\n> ~~~\r\n", "1. x\n\n   ~~~d2\n   a -> b\n   ~~~\n",
	} {
		blocks := allBlocks(blocksOf(t, []byte(src)))
		if last := blocks[len(blocks)-1]; last.Kind != marksani.Diagram || projectedText(last) != "a -> b\n" {
			t.Errorf("%q = %+v", src, last)
		}
	}
}
