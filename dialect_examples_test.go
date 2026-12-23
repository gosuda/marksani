package marksani_test

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
	"github.com/gosuda/marksani/internal/corpus"
)

var dialectGrades = [...]string{"exact", "high", "medium", "unsure"}

func dialectBlocks(src string, options ...marksani.Options) []marksani.Block {
	var blocks []marksani.Block
	stream := marksani.NewStream("m", strings.NewReader(src), func(p marksani.Patch) error {
		blocks = append(blocks, p.Sealed...)
		return nil
	}, options...)
	checked(stream.Feed([]byte(src)))
	checked(stream.Finish())
	return blocks
}

func dialectAttributes(b marksani.Block) string {
	var out []string
	if b.Level != 0 {
		out = append(out, fmt.Sprintf("level=%d", b.Level))
	}
	if b.StartNumber != 0 {
		out = append(out, fmt.Sprintf("start=%d", b.StartNumber))
	}
	for _, v := range []string{b.Language, string(b.Fence), string(b.Task), string(b.Align)} {
		if v != "" {
			out = append(out, v)
		}
	}
	for _, d := range b.Diagnostics {
		out = append(out, "!"+string(d.Reason))
	}
	return strings.Join(append([]string{string(b.Kind)}, out...), " ")
}

func dialectRun(r marksani.Run) string {
	out := fmt.Sprintf("%q", r.Text)
	if r.Kind != marksani.Text {
		out = string(r.Kind) + " " + out
	}
	for bit, name := range []string{"strong", "emphasis", "strike", "link"} {
		if r.Style&(1<<bit) != 0 {
			out += " " + name
		}
	}
	if r.Grade != marksani.Exact {
		out += fmt.Sprintf(" (%s: %s)", dialectGrades[r.Grade], r.Reason)
	}
	return out
}

func dialectPrint(blocks []marksani.Block, indent string) {
	for _, b := range content(blocks) {
		runs := make([]string, len(b.Runs))
		for i, r := range b.Runs {
			runs[i] = dialectRun(r)
		}
		line := indent + dialectAttributes(b)
		if len(runs) != 0 {
			line += ": " + strings.Join(runs, ", ")
		}
		say(line)
		dialectPrint(b.Children, indent+"  ")
	}
}

func Example_dialectRoles() {
	dialectPrint(dialectBlocks("# Title\n\nSome *em*, **strong**, ~~gone~~ `code`\nsoft\\\nhard\n\n---\n\n"+
		"> quoted\n\n3. [x] done\n4. [ ] next\n\n```go\nfunc f()\n```\n\n    indented\n\n<div>raw</div>\n\na <b>b</b>\n"), "")
	// Output:
	// heading level=1: "Title"
	// paragraph: "Some ", "em" emphasis, ", ", "strong" strong, ", ", "gone" strike, " ", code "code", soft_break "\n", "soft", hard_break "\n", "hard"
	// rule
	// quote
	//   paragraph: "quoted"
	// ordered_list start=3
	//   list_item done
	//     paragraph: "done"
	//   list_item open
	//     paragraph: "next"
	// code_block go closed: "func f()\n"
	// code_block: "indented\n"
	// literal: "<div>raw</div>\n"
	// paragraph: "a ", "<b>", "b", "</b>"
}

func Example_dialectTables() {
	dialectPrint(dialectBlocks("| a | b |\n|:--|--:|\n| 1 |\n| `x\\|y` | 3 | 4 |\n\n"+
		"| n | m |\n| 1 | 2 |\n| 3 | 4 |\n\n| n | m |\n| 1 | 2 |\n"), "")
	// Output:
	// table !excess cells
	//   table_header
	//     table_cell left: "a"
	//     table_cell right: "b"
	//   table_row
	//     table_cell left: "1"
	//     table_cell right
	//   table_row
	//     table_cell left: code "x|y"
	//     table_cell right: "3"
	//     table_cell: "4"
	// table !missing table separator
	//   table_header
	//     table_cell: "n" (medium: missing table separator)
	//     table_cell: "m" (medium: missing table separator)
	//   table_row
	//     table_cell: "1" (medium: missing table separator)
	//     table_cell: "2" (medium: missing table separator)
	//   table_row
	//     table_cell: "3" (medium: missing table separator)
	//     table_cell: "4" (medium: missing table separator)
	// paragraph: "| n | m |", soft_break "\n", "| 1 | 2 |"
}

func Example_dialectMath() {
	dialectPrint(dialectBlocks("$x^2$ costs $5 and $10, \\(y\\)\n\n\\[\nz\n\\]\n\nsum $a+b\n\nopen \\(c\n\n$d\n\n```math\n$e$\n```\n\n\\begin{align}\n"), "")
	// Output:
	// paragraph: formula "x^2", " costs $5 and $10, ", formula "y"
	// formula closed: "z"
	// paragraph: "sum ", formula "a+b" (medium: unclosed formula)
	// paragraph: "open ", formula "c" (high: unclosed formula)
	// paragraph: "$d"
	// code_block math closed: "$e$\n"
	// paragraph: "\\begin{align}"
}

func Example_dialectDiagrams() {
	const src = "~~~mermaid\ngraph TD\n~~~\n\n~~~d2\na -> b\n~~~\n\n~~~d2\nc\n"
	for _, options := range []marksani.Options{{}, {Mermaid: true, D2: true}, {D2: true, Images: true}} {
		say(fmt.Sprintf("%+v", options))
		dialectPrint(dialectBlocks(src, options), "  ")
	}
	// Output:
	// {Images:false D2:false Mermaid:false}
	//   diagram mermaid closed !engine absent: "graph TD\n"
	//   diagram d2 closed !engine absent: "a -> b\n"
	//   code_block d2 open: "c\n" (high: unclosed fence)
	// {Images:false D2:true Mermaid:true}
	//   diagram mermaid closed: "graph TD\n"
	//   diagram d2 closed !images absent: "a -> b\n"
	//   code_block d2 open: "c\n" (high: unclosed fence)
	// {Images:true D2:true Mermaid:false}
	//   diagram mermaid closed !engine absent: "graph TD\n"
	//   diagram d2 closed: "a -> b\n"
	//   code_block d2 open: "c\n" (high: unclosed fence)
}

func Example_dialectTargets() {
	const src = "[a](HTTPS://h/a \"T\") [b](javascript:x) [c](https://u@h) [d](/d) <https://e> <x@y.z> " +
		"![i](https://h/i.png) ![j](j.png) [r][] www.example.org x[^1]\n\n[r]: http://h/r\n[^1]: y\n"
	runs := dialectBlocks(src)[0].Runs
	for _, r := range runs {
		if r.Style&marksani.Linked != 0 || r.Kind == marksani.Image {
			say(fmt.Sprintf("%s link=%q title=%q image=%q from=%d", dialectRun(r), r.Link, r.Title, r.ImageURL, r.LinkStart))
		}
	}
	say(dialectRun(runs[len(runs)-2]))
	// Output:
	// "a" link link="HTTPS://h/a" title="T" image="" from=0
	// "b" link link="" title="" image="" from=0
	// "c" link link="" title="" image="" from=0
	// "d" link link="" title="" image="" from=0
	// "https://e" link link="https://e" title="" image="" from=64
	// "x@y.z" link link="" title="" image="" from=0
	// image "i" link="" title="" image="https://h/i.png" from=0
	// image "j" link="" title="" image="" from=0
	// "r" link link="http://h/r" title="" image="" from=118
	// "^1" link link="" title="" image="" from=0
	// " www.example.org x"
}

func Example_dialectSpansAndCopy() {
	const src = "> a &amp; \\* b\r\n> `x\n> y` **z\x1b\n"
	quote := dialectBlocks(src)[0]
	say(fmt.Sprintf("block %q", src[quote.Span.Start:quote.Span.End]))
	for _, r := range quote.Children[0].Runs {
		line := fmt.Sprintf("%s <- %q", dialectRun(r), src[r.Span.Start:r.Span.End])
		for _, part := range r.Body {
			line += fmt.Sprintf(" body %q", src[part.Start:part.End])
		}
		say(line)
	}
	const math = "> $$\n> a\n> +b\n> $$\n"
	var tex strings.Builder
	for _, r := range dialectBlocks(math)[0].Children[0].Runs {
		tex.WriteString(math[r.Span.Start:r.Span.End])
	}
	say(fmt.Sprintf("TeX %q", tex.String()))
	// Output:
	// block "> a &amp; \\* b\r\n> `x\n> y` **z\x1b\n"
	// "a " <- "a "
	// "&" <- "&amp;"
	// " " <- " "
	// "*" <- "\\*"
	// " b" <- " b"
	// soft_break "\n" <- "\r\n"
	// code "x y" <- "x\n> y" body "x\n" body "y"
	// " " <- " "
	// "z�" strong (high: unclosed emphasis) <- "z\x1b"
	// TeX "a\n+b"
}

func dialectPatches(chunks ...string) {
	src := strings.Join(chunks, "")
	stream := marksani.NewStream("m", strings.NewReader(src), func(p marksani.Patch) error {
		say(fmt.Sprintf("through %d final=%t", p.Through, p.Final))
		dialectPrint(p.Sealed, "  sealed ")
		dialectPrint(p.Tail, "  tail ")
		return nil
	})
	for _, chunk := range chunks {
		checked(stream.Feed([]byte(chunk)))
		checked(stream.Preview())
	}
	checked(stream.Finish())
}

func Example_dialectLiveTail() {
	dialectPatches("# A\n\n```sh\nls\n``", "`\n- [docs](https://exa", "mple.org)\n\nNotes\n-")
	// Output:
	// through 5 final=false
	//   sealed heading level=1: "A"
	// through 16 final=false
	//   tail code_block sh open: "ls\n" (high: unclosed fence)
	// through 18 final=false
	//   sealed code_block sh closed: "ls\n"
	// through 38 final=false
	//   tail unordered_list
	//   tail   list_item
	//   tail     paragraph: "docs" link (medium: incomplete link)
	// through 49 final=false
	//   sealed unordered_list
	//   sealed   list_item
	//   sealed     paragraph: "docs" link
	// through 56 final=false
	//   tail heading level=2: "Notes"
	// through 56 final=true
	//   sealed heading level=2: "Notes"
}

func TestDialectLimitValues(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want int
	}{
		{"DialectRevision", marksani.DialectRevision, 1},
		{"ReferenceWindow", marksani.ReferenceWindow, 16384},
		{"MaxDefinitions", marksani.MaxDefinitions, 1024},
		{"MaxDefinitionBytes", marksani.MaxDefinitionBytes, 65536},
		{"MaxRegionBytes", marksani.MaxRegionBytes, 65536},
		{"MaxPreviewBytes", marksani.MaxPreviewBytes, 8192},
		{"MaxDepth", marksani.MaxDepth, 32},
		{"MaxNodes", marksani.MaxNodes, 16384},
		{"MaxColumns", marksani.MaxColumns, 256},
		{"MaxCells", marksani.MaxCells, 4096},
		{"MaxDiagnostics", marksani.MaxDiagnostics, 256},
		{"MaxFigureBytes", marksani.MaxFigureBytes, 16384},
		{"StepsPerByte", marksani.StepsPerByte, 128},
		{"BaseSteps", marksani.BaseSteps, 1024},
		{"CitationStepsPerByte", marksani.CitationStepsPerByte, 48},
		{"RepairReserve", marksani.RepairReserve, 8},
		{"MaxRepairs", marksani.MaxRepairs, 4},
		{"MaxLinkCandidates", marksani.MaxLinkCandidates, 8},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d: a new value needs a new DialectRevision", c.name, c.got, c.want)
		}
	}
}

func dialectCount(blocks []marksani.Block, reason marksani.Reason) int {
	n := 0
	for _, b := range allBlocks(blocks) {
		if diagnosed(b, reason) || slices.ContainsFunc(b.Runs, func(r marksani.Run) bool { return r.Reason == reason }) {
			n++
		}
	}
	return n
}

type dialectLimit struct {
	name   string
	src    string
	reason marksani.Reason
	kind   marksani.BlockKind
	hit    int
}

func checkDialectLimits(t *testing.T, cases []dialectLimit) {
	t.Helper()
	for _, c := range cases {
		blocks := blocksOf(t, []byte(c.src))
		if got := dialectCount(blocks, c.reason); got != c.hit {
			t.Errorf("%s: %d blocks carry %q, want %d", c.name, got, c.reason, c.hit)
		}
		if last := blocks[len(blocks)-1]; last.Kind != c.kind {
			t.Errorf("%s: the last block is %s, want %s", c.name, last.Kind, c.kind)
		}
	}
}

func TestDialectRegionLimits(t *testing.T) {
	quotes := func(n int) string { return strings.Repeat("> ", n) + "x\n" }
	items := func(n int) string { return strings.Repeat("- ", n) + "x\n" }
	columns := func(n int) string { return strings.Repeat("|a", n) + "|\n" + strings.Repeat("|-", n) + "|\n" }
	cells := func(rows int) string { return columns(256) + strings.Repeat(strings.Repeat("|a", 256)+"|\n", rows-1) }
	excess := func(rows int) string { return "|a|\n|-|\n" + strings.Repeat("|b|c|\n", rows) }
	steps := "[r]: /" + strings.Repeat("x", 1024) + "\n\n" + strings.Repeat("[r][] ", 256)
	checkDialectLimits(t, []dialectLimit{
		{"30 quotes", quotes(30), marksani.ReasonDepthLimit, marksani.Quote, 0},
		{"31 quotes", quotes(31), marksani.ReasonDepthLimit, marksani.Literal, 1},
		{"15 nested items", items(15), marksani.ReasonDepthLimit, marksani.UnorderedList, 0},
		{"16 nested items", items(16), marksani.ReasonDepthLimit, marksani.Literal, 1},
		{"16384 nodes", strings.Repeat("*a* ", 5461), marksani.ReasonNodeLimit, marksani.Paragraph, 0},
		{"16387 nodes", strings.Repeat("*a* ", 5462), marksani.ReasonNodeLimit, marksani.Literal, 1},
		{"256 columns", columns(256), marksani.ReasonColumnLimit, marksani.Table, 0},
		{"257 columns", columns(257), marksani.ReasonColumnLimit, marksani.Literal, 1},
		{"4096 cells", cells(16), marksani.ReasonCellLimit, marksani.Table, 0},
		{"4352 cells", cells(17), marksani.ReasonCellLimit, marksani.Literal, 1},
		{"255 diagnostics", excess(255), marksani.ReasonDiagnosticLimit, marksani.Table, 0},
		{"256 diagnostics", excess(256), marksani.ReasonDiagnosticLimit, marksani.Literal, 1},
		{"step allowance", steps, marksani.ReasonStepLimit, marksani.Literal, 1},
	})
}

func TestDialectFigureLimits(t *testing.T) {
	diagram := func(n int) string { return "~~~mermaid\n" + strings.Repeat("x", n) + "\n~~~\n" }
	display := func(n int) string { return "$$\n" + strings.Repeat("x", n) + "\n$$\n" }
	inline := func(n int) string { return "a $" + strings.Repeat("x", n) + "$\n" }
	checkDialectLimits(t, []dialectLimit{
		{"16384-byte diagram fence", diagram(16369), marksani.ReasonSourceLimit, marksani.Diagram, 0},
		{"16385-byte diagram fence", diagram(16370), marksani.ReasonSourceLimit, marksani.CodeBlock, 1},
		{"16384-byte formula body", display(16382), marksani.ReasonSourceLimit, marksani.Formula, 0},
		{"16385-byte formula body", display(16383), marksani.ReasonSourceLimit, marksani.Literal, 1},
		{"16384-byte inline formula", inline(16384), marksani.ReasonSourceLimit, marksani.Paragraph, 0},
		{"16385-byte inline formula", inline(16385), marksani.ReasonSourceLimit, marksani.Paragraph, 1},
	})
}

func TestDialectRepairCaps(t *testing.T) {
	for _, c := range []struct {
		src           string
		reason        marksani.Reason
		healed, stops int
	}{
		{strings.Repeat("- words here and there **bold\n", 4), marksani.ReasonUnclosedEmphasis, 4, 0},
		{strings.Repeat("- words here and there **bold\n", 5), marksani.ReasonUnclosedEmphasis, 4, 1},
		{strings.Repeat("[a]( x y) ", 7) + "[b](https://h", marksani.ReasonIncompleteLink, 1, 0},
		{strings.Repeat("[a]( x y) ", 8) + "[b](https://h", marksani.ReasonIncompleteLink, 0, 0},
	} {
		blocks := blocksOf(t, []byte(c.src))
		healed, stops := dialectCount(blocks, c.reason), dialectCount(blocks, marksani.ReasonAmbiguous)
		if healed != c.healed || stops != c.stops {
			t.Errorf("%.40q: %d repaired and %d stopped, want %d and %d", c.src, healed, stops, c.healed, c.stops)
		}
	}
}

func dialectDefinitions(n, size int) string {
	var src strings.Builder
	for i := range n {
		fmt.Fprintf(&src, "[k%03d]: /%s\n\n", i, strings.Repeat("u", size-5))
	}
	src.WriteString("[k000] [k" + fmt.Sprintf("%03d", n-1) + "] " + strings.Repeat("word ", 40) + "\n")
	return src.String()
}

func TestDialectReferenceWindow(t *testing.T) {
	forward := func(pad int) string {
		return "[r]\n\n" + strings.Repeat("x", pad) + "\n\n[r]: https://example.org/\n"
	}
	for _, c := range []struct {
		src   string
		links int
	}{
		{forward(16352), 1},
		{forward(16353), 0},
		{"[r]: https://example.org/\n\n" + strings.Repeat("x\n\n", 8000) + "[r]\n", 1},
	} {
		if got := dialectLinks(blocksOf(t, []byte(c.src))); got != c.links {
			t.Errorf("%d bytes: %d links, want %d", len(c.src), got, c.links)
		}
	}
	checkDialectLimits(t, []dialectLimit{
		{"1024 labels", dialectDefinitions(1024, 8), marksani.ReasonDefinitionLimit, marksani.Paragraph, 0},
		{"1025 labels", dialectDefinitions(1025, 8), marksani.ReasonDefinitionLimit, marksani.Paragraph, 1},
		{"65536 definition bytes", dialectDefinitions(64, 1024), marksani.ReasonDefinitionLimit, marksani.Paragraph, 0},
		{"66560 definition bytes", dialectDefinitions(65, 1024), marksani.ReasonDefinitionLimit, marksani.Paragraph, 1},
	})
}

func dialectLinks(blocks []marksani.Block) int {
	n := 0
	for _, b := range allBlocks(blocks) {
		for _, r := range b.Runs {
			if r.Link != "" {
				n++
			}
		}
	}
	return n
}

func TestDialectForcedSplit(t *testing.T) {
	checkDialectLimits(t, []dialectLimit{
		{"65535 bytes", strings.Repeat("x", 65535), marksani.ReasonRegionLimit, marksani.Paragraph, 0},
		{"65536 bytes", strings.Repeat("x", 65536), marksani.ReasonRegionLimit, marksani.Paragraph, 1},
	})
	blocks := blocksOf(t, []byte("```sh\n"+strings.Repeat("y\n", 40000)+"```\n"))
	if len(blocks) != 2 || blocks[1].Kind != marksani.CodeBlock || blocks[1].Language != "sh" || blocks[1].Fence != marksani.ClosedFence || dialectCount(blocks, marksani.ReasonRegionLimit) != 2 {
		t.Errorf("a split fence must continue as %s code: %d blocks, %d split", "sh", len(blocks), dialectCount(blocks, marksani.ReasonRegionLimit))
	}
	blocks = blocksOf(t, []byte("[r]: https://example.org/\n\n"+strings.Repeat("x", 65536)+"\n\n[r]\n"))
	if got := dialectLinks(blocks); got != 0 {
		t.Errorf("a definition reached across a forced split: %d links", got)
	}
}

func TestDialectPreviewWindow(t *testing.T) {
	for _, c := range []struct{ size, limited int }{{8192, 0}, {8193, 1}} {
		var d delivery
		feedBlocks(t, &d, []byte(strings.Repeat("x", c.size)))
		d.Preview()
		if got := dialectCount(d.tail, marksani.ReasonPreviewLimit); got != c.limited {
			t.Errorf("%d bytes: %d blocks carry the preview limit, want %d", c.size, got, c.limited)
		}
	}
}

func TestDialectPreviewFenceCloser(t *testing.T) {
	for _, c := range []struct {
		src, body string
		fence     marksani.Fence
	}{
		{"```sh\none\ntwo\n```", "one\ntwo\n", marksani.OpenFence},
		{"~~~sh\none\ntwo\n~~~", "one\ntwo\n", marksani.OpenFence},
		{"```sh\none\ntwo\n``", "one\ntwo\n", marksani.OpenFence},
	} {
		var d delivery
		feedBlocks(t, &d, []byte(c.src))
		d.Preview()
		if len(d.tail) != 1 || d.tail[0].Kind != marksani.CodeBlock || d.tail[0].Fence != c.fence || projectedText(d.tail[0]) != c.body {
			t.Errorf("%q: preview tail = %+v, want one %s code block %q", c.src, d.tail, c.fence, c.body)
		}
	}
}

func TestDialectHeldRegions(t *testing.T) {
	var math delivery
	feedBlocks(t, &math, []byte("$$\n\na\n\nb\n\n"))
	if len(math.sealed) != 0 {
		t.Errorf("an open display formula sealed %d blocks", len(math.sealed))
	}
	math.feed([]byte("# heading\n\nc\n\n"))
	if len(math.sealed) == 0 {
		t.Error("a heading must end an open display formula")
	}
	var disputed delivery
	src := []byte("- a\n\n> q\n\n  ```\n\nx\n  ```\n\n" + strings.Repeat("y\n\n", 30000))
	feedBlocks(t, &disputed, src)
	disputed.Preview()
	if len(disputed.sealed) != 0 || disputed.tail[len(disputed.tail)-1].Span.End != len(src) {
		t.Fatalf("after a disagreement %d blocks sealed and the tail ends at %d", len(disputed.sealed), disputed.tail[len(disputed.tail)-1].Span.End)
	}
	disputed.Finish()
	if got := dialectCount(disputed.sealed, marksani.ReasonBoundaryDisagreement); got != 1 {
		t.Errorf("%d blocks report the disagreement, want 1", got)
	}
}

var dialectHealing = map[string]string{
	"healing-1":  `paragraph("orbit "/1!1:unclosed emphasis "fast"/3!1:unclosed emphasis )`,
	"healing-4":  `paragraph("north"/1!1:unclosed emphasis )`,
	"healing-7":  `paragraph("pond"/1!1:unclosed emphasis )`,
	"healing-10": `paragraph("drift"/4!1:unclosed emphasis )`,
	"healing-13": `paragraph("orbit"/2!1:unclosed emphasis )`,
	"healing-16": `paragraph("새벽"/2!1:unclosed emphasis )`,
	"healing-19": `paragraph("glow"/1!1:unclosed emphasis )`,
	"healing-22": `paragraph("**"!3:ambiguous delimiter "Memo:" "**"!3:ambiguous delimiter "below" )`,
	"healing-25": `paragraph("결론:"/1 "다음" )`,
	"healing-28": `paragraph("short"/2!1:unclosed emphasis )`,
	"healing-31": "paragraph(\"``\"!3:ambiguous delimiter \"a\" \"b\" )",
	"healing-34": `paragraph("value"!1:unclosed code span )`,
	"healing-35": `paragraph("value"!1:unclosed code span )paragraph("next" )`,
	"healing-37": `paragraph("token"/1!1:unclosed code span )`,
	"healing-40": `code_block("**opaque"!1:unclosed fence )`,
	"healing-43": `paragraph("moon"!2:incomplete link )`,
	"healing-46": `paragraph("port"/8!2:incomplete link )`,
	"healing-49": `paragraph("map"/8!2:incomplete link )`,
	"healing-52": `paragraph("lake"/9!2:incomplete link )`,
	"healing-55": `formula("u+v"!1:unclosed formula )`,
	"healing-58": `paragraph("sum " "a+b"!2:unclosed formula )`,
	"healing-61": `paragraph("item " "<span cla"!3:ambiguous delimiter )`,
	"healing-64": `heading("Notes" )`,
	"healing-67": `unordered_list(list_item(quote(paragraph("42" ))))`,
	"healing-70": `table(table_header(table_cell("A" )table_cell("B" ))table_row(table_cell("val" )table_cell()))`,
}

func TestDialectHealingRules(t *testing.T) {
	rows, err := corpus.Load(os.DirFS("testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	rules := map[string]bool{}
	for _, row := range rows {
		if row.Role == "" {
			continue
		}
		if row.Role == "heal" {
			rules[row.Rule] = true
		}
		checkDialectHealing(t, row)
	}
	if len(rules) != 24 {
		t.Errorf("%d healing rules have a labelled repair case, want 24", len(rules))
	}
}

func checkDialectHealing(t *testing.T, row corpus.Case) {
	t.Helper()
	blocks := blocksOf(t, []byte(row.Markdown))
	want, listed := dialectHealing[row.ID]
	var got strings.Builder
	switch {
	case listed:
		writeReading(&got, blocks)
		if got.String() != want {
			t.Errorf("%s %s %q\n got %s\nwant %s", row.ID, row.Rule, row.Markdown, got.String(), want)
		}
	case row.Role == "heal":
		t.Errorf("%s %s has no reading", row.ID, row.Rule)
	case dialectRepaired(blocks):
		t.Errorf("%s %s %q must not be repaired", row.ID, row.Rule, row.Markdown)
	}
}

func dialectRepaired(blocks []marksani.Block) bool {
	for _, b := range allBlocks(blocks) {
		if slices.ContainsFunc(b.Runs, func(r marksani.Run) bool { return r.Grade == marksani.High || r.Grade == marksani.Medium }) {
			return true
		}
	}
	return false
}
