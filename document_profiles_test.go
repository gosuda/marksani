package marksani_test

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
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
	if containsRaw(row.Expected) {
		return
	}
	rendered := marksani.Render(src)
	if row.HTML != nil {
		wantHTML := htmlSpelling.Replace(*row.HTML)
		if rendered != wantHTML {
			t.Errorf("HTML for %q\n got %q\nwant %q", row.Markdown, rendered, wantHTML)
		}
		return
	}
	checkHTMLMeaning(t, row.Markdown, rendered, want)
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
	if !containsRaw(row.Expected) {
		checkHTMLMeaning(t, row.Markdown, marksani.Preview(src), want)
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

type htmlAttrs struct {
	class, align, start, alt string
	hasHref, checked, task   bool
}

type htmlFrame struct {
	tag       string
	leafKind  string
	emitsEnd  bool
	style     marksani.Style
	pending   bool
	codeFence bool
}

type htmlWalker struct {
	stack []htmlFrame
	out   meaning
}

func checkHTMLMeaning(t *testing.T, md, rawHTML string, want meaning) {
	t.Helper()
	dec := xml.NewDecoder(strings.NewReader("<root>" + rawHTML + "</root>"))
	dec.Strict = false
	dec.AutoClose = xml.HTMLAutoClose
	dec.Entity = xml.HTMLEntity
	var w htmlWalker
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("HTML XML parse error for %q (%q): %v", md, rawHTML, err)
		}
		w.token(t, tok, rawHTML)
	}
	if !slices.Equal(w.out, want) {
		t.Errorf("HTML meaning for %q\nhtml %q\n got %#v\nwant %#v", md, rawHTML, w.out, want)
	}
}

func (w *htmlWalker) token(t *testing.T, tok xml.Token, rawHTML string) {
	t.Helper()
	switch v := tok.(type) {
	case xml.StartElement:
		attrs := parseHTMLAttrs(t, v.Attr, rawHTML)
		w.pushElement(v.Name.Local, attrs)
	case xml.EndElement:
		w.popElement()
	case xml.CharData:
		w.charData(string(v))
	}
}

func parseHTMLAttrs(t *testing.T, list []xml.Attr, rawHTML string) htmlAttrs {
	t.Helper()
	var a htmlAttrs
	for _, attr := range list {
		applyHTMLAttr(t, &a, attr, rawHTML)
	}
	return a
}

func applyHTMLAttr(t *testing.T, dst *htmlAttrs, attr xml.Attr, rawHTML string) {
	t.Helper()
	switch attr.Name.Local {
	case "class":
		dst.class = attr.Value
	case "style":
		dst.align = parseAlignStyle(t, attr.Value, rawHTML)
	case "start":
		dst.start = attr.Value
	case "alt":
		dst.alt = attr.Value
	case "href":
		dst.hasHref = true
	case "checked":
		dst.checked = true
	case "type":
		dst.task = attr.Value == "checkbox"
	}
}

func parseAlignStyle(t *testing.T, value, rawHTML string) string {
	t.Helper()
	align, ok := strings.CutPrefix(value, "text-align:")
	align = strings.TrimSpace(align)
	if !ok || align == "" {
		t.Errorf("invalid style attribute %q in HTML %q", value, rawHTML)
	}
	return align
}

var htmlContainerKinds = map[string]string{
	"p": "paragraph", "blockquote": "quote", "ul": "list", "li": "item",
	"table": "table", "tr": "row", "h1": "heading1", "h2": "heading2",
	"h3": "heading3", "h4": "heading4", "h5": "heading5", "h6": "heading6",
}

var htmlInlineStyles = map[string]marksani.Style{
	"strong": marksani.Strong, "em": marksani.Emphasis, "del": marksani.Strike,
}

func (w *htmlWalker) activeStyle() (marksani.Style, bool) {
	var st marksani.Style
	pend := false
	for _, f := range w.stack {
		st |= f.style
		pend = pend || f.pending
	}
	return st, pend
}

func (w *htmlWalker) pushElement(tag string, a htmlAttrs) {
	if kind, ok := htmlContainerKinds[tag]; ok {
		w.out.emit(kind, "", 0, false)
		w.stack = append(w.stack, htmlFrame{tag: tag, emitsEnd: true})
		return
	}
	if st, ok := htmlInlineStyles[tag]; ok {
		w.stack = append(w.stack, htmlFrame{tag: tag, style: st})
		return
	}
	w.pushSpecialElement(tag, a)
}

func (w *htmlWalker) pushSpecialElement(tag string, a htmlAttrs) {
	switch tag {
	case "ol":
		start := a.start
		if start == "" {
			start = "1"
		}
		w.out.emit("ordered_list", start, 0, false)
		w.stack = append(w.stack, htmlFrame{tag: tag, emitsEnd: true})
	case "th", "td":
		w.out.emit("cell", a.align, 0, false)
		w.stack = append(w.stack, htmlFrame{tag: tag, emitsEnd: true})
	case "code":
		w.pushCodeElement(a.class)
	case "div", "span":
		w.pushClassElement(tag, a.class)
	default:
		w.pushVoidOrLinkElement(tag, a)
	}
}

func (w *htmlWalker) pushCodeElement(class string) {
	if n := len(w.stack); n > 0 && w.stack[n-1].tag == "pre" {
		w.out.emit("code_block", strings.TrimPrefix(class, "language-"), 0, false)
		w.stack = append(w.stack, htmlFrame{tag: "code", leafKind: "text", emitsEnd: true, codeFence: true})
		return
	}
	w.stack = append(w.stack, htmlFrame{tag: "code", leafKind: "code"})
}

func (w *htmlWalker) pushClassElement(tag, class string) {
	switch class {
	case "math-display":
		w.out.emit("display_math", "", 0, false)
		w.stack = append(w.stack, htmlFrame{tag: tag, leafKind: "text", emitsEnd: true, codeFence: true})
	case "math-inline":
		w.stack = append(w.stack, htmlFrame{tag: tag, leafKind: "math"})
	case "pending-image":
		w.stack = append(w.stack, htmlFrame{tag: tag, leafKind: "pending_image"})
	default:
		w.stack = append(w.stack, htmlFrame{tag: tag})
	}
}

func (w *htmlWalker) pushVoidOrLinkElement(tag string, a htmlAttrs) {
	st, pend := w.activeStyle()
	switch tag {
	case "a":
		w.stack = append(w.stack, htmlFrame{tag: tag, pending: !a.hasHref})
		return
	case "hr":
		w.out.emit("rule", "", 0, false)
		w.out.emit("end", "", 0, false)
	case "br":
		w.out.emit("break", "\n", st, pend)
	case "img":
		w.out.emit("image", a.alt, st, pend)
	case "input":
		if a.task {
			w.out.emit("task", strconv.FormatBool(a.checked), 0, false)
		}
	}
	w.stack = append(w.stack, htmlFrame{tag: tag})
}

func (w *htmlWalker) popElement() {
	n := len(w.stack)
	if n == 0 {
		return
	}
	top := w.stack[n-1]
	w.stack = w.stack[:n-1]
	if top.emitsEnd {
		w.out.emit("end", "", 0, false)
	}
}

var whitespaceOnlyTags = map[string]bool{
	"root": true, "ul": true, "ol": true, "blockquote": true,
	"table": true, "thead": true, "tbody": true, "tr": true,
}

func (w *htmlWalker) charData(s string) {
	if len(w.stack) == 0 || s == "" {
		return
	}
	top := w.stack[len(w.stack)-1]
	if whitespaceOnlyTags[top.tag] && strings.TrimSpace(s) == "" {
		return
	}
	if top.tag == "li" {
		s = cleanListItemText(s, w.out)
		if s == "" {
			return
		}
	}
	w.emitCharData(top, s)
}

func cleanListItemText(s string, out meaning) string {
	if len(out) > 0 && out[len(out)-1].kind == "task" {
		s = strings.TrimPrefix(s, " ")
	}
	if strings.Trim(s, "\n") == "" {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(s, "\n"), "\n")
}

func (w *htmlWalker) emitCharData(top htmlFrame, s string) {
	if top.codeFence {
		w.out.emit("text", s, 0, false)
		return
	}
	st, pend := w.activeStyle()
	kind := top.leafKind
	if kind == "" {
		kind = "text"
	}
	w.out.emit(kind, s, st, pend)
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
