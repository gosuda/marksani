package marksani_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func inlineParagraph(t *testing.T, src string) []marksani.Run {
	t.Helper()
	input := []byte(src)
	blocks := marksani.Blocks(input)
	clear(input)
	if len(blocks) == 0 || blocks[len(blocks)-1].Kind != marksani.Paragraph {
		t.Fatalf("no final paragraph for %q: %+v", src, blocks)
	}
	return blocks[len(blocks)-1].Runs
}

func TestInlineStylesStayInsideLinkLabel(t *testing.T) {
	const (
		src   = `[**keep *~~雪~~* tail**](https://例.test/文?q=1&amp;b=2 "a &amp; &#x202e; b") out`
		link  = "https://例.test/文?q=1&b=2"
		title = "a & � b"
	)
	want := []marksani.Run{
		{Kind: marksani.Text, Span: marksani.Span{Start: 3, End: 8}, Text: "keep ", Style: marksani.Strong, Link: link, Title: title},
		{Kind: marksani.Text, Span: marksani.Span{Start: 11, End: 14}, Text: "雪", Style: marksani.Strong | marksani.Emphasis | marksani.Strike, Link: link, Title: title},
		{Kind: marksani.Text, Span: marksani.Span{Start: 17, End: 22}, Text: " tail", Style: marksani.Strong, Link: link, Title: title},
		{Kind: marksani.Text, Span: marksani.Span{Start: len(src) - 4, End: len(src)}, Text: " out"},
	}
	if got := inlineParagraph(t, src); !slices.Equal(got, want) {
		t.Fatalf("nested label styles or boundaries changed: %+v, want %+v", got, want)
	}
}

func TestInlineDecodedUnitsSelectOriginalBytes(t *testing.T) {
	pieces := []struct{ source, visible string }{
		{"猫\xff\xfe", "猫�"},
		{`\*`, "*"},
		{"猫", "猫"},
		{"&amp;", "&"},
		{"&amp;", "&"},
		{"&#x2000B;", "𠀋"},
		{"&#27;", "�"},
		{"&#x9b;", "�"},
		{"&#x202E;", "�"},
		{"&NotEqualTilde;", "\u2242\u0338"},
		{`\&`, "&"},
		{"amp;", "amp;"},
		{`\\`, `\`},
		{"末", "末"},
	}
	var src strings.Builder
	src.WriteString("first\n\n")
	var want []marksani.Run
	for _, piece := range pieces {
		start := src.Len()
		src.WriteString(piece.source)
		want = append(want, marksani.Run{Kind: marksani.Text, Text: piece.visible, Span: marksani.Span{Start: start, End: src.Len()}})
	}
	if got := inlineParagraph(t, src.String()); !slices.Equal(got, want) {
		t.Fatalf("decoded runs lost their raw byte ranges: %+v, want %+v", got, want)
	}
}

func TestInlineBreaksIncludeMarkersAndCRLF(t *testing.T) {
	for _, test := range []struct {
		marker string
		kind   marksani.RunKind
	}{
		{"\n", marksani.SoftBreak}, {" \r\n", marksani.SoftBreak}, {"   \r\n", marksani.HardBreak}, {"\\\n", marksani.HardBreak}, {"\\\r\n", marksani.HardBreak},
	} {
		const prefix = "**雪**"
		src := prefix + test.marker + "雪\r\n"
		got := inlineParagraph(t, src)
		want := marksani.Run{Kind: test.kind, Text: "\n", Span: marksani.Span{Start: len(prefix), End: len(prefix + test.marker)}}
		if len(got) != 3 || got[1] != want || got[2].Span.Start != want.Span.End {
			t.Errorf("break %q: %+v, want middle run %+v", test.marker, got, want)
		}
	}
}

func TestInlineTargetsRejectAmbiguousOrUnsafeURLs(t *testing.T) {
	for _, target := range []string{
		"/local", "//example.org", "https:opaque", "https:///no-host", "https://:8080", "javascript:alert(1)",
		"mailto:x@example.org", "https://name:pass@example.org", "https://x.test/a&#32;b", "https://x.test/a&Tab;b",
		"https://x.test/&#27;", "https://x.test/&#x202e;", "https://x.test/a\u00a0b",
	} {
		src := "[go](<" + target + ">)![pic](<" + target + ">)"
		runs := inlineParagraph(t, src)
		if len(runs) != 2 || runs[0].Text != "go" || runs[1].Kind != marksani.Image || runs[1].Text != "pic" {
			t.Fatalf("inert target %q lost its labels: %+v", target, runs)
		}
		for _, run := range runs {
			if run.Link != "" || run.ImageURL != "" {
				t.Errorf("target %q became actionable: %+v", target, run)
			}
		}
	}
}

func TestInlineImageKeepsLinkAndSourceSeparate(t *testing.T) {
	const (
		alt = "a **fox** &amp; `x&y`."
		src = `[![` + alt + `](https://img.test/a "A &amp; B")](https://page.test)`
	)
	want := marksani.Run{
		Kind: marksani.Image, Text: "a fox & x&y.", Title: "A & B", Link: "https://page.test", ImageURL: "https://img.test/a",
		Span: marksani.Span{Start: 3, End: 3 + len(alt)},
	}
	if got := inlineParagraph(t, src); len(got) != 1 || got[0] != want {
		t.Fatalf("linked image = %+v, want %+v", got, want)
	}
}

func TestInlineImageSpanCoversRawAltOnly(t *testing.T) {
	for _, test := range []struct{ alt, suffix, visible string }{
		{"**雪**", "(https://img.test)", "雪"},
		{"`x`", "()", "x"},
		{"[go](https://inner.test)", "(https://img.test)", "go"},
		{"[go][]", "(https://img.test)\n\n[go]: https://inner.test", "go"},
		{"![**go**][img]", "(https://img.test)\n\n[img]: https://inner.test", "go"},
		{"*sky*", "[pic]\n\n[pic]: https://img.test", "sky"},
		{"", "(https://img.test)", ""},
	} {
		src := "![" + test.alt + "]" + test.suffix
		got := inlineParagraph(t, src)
		want := marksani.Span{Start: 2, End: 2 + len(test.alt)}
		if len(got) != 1 || got[0].Kind != marksani.Image || got[0].Span != want || got[0].Text != test.visible || got[0].Link != "" {
			t.Errorf("image label in %q = %+v, want %q at %+v without nested actions", src, got, test.visible, want)
		}
	}
}

func TestInlineAutolinksAndTagsExposeOnlyLabels(t *testing.T) {
	for _, test := range []struct{ label, target string }{
		{"http://x.test/λ?a=1&b=2", "http://x.test/λ?a=1&b=2"}, {"a@x.test", ""}, {"ftp://x.test/path", ""},
	} {
		const prefix = "a<i><"
		src := prefix + test.label + "></i>a"
		runs := inlineParagraph(t, src)
		want := marksani.Run{Kind: marksani.Text, Span: marksani.Span{Start: len(prefix), End: len(prefix + test.label)}, Text: test.label, Link: test.target}
		if test.target != "" {
			want.LinkStart = len(prefix) - 1
		}
		if len(runs) != 3 || runs[0].Text != "a" || runs[1] != want || runs[2].Text != "a" {
			t.Errorf("unexpected autolink or raw tags in %q: %+v", src, runs)
		}
	}
}

func TestInlineCodeIsOpaqueAndKeepsOriginalRange(t *testing.T) {
	for _, test := range []struct{ raw, visible string }{
		{" a\r\n**b** &amp; \\* ", `a **b** &amp; \*`}, {"\r\n雪\r\n", "雪"}, {"   ", "   "}, {"\x1b[31m", "�[31m"},
	} {
		src := "**`" + test.raw + "`**"
		want := marksani.Run{Kind: marksani.InlineCode, Style: marksani.Strong, Text: test.visible, Span: marksani.Span{Start: 3, End: 3 + len(test.raw)}}
		if got := inlineParagraph(t, src); len(got) != 1 || got[0] != want {
			t.Errorf("opaque span in %q = %+v, want %+v", src, got, want)
		}
	}
}

func TestInlineTableCodeUsesEachOriginalOccurrence(t *testing.T) {
	const (
		prefix  = "| h |\n| --- |\n| [x](https://a/`x`) `"
		content = `a\|b`
		between = "` **``"
		src     = prefix + content + between + content + "``** |"
	)
	blocks := marksani.Blocks([]byte(src))
	if len(blocks) != 1 || len(blocks[0].Children) != 2 || len(blocks[0].Children[1].Children) != 1 {
		t.Fatalf("expected one table body cell, got %+v", blocks)
	}
	var code []marksani.Run
	for _, run := range blocks[0].Children[1].Children[0].Runs {
		if run.Kind == marksani.InlineCode {
			code = append(code, run)
		}
	}
	second := len(prefix + content + between)
	want := []marksani.Run{
		{Kind: marksani.InlineCode, Text: "a|b", Span: marksani.Span{Start: len(prefix), End: len(prefix + content)}},
		{Kind: marksani.InlineCode, Style: marksani.Strong, Text: "a|b", Span: marksani.Span{Start: second, End: second + len(content)}},
	}
	if !slices.Equal(code, want) {
		t.Fatalf("escaped table code = %+v, want %+v", code, want)
	}
}

func TestInlineTableOffsetsStayOutOfHTML(t *testing.T) {
	const src = "| h |\n| --- |\n| `a\\|b` `p` `open |"
	html := marksani.Render([]byte(src))
	if !strings.Contains(html, "<td><code>a|b</code> <code>p</code> `open</td>") || strings.Contains(html, `a\|b`) {
		t.Fatalf("table code exposed source metadata or consumed an unmatched delimiter: %s", html)
	}
}
