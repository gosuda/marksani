package proptest

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

type corpusProfile struct {
	family      string
	first, last int
	exclusion   string
}

func proptestCorpusProfiles() map[string]string {
	profiles := make(map[string]string)
	for _, p := range []corpusProfile{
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
	for _, id := range []string{
		"cjk-27", "commonmark-42", "commonmark-91", "commonmark-341", "commonmark-347", "commonmark-348",
		"commonmark-365", "commonmark-442", "commonmark-444", "commonmark-454", "commonmark-456",
		"commonmark-471", "commonmark-472", "commonmark-475", "commonmark-476", "commonmark-477",
		"commonmark-480", "commonmark-481", "commonmark-493", "commonmark-497", "commonmark-563", "gfm-492",
	} {
		profiles[id] = "repaired"
	}
	for _, id := range []string{"commonmark-12", "commonmark-14", "commonmark-515", "commonmark-529", "commonmark-592"} {
		profiles[id] = "`\\[` and `\\(` open math in this dialect."
	}
	for _, id := range []string{"gfm-204", "tables-2"} {
		profiles[id] = "Excess body cells stay visible."
	}
	for _, id := range []string{"math-9", "math-18", "math-22"} {
		profiles[id] = "The row describes the math package scanner; the root grammar reads math."
	}
	return profiles
}

type corpusEvent struct {
	kind, text string
	style      marksani.Style
}

type corpusMeaning []corpusEvent

func (m *corpusMeaning) emit(kind, text string, style marksani.Style) {
	n := len(*m)
	if kind == "text" && n > 0 && (*m)[n-1].kind == kind && (*m)[n-1].style == style {
		(*m)[n-1].text += text
		return
	}
	*m = append(*m, corpusEvent{kind, text, style})
}

var corpusLeafStyle = map[string]marksani.Style{"strong": marksani.Strong, "emphasis": marksani.Emphasis, "strike": marksani.Strike}

func (m *corpusMeaning) nodes(nodes []corpus.Node, style marksani.Style) {
	for i, n := range nodes {
		switch n.Kind {
		case "html":
			m.emit("text", *n.Text, style)
		case "strong", "emphasis", "strike", "link", "body", "head":
			m.nodes(n.Children, style|corpusLeafStyle[n.Kind])
		case "break":
			m.emit("break", "\n", style)
		case "text", "code", "image":
			m.emit(n.Kind, corpusReferenceLabel(nodes, i), style)
		case "checkbox":
			m.emit("task", strconv.FormatBool(*n.Checked), 0)
		case "html_block", "math", "display_math":
			m.leaf(n, style)
		default:
			m.container(n)
		}
	}
}

func corpusReferenceLabel(nodes []corpus.Node, i int) string {
	label := *nodes[i].Text
	if i > 0 && nodes[i-1].Kind == "checkbox" {
		return strings.TrimPrefix(label, " ")
	}
	return label
}

func (m *corpusMeaning) leaf(n corpus.Node, style marksani.Style) {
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

func (m *corpusMeaning) container(n corpus.Node) {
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

var corpusBlockKinds = map[marksani.BlockKind]string{
	marksani.UnorderedList: "list", marksani.ListItem: "item",
	marksani.TableHeader: "row", marksani.TableRow: "row", marksani.TableCell: "cell",
}

func (m *corpusMeaning) blocks(blocks []marksani.Block, tight bool) {
	for _, b := range blocks {
		if tight && b.Kind == marksani.Paragraph {
			m.runs(b.Runs)
			continue
		}
		kind, value := corpusEventKind(b)
		m.emit(kind, value, 0)
		if b.Task != "" {
			m.emit("task", strconv.FormatBool(b.Task == marksani.TaskDone), 0)
		}
		m.runs(b.Runs)
		if corpusNeedsFinalLF(b) {
			m.emit("text", "\n", 0)
		}
		m.blocks(b.Children, b.Tight || b.Kind == marksani.ListItem && tight)
		m.emit("end", "", 0)
	}
}

func corpusNeedsFinalLF(b marksani.Block) bool {
	return b.Kind == marksani.CodeBlock && b.Fence == marksani.OpenFence && len(b.Runs) > 0 && !strings.HasSuffix(b.Runs[len(b.Runs)-1].Text, "\n")
}

func corpusEventKind(b marksani.Block) (string, string) {
	kind := corpusBlockKinds[b.Kind]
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

func (m *corpusMeaning) runs(runs []marksani.Run) {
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

func contentBlocks(blocks []marksani.Block) []marksani.Block {
	return slices.DeleteFunc(slices.Clone(blocks), func(b marksani.Block) bool { return b.Kind == marksani.Trivia })
}

func chunkedSealed(t *testing.T, src []byte) []marksani.Block {
	t.Helper()
	live := start(t, src)
	for i := 0; i < len(src); i++ {
		live.feed(t, src[i:i+1])
		if i%13 == 12 {
			live.call(t, "Preview", live.stream.Preview)
		}
	}
	live.call(t, "Preview", live.stream.Preview)
	live.call(t, "Finish", live.stream.Finish)
	v, err := live.view()
	if err != nil {
		t.Fatal(err)
	}
	if !v.final || v.through != len(src) || len(v.tail) != 0 {
		t.Fatalf("chunked finish view = %+v for %q", v, src)
	}
	requireIndependentPartition(t, src, v.sealed)
	return v.sealed
}

func checkCorpusRow(t *testing.T, row corpus.Case, reason string) {
	t.Helper()
	src := []byte(row.Markdown)
	switch reason {
	case "":
		var got, want corpusMeaning
		got.blocks(contentBlocks(chunkedSealed(t, src)), false)
		want.nodes(row.Expected.Children, 0)
		if !slices.Equal(got, want) {
			t.Errorf("chunked blocks for %q\n got %#v\nwant %#v", row.Markdown, got, want)
		}
	case "repaired":
		batch := finish(t, src)
		if got := chunkedSealed(t, src); !slices.EqualFunc(got, batch.sealed, func(a, b marksani.Block) bool {
			return fmt.Sprintf("%#v", a) == fmt.Sprintf("%#v", b)
		}) {
			t.Errorf("chunked repaired blocks for %q differ from the whole feed", row.Markdown)
		}
	default:
		t.Skip(reason)
	}
}

func TestChunkedStreamMatchesCorpusOracle(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	profiles := proptestCorpusProfiles()
	for _, row := range rows {
		reason, ok := profiles[row.ID]
		delete(profiles, row.ID)
		t.Run(row.ID, func(t *testing.T) {
			if !ok {
				t.Fatal("no corpus profile")
			}
			checkCorpusRow(t, row, reason)
		})
	}
	for id := range profiles {
		t.Errorf("%s: profile lacks a row", id)
	}
}
