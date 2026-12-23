package conformance_test

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

func subjectEvents(blocks []marksani.Block) []strictEvent {
	var out []strictEvent
	emitSubjectBlocks(&out, blocks, false)
	return out
}

func emitSubjectBlocks(out *[]strictEvent, blocks []marksani.Block, tight bool) {
	for _, block := range blocks {
		emitSubjectBlock(out, block, tight)
	}
}

func emitSubjectBlock(out *[]strictEvent, block marksani.Block, tight bool) {
	if block.Kind == marksani.Trivia {
		return
	}
	if tight && block.Kind == marksani.Paragraph {
		emitSubjectRuns(out, block.Runs)
		return
	}
	if block.Kind == marksani.Table {
		emitSubjectTable(out, block)
		return
	}
	kind, text := subjectBlockEvent(block)
	appendEvent(out, strictEvent{kind: kind, text: text})
	if block.Kind == marksani.ListItem && block.Task != "" {
		appendEvent(out, strictEvent{kind: "checkbox", text: strconv.FormatBool(block.Task == marksani.TaskDone)})
	}
	emitSubjectRuns(out, block.Runs)
	emitSubjectOpenCodeLF(out, block)
	emitSubjectBlocks(out, block.Children, block.Tight || block.Kind == marksani.ListItem && tight)
	appendEvent(out, strictEvent{kind: "end"})
}

func emitSubjectOpenCodeLF(out *[]strictEvent, block marksani.Block) {
	if block.Kind != marksani.CodeBlock || block.Fence != marksani.OpenFence || len(block.Runs) == 0 {
		return
	}
	if last := block.Runs[len(block.Runs)-1].Text; last != "" && !strings.HasSuffix(last, "\n") {
		appendEvent(out, strictEvent{kind: "text", text: "\n"})
	}
}

var subjectSimpleKinds = map[marksani.BlockKind]string{
	marksani.Paragraph:     "paragraph",
	marksani.Rule:          "rule",
	marksani.Quote:         "quote",
	marksani.Table:         "table",
	marksani.TableHeader:   "table_header",
	marksani.TableRow:      "table_row",
	marksani.Trivia:        "trivia",
	marksani.UnorderedList: "list",
	marksani.ListItem:      "item",
	marksani.Formula:       "display_math",
	marksani.Literal:       "html_block",
}

func subjectBlockEvent(block marksani.Block) (string, string) {
	if block.Kind == marksani.Heading {
		return "heading", strconv.Itoa(block.Level)
	}
	if block.Kind == marksani.OrderedList {
		return "ordered_list", strconv.Itoa(block.StartNumber)
	}
	if block.Kind == marksani.CodeBlock {
		return "code_block", block.Language
	}
	if block.Kind == marksani.Diagram {
		return "diagram", block.Language
	}
	if block.Kind == marksani.TableCell {
		return "cell", string(block.Align)
	}
	if kind, ok := subjectSimpleKinds[block.Kind]; ok {
		return kind, ""
	}
	return string(block.Kind), ""
}

func emitSubjectTable(out *[]strictEvent, table marksani.Block) {
	appendEvent(out, strictEvent{kind: "table"})
	bodyOpen := false
	for _, child := range table.Children {
		if child.Kind == marksani.TableHeader {
			emitSubjectRow(out, child, "head")
			continue
		}
		if !bodyOpen {
			appendEvent(out, strictEvent{kind: "body"})
			bodyOpen = true
		}
		emitSubjectRow(out, child, "")
	}
	if bodyOpen {
		appendEvent(out, strictEvent{kind: "end"})
	}
	appendEvent(out, strictEvent{kind: "end"})
}

func emitSubjectRow(out *[]strictEvent, row marksani.Block, wrapper string) {
	if wrapper != "" {
		appendEvent(out, strictEvent{kind: wrapper})
	}
	appendEvent(out, strictEvent{kind: "row"})
	cellKind := "cell"
	if row.Kind == marksani.TableHeader {
		cellKind = "header"
	}
	for _, cell := range row.Children {
		appendEvent(out, strictEvent{kind: cellKind, text: string(cell.Align)})
		emitSubjectRuns(out, cell.Runs)
		emitSubjectBlocks(out, cell.Children, false)
		appendEvent(out, strictEvent{kind: "end"})
	}
	appendEvent(out, strictEvent{kind: "end"})
	if wrapper != "" {
		appendEvent(out, strictEvent{kind: "end"})
	}
}

func emitSubjectRuns(out *[]strictEvent, runs []marksani.Run) {
	for _, run := range runs {
		if run.Kind == marksani.Text && run.Text == "" {
			continue
		}
		appendEvent(out, subjectRunEvent(run))
	}
}

func subjectRunEvent(run marksani.Run) strictEvent {
	event := strictEvent{text: run.Text, link: run.Link, title: run.Title, style: maskedStyle(run.Style)}
	switch run.Kind {
	case marksani.Text:
		event.kind = "text"
	case marksani.InlineCode:
		event.kind = "code"
	case marksani.SoftBreak:
		event.kind = "text"
		event.text = "\n"
	case marksani.HardBreak:
		event.kind = "break"
		event.text = "\n"
	case marksani.Image:
		event.kind = "image"
		event.link = run.ImageURL
	case marksani.InlineFormula:
		event.kind = "math"
	default:
		event.kind = string(run.Kind)
	}
	return event
}

func expectedEvents(children []corpus.Node) []strictEvent {
	var out []strictEvent
	emitExpectedNodes(&out, children, 0, linkContext{})
	return out
}

var inlineLeafKinds = map[string]bool{
	"text": true, "code": true, "image": true, "math": true,
	"html": true, "break": true, "checkbox": true,
}

func emitExpectedNodes(out *[]strictEvent, nodes []corpus.Node, style marksani.Style, ctx linkContext) {
	for i, node := range nodes {
		if inlineLeafKinds[node.Kind] {
			emitExpectedInline(out, nodes, i, style, ctx)
			continue
		}
		emitExpectedBlock(out, node, style, ctx)
	}
}

func emitExpectedInline(out *[]strictEvent, nodes []corpus.Node, i int, style marksani.Style, ctx linkContext) {
	node := nodes[i]
	event := strictEvent{kind: node.Kind, text: deref(node.Text), style: style, link: ctx.dest, title: ctx.title}
	switch node.Kind {
	case "html":
		event.kind = "text"
	case "break":
		event.text = "\n"
	case "image":
		event.link = expectedTarget(deref(node.Destination))
		event.title = deref(node.Title)
	case "checkbox":
		event.text = strconv.FormatBool(node.Checked != nil && *node.Checked)
	case "text":
		event.text = expectedLabel(nodes, i)
	}
	appendEvent(out, event)
}

func expectedLabel(nodes []corpus.Node, i int) string {
	label := deref(nodes[i].Text)
	if i > 0 && nodes[i-1].Kind == "checkbox" {
		label = strings.TrimPrefix(label, " ")
	}
	return label
}

func expectedTarget(target string) string {
	if decoded, err := url.PathUnescape(target); err == nil {
		target = decoded
	}
	return safeTarget(target)
}

func emitExpectedBlock(out *[]strictEvent, node corpus.Node, style marksani.Style, ctx linkContext) {
	switch node.Kind {
	case "strong", "emphasis", "strike":
		emitExpectedNodes(out, node.Children, style|expectedStyle(node.Kind), ctx)
	case "link":
		inner := linkContext{dest: expectedTarget(deref(node.Destination)), title: deref(node.Title)}
		emitExpectedNodes(out, node.Children, style, inner)
	case "pending_link":
		emitExpectedNodes(out, node.Children, style, ctx)
	case "pending_image":
		appendEvent(out, strictEvent{kind: "image", text: deref(node.Text), style: style, link: ctx.dest, title: ctx.title})
	case "code_block", "display_math", "html_block":
		emitExpectedLeafBlock(out, node)
	case "table":
		emitExpectedTable(out, node)
	default:
		emitExpectedContainer(out, node)
	}
}

func expectedStyle(kind string) marksani.Style {
	switch kind {
	case "strong":
		return marksani.Strong
	case "emphasis":
		return marksani.Emphasis
	default:
		return marksani.Strike
	}
}

func emitExpectedLeafBlock(out *[]strictEvent, node corpus.Node) {
	text := ""
	if node.Kind == "code_block" {
		text = firstWord(deref(node.Info))
	}
	appendEvent(out, strictEvent{kind: node.Kind, text: text})
	if textBody := deref(node.Text); textBody != "" {
		appendEvent(out, strictEvent{kind: "text", text: textBody})
	}
	appendEvent(out, strictEvent{kind: "end"})
}

func emitExpectedContainer(out *[]strictEvent, node corpus.Node) {
	kind, text := expectedBlockEvent(node)
	appendEvent(out, strictEvent{kind: kind, text: text})
	var inner []strictEvent
	emitExpectedNodes(&inner, node.Children, 0, linkContext{})
	for _, event := range inner {
		appendEvent(out, event)
	}
	appendEvent(out, strictEvent{kind: "end"})
}

var expectedSimpleKinds = map[string]string{
	"paragraph": "paragraph",
	"quote":     "quote",
	"rule":      "rule",
	"list":      "list",
	"item":      "item",
}

func expectedBlockEvent(node corpus.Node) (string, string) {
	if node.Kind == "ordered_list" {
		start := "1"
		if node.Start != nil {
			start = *node.Start
		}
		return "ordered_list", start
	}
	if kind, ok := expectedSimpleKinds[node.Kind]; ok {
		return kind, ""
	}
	if strings.HasPrefix(node.Kind, "heading") {
		return "heading", strings.TrimPrefix(node.Kind, "heading")
	}
	return node.Kind, ""
}

func emitExpectedTable(out *[]strictEvent, node corpus.Node) {
	appendEvent(out, strictEvent{kind: "table"})
	for _, section := range node.Children {
		kind := section.Kind
		if kind != "head" && kind != "body" {
			kind = "body"
		}
		appendEvent(out, strictEvent{kind: kind})
		for _, row := range section.Children {
			appendEvent(out, strictEvent{kind: "row"})
			for _, cell := range row.Children {
				emitExpectedCell(out, cell)
			}
			appendEvent(out, strictEvent{kind: "end"})
		}
		appendEvent(out, strictEvent{kind: "end"})
	}
	appendEvent(out, strictEvent{kind: "end"})
}

func emitExpectedCell(out *[]strictEvent, cell corpus.Node) {
	appendEvent(out, strictEvent{kind: cell.Kind, text: deref(cell.Align)})
	var inner []strictEvent
	emitExpectedNodes(&inner, cell.Children, 0, linkContext{})
	for _, event := range inner {
		appendEvent(out, event)
	}
	appendEvent(out, strictEvent{kind: "end"})
}
