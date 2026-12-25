package inline

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/v2/ast"
	extast "github.com/yuin/goldmark/v2/extension/ast"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

type delimiters struct{}

func NewParser() parser.Extension {
	return delimiters{}
}

func Preceding(prefix []byte, r rune) rune {
	return preceding(prefix, r)
}

func Flanks(outside, inside rune) bool {
	return flanks(outside, inside)
}

func IsCJK(r rune) bool {
	return cjk(r)
}

func NewDelimiter(open, closeRun bool, n int, mark byte) *parser.Delimiter {
	return parser.NewDelimiter(open, closeRun, n, mark, processor(mark))
}

func (d delimiters) ParserOptions(*parser.Config) []parser.Option {
	return []parser.Option{parser.WithInlineParsers(util.Prioritized[parser.InlineParser](d, 499))}
}

func (delimiters) Trigger() []byte {
	return []byte{'*', '~'}
}

func (delimiters) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, segment := block.PeekLine()
	mark := line[0]
	n := 1
	for n < len(line) && line[n] == mark {
		n++
	}
	before := block.PrecedingCharacter()
	after := ' '
	if n < len(line) {
		after, _ = utf8.DecodeRune(line[n:])
	}
	value := text.NewSingleLineValueFromSegment(segment.WithStop(segment.Start+n), block.Decoder())
	block.Advance(n)
	if mark == '~' && n != 2 {
		return ast.NewText(value)
	}
	left := preceding(block.Source()[:segment.Start], before)
	open, closeRun := flanks(left, after), flanks(after, left)
	if !open && !closeRun {
		return ast.NewText(value)
	}
	node := parser.NewDelimiter(open, closeRun, n, mark, processor(mark))
	node.Value = value
	pc.PushDelimiter(node)
	return node
}

func preceding(prefix []byte, r rune) rune {
	if r >= 0xe0100 && r <= 0xe01ef {
		return '漢'
	}
	if r < 0xfe00 || r > 0xfe0e {
		return r
	}
	base, _ := utf8.DecodeLastRune(prefix[:len(prefix)-utf8.RuneLen(r)])
	if r == 0xfe01 && strings.ContainsRune("‘’“”", base) {
		return '「'
	}
	return base
}

func flanks(outside, inside rune) bool {
	if util.IsSpaceRune(inside) {
		return false
	}
	return !util.IsPunctRune(inside) || util.IsSpaceRune(outside) || util.IsPunctRune(outside) || cjk(outside) || cjk(inside)
}

func cjk(r rune) bool {
	if r < 0x1100 {
		return false
	}
	i := sort.Search(len(cjkWidth), func(i int) bool { return cjkWidth[i].last >= r })
	return i < len(cjkWidth) && cjkWidth[i].first <= r || unicode.Is(unicode.Hangul, r)
}

type processor byte

func (p processor) IsDelimiter(b byte) bool {
	return byte(p) == b
}

func (processor) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}

func (p processor) OnMatch(n int) ast.Node {
	if p == '~' {
		return extast.NewStrikethrough()
	}
	if n == 2 {
		return ast.NewStrong()
	}
	return ast.NewEmphasis()
}
