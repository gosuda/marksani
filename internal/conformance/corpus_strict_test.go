package conformance_test

import (
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

const (
	devNone        = ""
	devRepaired    = "end of input keeps a repair"
	devHealing     = "healing expectations carry grades by confidence and role"
	devAutolink    = "extended autolinks are disabled"
	devExcess      = "excess body cells stay visible"
	devTables1     = "missing delimiter row stays literal at finish"
	devTables3     = "escaped pipe is required even in a code span"
	devMathOpeners = "backslash bracket and paren open math in this dialect"
	devMathFences  = "math code fences stay code blocks"
	devMathEnv     = "LaTeX environments are not math delimiters"
	devMathReading = "the root grammar reads math the scanner rows describe"
)

var repairedIDs = []string{
	"cjk-27", "commonmark-42", "commonmark-91", "commonmark-127", "commonmark-128",
	"commonmark-137", "commonmark-139", "commonmark-341", "commonmark-347", "commonmark-348",
	"commonmark-365", "commonmark-442", "commonmark-444", "commonmark-454", "commonmark-456",
	"commonmark-471", "commonmark-472", "commonmark-475", "commonmark-476", "commonmark-477",
	"commonmark-480", "commonmark-481", "commonmark-493", "commonmark-497", "commonmark-563",
	"fences-1", "fences-6", "gfm-492",
}

func deviationMap() map[string]string {
	deviations := map[string]string{}
	for _, id := range repairedIDs {
		deviations[id] = devRepaired
	}
	for i := 621; i <= 631; i++ {
		deviations[fmt.Sprintf("gfm-%d", i)] = devAutolink
	}
	for i := 1; i <= 72; i++ {
		deviations[fmt.Sprintf("healing-%d", i)] = devHealing
	}
	for i := 23; i <= 26; i++ {
		deviations[fmt.Sprintf("math-%d", i)] = devMathFences
	}
	for i := 27; i <= 28; i++ {
		deviations[fmt.Sprintf("math-%d", i)] = devMathEnv
	}
	for _, id := range []string{
		"commonmark-12", "commonmark-14", "commonmark-515", "commonmark-529", "commonmark-592",
	} {
		deviations[id] = devMathOpeners
	}
	for _, id := range []string{"math-9", "math-18", "math-22"} {
		deviations[id] = devMathReading
	}
	for _, id := range []string{"gfm-204", "tables-2"} {
		deviations[id] = devExcess
	}
	deviations["tables-1"] = devTables1
	deviations["tables-3"] = devTables3
	return deviations
}

type strictEvent struct {
	kind  string
	text  string
	link  string
	title string
	style marksani.Style
}

type linkContext struct {
	dest  string
	title string
}

func appendEvent(out *[]strictEvent, event strictEvent) {
	if event.kind == "text" && len(*out) > 0 {
		last := &(*out)[len(*out)-1]
		if last.kind == "text" && last.style == event.style && last.link == event.link && last.title == event.title {
			last.text += event.text
			return
		}
	}
	*out = append(*out, event)
}

func maskedStyle(style marksani.Style) marksani.Style {
	return style & (marksani.Strong | marksani.Emphasis | marksani.Strike)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func firstWord(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[0]
}

func TestCorpusStrictCanonical(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	deviations := deviationMap()
	covered := map[string]bool{}
	for _, row := range rows {
		t.Run(row.ID, func(t *testing.T) {
			src := []byte(row.Markdown)
			blocks, _ := runStream(t, src, [][]byte{src}, "strict")
			checkCanonicalInvariants(t, src, blocks)
			checkModelSpans(t, src, blocks)
			kind := deviations[row.ID]
			if kind != devNone {
				covered[row.ID] = true
			}
			checkRowExpectation(t, row, blocks, kind)
		})
	}
	for id, kind := range deviations {
		if !covered[id] {
			t.Errorf("deviation %s (%s) lacks a corpus row", id, kind)
		}
	}
}

var deviationChecks = map[string]func(*testing.T, corpus.Case, []marksani.Block){
	devNone:        checkRowExact,
	devHealing:     checkRowHealing,
	devAutolink:    checkRowAutolink,
	devRepaired:    checkRowRepaired,
	devExcess:      checkRowExcess,
	devTables1:     checkRowTables1,
	devTables3:     checkRowTables3,
	devMathOpeners: checkRowMathOpeners,
	devMathReading: checkRowMathFormula,
	devMathFences:  checkRowMathFences,
	devMathEnv:     checkRowMathEnv,
}

func checkRowExpectation(t *testing.T, row corpus.Case, blocks []marksani.Block, kind string) {
	t.Helper()
	if check, ok := deviationChecks[kind]; ok {
		check(t, row, blocks)
		return
	}
	t.Errorf("unknown deviation kind %q for %s", kind, row.ID)
}

func checkRowExact(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	compareEvents(t, row, blocks)
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkRowHealing(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	checkHealingGrades(t, row, blocks)
}

func checkRowAutolink(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	compareEventsIgnoringLinks(t, row, blocks)
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
	checkAutolinkDeviation(t, row, blocks)
}

func checkRowRepaired(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	requireSomeRepair(t, blocks)
	compareBlockStructure(t, row, blocks)
	checkRepairedProjection(t, row, blocks)
}

func checkRowExcess(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	requireDiagnostic(t, blocks, marksani.ReasonExcessCells)
	compareEvents(t, row, excessTruncatedBlocks(blocks))
}

func checkRowTables1(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	checkTables1(t, blocks)
	compareTables1Events(t, row, blocks)
}

func checkRowTables3(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	requireDiagnostic(t, blocks, marksani.ReasonExcessCells)
	requireRepairReason(t, blocks, marksani.ReasonUnclosedCode)
	compareTables3Events(t, blocks)
}

func checkRowMathFormula(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	requireInlineFormula(t, blocks)
	compareEventsTransformed(t, row, blocks, splitMathExpectedEvents)
}

func checkRowMathOpeners(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	requireInlineFormula(t, blocks)
	compareMathOpenerEvents(t, row, blocks)
}

func checkRowMathFences(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	checkMathFences(t, blocks)
	compareEventsTransformed(t, row, blocks, func(events []strictEvent) []strictEvent {
		return mathFenceEvents(events, row)
	})
}

func checkRowMathEnv(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	checkNoFormula(t, blocks)
	compareEventsTransformed(t, row, blocks, func(events []strictEvent) []strictEvent {
		return mathEnvEvents(events, row)
	})
}

func compareEvents(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	compareEventsMode(t, row, blocks, false)
}

func compareEventsIgnoringLinks(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	compareEventsMode(t, row, blocks, true)
}

func compareEventsMode(t *testing.T, row corpus.Case, blocks []marksani.Block, ignoreLinks bool) {
	t.Helper()
	got := subjectEvents(blocks)
	want := expectedEvents(row.Expected.Children)
	if ignoreLinks {
		clearEventLinks(got)
		clearEventLinks(want)
		got = normalizeIgnoringLinks(got)
		want = normalizeIgnoringLinks(want)
	}
	if !slices.Equal(got, want) {
		t.Errorf("strict events for %q differ\n%s", row.Markdown, eventDiff(got, want))
	}
}

func clearEventLinks(events []strictEvent) {
	for i := range events {
		events[i].link = ""
		events[i].title = ""
	}
}

func normalizeIgnoringLinks(events []strictEvent) []strictEvent {
	var out []strictEvent
	for _, event := range events {
		appendEvent(&out, event)
	}
	return out
}

func eventDiff(got, want []strictEvent) string {
	n := min(len(got), len(want))
	for i := range n {
		if got[i] != want[i] {
			return fmt.Sprintf("first difference at event %d:\n got %+v\nwant %+v\n(len got=%d want=%d)", i, got[i], want[i], len(got), len(want))
		}
	}
	return fmt.Sprintf("event counts differ: got %d want %d; extra got=%+v want=%+v", len(got), len(want), got[n:], want[n:])
}

func requireAllExact(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	walkRuns(blocks, func(r marksani.Run) {
		if r.Grade != marksani.Exact || r.Reason != "" {
			t.Errorf("run %q grade=%d reason=%q, want exact", r.Text, r.Grade, r.Reason)
		}
	})
	walkBlocks(blocks, func(b marksani.Block) {
		if len(b.Diagnostics) != 0 {
			t.Errorf("%s span=%d:%d diagnostics=%+v, want none", b.Kind, b.Span.Start, b.Span.End, b.Diagnostics)
		}
	})
}

func requireExactOrAmbiguous(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	walkRuns(blocks, func(r marksani.Run) {
		if r.Grade == marksani.High || r.Grade == marksani.Medium {
			t.Errorf("run %q grade=%d reason=%q, want exact or ambiguous", r.Text, r.Grade, r.Reason)
		}
		if r.Grade == marksani.Exact && r.Reason != "" {
			t.Errorf("run %q grade=%d reason=%q, want exact with empty reason", r.Text, r.Grade, r.Reason)
		}
		if r.Grade == marksani.Unsure && r.Reason != marksani.ReasonAmbiguous {
			t.Errorf("run %q grade=%d reason=%q, want unsure with reason %q", r.Text, r.Grade, r.Reason, marksani.ReasonAmbiguous)
		}
		if r.Grade != marksani.Exact && r.Reason == "" {
			t.Errorf("run %q grade=%d reason=%q, want non-exact with a reason", r.Text, r.Grade, r.Reason)
		}
	})
}

func requireNoDiagnostics(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	walkBlocks(blocks, func(b marksani.Block) {
		if len(b.Diagnostics) != 0 {
			t.Errorf("%s span=%d:%d diagnostics=%+v, want none", b.Kind, b.Span.Start, b.Span.End, b.Diagnostics)
		}
	})
}

func requireSomeRepair(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	found := false
	walkRuns(blocks, func(r marksani.Run) {
		if (r.Grade == marksani.High || r.Grade == marksani.Medium) && r.Reason != "" {
			found = true
		}
	})
	if !found {
		t.Errorf("repaired row has no High or Medium run with a reason")
	}
}

func requireRepairReason(t *testing.T, blocks []marksani.Block, reason marksani.Reason) {
	t.Helper()
	found := false
	walkRuns(blocks, func(r marksani.Run) {
		if r.Reason == reason && r.Grade != marksani.Exact {
			found = true
		}
	})
	if !found {
		t.Errorf("no repaired run with reason %q", reason)
	}
}

func requireDiagnostic(t *testing.T, blocks []marksani.Block, reason marksani.Reason) {
	t.Helper()
	found := false
	walkBlocks(blocks, func(b marksani.Block) {
		for _, d := range b.Diagnostics {
			if d.Reason == reason {
				found = true
			}
		}
	})
	if !found {
		t.Errorf("no diagnostic with reason %q", reason)
	}
}

func requireInlineFormula(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	found := false
	walkRuns(blocks, func(r marksani.Run) {
		if r.Kind == marksani.InlineFormula {
			found = true
		}
	})
	if !found {
		t.Errorf("no inline formula run")
	}
}

func checkMathFences(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	found := false
	walkBlocks(blocks, func(b marksani.Block) {
		if b.Kind == marksani.CodeBlock && slices.Contains([]string{"math", "latex", "tex", "katex"}, b.Language) {
			found = true
		}
		if b.Kind == marksani.Formula {
			t.Errorf("math fence became a formula block")
		}
	})
	if !found {
		t.Errorf("no math-language code block")
	}
}

func checkNoFormula(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	walkBlocks(blocks, func(b marksani.Block) {
		if b.Kind == marksani.Formula {
			t.Errorf("LaTeX environment became a formula block")
		}
	})
	walkRuns(blocks, func(r marksani.Run) {
		if r.Kind == marksani.InlineFormula {
			t.Errorf("LaTeX environment became an inline formula")
		}
	})
}

func checkTables1(t *testing.T, blocks []marksani.Block) {
	t.Helper()
	content := contentBlocks(blocks)
	if len(content) != 1 || content[0].Kind != marksani.Paragraph {
		t.Fatalf("missing-separator table at finish: %+v", content)
	}
	if text := projectedText(content[0]); !strings.Contains(text, "| A | B |") || !strings.Contains(text, "| x | y |") {
		t.Errorf("literal table text lost: %q", text)
	}
}

func checkHealingGrades(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	if healingFinalReadings(t, row, blocks) {
		return
	}
	switch row.Role {
	case "heal":
		compareEvents(t, row, blocks)
		if !hasHighMediumRepair(blocks) {
			requireExactOrAmbiguous(t, blocks)
		}
	case "keep":
		compareEvents(t, row, blocks)
		requireExactOrAmbiguous(t, blocks)
		requireNoDiagnostics(t, blocks)
	case "opaque":
		compareEvents(t, row, blocks)
		requireAllExact(t, blocks)
	default:
		if row.Confidence != "literal" {
			requireSomeRepair(t, blocks)
		} else {
			compareEvents(t, row, blocks)
			requireExactOrAmbiguous(t, blocks)
		}
	}
}

func healingFinalReadings(t *testing.T, row corpus.Case, blocks []marksani.Block) bool {
	t.Helper()
	switch row.ID {
	case "healing-22":
		checkHealing22(t, row, blocks)
	case "healing-31":
		checkHealing31(t, row, blocks)
	case "healing-35":
		checkHealing35(t, row, blocks)
	case "healing-61":
		checkHealing61(t, row, blocks)
	case "healing-64":
		checkHealing64(t, row, blocks)
	case "healing-67":
		checkHealing67(t, row, blocks)
	case "healing-70":
		checkHealing70(t, row, blocks)
	default:
		return false
	}
	return true
}

func projectedAll(blocks []marksani.Block) string {
	var b strings.Builder
	for _, block := range contentBlocks(blocks) {
		b.WriteString(projectedText(block))
	}
	return b.String()
}

func hasKindBlock(blocks []marksani.Block, kind marksani.BlockKind) bool {
	found := false
	walkBlocks(blocks, func(b marksani.Block) {
		if b.Kind == kind {
			found = true
		}
	})
	return found
}

func checkHealing22(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	if got := projectedAll(blocks); got != row.Markdown {
		t.Errorf("healing-22 final projection %q, want literal %q", got, row.Markdown)
	}
	walkRuns(blocks, func(r marksani.Run) {
		if r.Style&marksani.Strong != 0 {
			t.Errorf("healing-22 final run %q is strong, want literal", r.Text)
		}
	})
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkHealing31(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	found := false
	walkRuns(blocks, func(r marksani.Run) {
		if r.Kind == marksani.InlineCode && r.Text == "b" {
			found = true
		}
	})
	if !found {
		t.Errorf("healing-31 final reading has no code run %q: %s", "b", canonicalString(blocks))
	}
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkHealing35(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	content := contentBlocks(blocks)
	if len(content) != 2 {
		t.Fatalf("healing-35 final reading has %d content blocks, want 2: %s", len(content), canonicalString(blocks))
	}
	runs := content[0].Runs
	if len(runs) != 1 || runs[0].Kind != marksani.InlineCode || runs[0].Text != "value" || runs[0].Grade != marksani.High || runs[0].Reason != marksani.ReasonUnclosedCode {
		t.Errorf("healing-35 first block runs %+v, want one unclosed code run %q at grade High", runs, "value")
	}
	if got := projectedText(content[1]); got != "next" {
		t.Errorf("healing-35 second-block projection %q, want %q", got, "next")
	}
	requireNoDiagnostics(t, blocks)
}

func checkHealing61(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	if got := projectedAll(blocks); got != row.Markdown {
		t.Errorf("healing-61 final projection %q, want literal %q", got, row.Markdown)
	}
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkHealing64(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	content := contentBlocks(blocks)
	if len(content) != 1 || content[0].Kind != marksani.Heading || content[0].Level != 2 {
		t.Errorf("healing-64 final reading %+v, want one level-2 heading", content)
	}
	if got := projectedAll(blocks); got != "Notes" {
		t.Errorf("healing-64 final projection %q, want %q", got, "Notes")
	}
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkHealing67(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	if !hasKindBlock(blocks, marksani.Quote) {
		t.Errorf("healing-67 final reading has no quote block: %s", canonicalString(blocks))
	}
	if got := projectedAll(blocks); got != "42" {
		t.Errorf("healing-67 final projection %q, want %q", got, "42")
	}
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func checkHealing70(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	if !hasKindBlock(blocks, marksani.Table) {
		t.Errorf("healing-70 final reading has no table block: %s", canonicalString(blocks))
	}
	if got := projectedAll(blocks); got != "ABval" {
		t.Errorf("healing-70 final projection %q, want %q", got, "ABval")
	}
	requireExactOrAmbiguous(t, blocks)
	requireNoDiagnostics(t, blocks)
}

func hasHighMediumRepair(blocks []marksani.Block) bool {
	found := false
	walkRuns(blocks, func(r marksani.Run) {
		if (r.Grade == marksani.High || r.Grade == marksani.Medium) && r.Reason != "" {
			found = true
		}
	})
	return found
}

func expectedDestinations(node corpus.Node, out *[]string) {
	if node.Destination != nil {
		*out = append(*out, *node.Destination)
	}
	for _, child := range node.Children {
		expectedDestinations(child, out)
	}
}

func checkAutolinkDeviation(t *testing.T, row corpus.Case, blocks []marksani.Block) {
	t.Helper()
	var dests []string
	expectedDestinations(row.Expected, &dests)
	links := subjectLinks(blocks)
	for _, dest := range dests {
		if !strings.HasPrefix(dest, "http://www.") && !strings.HasPrefix(dest, "mailto:") {
			continue
		}
		for _, link := range links {
			if link.dest == dest {
				t.Errorf("extended autolink %q is bound, want disabled", dest)
			}
		}
	}
}

func checkCanonicalInvariants(t *testing.T, src []byte, blocks []marksani.Block) {
	t.Helper()
	at := 0
	for _, b := range blocks {
		if b.Span.Start != at || b.Span.End <= at || b.Span.End > len(src) {
			t.Fatalf("top-level tiling breaks at byte %d: %s span=%d:%d of %d", at, b.Kind, b.Span.Start, b.Span.End, len(src))
		}
		if want := "strict#" + strconv.Itoa(b.Span.Start); b.ID != want {
			t.Fatalf("block ID %q at byte %d, want %q", b.ID, b.Span.Start, want)
		}
		at = b.Span.End
	}
	if at != len(src) {
		t.Fatalf("top-level blocks cover %d of %d bytes", at, len(src))
	}
	for i := range blocks {
		checkBlockInvariant(t, src, blocks[i], true)
	}
}

func checkBlockInvariant(t *testing.T, src []byte, block marksani.Block, top bool) {
	t.Helper()
	if !top && block.ID != "" {
		t.Errorf("child %s has ID %q", block.Kind, block.ID)
	}
	checkBlockDiagnostics(t, block)
	for _, r := range block.Runs {
		checkRunInvariant(t, src, block, r)
	}
	checkBlockChildren(t, src, block)
}

func checkBlockDiagnostics(t *testing.T, block marksani.Block) {
	t.Helper()
	for _, d := range block.Diagnostics {
		if d.Span.Start < block.Span.Start || d.Span.End > block.Span.End || d.Span.Start > d.Span.End {
			t.Errorf("diagnostic %+v outside %s span=%d:%d", d, block.Kind, block.Span.Start, block.Span.End)
		}
	}
}

func checkBlockChildren(t *testing.T, src []byte, block marksani.Block) {
	t.Helper()
	childAt := block.Span.Start
	for _, child := range block.Children {
		if child.Span.Start < childAt || child.Span.End > block.Span.End || child.Span.Start > child.Span.End {
			t.Errorf("child %s span=%d:%d outside %s after byte %d", child.Kind, child.Span.Start, child.Span.End, block.Kind, childAt)
		}
		childAt = child.Span.End
		checkBlockInvariant(t, src, child, false)
	}
}

func checkRunInvariant(t *testing.T, src []byte, block marksani.Block, r marksani.Run) {
	t.Helper()
	if r.Span.Start < block.Span.Start || r.Span.End > block.Span.End || r.Span.Start > r.Span.End {
		t.Errorf("run %s span=%d:%d outside %s span=%d:%d", r.Kind, r.Span.Start, r.Span.End, block.Kind, block.Span.Start, block.Span.End)
	}
	checkRunBodyInvariant(t, r)
	checkRunGradeInvariant(t, r)
	if r.Link != "" {
		checkLinkInvariant(t, src, r)
	}
	if r.ImageURL != "" && (r.Kind != marksani.Image || safeTarget(r.ImageURL) != r.ImageURL) {
		t.Errorf("unsafe or misplaced image target %q on %s run", r.ImageURL, r.Kind)
	}
}

func checkRunBodyInvariant(t *testing.T, r marksani.Run) {
	t.Helper()
	for _, body := range r.Body {
		if body.Start < r.Span.Start || body.End > r.Span.End {
			t.Errorf("body span %+v outside run span=%d:%d", body, r.Span.Start, r.Span.End)
		}
	}
}

func checkRunGradeInvariant(t *testing.T, r marksani.Run) {
	t.Helper()
	if r.Grade == marksani.Exact && r.Reason != "" {
		t.Errorf("exact run %q carries reason %q", r.Text, r.Reason)
	}
	if r.Grade != marksani.Exact && r.Reason == "" {
		t.Errorf("repaired run %q (grade %d) carries no reason", r.Text, r.Grade)
	}
}

func checkLinkInvariant(t *testing.T, src []byte, r marksani.Run) {
	t.Helper()
	if r.Style&marksani.Linked == 0 {
		t.Errorf("link %q on unlinked run %q", r.Link, r.Text)
	}
	if safeTarget(r.Link) != r.Link {
		t.Errorf("unsafe link target %q", r.Link)
	}
	if r.LinkStart < 0 || r.LinkStart >= len(src) || (src[r.LinkStart] != '[' && src[r.LinkStart] != '<') {
		t.Errorf("link start %d for %q does not point at a bracket", r.LinkStart, r.Link)
	}
}

func cmarkBinary(t *testing.T) string {
	t.Helper()
	path := os.Getenv("CMARK_BIN")
	if path == "" {
		found, err := exec.LookPath("cmark")
		if err != nil {
			t.Skipf("cmark 0.31.2 binary not available (CMARK_BIN unset and no cmark on PATH); cmark fixture integrity not run, mendmark conformance still covered by TestCorpusStrictCanonical")
		}
		path = found
	}
	version, err := cmarkOutput(path, []string{"--version"}, "")
	if err != nil {
		t.Skipf("cmark at %s cannot report a version: %v; cmark fixture integrity not run, mendmark conformance still covered by TestCorpusStrictCanonical", path, err)
	}
	if !strings.Contains(string(version), "0.31.2") {
		t.Skipf("cmark at %s reports %q, want 0.31.2; cmark fixture integrity not run, mendmark conformance still covered by TestCorpusStrictCanonical", path, strings.TrimSpace(string(version)))
	}
	return path
}

func cmarkOutput(path string, args []string, input string) ([]byte, error) {
	cmd := exec.Command(path, args...) //nolint:gosec // G204: path from CMARK_BIN or exec.LookPath, pinned by version check
	cmd.Stdin = strings.NewReader(input)
	return cmd.Output()
}

func checkCmarkRow(t *testing.T, path string, row corpus.Case) {
	t.Helper()
	out, err := cmarkOutput(path, []string{"--unsafe"}, row.Markdown)
	if err != nil {
		t.Fatalf("cmark: %v", err)
	}
	if string(out) != *row.HTML {
		t.Errorf("cmark fixture output for %q\n got %q\nwant %q", row.Markdown, out, *row.HTML)
	}
	blocks, _ := runStream(t, []byte(row.Markdown), [][]byte{[]byte(row.Markdown)}, "strict")
	compareEvents(t, row, blocks)
}

func TestCmarkFixtureIntegrity(t *testing.T) {
	path := cmarkBinary(t)
	rows, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	deviations := deviationMap()
	for _, row := range rows {
		if !strings.HasPrefix(row.ID, "commonmark-") || deviations[row.ID] != devNone || row.HTML == nil {
			continue
		}
		t.Run(row.ID, func(t *testing.T) {
			checkCmarkRow(t, path, row)
		})
	}
}
