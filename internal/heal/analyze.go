package heal

import (
	"bytes"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/util"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/inline"
	"github.com/gosuda/marksani/internal/work"
)

const (
	protected uint8 = iota
	literal
	delimiter
)

const MaxLinkCandidates = 8

type run struct {
	at, n int
	mark  byte
}

func (r run) end() int { return r.at + r.n }

type analysis struct {
	m                   work.Meter
	text                []byte
	state               []uint8
	end, escaped        int
	runs                []run
	bracket, tail, html int
	closers             string
}

func analyze(m work.Meter, text []byte, state []uint8) *analysis {
	a := &analysis{m: m, text: text, state: state, end: len(bytes.TrimRight(text, " \t\r\n"))}
	a.escaped = a.end
	if oddBackslashes(text, a.end) {
		a.escaped--
	}
	a.scanRuns()
	a.scanLink()
	a.scanHTML()
	return a
}

func (a *analysis) scanRuns() {
	for i := 0; i < a.end; {
		c := a.text[i]
		if bytes.IndexByte([]byte("*_~`"), c) < 0 || oddBackslashes(a.text, i) {
			i++
			continue
		}
		n := 1
		for i+n < a.end && a.text[i+n] == c {
			n++
		}
		a.runs = append(a.runs, run{at: i, n: n, mark: c})
		i += n
	}
}

func (a *analysis) all(r run, want ...uint8) bool {
	for _, s := range a.state[r.at:r.end()] {
		if bytes.IndexByte(want, s) < 0 {
			return false
		}
	}
	return true
}

func (a *analysis) literalAt(i int, c byte) bool {
	return i < a.end && a.text[i] == c && a.state[i] == literal && !oddBackslashes(a.text, i)
}

func (a *analysis) scanLink() {
	a.bracket, a.tail = a.end, a.end
	var open []int
	examined := 0
	for i := 0; i < a.end && examined < MaxLinkCandidates; i++ {
		switch {
		case a.literalAt(i, '['):
			open = append(open, i)
		case a.literalAt(i, ']') && len(open) > 0:
			start := open[len(open)-1]
			open = open[:len(open)-1]
			if !a.literalAt(i+1, '(') {
				continue
			}
			examined++
			if a.pendingAt(start, i) {
				return
			}
		}
	}
}

func (a *analysis) pendingAt(open, shut int) bool {
	_, closers, ok := scanTail(a.text[:a.end], shut+1)
	if !ok || closers == "" {
		return false
	}
	image := open > 0 && a.literalAt(open-1, '!')
	if !image && len(bytes.TrimSpace(a.text[open+1:shut])) == 0 {
		return false
	}
	a.bracket, a.tail, a.closers = open, shut+1, closers
	if image {
		a.bracket--
	}
	return true
}

func (a *analysis) scanHTML() {
	a.html = a.end
	closed := bytes.LastIndexByte(a.text[:a.end], '>')
	for i := range a.tail {
		if i > closed && a.literalAt(i, '<') && i+1 < a.end && opensMarkup(a.text[i+1]) {
			a.html = i
			return
		}
	}
}

func opensMarkup(c byte) bool {
	return c == '/' || c == '!' || c == '?' || util.IsAlphaNumeric(c) && !util.IsNumeric(c)
}

func (a *analysis) before(at int) rune {
	if at == 0 {
		return '\n'
	}
	r, _ := utf8.DecodeLastRune(a.text[:at])
	return inline.Neighbor(a.text[:at], r)
}

func (a *analysis) after(at int) rune {
	if at >= len(a.text) {
		return '\n'
	}
	r, _ := utf8.DecodeRune(a.text[at:])
	return r
}

func (a *analysis) flanking(r run) (open, shut bool) {
	before, after := a.before(r.at), a.after(r.end())
	left, right := inline.Flanks(before, after), inline.Flanks(after, before)
	if r.mark != '_' {
		return left, right
	}
	return left && (!right || util.IsPunctRune(before)), right && (!left || util.IsPunctRune(after))
}

func legalLength(r run) bool {
	if r.mark == '~' {
		return r.n == 2
	}
	return r.mark != '`' && r.n <= 3
}

func (a *analysis) boundary(r run) bool {
	before := a.before(r.at)
	return util.IsSpaceRune(before) || util.IsPunctRune(before) || r.mark == '*' && inline.CJK(before)
}

func (a *analysis) rest(r run) []byte {
	rest := a.text[r.end():a.end]
	if i := bytes.IndexAny(rest, " \t\r\n"); i >= 0 {
		rest = rest[:i]
	}
	return rest
}

func (a *analysis) token(r run) []byte {
	start := bytes.LastIndexAny(a.text[:r.at], " \t\r\n") + 1
	return a.text[start : r.end()+len(a.rest(r))]
}

func pathLike(token []byte) bool {
	if bytes.IndexByte(token, '/') >= 0 {
		return true
	}
	dot := bytes.LastIndexByte(token, '.')
	next, _ := utf8.DecodeRune(token[dot+1:])
	return dot >= 0 && unicode.IsLetter(next)
}

func (a *analysis) glob(r run) bool {
	before, after := a.before(r.at), a.after(r.end())
	if bytes.ContainsRune([]byte("./?{"), after) {
		return true
	}
	attached := bytes.ContainsRune([]byte("*_-"), after) || bytes.ContainsRune([]byte("*_-"), before)
	return attached && pathLike(a.token(r))
}

func (a *analysis) identifier(r run) bool {
	rest := a.rest(r)
	inner := bytes.IndexByte(rest, '_')
	if r.mark != '_' || inner < 0 {
		return false
	}
	tail := bytes.TrimLeft(rest[inner:], "_")
	next, _ := utf8.DecodeRune(tail)
	prev, _ := utf8.DecodeLastRune(rest[:inner])
	lone := len(rest)-inner-len(tail) == 1
	return alnum(next) && (lone || alnum(prev))
}

func alnum(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func (a *analysis) arithmetic(r run) bool {
	if bytes.ContainsRune([]byte(")]}"), a.before(r.at)) {
		return true
	}
	left := bytes.TrimRight(a.text[:r.at], " \t")
	last, _ := utf8.DecodeLastRune(left)
	next := bytes.TrimLeft(a.text[r.end():a.end], " \t")
	first, _ := utf8.DecodeRune(next)
	return unicode.IsDigit(last) && unicode.IsDigit(first)
}

func (a *analysis) extendsEscape(r run) bool {
	return r.at > 0 && a.text[r.at-1] == r.mark && oddBackslashes(a.text, r.at-1)
}

func (a *analysis) lastSubstance(limit int) int {
	return bytes.LastIndexFunc(a.text[:limit], func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) })
}

func (a *analysis) opener(r run, substance int) bool {
	if !legalLength(r) || r.end() > substance {
		return false
	}
	open, _ := a.flanking(r)
	return open && a.boundary(r) && !a.glob(r) && !a.arithmetic(r) && !a.extendsEscape(r) && !a.identifier(r)
}

func (a *analysis) codeFix() (fix, bool) {
	for i, r := range a.runs {
		if r.mark == '`' && a.all(r, literal) && r.at < a.tail {
			return a.closeCode(r, a.runs[i+1:])
		}
	}
	return fix{}, false
}

func (a *analysis) closeCode(open run, later []run) (fix, bool) {
	body, have := a.end, 0
	if len(later) > 0 {
		last := later[len(later)-1]
		if last.mark == '`' && last.end() == a.end && last.n < open.n && a.all(last, literal) {
			body, have = last.at, last.n
		}
	}
	if len(bytes.TrimSpace(a.text[open.end():body])) == 0 {
		return fix{}, false
	}
	closer := bytes.Repeat([]byte{'`'}, open.n-have)
	if a.fences(closer) {
		return fix{}, false
	}
	return fix{closer: string(closer), grade: High, rule: RuleCode, kind: Code, open: open}, true
}

func (a *analysis) fences(closer []byte) bool {
	line := a.text[bytes.LastIndexByte(a.text[:a.end], '\n')+1 : a.end]
	if !bytes.HasPrefix(bytes.TrimLeft(line, " \t"), []byte("``")) {
		return false
	}
	_, fence := block.OpenFence(a.m, block.Line{Text: string(line) + string(closer)})
	return fence
}

func (a *analysis) linkFix() (fix, bool) {
	if a.bracket == a.end {
		return fix{}, false
	}
	kind, width := Link, 1
	if a.text[a.bracket] == '!' {
		kind, width = Image, 2
	}
	return fix{closer: a.closers, grade: Medium, rule: RuleLink, kind: kind, open: run{at: a.bracket, n: width}}, true
}

func emphasisKind(mark byte) Kind {
	if mark == '~' {
		return Strike
	}
	return Emphasis
}

func emphasisFix(open run, n int) fix {
	return fix{closer: string(bytes.Repeat([]byte{open.mark}, n)), grade: High, rule: RuleEmphasis, kind: emphasisKind(open.mark), open: open}
}

func (a *analysis) trailingShut() (int, bool) {
	last := len(a.runs) - 1
	if last < 0 || a.runs[last].end() != a.escaped {
		return 0, false
	}
	t := a.runs[last]
	_, shut := a.flanking(t)
	return last, shut && a.all(t, literal, delimiter) && (t.mark != '~' || !unicode.IsDigit(a.before(t.at)))
}

func (a *analysis) halfFix() (fix, bool) {
	last, ok := a.trailingShut()
	if !ok {
		return fix{}, false
	}
	t := a.runs[last]
	for i := last - 1; i >= 0; i-- {
		if o := a.runs[i]; o.mark == t.mark {
			if o.n <= t.n || !a.opener(o, a.lastSubstance(t.at)) || !a.all(o, literal, delimiter) {
				break
			}
			f := emphasisFix(o, o.n-t.n)
			f.half = &t
			return f, true
		}
	}
	return fix{}, false
}

func (a *analysis) openers(limit int) []run {
	substance := a.lastSubstance(a.escaped)
	var out []run
	for _, r := range a.runs {
		if r.at < limit && a.all(r, literal) && a.opener(r, substance) {
			out = append(out, r)
		}
	}
	return out
}

func (a *analysis) rivals(limit int) map[run]int {
	count := map[run]int{}
	for _, q := range a.runs {
		if q.at < limit && a.all(q, literal) {
			if open, shut := a.flanking(q); open || shut {
				count[run{mark: q.mark, n: q.n}]++
			}
		}
	}
	return count
}

func (a *analysis) competing(openers []run, limit int) (kept, dropped []run) {
	count, ambiguous := a.rivals(limit), map[byte]bool{}
	for _, r := range openers {
		itself := 0
		if a.all(r, literal) {
			itself = 1
		}
		ambiguous[r.mark] = ambiguous[r.mark] || count[run{mark: r.mark, n: r.n}] > itself
	}
	for _, r := range openers {
		if ambiguous[r.mark] {
			dropped = append(dropped, r)
		} else {
			kept = append(kept, r)
		}
	}
	return kept, dropped
}
