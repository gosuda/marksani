package marksani_test

import (
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

const disputed = "hello\n\n* star\nmore text\n\n> $$\n  ```\n\n<a>\n?>\n"

func linkTargets(blocks []marksani.Block) []string {
	var targets []string
	for _, b := range blocks {
		visitRuns(b, func(run marksani.Run) {
			if run.Link != "" {
				targets = append(targets, run.Link)
			}
		})
	}
	return targets
}

func TestBoundaryDisagreementDiagnosisIgnoresTheChunking(t *testing.T) {
	want := blocksOf(t, []byte(disputed))
	if len(want) < 2 || diagnosed(want[0], marksani.ReasonBoundaryDisagreement) || !diagnosed(want[1], marksani.ReasonBoundaryDisagreement) {
		t.Fatalf("the first held block needs the diagnosis: %+v", want)
	}
	for cut := 1; cut < len(disputed); cut++ {
		var d delivery
		feedBlocks(t, &d, []byte(disputed[:cut]))
		d.Preview()
		feedBlocks(t, &d, []byte(disputed[cut:]))
		d.Finish()
		if got := content(d.sealed); !reflect.DeepEqual(got, want) {
			t.Fatalf("split at byte %d sealed %+v, want %+v", cut, got, want)
		}
	}
}

func TestHeldPreviewStartsAtTheFirstHeldBlock(t *testing.T) {
	src := disputed + "```\n\n~~~\n" + strings.Repeat("y\n", regionLimit)
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Preview()
	preview := content(slices.Concat(d.sealed, d.tail))
	d.Finish()
	final := content(d.sealed)
	for i := range 4 {
		if preview[i].Kind != final[i].Kind || preview[i].Span != final[i].Span {
			t.Fatalf("held preview block %d is %s %+v, sealed as %s %+v", i, preview[i].Kind, preview[i].Span, final[i].Kind, final[i].Span)
		}
	}
}

func TestHeldPreviewKeepsTheCitationOfItsScope(t *testing.T) {
	filler := func(n int) string { return strings.Repeat(strings.Repeat("word ", 40)+"\n\n", n/202) }
	src := disputed + "```\n\nsee [x]\n\n" + filler(9<<10) + "[x]: http://held.example\n\n" + filler(regionLimit) + "[x]: http://later.example\n\ntail\n"
	var d delivery
	feedBlocks(t, &d, []byte(src))
	d.Preview()
	if len(d.sealed) != 0 && blockEnd(d.sealed) > strings.Index(disputed, "* star") {
		t.Fatalf("a disputed prefix was published: %+v", d.sealed)
	}
	preview := linkTargets(d.tail)
	d.Finish()
	final := linkTargets(d.sealed)
	if want := []string{"http://held.example"}; !slices.Equal(final, want) || !slices.Equal(preview, want) {
		t.Errorf("preview links %v, sealed %v, want %v", preview, final, want)
	}
}

func TestPreviewLinksTheDefinitionThatSeals(t *testing.T) {
	for _, test := range []struct {
		name, src string
		want      []string
	}{
		{"an earlier sealed definition wins", "[x]: http://first.example\n\n[x]: http://second.example\nsee [x]\n", []string{"http://first.example"}},
		{"an unterminated definition", "see [repo]\n\n[repo]: https://github.com/gosuda/mark", nil},
		{"an unterminated title", "see [repo]\n\n[repo]: https://github.com/gosuda/mark \"t\"", nil},
		{"a terminated definition", "see [repo]\n\n[repo]: https://github.com/gosuda/marksani\n", []string{"https://github.com/gosuda/marksani"}},
		{"a terminated definition before a partial one", "see [a] [b]\n\n[a]: http://a.example\r\n[b]: http://b.exa", []string{"http://a.example"}},
		{"a CR terminated definition", "see [a]\n\n[a]: http://a.example\r", []string{"http://a.example"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			var d delivery
			feedBlocks(t, &d, []byte(test.src))
			d.Preview()
			if got := linkTargets(slices.Concat(d.sealed, d.tail)); !slices.Equal(got, test.want) {
				t.Errorf("preview links %v, want %v", got, test.want)
			}
		})
	}
}

func TestReferenceExpiryKeepsFollowingParagraph(t *testing.T) {
	const prefix, gap, list, overlap = "[x] ", "\n\n", "- b\n\n", 6
	first := prefix + strings.Repeat("a", marksani.ReferenceWindow-len(prefix+gap+list)-overlap)
	last := strings.Repeat("c", 16)
	src := []byte(first + gap + list + last + "\n")
	want := []struct {
		kind  marksani.BlockKind
		start int
		text  string
	}{
		{marksani.Paragraph, 0, first},
		{marksani.UnorderedList, len(first) + len(gap), "b"},
		{marksani.Paragraph, len(src) - len(last) - 1, last},
	}
	for _, cut := range []int{len(src), marksani.ReferenceWindow} {
		var d delivery
		feedBlocks(t, &d, src[:cut])
		d.Preview()
		if cut < len(src) {
			feedBlocks(t, &d, src[cut:])
		}
		d.Finish()
		got := content(d.sealed)
		if len(got) != len(want) || len(linkTargets(got)) != 0 {
			t.Fatalf("cut %d: got %d blocks, links %v; want three unlinked blocks", cut, len(got), linkTargets(got))
		}
		for i, w := range want {
			b := got[i]
			var text strings.Builder
			visitRuns(b, func(r marksani.Run) { text.WriteString(r.Text) })
			if b.Kind != w.kind || b.Span.Start != w.start || text.String() != w.text {
				t.Fatalf("cut %d, block %d: got %s at %d with %.32q, want %s at %d with %.32q", cut, i, b.Kind, b.Span.Start, text.String(), w.kind, w.start, w.text)
			}
		}
	}
}

func TestSealingPatchTailUsesNoLaterDefinition(t *testing.T) {
	var d delivery
	feedBlocks(t, &d, []byte("[z]\n\nsee [y] [w]"))
	d.Preview()
	feedBlocks(t, &d, []byte("\n\n[y]: http://y.example\n\n[z]: http://z.example\n\nq"))
	if len(d.sealed) == 0 || len(linkTargets(d.sealed)) != 1 {
		t.Fatalf("the first citation did not seal alone: %+v", d.sealed)
	}
	if len(d.tail) == 0 {
		t.Fatal("the unsealed citation left the tail")
	}
	if got := linkTargets(d.tail); len(got) != 0 {
		t.Errorf("tail ending before the definition links %v", got)
	}
}

const citedStructure = "> quoted [g] **x\n**bold** then [g]\n- item [g]\n## Head [g]\n\n[g]: https://example.com/guide/getting-started#install\n"

func TestCitedMessageSealsItsStructure(t *testing.T) {
	blocks := blocksOf(t, []byte(citedStructure))
	want := []marksani.BlockKind{marksani.Quote, marksani.UnorderedList, marksani.Heading}
	var kinds []marksani.BlockKind
	for _, b := range blocks {
		kinds = append(kinds, b.Kind)
	}
	if !slices.Equal(kinds, want) || len(diagnosedSpans(blocks, marksani.ReasonStepLimit)) != 0 {
		t.Fatalf("sealed %v: %+v", kinds, blocks)
	}
	var d delivery
	feedBlocks(t, &d, []byte(citedStructure))
	d.Preview()
	if preview := content(slices.Concat(d.sealed, d.tail)); !reflect.DeepEqual(preview, blocks) {
		t.Errorf("preview differs from the sealed blocks:\n%+v\n%+v", preview, blocks)
	}
}

func TestRepairsLeaveTheAllowanceForLaterBlocks(t *testing.T) {
	const src = "> quoted [g] **x\nplain *em [g]\n$x [g]\n> `code [g]\n- item [g]\n[g] [g] **open\nplain *em [g]\n\n[g]: http://x.y\n"
	if limited := diagnosedSpans(blocksOf(t, []byte(src)), marksani.ReasonStepLimit); len(limited) != 0 {
		t.Errorf("repairs spent the allowance of later blocks: %v", limited)
	}
}

func requireWithinSteps(t *testing.T, message string) {
	t.Helper()
	if limited := diagnosedSpans(blocksOf(t, []byte(message)), marksani.ReasonStepLimit); len(limited) != 0 {
		t.Fatalf("step limit at %v in %q", limited, message)
	}
}

func TestGeneratedCitationsStayWithinTheStepAllowance(t *testing.T) {
	lines := []string{"> quoted [g] **x", "**bold** then [g]", "- item [g]", "## Head [g]", "[g] [g] **open", "plain *em [g]", "> `code [g]", "1. one [link](http", "| a | b [g] |", "|---|---|", "| [g] | **c |", "", "```", "$x [g]"}
	urls := []string{"http://x.y", "https://example.com/guide/getting-started#install", "https://example.com/" + strings.Repeat("a", 300)}
	for _, url := range urls {
		sources := []string{""}
		for range 3 {
			var longer []string
			for _, prefix := range sources {
				for _, line := range lines {
					src := prefix + line + "\n"
					longer = append(longer, src)
					message := src + "\n[g]: " + url + "\n"
					requireWithinSteps(t, message)
				}
			}
			sources = longer
		}
	}
}

func TestDefinitionLimitIgnoresTheLineEnding(t *testing.T) {
	var src strings.Builder
	for i := range 1027 {
		src.WriteString("[d" + strconv.Itoa(i) + "]: http://x.example/\n")
	}
	lf := blocksOf(t, []byte(src.String()))
	crlf := blocksOf(t, []byte(strings.ReplaceAll(src.String(), "\n", "\r\n")))
	if len(lf) != 3 || len(crlf) != len(lf) {
		t.Fatalf("%d LF blocks and %d CRLF blocks over the limit, want 3", len(lf), len(crlf))
	}
	for i := range lf {
		if !diagnosed(crlf[i], marksani.ReasonDefinitionLimit) || projectedText(crlf[i]) != projectedText(lf[i]) {
			t.Errorf("block %d: LF %+v, CRLF %+v", i, lf[i], crlf[i])
		}
	}
}

func TestForcedSplitClosesAFenceWithEveryLineEnding(t *testing.T) {
	body := strings.Repeat("x\n", regionLimit)
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		src := strings.ReplaceAll("```\n"+body+"```\n\n# after\n", "\n", ending)
		blocks := blocksOf(t, []byte(src))
		var text strings.Builder
		for _, b := range blocks[:len(blocks)-1] {
			text.WriteString(projectedText(b))
		}
		if last := blocks[len(blocks)-2]; last.Kind != marksani.CodeBlock || last.Fence != marksani.ClosedFence || text.String() != body {
			t.Errorf("%q fence ends %s %s with %d of %d body bytes", ending, last.Kind, last.Fence, text.Len(), len(body))
		}
	}
}

func TestLiteralSourceShowsEveryLineEndingAsNewline(t *testing.T) {
	body := strings.Repeat("abc\n", 3<<10)
	for _, ending := range []string{"\n", "\r\n", "\r"} {
		var d delivery
		feedBlocks(t, &d, []byte(strings.ReplaceAll(body, "\n", ending)))
		d.Preview()
		literals := 0
		for _, b := range d.tail {
			if b.Kind == marksani.Literal {
				literals++
				text := projectedText(b)
				if strings.ContainsRune(text, '\ufffd') || strings.ContainsRune(text, '\r') || text != strings.Repeat("abc\n", len(text)/4) {
					t.Errorf("%q preview literal has a damaged line ending: %.40q", ending, text)
				}
			}
		}
		if literals == 0 {
			t.Errorf("%q preview has no literal tail", ending)
		}
	}
}
