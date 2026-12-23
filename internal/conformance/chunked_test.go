package conformance_test

import (
	"bytes"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

const oracleGeneration = "oracle"

func sp(start, end int) marksani.Span { return marksani.Span{Start: start, End: end} }

func textRun(start, end int, text string) marksani.Run {
	return marksani.Run{Kind: marksani.Text, Span: sp(start, end), Text: text}
}

type oracleCase struct {
	name    string
	src     string
	want    []marksani.Block
	textOK  bool
	linksOK bool
}

func oracleCases() []oracleCase {
	return []oracleCase{
		{
			name: "late-definition",
			src:  "[see][ref]\n\n[ref]: https://example.org/page\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 11), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(1, 4), Text: "see", Style: marksani.Linked,
					Link: "https://example.org/page", LinkStart: 0,
				}}},
				{ID: "oracle#11", Kind: marksani.Trivia, Span: sp(11, 12)},
				{ID: "oracle#12", Kind: marksani.Trivia, Span: sp(12, 44)},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "early-definition",
			src:  "[ref]: https://example.org/page\n\n[see][ref]\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Trivia, Span: sp(0, 33)},
				{ID: "oracle#33", Kind: marksani.Paragraph, Span: sp(33, 44), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(34, 37), Text: "see", Style: marksani.Linked,
					Link: "https://example.org/page", LinkStart: 33,
				}}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "setext-underline",
			src:  "Title\n---\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Heading, Span: sp(0, 10), Level: 2, Runs: []marksani.Run{textRun(0, 5, "Title")}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "inline-link-relative",
			src:  "[see](/relative)\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 17), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(1, 4), Text: "see", Style: marksani.Linked, LinkStart: 0,
				}}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "unclosed-emphasis",
			src:  "**open",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 6), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(2, 6), Text: "open", Style: marksani.Strong,
					Grade: marksani.High, Reason: marksani.ReasonUnclosedEmphasis,
				}}},
			},
			textOK: false, linksOK: false,
		},
		{
			name: "incomplete-link",
			src:  "[link](<foo\\>)\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 15), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(1, 5), Text: "link", Style: marksani.Linked,
					Grade: marksani.Medium, Reason: marksani.ReasonIncompleteLink,
				}}},
			},
			textOK: false, linksOK: false,
		},
		{
			name: "entity-escape",
			src:  "a &amp; \\* b\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 13), Runs: []marksani.Run{
					textRun(0, 2, "a "), textRun(2, 7, "&"), textRun(7, 8, " "), textRun(8, 10, "*"), textRun(10, 12, " b"),
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "code-fence",
			src:  "```go\ncode\n```\n",
			want: []marksani.Block{
				{
					ID: "oracle#0", Kind: marksani.CodeBlock, Span: sp(0, 15), Language: "go", Fence: marksani.ClosedFence,
					Runs: []marksani.Run{textRun(6, 11, "code\n")},
				},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "table-alignments",
			src:  "| a | b |\n| :- | -: |\n| 1 | 2 |\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Table, Span: sp(0, 32), Children: []marksani.Block{
					{Kind: marksani.TableHeader, Span: sp(0, 10), Children: []marksani.Block{
						{Kind: marksani.TableCell, Span: sp(2, 3), Align: marksani.AlignLeft, Runs: []marksani.Run{textRun(2, 3, "a")}},
						{Kind: marksani.TableCell, Span: sp(6, 7), Align: marksani.AlignRight, Runs: []marksani.Run{textRun(6, 7, "b")}},
					}},
					{Kind: marksani.TableRow, Span: sp(22, 32), Children: []marksani.Block{
						{Kind: marksani.TableCell, Span: sp(24, 25), Align: marksani.AlignLeft, Runs: []marksani.Run{textRun(24, 25, "1")}},
						{Kind: marksani.TableCell, Span: sp(28, 29), Align: marksani.AlignRight, Runs: []marksani.Run{textRun(28, 29, "2")}},
					}},
				}},
			},
			textOK: true, linksOK: true,
		},
		{name: "empty", src: "", want: []marksani.Block{}, textOK: true, linksOK: true},
		{
			name: "tiny-emphasis",
			src:  "a *b*\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 6), Runs: []marksani.Run{
					textRun(0, 2, "a "),
					{Kind: marksani.Text, Span: sp(3, 4), Text: "b", Style: marksani.Emphasis},
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "inline-link-prose",
			src:  "[t](https://example.org/x)\n\nprose follows here\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 27), Runs: []marksani.Run{{
					Kind: marksani.Text, Span: sp(1, 2), Text: "t", Style: marksani.Linked,
					Link: "https://example.org/x", LinkStart: 0,
				}}},
				{ID: "oracle#27", Kind: marksani.Trivia, Span: sp(27, 28)},
				{ID: "oracle#28", Kind: marksani.Paragraph, Span: sp(28, 47), Runs: []marksani.Run{textRun(28, 46, "prose follows here")}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "loose-list",
			src:  "- one\n\n- two\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.UnorderedList, Span: sp(0, 13), Tight: false, Children: []marksani.Block{
					{Kind: marksani.ListItem, Span: sp(0, 6), Children: []marksani.Block{
						{Kind: marksani.Paragraph, Span: sp(2, 6), Runs: []marksani.Run{textRun(2, 5, "one")}},
					}},
					{Kind: marksani.ListItem, Span: sp(7, 13), Children: []marksani.Block{
						{Kind: marksani.Paragraph, Span: sp(9, 13), Runs: []marksani.Run{textRun(9, 12, "two")}},
					}},
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "ordered-list",
			src:  "1. one\n2. two\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.OrderedList, Span: sp(0, 14), StartNumber: 1, Tight: true, Children: []marksani.Block{
					{Kind: marksani.ListItem, Span: sp(0, 7), Children: []marksani.Block{
						{Kind: marksani.Paragraph, Span: sp(3, 7), Runs: []marksani.Run{textRun(3, 6, "one")}},
					}},
					{Kind: marksani.ListItem, Span: sp(7, 14), Children: []marksani.Block{
						{Kind: marksani.Paragraph, Span: sp(10, 14), Runs: []marksani.Run{textRun(10, 13, "two")}},
					}},
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "task-list",
			src:  "- [x] done\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.UnorderedList, Span: sp(0, 11), Tight: true, Children: []marksani.Block{
					{Kind: marksani.ListItem, Span: sp(0, 11), Task: marksani.TaskDone, Children: []marksani.Block{
						{Kind: marksani.Paragraph, Span: sp(2, 11), Runs: []marksani.Run{textRun(6, 10, "done")}},
					}},
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "quote-and-para",
			src:  "> quote\n\npara\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Quote, Span: sp(0, 8), Children: []marksani.Block{
					{Kind: marksani.Paragraph, Span: sp(2, 8), Runs: []marksani.Run{textRun(2, 7, "quote")}},
				}},
				{ID: "oracle#8", Kind: marksani.Trivia, Span: sp(8, 9)},
				{ID: "oracle#9", Kind: marksani.Paragraph, Span: sp(9, 14), Runs: []marksani.Run{textRun(9, 13, "para")}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "rule-between",
			src:  "before\n\n---\n\nafter\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 7), Runs: []marksani.Run{textRun(0, 6, "before")}},
				{ID: "oracle#7", Kind: marksani.Trivia, Span: sp(7, 8)},
				{ID: "oracle#8", Kind: marksani.Rule, Span: sp(8, 12)},
				{ID: "oracle#12", Kind: marksani.Trivia, Span: sp(12, 13)},
				{ID: "oracle#13", Kind: marksani.Paragraph, Span: sp(13, 19), Runs: []marksani.Run{textRun(13, 18, "after")}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "html-literal",
			src:  "<div>\nhtml\n</div>\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Literal, Span: sp(0, 18), Runs: []marksani.Run{textRun(0, 18, "<div>\nhtml\n</div>\n")}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "inline-code-formula",
			src:  "`code` and $x+1$ end\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 21), Runs: []marksani.Run{
					{Kind: marksani.InlineCode, Span: sp(1, 5), Text: "code"},
					textRun(6, 11, " and "),
					{Kind: marksani.InlineFormula, Span: sp(12, 15), Text: "x+1"},
					textRun(16, 20, " end"),
				}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "image-safe",
			src:  "![alt](https://example.org/i.png \"it\")\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 39), Runs: []marksani.Run{{
					Kind: marksani.Image, Span: sp(2, 5), Text: "alt", Title: "it",
					ImageURL: "https://example.org/i.png",
				}}},
			},
			textOK: true, linksOK: true,
		},
		{
			name: "display-formula",
			src:  "$$\nx\n$$\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Formula, Span: sp(0, 8), Fence: marksani.ClosedFence, Runs: []marksani.Run{textRun(3, 4, "x")}},
			},
			textOK: false, linksOK: true,
		},
		{
			name:   "crlf-heading",
			src:    "# Notes\r\n\r\n**bold** & tea\n",
			textOK: true, linksOK: true,
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Heading, Span: sp(0, 9), Level: 1, Runs: []marksani.Run{textRun(2, 7, "Notes")}},
				{ID: "oracle#9", Kind: marksani.Trivia, Span: sp(9, 11)},
				{ID: "oracle#11", Kind: marksani.Paragraph, Span: sp(11, 26), Runs: []marksani.Run{
					{Kind: marksani.Text, Span: sp(13, 17), Text: "bold", Style: marksani.Strong},
					textRun(19, 25, " & tea"),
				}},
			},
		},
		{
			name: "multiline-paragraph",
			src:  "one\ntwo\n",
			want: []marksani.Block{
				{ID: "oracle#0", Kind: marksani.Paragraph, Span: sp(0, 8), Runs: []marksani.Run{
					textRun(0, 3, "one"),
					{Kind: marksani.SoftBreak, Span: sp(3, 4), Text: "\n"},
					textRun(4, 7, "two"),
				}},
			},
			textOK: true, linksOK: true,
		},
	}
}

func cutsOf(chunks [][]byte) []int {
	cuts := []int{}
	at := 0
	for _, c := range chunks {
		at += len(c)
		cuts = append(cuts, at)
	}
	return cuts
}

func chunkAt(src []byte, cuts []int) [][]byte {
	chunks := [][]byte{}
	at := 0
	for _, cut := range cuts {
		chunks = append(chunks, src[at:cut])
		at = cut
	}
	return append(chunks, src[at:])
}

func singleByteChunks(src []byte) [][]byte {
	chunks := make([][]byte, 0, len(src))
	for i := range src {
		chunks = append(chunks, src[i:i+1])
	}
	if len(chunks) == 0 {
		chunks = append(chunks, nil)
	}
	return chunks
}

func cutSchedules(src []byte) [][][]byte {
	var out [][][]byte
	for i := 1; i < len(src); i++ {
		out = append(out, chunkAt(src, []int{i}))
	}
	if len(src) <= 40 {
		for i := 1; i < len(src); i++ {
			for j := i + 1; j < len(src); j++ {
				out = append(out, chunkAt(src, []int{i, j}))
			}
		}
	}
	return out
}

func maskSchedules(src []byte) [][][]byte {
	if len(src) == 0 || len(src) > 12 {
		return nil
	}
	var out [][][]byte
	for mask := 0; mask < 1<<(len(src)-1); mask++ {
		var cuts []int
		for i := 0; i < len(src)-1; i++ {
			if mask&(1<<i) != 0 {
				cuts = append(cuts, i+1)
			}
		}
		out = append(out, chunkAt(src, cuts))
	}
	return out
}

func randomSchedules(src []byte) [][][]byte {
	if len(src) == 0 {
		return [][][]byte{{{}}}
	}
	rng := rand.New(rand.NewPCG(12345, 6789)) //nolint:gosec // G404: seeded so failures replay
	var out [][][]byte
	for s := range 12 {
		cutSet := map[int]bool{}
		for range rng.IntN(5) {
			cutSet[rng.IntN(len(src)+1)] = true
		}
		cuts := slices.Sorted(maps.Keys(cutSet))
		chunks := chunkAt(src, cuts)
		if s%3 == 0 {
			chunks = append([][]byte{nil}, chunks...)
			chunks = append(chunks, nil)
		}
		out = append(out, chunks)
	}
	return out
}

func partitionsFor(src []byte) [][][]byte {
	out := [][][]byte{{src}, singleByteChunks(src)}
	out = append(out, cutSchedules(src)...)
	out = append(out, maskSchedules(src)...)
	out = append(out, randomSchedules(src)...)
	return out
}

func checkWholeAgainstOracle(t *testing.T, tc oracleCase, whole []marksani.Block) string {
	t.Helper()
	src := []byte(tc.src)
	checkModelSpans(t, src, whole)
	if tc.textOK {
		checkModelText(t, src, whole)
	}
	if tc.linksOK {
		checkModelLinks(t, src, whole)
	}
	if tc.want == nil {
		t.Fatalf("case %s has no hand-labelled canonical model", tc.name)
	}
	want := canonicalString(tc.want)
	if got := canonicalString(whole); got != want {
		t.Fatalf("whole feed differs from hand-labelled canonical model\n got %s\nwant %s", got, want)
	}
	return want
}

func TestChunkedAgainstIndependentOracle(t *testing.T) {
	for _, tc := range oracleCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			src := []byte(tc.src)
			whole, _ := runStream(t, src, [][]byte{src}, oracleGeneration)
			want := checkWholeAgainstOracle(t, tc, whole)
			for i, chunks := range partitionsFor(src) {
				got, _ := runStream(t, src, chunks, oracleGeneration)
				if canonicalString(got) != want {
					t.Fatalf("partition %d cuts=%v differs from the independent model\n got %s\nwant %s", i, cutsOf(chunks), canonicalString(got), want)
				}
			}
			previewed, _ := runStreamPreviewed(t, src, singleByteChunks(src), oracleGeneration)
			if canonicalString(previewed) != want {
				t.Fatalf("single-byte previewed schedule differs from the independent model\n got %s\nwant %s", canonicalString(previewed), want)
			}
		})
	}
}

type previewClient struct {
	view    *clientView
	patches []marksani.Patch
	applied int
}

func (c *previewClient) applyNew(t *testing.T) {
	t.Helper()
	for ; c.applied < len(c.patches); c.applied++ {
		if err := c.view.apply(c.patches[c.applied]); err != nil {
			t.Fatalf("apply: %v", err)
		}
	}
}

func checkSealedPrefix(t *testing.T, whole, sealed []marksani.Block, at int) {
	t.Helper()
	if len(sealed) > len(whole) || canonicalString(sealed) != canonicalString(whole[:len(sealed)]) {
		t.Fatalf("sealed prefix at byte %d is not a prefix of the final model: sealed %s", at, canonicalString(sealed))
	}
}

func checkSealedCutSafe(t *testing.T, prefix []byte, sealed []marksani.Block) {
	t.Helper()
	cut := -1
	for i := len(sealed) - 1; i >= 0; i-- {
		if sealed[i].Kind != marksani.Trivia {
			cut = sealed[i].Span.End
			break
		}
	}
	if cut < 0 {
		return
	}
	if witness := modelOracle.Refute(prefix, cut); witness != nil {
		t.Fatalf("sealed cut %d for prefix %q is not cut-safe: %v", cut, prefix, witness)
	}
}

func checkPreviewTightness(t *testing.T, prefix []byte, blocks []marksani.Block) {
	t.Helper()
	content := contentBlocks(blocks)
	model := modelOracle.Model(prefix)
	if len(content) != len(model.Blocks) {
		return
	}
	for i, block := range content {
		if block.Kind != marksani.UnorderedList && block.Kind != marksani.OrderedList {
			continue
		}
		wantTight := !strings.Contains(model.Blocks[i].HTML, "<p>")
		if block.Tight != wantTight {
			t.Fatalf("preview tightness for prefix %q block %d: got Tight=%v, want %v (boundary model HTML %q)", prefix, i, block.Tight, wantTight, model.Blocks[i].HTML)
		}
	}
}

func runPreviewOracle(t *testing.T, tc oracleCase) {
	t.Helper()
	src := []byte(tc.src)
	if tc.want == nil {
		t.Fatalf("case %s has no hand-labelled canonical model", tc.name)
	}
	whole := tc.want
	client := &previewClient{view: &clientView{generation: oracleGeneration}}
	stream := marksani.NewStream(oracleGeneration, bytes.NewReader(src), func(p marksani.Patch) error {
		client.patches = append(client.patches, p)
		return nil
	})
	for i := range src {
		if err := stream.Feed(src[i : i+1]); err != nil {
			t.Fatal(err)
		}
		if err := stream.Preview(); err != nil {
			t.Fatal(err)
		}
		client.applyNew(t)
		checkModelSpans(t, src[:i+1], client.view.blocks())
		checkSealedPrefix(t, whole, client.view.sealed, i+1)
		checkSealedCutSafe(t, src[:i+1], client.view.sealed)
		checkPreviewTightness(t, src[:i+1], client.view.blocks())
	}
}

func TestPreviewMatchesPrefixModelAndSealedPrefix(t *testing.T) {
	for _, tc := range oracleCases() {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			runPreviewOracle(t, tc)
		})
	}
}
