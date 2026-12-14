package inline

import (
	"bytes"
	"strings"
	"testing"

	"github.com/yuin/goldmark/v2/ast"
	"github.com/yuin/goldmark/v2/extension"
	"github.com/yuin/goldmark/v2/parser"
	"github.com/yuin/goldmark/v2/renderer/html"
	"github.com/yuin/goldmark/v2/text"
	"github.com/yuin/goldmark/v2/util"
)

func render(t testing.TB, p parser.Parser, markdown string) string {
	t.Helper()
	source := []byte(markdown)
	var buf bytes.Buffer
	r := html.New(html.WithExtensions(extension.NewStrikethroughHTMLRenderer()))
	if err := r.Render(&buf, source, p.Parse(source)); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func TestInline(t *testing.T) {
	p := parser.New(parser.WithExtensions(NewParser()))
	for _, pair := range [][2]string{
		{"**안녕**하세요", "<strong>안녕</strong>하세요"},
		{`**"안녕"**하세요`, "<strong>&quot;안녕&quot;</strong>하세요"},
		{"**(주)**삼성", "<strong>(주)</strong>삼성"},
		{"한국어**(주)**", "한국어<strong>(주)</strong>"},
		{"日本語**「重要」**です", "日本語<strong>「重要」</strong>です"},
		{"这是**“重点”**内容", "这是<strong>“重点”</strong>内容"},
		{"**안녕**, 세계", "<strong>안녕</strong>, 세계"},
		{`a**"b"**c`, "a**&quot;b&quot;**c"},
		{`__"안녕"__하세요`, "__&quot;안녕&quot;__하세요"},
		{"** 안녕**", "** 안녕**"},
		{"**안녕 **하세요", "**안녕 **하세요"},
		{"*한*글*국*", "<em>한</em>글<em>국</em>"},
		{"이것은 **굵게**입니다", "이것은 <strong>굵게</strong>입니다"},
		{"**“안녕”**", "<strong>“안녕”</strong>"},
		{"**안녕**😀", "<strong>안녕</strong>😀"},
		{"100~200", "100~200"},
		{"100~200 그리고 300~400", "100~200 그리고 300~400"},
		{"1~2시간 걸립니다", "1~2시간 걸립니다"},
		{"~10% 증가", "~10% 증가"},
		{"~/path/to/file and ~/other", "~/path/to/file and ~/other"},
		{"A ~ B", "A ~ B"},
		{"~~취소선~~", "<del>취소선</del>"},
		{"~~취소~~선", "<del>취소</del>선"},
		{"가격은 ~~100~~ 200", "가격은 <del>100</del> 200"},
		{"~~ a ~~", "~~ a ~~"},
		{"x ~~~code~~~", "x ~~~code~~~"},
		{"~~미닫힘 ...", "~~미닫힘 ..."},
		{"~one~", "~one~"},
		{"5~~10", "5~~10"},
		{"～ 100～200", "～ 100～200"},
		{"*foo (*bar*) baz*", "<em>foo (<em>bar</em>) baz</em>"},
		{"한*(말)*글", "한<em>(말)</em>글"},
		{"한~~(말)~~글", "한<del>(말)</del>글"},
		{"~~x~ ~y~~", "<del>x~ ~y</del>"},
		{"a*😀*b", "a*😀*b"},
		{"a*「字」*b", "a<em>「字」</em>b"},
		{"漢\U000e0100*(字)*", "漢\U000e0100<em>(字)</em>"},
		{"漢\ufe00*(字)*", "漢\ufe00<em>(字)</em>"},
		{"`~~one~~`", "<code>~~one~~</code>"},
	} {
		if got := render(t, p, pair[0]); got != "<p>"+pair[1]+"</p>\n" {
			t.Errorf("%q: got %q, want paragraph containing %q", pair[0], got, pair[1])
		}
	}
	if got := render(t, p, "~~~code~~~"); got != "<pre><code class=\"language-code~~~\"></code></pre>\n" {
		t.Errorf("fence: %q", got)
	}
}

func TestCommonMarkEmphasis(t *testing.T) {
	stock, amended := parser.New(), parser.New(parser.WithExtensions(NewParser()))
	for _, source := range []string{
		"the *orchard **gate** swung* shut",
		"un**fold**ing the *map*",
		"west***wind***east",
		"*mist**below* the valley",
		"two **loose* threads",
		"oak*(leaf)*bud",
		"** pale stars **",
		`a\*spark* in **glass**`,
		"**read [*this*](guide) first**",
		"an _inner **ring**_ and `*wax*`",
	} {
		if got, want := render(t, amended, source), render(t, stock, source); got != want {
			t.Errorf("%q: got %q, stock %q", source, got, want)
		}
	}
}

func FuzzUnmarked(f *testing.F) {
	for _, source := range []string{"!hello!", "`code`", "[한](url)", "# 你好\n\n> test", "\\! &amp;", "\xff"} {
		f.Add(source)
	}
	f.Fuzz(func(t *testing.T, source string) {
		if strings.ContainsAny(source, "*_~") {
			t.Skip()
		}
		if got, want := render(t, parser.New(parser.WithExtensions(NewParser())), source), render(t, parser.New(), source); got != want {
			t.Errorf("%q: got %q, stock %q", source, got, want)
		}
	})
}

type countingParser struct {
	delimiters
	steps int
}

func (p *countingParser) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, _ := block.PeekLine()
	p.steps += len(line)
	return p.delimiters.Parse(parent, block, pc)
}

func TestRunWork(t *testing.T) {
	for _, mark := range []string{"*", "~"} {
		counter := new(countingParser)
		p := parser.New(parser.WithInlineParsers(util.Prioritized[parser.InlineParser](counter, 499)))
		source := "a" + strings.Repeat(mark, 10_000) + "b"
		if got := render(t, p, source); got != "<p>"+source+"</p>\n" {
			t.Errorf("lost literal %s run", mark)
		}
		if counter.steps < 10_000 || counter.steps > 2*len(source) {
			t.Errorf("%s run: %d candidate bytes", mark, counter.steps)
		}
	}
}
