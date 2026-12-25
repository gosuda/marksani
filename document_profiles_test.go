package marksani_test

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

type profile struct {
	family      string
	first, last int
	exclusion   string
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
		{"tables", 2, 4, ""},
		{"math", 1, 28, ""},
		{"healing", 1, 72, "Provisional repairs apply only to the healing preview."},
	} {
		for i := p.first; i <= p.last; i++ {
			profiles[fmt.Sprintf("%s-%d", p.family, i)] = p.exclusion
		}
	}
	return profiles
}

func previewProfiles() map[string]bool {
	profiles := make(map[string]bool)
	for _, p := range []profile{
		{"tables", 1, 1, ""},
		{"healing", 1, 72, ""},
	} {
		for i := p.first; i <= p.last; i++ {
			profiles[fmt.Sprintf("%s-%d", p.family, i)] = true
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
			if reason != "" {
				t.Skip(reason)
			}
			checkMeaning(t, row)
		})
	}
	for id := range profiles {
		t.Errorf("%s: profile lacks a row", id)
	}
}

func TestCorpusPreviewMeaning(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	profiles := previewProfiles()
	for _, row := range rows {
		if row.Rule == "" {
			continue
		}
		ok := profiles[row.ID]
		delete(profiles, row.ID)
		t.Run(row.ID, func(t *testing.T) {
			if !ok {
				t.Fatal("no preview profile")
			}
			checkPreviewMeaning(t, row)
		})
	}
	for id := range profiles {
		t.Errorf("%s: preview profile lacks a row", id)
	}
}

func checkMeaning(t *testing.T, row corpus.Case) {
	t.Helper()
	src := []byte(row.Markdown)
	var got, want meaning
	got.blocks(marksani.Blocks(src), false)
	want.nodes(row.Expected.Children, 0, false)
	if !slices.Equal(got, want) {
		t.Errorf("blocks for %q\n got %#v\nwant %#v", row.Markdown, got, want)
	}
	if row.HTML != nil && !containsRaw(row.Expected) {
		wantHTML := htmlSpelling.Replace(*row.HTML)
		if h := marksani.Render(src); h != wantHTML {
			t.Errorf("HTML for %q\n got %q\nwant %q", row.Markdown, h, wantHTML)
		}
	}
}

func checkPreviewMeaning(t *testing.T, row corpus.Case) {
	t.Helper()
	src := []byte(row.Markdown)
	var got, want meaning
	got.blocks(marksani.PreviewBlocks(src), false)
	want.nodes(row.Expected.Children, 0, false)
	if !slices.Equal(got, want) {
		t.Errorf("preview blocks for %q (%s)\n got %#v\nwant %#v", row.Markdown, row.Rule, got, want)
	}
}

func containsRaw(n corpus.Node) bool {
	return n.Kind == "html_block" || n.Kind == "html" || slices.ContainsFunc(n.Children, containsRaw)
}

var htmlSpelling = strings.NewReplacer(
	" />", ">",
	`<th align="`, `<th style="text-align:`,
	`<td align="`, `<td style="text-align:`,
)

// Compare only structure and visible runs. Block destinations have a more
// restrictive policy than the references. Span checks run independently.
type event struct {
	kind, text string
	style      marksani.Style
	pending    bool
}

type meaning []event

func (m *meaning) emit(kind, text string, style marksani.Style, pending bool) {
	n := len(*m)
	if n > 0 && canMergeText((*m)[n-1], kind, style, pending) {
		(*m)[n-1].text += text
		return
	}
	*m = append(*m, event{kind: kind, text: text, style: style, pending: pending})
}

func canMergeText(prev event, kind string, style marksani.Style, pending bool) bool {
	return kind == "text" && prev.kind == "text" && prev.style == style && prev.pending == pending
}

var leafStyle = map[string]marksani.Style{"strong": marksani.Strong, "emphasis": marksani.Emphasis, "strike": marksani.Strike}

func (m *meaning) nodes(nodes []corpus.Node, style marksani.Style, pending bool) {
	for i, n := range nodes {
		switch n.Kind {
		case "html", "html_block":
			continue
		case "pending_link":
			m.nodes(n.Children, style, true)
		case "strong", "emphasis", "strike", "link", "body", "head":
			m.nodes(n.Children, style|leafStyle[n.Kind], pending)
		case "break":
			m.emit("break", "\n", style, pending)
		case "text", "code", "image", "pending_image", "math":
			m.emit(n.Kind, referenceLabel(nodes, i), style, pending)
		case "checkbox":
			m.emit("task", strconv.FormatBool(*n.Checked), 0, false)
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

func containerAttr(n corpus.Node) (string, string) {
	switch n.Kind {
	case "header", "cell":
		if n.Align != nil {
			return "cell", *n.Align
		}
		return "cell", ""
	case "ordered_list":
		if n.Start != nil {
			return n.Kind, *n.Start
		}
		return n.Kind, "1"
	case "code_block":
		if n.Info != nil {
			return n.Kind, *n.Info
		}
	}
	return n.Kind, ""
}

func (m *meaning) container(n corpus.Node) {
	kind, value := containerAttr(n)
	m.emit(kind, value, 0, false)
	if (n.Kind == "code_block" || n.Kind == "display_math") && *n.Text != "" {
		m.emit("text", *n.Text, 0, false)
	}
	m.nodes(n.Children, 0, false)
	m.emit("end", "", 0, false)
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
		m.emit(kind, value, 0, false)
		if b.Task != "" {
			m.emit("task", strconv.FormatBool(b.Task == marksani.TaskDone), 0, false)
		}
		m.runs(b.Runs)
		if needsFinalLF(b) {
			m.emit("text", "\n", 0, false)
		}
		m.blocks(b.Children, b.Tight || b.Kind == marksani.ListItem && tight)
		m.emit("end", "", 0, false)
	}
}

// The reference includes a final LF for unfinished code. Runs preserve EOF.
func needsFinalLF(b marksani.Block) bool {
	return b.Fence == marksani.OpenFence && len(b.Runs) > 0 && !strings.HasSuffix(b.Runs[len(b.Runs)-1].Text, "\n")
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
		return kind, strconv.Itoa(b.Start)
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
		m.emit(kind, r.Text, r.Style, r.PendingLink)
	}
}

func TestMeaningRejectsWrongHeadingAndLabel(t *testing.T) {
	var got meaning
	got.blocks(marksani.Blocks([]byte("## Notes")), false)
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
		want.nodes([]corpus.Node{{Kind: tc.kind, Children: []corpus.Node{child}}}, 0, false)
		if slices.Equal(got, want) != tc.matches {
			t.Errorf("comparing %s %q to the same rendered heading, want match = %v", tc.kind, tc.label, tc.matches)
		}
	}
}
