package marksani_test

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

type profile struct {
	family      string
	first, last int
	exclusion   string
}

const repaired = "end of input keeps a repair"

// Each row ends its message inside unfinished syntax. The reading names every
// block, run, style, target and repair, so lost text or a changed grade fails.
var repairedReadings = map[string]string{
	"cjk-27":         "paragraph(\"미닫힘 ...\"/4!1:unclosed emphasis )",
	"commonmark-42":  "unordered_list(list_item(paragraph(\"one\"!1:unclosed code span ))list_item(paragraph(\"two\" \"`\" )))",
	"commonmark-91":  "heading(\"Foo\"!1:unclosed code span )paragraph(\"`\" )heading(\"<a title=\\\"a lot\"!3:ambiguous delimiter )paragraph(\"of dashes\\\"/>\" )",
	"commonmark-341": "paragraph(\"foo\"/2!1:unclosed emphasis \"*\"/2!1:unclosed emphasis )",
	"commonmark-347": "paragraph(\"foo\"!1:unclosed code span )",
	"commonmark-348": "paragraph(\"foo\"!1:unclosed code span )",
	"commonmark-365": "paragraph(\"foo\"/2!1:unclosed emphasis \"*\"/2!1:unclosed emphasis )",
	"commonmark-442": "paragraph(\"foo\"/1!1:unclosed emphasis )",
	"commonmark-444": "paragraph(\"foo\"/3!1:unclosed emphasis )",
	"commonmark-454": "paragraph(\"foo\"/1!1:unclosed emphasis )",
	"commonmark-456": "paragraph(\"foo\"/3!1:unclosed emphasis )",
	"commonmark-471": "paragraph(\"foo \"/1!1:unclosed emphasis \"bar baz\"/1!1:unclosed emphasis )",
	"commonmark-472": "paragraph(\"foo \"/2!1:unclosed emphasis \"bar baz\"/2!1:unclosed emphasis )",
	"commonmark-475": "paragraph(\"<img src=\\\"foo\\\" title=\\\"*\\\"/>\"/2!1:unclosed emphasis )",
	"commonmark-476": "paragraph(\"<a href=\\\"**\\\">\"/1!1:unclosed emphasis )",
	"commonmark-477": "paragraph(\"<a href=\\\"__\\\">\"/1!1:unclosed emphasis )",
	"commonmark-480": "paragraph(\"a\"/1!1:unclosed emphasis \"https://foo.bar/?q=**\"/9<https://foo.bar/?q=**>!1:unclosed emphasis )",
	"commonmark-481": "paragraph(\"a\"/1!1:unclosed emphasis \"https://foo.bar/?q=__\"/9<https://foo.bar/?q=__>!1:unclosed emphasis )",
	"commonmark-493": "paragraph(\"link\"/8!2:incomplete link )",
	"commonmark-497": "paragraph(\"link\"/8!2:incomplete link )",
	"commonmark-563": "formula(\"foo]\"!1:unclosed formula )",
	"gfm-492":        "paragraph(\"This \" \"has a\"/4!1:unclosed emphasis )paragraph(\"new paragraph\" \"~~\" \".\" )",
}

var reviewed = map[string][]string{
	repaired: slices.Collect(maps.Keys(repairedReadings)),
	"`\\[` and `\\(` open math in this dialect.":                               {"commonmark-12", "commonmark-14", "commonmark-515", "commonmark-529", "commonmark-592"},
	"Excess body cells stay visible.":                                          {"gfm-204", "tables-2"},
	"The row describes the math package scanner; the root grammar reads math.": {"math-9", "math-18", "math-22"},
}

// Only these IDs have a reviewed final-output profile. No family wildcard
// can silently include or exclude a newly added case.
func corpusProfiles() map[string]string {
	profiles := make(map[string]string)
	for _, p := range []profile{
		{"commonmark", 1, 652, ""},
		{"gfm", 198, 205, ""},
		{"gfm", 279, 280, ""},
		{"gfm", 491, 492, ""},
		{"gfm", 621, 631, "Extended autolinks are disabled."},
		{"cjk", 1, 32, ""},
		{"fences", 1, 7, ""},
		{"tables", 1, 1, "Missing delimiter rows require H24 preview repairs."},
		{"tables", 2, 2, ""},
		{"tables", 3, 3, "The table dialect requires an escaped pipe even in a code span."},
		{"tables", 4, 4, ""},
		{"math", 1, 6, ""},
		{"math", 7, 22, ""},
		{"math", 23, 26, "Math code fences stay code blocks."},
		{"math", 27, 28, "LaTeX environments are not math delimiters."},
		{"healing", 1, 72, "Provisional repairs apply only to the healing preview."},
	} {
		for i := p.first; i <= p.last; i++ {
			profiles[fmt.Sprintf("%s-%d", p.family, i)] = p.exclusion
		}
	}
	for reason, ids := range reviewed {
		for _, id := range ids {
			profiles[id] = reason
		}
	}
	return profiles
}

func TestCorpusMeaning(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	profiles := corpusProfiles()
	for _, row := range rows {
		reason, ok := profiles[row.ID]
		delete(profiles, row.ID)
		t.Run(row.ID, func(t *testing.T) {
			if !ok {
				t.Fatal("no corpus profile")
			}
			switch reason {
			case "":
				checkMeaning(t, row)
			case repaired:
				checkRepaired(t, row)
			default:
				t.Skip(reason)
			}
		})
	}
	for id := range profiles {
		t.Errorf("%s: profile lacks a row", id)
	}
}

func checkMeaning(t *testing.T, row corpus.Case) {
	t.Helper()
	src := []byte(row.Markdown)
	var got, want meaning
	got.blocks(blocksOf(t, src), false)
	want.nodes(row.Expected.Children, 0)
	if !slices.Equal(got, want) {
		t.Errorf("blocks for %q\n got %#v\nwant %#v", row.Markdown, got, want)
	}
}

func checkRepaired(t *testing.T, row corpus.Case) {
	t.Helper()
	var got strings.Builder
	writeReading(&got, blocksOf(t, []byte(row.Markdown)))
	if want := repairedReadings[row.ID]; got.String() != want {
		t.Errorf("reading of %q\n got %s\nwant %s", row.Markdown, got.String(), want)
	}
}

func writeReading(w *strings.Builder, blocks []marksani.Block) {
	for _, b := range content(blocks) {
		fmt.Fprintf(w, "%s(", b.Kind)
		for _, r := range b.Runs {
			writeRun(w, r)
		}
		writeReading(w, b.Children)
		w.WriteByte(')')
	}
}

func writeRun(w *strings.Builder, r marksani.Run) {
	w.WriteString(strconv.Quote(r.Text))
	if r.Style != 0 {
		fmt.Fprintf(w, "/%d", r.Style)
	}
	if r.Link != "" {
		fmt.Fprintf(w, "<%s>", r.Link)
	}
	if r.Grade != marksani.Exact {
		fmt.Fprintf(w, "!%d:%s", r.Grade, r.Reason)
	}
	w.WriteByte(' ')
}

// Compare only structure and visible runs. Block destinations have a more
// restrictive policy than the references. Span checks run independently.
type event struct {
	kind, text string
	style      marksani.Style
}

type meaning []event

func (m *meaning) emit(kind, text string, style marksani.Style) {
	n := len(*m)
	if kind == "text" && n > 0 && (*m)[n-1].kind == kind && (*m)[n-1].style == style {
		(*m)[n-1].text += text
		return
	}
	*m = append(*m, event{kind, text, style})
}

var leafStyle = map[string]marksani.Style{"strong": marksani.Strong, "emphasis": marksani.Emphasis, "strike": marksani.Strike}

func (m *meaning) nodes(nodes []corpus.Node, style marksani.Style) {
	for i, n := range nodes {
		switch n.Kind {
		case "html":
			m.emit("text", *n.Text, style)
		case "strong", "emphasis", "strike", "link", "body", "head":
			m.nodes(n.Children, style|leafStyle[n.Kind])
		case "break":
			m.emit("break", "\n", style)
		case "text", "code", "image":
			m.emit(n.Kind, referenceLabel(nodes, i), style)
		case "checkbox":
			m.emit("task", strconv.FormatBool(*n.Checked), 0)
		case "html_block", "math", "display_math":
			m.leaf(n, style)
		default:
			m.container(n)
		}
	}
}

// The reference HTML prints a separator after the task marker.
func referenceLabel(nodes []corpus.Node, i int) string {
	label := *nodes[i].Text
	if i > 0 && nodes[i-1].Kind == "checkbox" {
		return strings.TrimPrefix(label, " ")
	}
	return label
}

func (m *meaning) leaf(n corpus.Node, style marksani.Style) {
	switch n.Kind {
	case "math":
		m.emit(string(marksani.InlineFormula), *n.Text, style)
	case "html_block":
		m.emit(string(marksani.Literal), "", 0)
		m.emit("text", *n.Text, 0)
		m.emit("end", "", 0)
	default:
		m.emit(string(marksani.Formula), "", 0)
		m.emit("text", *n.Text, 0)
		m.emit("end", "", 0)
	}
}

func (m *meaning) container(n corpus.Node) {
	kind := n.Kind
	value := ""
	switch kind {
	case "header", "cell":
		kind = "cell"
		if n.Align != nil {
			value = *n.Align
		}
	case "ordered_list":
		value = "1"
		if n.Start != nil {
			value = *n.Start
		}
	case "code_block":
		if n.Info != nil {
			value = *n.Info
		}
	}
	m.emit(kind, value, 0)
	if n.Kind == "code_block" && *n.Text != "" {
		m.emit("text", *n.Text, 0)
	}
	m.nodes(n.Children, 0)
	m.emit("end", "", 0)
}

var blockKinds = map[marksani.BlockKind]string{
	marksani.UnorderedList: "list", marksani.ListItem: "item",
	marksani.TableHeader: "row", marksani.TableRow: "row", marksani.TableCell: "cell",
}

func (m *meaning) blocks(blocks []marksani.Block, tight bool) {
	for _, b := range blocks {
		if tight && b.Kind == marksani.Paragraph {
			m.runs(b.Runs)
			continue
		}
		kind, value := eventKind(b)
		m.emit(kind, value, 0)
		if b.Task != "" {
			m.emit("task", strconv.FormatBool(b.Task == marksani.TaskDone), 0)
		}
		m.runs(b.Runs)
		if needsFinalLF(b) {
			m.emit("text", "\n", 0)
		}
		m.blocks(b.Children, b.Tight || b.Kind == marksani.ListItem && tight)
		m.emit("end", "", 0)
	}
}

// The reference includes a final LF for unfinished code. Runs preserve EOF.
func needsFinalLF(b marksani.Block) bool {
	return b.Kind == marksani.CodeBlock && b.Fence == marksani.OpenFence && len(b.Runs) > 0 && !strings.HasSuffix(b.Runs[len(b.Runs)-1].Text, "\n")
}

func eventKind(b marksani.Block) (string, string) {
	kind := blockKinds[b.Kind]
	if kind == "" {
		kind = string(b.Kind)
	}
	if b.Kind == marksani.Heading {
		return kind + strconv.Itoa(b.Level), ""
	}
	if b.Kind == marksani.OrderedList {
		return kind, strconv.Itoa(b.StartNumber)
	}
	if b.Kind == marksani.TableCell {
		return kind, string(b.Align)
	}
	return kind, b.Language
}

func (m *meaning) runs(runs []marksani.Run) {
	for _, r := range runs {
		kind := string(r.Kind)
		if r.Kind == marksani.SoftBreak {
			kind = "text"
		}
		if r.Kind == marksani.HardBreak {
			kind = "break"
		}
		m.emit(kind, r.Text, r.Style&^marksani.Linked)
	}
}

func TestMeaningRejectsWrongHeadingAndLabel(t *testing.T) {
	var got meaning
	got.blocks(blocksOf(t, []byte("## Notes")), false)
	for _, tc := range []struct {
		kind, label string
		matches     bool
	}{
		{"heading2", "Notes", true},
		{"heading1", "Notes", false},
		{"heading2", "Other", false},
	} {
		var want meaning
		child := corpus.Node{Kind: "text", Text: &tc.label}
		want.nodes([]corpus.Node{{Kind: tc.kind, Children: []corpus.Node{child}}}, 0)
		if slices.Equal(got, want) != tc.matches {
			t.Errorf("comparing %s %q to the same rendered heading, want match = %v", tc.kind, tc.label, tc.matches)
		}
	}
}
