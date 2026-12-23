package boundary

import (
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/corpus"
)

func TestHandReasons(t *testing.T) {
	o := New(0)
	for _, r := range []struct {
		source string
		seen   int
		cut    int
		suffix string
	}{
		{"title\n---\n", 6, 6, "setext dash"},
		{"title\n\n---\n", 6, 6, "setext dash"},
		{"- a\n\n  b\n\nx\n", 5, 4, "item text after blank"},
		{"- a\nb\n\nx\n", 4, 4, "text"},
		{"> a\nb\n\nx\n", 4, 4, "text"},
		{"> a\n>\n> b\n\nx\n", 7, 4, "empty quote line"},
		{"```\n\nx\n```\nx\n", 5, 4, "text"},
		{"````\nc\n```\n````\n", 11, 11, "long fence"},
		{"<!-- a\n\n b -->\n", 8, 7, "comment end"},
		{"<pre>\n\na\n</pre>\n", 7, 6, "pre end"},
		{"| a | b |\n| --- | --- |\n| c | d |\n\n", 24, 24, "table row"},
		{"| a | b |\n| --- | --- |\n\n", 10, 10, "two column delimiter"},
		{"[a]: /u\n\nx\n", 8, 8, "title"},
		{"[a]: /u \"t1\nt2\"\n\nx\n", 12, 12, "open title"},
		{"[a]\n\n[a]: /u\n\n", 5, 4, "definition of a on the next line"},
		{"[d]\n\n[d]:u\n", 6, 5, "definition completed from open bracket for d"},
		{"[a]\n\n[a]: /one\n\n[a]: /two\n\n", 15, 4, "title"},
		{"a\n    b\n\n", 2, 2, "indented text 4"},
		{"a\n  \n", 4, 2, "text"},
		{"1. a\n\n   b\n\nx\n", 5, 4, "indented text 3"},
		{"10. a\n\n    b\n\nx\n", 6, 5, "indented text 4"},
	} {
		prefix := []byte(r.source[:r.seen])
		if o.Refute(prefix, r.cut) == nil {
			t.Errorf("%q after %d bytes: cut %d is safe", r.source, r.seen, r.cut)
		}
		if got := o.Refuters(prefix, r.cut); !slices.Contains(got, r.suffix) {
			t.Errorf("%q after %d bytes, cut %d: refuters %v lack %q", r.source, r.seen, r.cut, got, r.suffix)
		}
	}
}

func TestGeneratorCoversThePlan(t *testing.T) {
	templates := Templates()
	names := make([]string, len(templates))
	for i, template := range templates {
		names[i] = template.Name
	}
	want := []string{
		"blank", "paragraph", "triple dash", "triple equals", "bullet", "ordered item", "quote", "opening fence",
		"closing fence", "table header", "delimiter row", "definition", "indented code", "html opener", "setext underline",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("templates %v, want %v", names, want)
	}
	checkEveryPair(t, templates)
	constructs := Constructs()
	for _, line := range []string{"# head", "<!-- note", "<pre>", "<script>", "<?php", "<!A", "<![CDATA[", "<div>", "<span>", "~~~", "\tcode", "[r]", "[x][r]"} {
		if !slices.ContainsFunc(constructs, func(c Template) bool { return c.Line == line }) {
			t.Errorf("no construct line %q", line)
		}
	}
}

func checkEveryPair(t *testing.T, templates []Template) {
	t.Helper()
	pairs := map[[2]string]bool{}
	count := 0
	for d := range Sequences(2, templates) {
		count++
		if len(d.Lines) == 2 {
			pairs[[2]string{d.Lines[0], d.Lines[1]}] = true
		}
	}
	if count != 241 {
		t.Fatalf("%d documents of at most two lines, want 241", count)
	}
	for _, a := range templates {
		for _, b := range templates {
			if !pairs[[2]string{a.Line, b.Line}] {
				t.Errorf("no document holds %q then %q", a.Line, b.Line)
			}
		}
	}
}

func TestTierSessionsCoverEndingsAndNesting(t *testing.T) {
	sources := map[string]bool{}
	for _, s := range TierSessions(1) {
		sources[string(s.Source)] = true
	}
	for _, want := range []string{
		"| a | b |\n", "| a | b |\r\n", "| a | b |\r", "| a | b |", "text\r",
		"> - item\n", "- > quote\n", "> ```\n", "> <!-- open\n", "> > quote\n", "-     code\n",
	} {
		if !sources[want] {
			t.Errorf("no session feeds %q", want)
		}
	}
}

func TestEverySplitCoversEachOffset(t *testing.T) {
	sessions := EverySplit([]byte("abcd"))
	var feeds [][]int
	for _, s := range sessions {
		var ends []int
		visitFeeds(s, func(_ []byte, seen int) { ends = append(ends, seen) })
		feeds = append(feeds, ends)
	}
	want := [][]int{{4}, {1, 2, 3, 4}, {1, 4}, {2, 4}, {3, 4}}
	if len(feeds) != len(want) {
		t.Fatalf("%d sessions, want %d", len(feeds), len(want))
	}
	for i := range want {
		if !slices.Equal(feeds[i], want[i]) {
			t.Errorf("session %d feeds at %v, want %v", i, feeds[i], want[i])
		}
	}
}

func TestEndingsAndNesting(t *testing.T) {
	d := Document{Name: "a b", Lines: []string{"a", "", "b"}}
	for _, tc := range []struct {
		ending Ending
		text   string
	}{{LF, "a\n\nb\n"}, {CRLF, "a\r\n\r\nb\r\n"}, {CR, "a\r\rb\r"}, {Mixed, "a\n\r\nb\r"}, {Open, "a\n\nb"}} {
		if got := string(d.Bytes(tc.ending)); got != tc.text {
			t.Errorf("%s: %q, want %q", tc.ending, got, tc.text)
		}
	}
	for _, tc := range []struct {
		wrapper Wrapper
		lines   []string
	}{
		{Quote, []string{"> a", ">", "> b"}},
		{Item, []string{"- a", "  ", "  b"}},
		{QuoteInItem, []string{"> - a", ">", ">   b"}},
		{ItemInQuote, []string{"- > a", "  >", "  > b"}},
	} {
		if got := d.Nest(tc.wrapper).Lines; !slices.Equal(got, tc.lines) {
			t.Errorf("%s: %q, want %q", tc.wrapper, got, tc.lines)
		}
	}
}

func TestOracleStaysIndependent(t *testing.T) {
	judged := []string{"internal/commit", "internal/grammar", "internal/block", "internal/heal", "internal/work"}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imported := range file.Imports {
			path := strings.Trim(imported.Path.Value, `"`)
			if slices.ContainsFunc(judged, func(pkg string) bool { return strings.HasSuffix(path, pkg) }) {
				t.Errorf("%s imports %s: the oracle must not read the scanner or the grammar it judges", name, imported.Path.Value)
			}
		}
	}
}

func TestModelReadsTheCorpus(t *testing.T) {
	cases, err := corpus.Load(os.DirFS("../../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) == 0 {
		t.Fatal("the corpus is empty")
	}
	for _, window := range []int{0, 64} {
		o := New(window)
		for _, c := range cases {
			src := []byte(c.Markdown)
			o.Model(src)
			if len(src) <= 48 {
				o.Furthest(src)
			}
		}
	}
}

func TestWindowAtReleaseSizes(t *testing.T) {
	const cut = 4
	for _, window := range []int{16 << 10, 64 << 10} {
		for delta := -1; delta <= 1; delta++ {
			src, end := straddling(window, delta)
			o := New(window)
			if bound := strings.Contains(o.Model(src).Blocks[0].HTML, "href="); bound != (delta <= 0) {
				t.Errorf("window %d, definition ends at %d: bound %t", window, end, bound)
			}
			if short := o.Refute(src[:end-1], cut); (short == nil) != (delta > 0) {
				t.Errorf("window %d, definition ends at %d: one byte before its end, cut refuted %t", window, end, short != nil)
			}
			if w := o.Refute(src[:end+2], cut); w != nil {
				t.Errorf("window %d, definition ends at %d: blank line seen, cut still refuted: %v", window, end, w)
			}
		}
	}
}

func straddling(window, delta int) ([]byte, int) {
	head := "[k]\n\n"
	filler := strings.Repeat("x", window+delta-17) + "\n\n"
	definition := "[k]: / \"t\""
	return []byte(head + filler + definition + "\n\n"), len(head) + len(filler) + len(definition)
}

func TestInlineLinkDoesNotWaitForTheWindow(t *testing.T) {
	src := []byte("[t](dest)\n\n" + strings.Repeat("prose line\n", 200))
	if got := New(16 << 10).Furthest(src[:12]); got != 11 {
		t.Fatalf("after the blank line following an inline link the furthest safe cut is %d, want 11", got)
	}
}
