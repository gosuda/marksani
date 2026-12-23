package marksani_test

import (
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

type wantRun struct {
	kind marksani.RunKind
	copy string
	text string
}

type copyCase struct {
	name       string
	src        string
	blocks     []string
	runs       []wantRun
	rangeCopy  string
	bodyCopies []string
	noCloser   string
}

func flattenRuns(blocks []marksani.Block) []marksani.Run {
	var out []marksani.Run
	for _, b := range blocks {
		out = append(out, b.Runs...)
		out = append(out, flattenRuns(b.Children)...)
	}
	return out
}

func bodyCopyOf(src string, r marksani.Run) string {
	if r.Body == nil {
		return ""
	}
	var out strings.Builder
	for _, s := range r.Body {
		out.WriteString(src[s.Start:s.End])
	}
	return out.String()
}

func TestCopyEndpointMatrix(t *testing.T) {
	cases := []copyCase{
		{
			name: "CRLF entity escape lone CR",
			src:  "a &amp; \\* b\r\nsecond\rthird\n",
			blocks: []string{
				"a &amp; \\* b\r\nsecond\rthird\n",
			},
			runs: []wantRun{
				{marksani.Text, "a ", "a "},
				{marksani.Text, "&amp;", "&"},
				{marksani.Text, " ", " "},
				{marksani.Text, "\\*", "*"},
				{marksani.Text, " b", " b"},
				{marksani.SoftBreak, "\r\n", "\n"},
				{marksani.Text, "second", "second"},
				{marksani.SoftBreak, "\r", "\n"},
				{marksani.Text, "third", "third"},
			},
			rangeCopy: "a &amp; \\* b\r\nsecond\rthird",
		},
		{
			name: "bad UTF-8 run",
			src:  "a \xff\xfe b\n",
			blocks: []string{
				"a \xff\xfe b\n",
			},
			runs: []wantRun{
				{marksani.Text, "a \xff\xfe b", "a \uFFFD b"},
			},
			rangeCopy: "a \xff\xfe b",
		},
		{
			name: "controls and bidi",
			src:  "a\x00\a\u202e\u2060b\n",
			blocks: []string{
				"a\x00\a\u202e\u2060b\n",
			},
			runs: []wantRun{
				{marksani.Text, "a\x00\a\u202e\u2060b", "a\uFFFD\uFFFD\uFFFD\u2060b"},
			},
			rangeCopy: "a\x00\a\u202e\u2060b",
		},
		{
			name:     "unclosed code span invents no closer",
			src:      "`abc",
			blocks:   []string{"`abc"},
			runs:     []wantRun{{marksani.InlineCode, "abc", "abc"}},
			noCloser: "`",
		},
		{
			name:     "unclosed emphasis invents no closer",
			src:      "**abc",
			blocks:   []string{"**abc"},
			runs:     []wantRun{{marksani.Text, "abc", "abc"}},
			noCloser: "**",
		},
		{
			name:      "unclosed fence invents no closer",
			src:       "```go\ncode\n",
			blocks:    []string{"```go\ncode\n"},
			runs:      []wantRun{{marksani.Text, "code\n", "code\n"}},
			rangeCopy: "code\n",
			noCloser:  "```\n",
		},
		{
			name:     "unclosed display formula invents no closer",
			src:      "$$\nx\n",
			blocks:   []string{"$$\nx\n"},
			runs:     []wantRun{{marksani.Text, "x", "x"}},
			noCloser: "$$",
		},
		{
			name: "astral characters",
			src:  "a 😀 𝄞 b\n",
			blocks: []string{
				"a 😀 𝄞 b\n",
			},
			runs:      []wantRun{{marksani.Text, "a 😀 𝄞 b", "a 😀 𝄞 b"}},
			rangeCopy: "a 😀 𝄞 b",
		},
		{
			name: "Korean emphasis range",
			src:  "한국어 **삼성**\n",
			blocks: []string{
				"한국어 **삼성**\n",
			},
			runs: []wantRun{
				{marksani.Text, "한국어 ", "한국어 "},
				{marksani.Text, "삼성", "삼성"},
			},
			rangeCopy: "한국어 **삼성",
		},
		{
			name: "quoted display math body",
			src:  "> $$\n> x+y\n> $$\n",
			blocks: []string{
				"> $$\n> x+y\n> $$\n",
			},
			runs:      []wantRun{{marksani.Text, "x+y", "x+y"}},
			rangeCopy: "x+y",
		},
		{
			name: "quoted inline math",
			src:  "> $x+y$\n",
			blocks: []string{
				"> $x+y$\n",
			},
			runs:      []wantRun{{marksani.InlineFormula, "x+y", "x+y"}},
			rangeCopy: "x+y",
		},
		{
			name:       "stripped indent code span body",
			src:        "- `a\n  b`\n",
			blocks:     []string{"- `a\n  b`\n"},
			runs:       []wantRun{{marksani.InlineCode, "a\nb", "a b"}},
			bodyCopies: []string{"a\nb"},
		},
		{
			name:   "stripped quote code span body",
			src:    "> `a\n> b` c\n",
			blocks: []string{"> `a\n> b` c\n"},
			runs: []wantRun{
				{marksani.InlineCode, "a\nb", "a b"},
				{marksani.Text, " c", " c"},
			},
			rangeCopy:  "a\n> b` c",
			bodyCopies: []string{"a\nb"},
		},
		{
			name: "link range includes hidden syntax",
			src:  "[a &amp; b](https://example.org) tail\n",
			blocks: []string{
				"[a &amp; b](https://example.org) tail\n",
			},
			runs: []wantRun{
				{marksani.Text, "a ", "a "},
				{marksani.Text, "&amp;", "&"},
				{marksani.Text, " b", " b"},
				{marksani.Text, " tail", " tail"},
			},
			rangeCopy: "a &amp; b](https://example.org) tail",
		},
		{
			name: "code block copies entity literally",
			src:  "```\na &amp; \\* \xff\n```\n",
			blocks: []string{
				"```\na &amp; \\* \xff\n```\n",
			},
			runs:      []wantRun{{marksani.Text, "a &amp; \\* \xff\n", "a &amp; \\* \uFFFD\n"}},
			rangeCopy: "a &amp; \\* \xff\n",
		},
		{
			name: "composite message",
			src:  "# Title &amp;\r\n\r\n- `a\n  b` $x$\n\n```go\ncode &amp;\n```\n",
			blocks: []string{
				"# Title &amp;\r\n", "\r\n", "- `a\n  b` $x$\n", "\n", "```go\ncode &amp;\n```\n",
			},
			runs: []wantRun{
				{marksani.Text, "Title ", "Title "},
				{marksani.Text, "&amp;", "&"},
				{marksani.InlineCode, "a\nb", "a b"},
				{marksani.Text, " ", " "},
				{marksani.InlineFormula, "x", "x"},
				{marksani.Text, "code &amp;\n", "code &amp;\n"},
			},
			bodyCopies: []string{"a\nb"},
		},
		{
			name: "table formula and entity",
			src:  "| a |\n|---|\n| $x$ &amp; |\n",
			blocks: []string{
				"| a |\n|---|\n| $x$ &amp; |\n",
			},
			runs: []wantRun{
				{marksani.Text, "a", "a"},
				{marksani.InlineFormula, "x", "x"},
				{marksani.Text, " ", " "},
				{marksani.Text, "&amp;", "&"},
			},
			rangeCopy: "a |\n|---|\n| $x$ &amp;",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requireCopyCase(t, tc)
		})
	}
}

func requireCopyCase(t *testing.T, tc copyCase) {
	t.Helper()
	var d delivery
	feedBlocks(t, &d, []byte(tc.src))
	d.Finish()
	top := d.sealed
	requireCopyBlocks(t, tc, top)
	runs, bodies := requireCopyRuns(t, tc, top)
	if len(bodies) != len(tc.bodyCopies) {
		t.Fatalf("body copies = %q, want %q", bodies, tc.bodyCopies)
	}
	for i := range bodies {
		if bodies[i] != tc.bodyCopies[i] {
			t.Errorf("body %d copy = %q, want %q", i, bodies[i], tc.bodyCopies[i])
		}
	}
	requireCopyRange(t, tc, runs)
	requireNoInventedCloser(t, tc, top, runs)
	checkMapping(t, tc.src, top)
}

func requireCopyBlocks(t *testing.T, tc copyCase, top []marksani.Block) {
	t.Helper()
	if len(top) != len(tc.blocks) {
		t.Fatalf("top-level blocks = %+v, want copies %q", top, tc.blocks)
	}
	var full strings.Builder
	for i, b := range top {
		got := tc.src[b.Span.Start:b.Span.End]
		full.WriteString(got)
		if got != tc.blocks[i] {
			t.Errorf("block %d copy = %q, want hand-annotated %q", i, got, tc.blocks[i])
		}
	}
	if full.String() != tc.src {
		t.Errorf("full-message copy = %q, want the exact source %q", full.String(), tc.src)
	}
}

func requireCopyRuns(t *testing.T, tc copyCase, top []marksani.Block) ([]marksani.Run, []string) {
	t.Helper()
	runs := flattenRuns(top)
	if len(runs) != len(tc.runs) {
		t.Fatalf("runs = %+v, want %d hand-annotated runs", runs, len(tc.runs))
	}
	var bodies []string
	for i, r := range runs {
		want := tc.runs[i]
		if r.Kind != want.kind || sourceOf(tc.src, r) != want.copy || r.Text != want.text {
			t.Errorf("run %d = kind %s copy %q text %q, want kind %s copy %q text %q", i, r.Kind, sourceOf(tc.src, r), r.Text, want.kind, want.copy, want.text)
		}
		if body := bodyCopyOf(tc.src, r); body != "" {
			bodies = append(bodies, body)
			if body != sourceOf(tc.src, r) {
				t.Errorf("run %d body copy %q differs from its span copy %q", i, body, sourceOf(tc.src, r))
			}
		}
	}
	return runs, bodies
}

func requireCopyRange(t *testing.T, tc copyCase, runs []marksani.Run) {
	t.Helper()
	if tc.rangeCopy != "" && len(runs) > 0 {
		first, last := runs[0], runs[len(runs)-1]
		got := tc.src[first.Span.Start:last.Span.End]
		if got != tc.rangeCopy {
			t.Errorf("range copy = %q, want hand-annotated %q", got, tc.rangeCopy)
		}
	}
}

func requireNoInventedCloser(t *testing.T, tc copyCase, top []marksani.Block, runs []marksani.Run) {
	t.Helper()
	if tc.noCloser != "" {
		for i, r := range runs {
			if strings.Contains(sourceOf(tc.src, r), tc.noCloser) && (i != 0 || r.Kind != marksani.InlineCode) {
				t.Errorf("run %d copy %q contains an invented closer %q", i, sourceOf(tc.src, r), tc.noCloser)
			}
		}
		for i, b := range top {
			if strings.HasSuffix(tc.src[b.Span.Start:b.Span.End], tc.noCloser) && tc.src != tc.blocks[i] {
				t.Errorf("block %d copy ends with an invented closer %q", i, tc.noCloser)
			}
		}
	}
}

func TestAstralSpanIsByteOffsets(t *testing.T) {
	src := "a 😀 𝄞 b\n"
	blocks := blocksOf(t, []byte(src))
	if len(blocks) != 1 || len(blocks[0].Runs) != 1 {
		t.Fatalf("blocks = %+v", blocks)
	}
	r := blocks[0].Runs[0]
	if r.Span != (marksani.Span{Start: 0, End: 13}) {
		t.Fatalf("astral run span = %+v, want bytes 0-13", r.Span)
	}
	if src[r.Span.Start:r.Span.End] != "a 😀 𝄞 b" {
		t.Fatalf("astral copy = %q", src[r.Span.Start:r.Span.End])
	}
}

func TestStrippedIndentBodyRanges(t *testing.T) {
	src := "- `a\n  b`\n"
	for _, r := range flattenRuns(blocksOf(t, []byte(src))) {
		if r.Kind != marksani.InlineCode {
			continue
		}
		if len(r.Body) != 2 || r.Body[0] != (marksani.Span{Start: 3, End: 5}) || r.Body[1] != (marksani.Span{Start: 7, End: 8}) {
			t.Fatalf("stripped indent body = %+v, want ranges covering a\\n and b with two spaces excluded", r.Body)
		}
		return
	}
	t.Fatal("no code span found")
}
