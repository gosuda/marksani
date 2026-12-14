package marksani_test

import (
	"html"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/gosuda/marksani"
)

func TestRenderMarkdown(t *testing.T) {
	const src = "## **(주)**삼성\n\n" +
		"1. ~one~ and ~~two~~\n2. *three*\n\n" +
		"| Site | Value |\n| --- | --- |\n| [guide](/docs) | `x < y` |\n\n" +
		"~~~go\nx < y && z\n~~~\n"
	got := marksani.Render([]byte(src))
	for _, part := range []string{
		"<h2><strong>(주)</strong>삼성</h2>",
		"<ol>", "<li>~one~ and <del>two</del></li>", "<li><em>three</em></li>",
		"<table>", "<th>Site</th>", `<td><a href="/docs">guide</a></td>`,
		"<td><code>x &lt; y</code></td>",
		`<pre><code class="language-go">x &lt; y &amp;&amp; z`,
	} {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %q", part, got)
		}
	}
}

func TestRenderTaskStatus(t *testing.T) {
	got := marksani.Render([]byte("- [x] done\n- [ ] later\n"))
	for _, checked := range []bool{true, false} {
		_, after, found := strings.Cut(got, "<input ")
		attrs, rest, closed := strings.Cut(after, ">")
		if !found || !closed || !strings.Contains(attrs, `type="checkbox"`) ||
			!strings.Contains(attrs, "disabled") || strings.Contains(attrs, "checked") != checked {
			t.Fatalf("want disabled checkbox with checked=%t in %q", checked, got)
		}
		got = rest
	}
}

func TestRenderRejectsActiveContent(t *testing.T) {
	const src = "<script>run()</script>\n\nleft <b>middle</b> right\n\n" +
		"[one](JaVaScRiPt:run) [two](file:///private) ![three](data:text/html,payload)\n\n" +
		"[safe](https://example.org)"
	got := strings.ToLower(marksani.Render([]byte(src)))
	for _, unsafe := range []string{"<script", "<b>", "javascript:", "file:", "data:text/html"} {
		if strings.Contains(got, unsafe) {
			t.Errorf("retained %q in %q", unsafe, got)
		}
	}
	for _, visible := range []string{"middle", "one", "two", "three", `<a href="https://example.org">safe</a>`} {
		if !strings.Contains(got, visible) {
			t.Errorf("lost %q in %q", visible, got)
		}
	}
}

func TestRenderRepairsDisplayUTF8(t *testing.T) {
	for _, tc := range []struct{ src, visible string }{
		{"left\xffright", "left\ufffdright"},
		{"`left\xe2\x82`", "left\ufffd"},
		{strings.Repeat("\xffa", 16000), strings.Repeat("\ufffda", 16000)},
	} {
		got := marksani.Render([]byte(tc.src))
		if !utf8.ValidString(got) || !strings.Contains(got, tc.visible) {
			t.Errorf("invalid or missing text for %d bytes: %.80q", len(tc.src), got)
		}
	}
}

func TestMalformedDelimiterPreservesMarkdown(t *testing.T) {
	for _, cell := range []string{"::--::", "--:--", "- -", ":--::"} {
		src := "**caption**\n" + strings.Repeat("|"+cell, 128) + "|\n" + strings.Repeat("x\n", 128)
		if !strings.Contains(marksani.Render([]byte(src)), "<strong>caption</strong>") {
			t.Errorf("invalid delimiter %q suppressed emphasis", cell)
		}
	}
}

func TestSparseTableAfterInvalidDelimiter(t *testing.T) {
	for _, space := range []string{"\v", "\f"} {
		src := "lead\n|-" + space + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128)
		if got := marksani.Render([]byte(src)); !strings.Contains(html.UnescapeString(got), src) {
			t.Errorf("invalid delimiter containing %q hid an oversized table", space)
		}
	}
}

func TestRenderEscapesExcessiveExpansion(t *testing.T) {
	sparse := strings.Repeat("| head ", 128) + "|\n" + strings.Repeat("|-", 128) + "|\n" + strings.Repeat("x\n", 128)
	if got := marksani.Render([]byte("```\n" + sparse + "```\n")); !strings.Contains(got, "<pre><code>"+sparse+"</code></pre>") {
		t.Errorf("table-like code was not preserved: %.80q", got)
	}
	refs := "[r]: /" + strings.Repeat("x", 1024) + "\n\n" + strings.Repeat("[r][] ", 256)
	for _, src := range []string{
		sparse, refs, strings.Repeat("> ", 256), strings.Repeat("*", 300) + "word" + strings.Repeat("*", 300),
	} {
		src += " <unsafe>"
		got := marksani.Render([]byte(src))
		if strings.Contains(got, "<unsafe>") || !strings.Contains(html.UnescapeString(got), src) {
			t.Errorf("expected escaped literal for %.40q, got %.80q", src, got)
		}
	}
}

func TestRenderConcurrentReferences(t *testing.T) {
	var wg sync.WaitGroup
	for _, path := range []string{"north", "east", "south", "west"} {
		wg.Go(func() {
			src := []byte("[go][r]\n\n[r]: /" + path)
			want := `<a href="/` + path + `">go</a>`
			for range 16 {
				if got := marksani.Render(src); !strings.Contains(got, want) {
					t.Errorf("wrong reference: want %q in %q", want, got)
					return
				}
			}
		})
	}
	wg.Wait()
}
