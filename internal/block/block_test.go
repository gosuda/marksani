package block_test

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/proptest"
	"github.com/gosuda/marksani/internal/work"
)

type config struct {
	prefixes []string
	split    bool
	brief    bool
}

type found struct {
	table           block.Table
	fence           block.Fence
	body            string
	closed, diagram bool
}

type outcome struct {
	reason  work.Reason
	through int
	spent   uint64
	src     string
	found   []found
}

type recognition struct {
	fence block.Fence
	table block.Table
	body  strings.Builder
	found []found
}

type sample struct {
	input, want string
	prefixes    []string
	split       bool
	brief       bool
}

func doc(input, want string) sample {
	return sample{input: input, want: want}
}

func (s sample) in(prefix ...string) sample {
	s.prefixes = prefix
	return s
}

func (s sample) forced() sample {
	s.split = true
	return s
}

func (s sample) summary() sample {
	s.brief = true
	return s
}

func strip(prefixes []string, raw string) (string, bool) {
	for _, prefix := range prefixes {
		if text, ok := strings.CutPrefix(raw, prefix); ok {
			return text, true
		}
	}
	return "", false
}

func (s *recognition) line(m work.Meter, c config, raw string, end int) {
	l := block.Line{Text: raw, Start: end - len(raw), Container: -1}
	if text, ok := strip(c.prefixes, raw); ok {
		l = block.Line{Text: text, Start: end - len(text), Column: len(raw) - len(text), Container: 1}
	}
	blank := strings.Trim(strings.TrimSuffix(raw, "\r"), " \t") == ""
	switch {
	case s.fence.Mark != 0:
		s.fenced(m, raw, l, end)
	case blank || l.Container == -1 && strings.HasPrefix(l.Text, ">"):
		s.finish()
	default:
		s.paragraph(m, c, l)
	}
}

func (s *recognition) fenced(m work.Meter, raw string, l block.Line, end int) {
	if s.fence.Closes(m, l) {
		s.found = append(s.found, found{fence: s.fence, body: s.body.String(), closed: true, diagram: s.fence.Diagram(m, l)})
		s.fence, s.body = block.Fence{}, strings.Builder{}
		return
	}
	span, spaces := s.fence.Body(l)
	at := end - len(raw)
	s.body.WriteString(strings.Repeat(" ", spaces) + raw[span.Start-at:span.End-at] + "\n")
}

func (s *recognition) paragraph(m work.Meter, c config, l block.Line) {
	if opened, ok := block.OpenFence(m, l); ok {
		s.finish()
		opened.Split = c.split
		s.fence = opened
		return
	}
	if !s.table.Add(m, l) {
		s.finish()
		s.table.Add(m, l)
	}
}

func (s *recognition) finish() {
	if s.table.Exact || s.table.Inferred {
		s.found = append(s.found, found{table: s.table})
	}
	if s.fence.Mark != 0 {
		s.found = append(s.found, found{fence: s.fence, body: s.body.String()})
	}
	s.table, s.fence, s.body = block.Table{}, block.Fence{}, strings.Builder{}
}

func (s *recognition) state() string {
	return fmt.Sprint(len(s.table.Rows), s.table.Exact, s.table.Inferred, len(s.found), s.fence.Info)
}

func (s *recognition) held(t *testing.T, text string) {
	t.Helper()
	before := s.state()
	m := work.Preview()
	l := block.Line{Text: text, Partial: true, Container: s.fence.Container}
	_, opened := block.OpenFence(m, l)
	changed := opened || s.fence.Closes(m, l) || s.fence.Diagram(m, l) || s.table.Add(m, l)
	if changed || before != s.state() {
		t.Fatalf("partial line %q changed recognition", text)
	}
}

func (c config) scan(t *testing.T, chunks [][]byte, emit func(proptest.Snapshot)) outcome {
	var b work.Budget
	m := b.Region()
	s := recognition{}
	var source strings.Builder
	start := 0
	for _, chunk := range chunks {
		for _, x := range chunk {
			m.Advance()
			source.WriteByte(x)
			if x == '\n' {
				s.line(m, c, source.String()[start:source.Len()-1], source.Len()-1)
				start = source.Len()
			}
		}
		if start < source.Len() {
			s.held(t, source.String()[start:])
		}
		emit(proptest.Snapshot{Work: b.Spent()})
	}
	if start < source.Len() {
		s.line(m, c, source.String()[start:], source.Len())
	}
	s.finish()
	return outcome{m.Reason(), m.Through(), b.Spent(), source.String(), s.found}
}

func (c config) value(o outcome) string {
	if o.reason != work.Running {
		return string(o.reason)
	}
	out := make([]string, 0, len(o.found))
	for _, f := range o.found {
		if f.fence.Mark != 0 {
			out = append(out, fmt.Sprintf("%s:%t:%t:%s", f.fence.Info, f.closed, f.diagram, f.body))
		} else {
			out = append(out, c.describe(f.table, o.src))
		}
	}
	if len(out) == 0 {
		return "prose"
	}
	return strings.Join(out, "; ")
}

func (c config) describe(table block.Table, src string) string {
	head := fmt.Sprintf("%t@%d", table.Exact, table.Start)
	if c.brief {
		return fmt.Sprintf("%s %dx%d", head, len(table.Rows[0].Cells), len(table.Rows))
	}
	out := fmt.Sprintf("%s %v", head, table.Align)
	for _, row := range table.Rows {
		out += "/"
		if row.Excess {
			out += "!"
		}
		for _, cell := range row.Cells {
			out += "[" + src[cell.Start:cell.End] + "]"
		}
	}
	return out
}

func (c config) render(t *testing.T) proptest.Render {
	return func(chunks [][]byte, emit func(proptest.Snapshot)) {
		o := c.scan(t, chunks, emit)
		value := c.value(o) + fmt.Sprint(o.through)
		emit(proptest.Snapshot{Committed: []proptest.Block{{End: len(o.src), Value: value, Copy: o.src}}, Work: o.spent})
	}
}

func (c config) whole(t *testing.T, input string) outcome {
	t.Helper()
	return c.scan(t, [][]byte{[]byte(input)}, func(proptest.Snapshot) {})
}

func (s sample) check(t *testing.T) {
	t.Helper()
	c := config{prefixes: s.prefixes, split: s.split, brief: s.brief}
	if got := c.value(c.whole(t, s.input)); got != s.want {
		t.Fatalf("%q: got %q want %q", s.input, got, s.want)
	}
	for _, a := range [][]byte{{1}, {0, 0, 1}, {1, 0}} {
		err := proptest.Convergence(c.render(t), proptest.Case{Source: []byte(s.input), A: a})
		if err != nil {
			t.Fatalf("%q mask %b: %v", s.input, a, err)
		}
	}
}

func TestLineEndings(t *testing.T) {
	for _, s := range []sample{
		doc("```d2\r\nx\r\n```\r\n", "d2:true:true:x\n"),
		doc("| A | B |\r\n|-|-|\r\n|字|y|\r\n", "true@0 [none none]/[A][B]/[字][y]"),
		doc("```d2\nx\r\n```\n", "d2:true:true:x\n"),
		doc("```d2\r\nx\r\n```", "d2:true:true:x\n"),
		doc("```d2\r\nx\r\n``", "d2:false:false:x\n``\n"),
		doc("```d2\r\nx\r\n```\r", "d2:true:true:x\n"),
		doc("a|b\r\n-|-\r\n1|2\r", "true@0 [none none]/[a][b]/[1][2]"),
		doc("```d2\rx\n```\n", "d2\rx:true:false:"),
		doc("|a|b|\r\n|-|-|\r\n|c|d|\r\n|e|f|\n", "true@0 [none none]/[a][b]/[c][d]/[e][f]"),
	} {
		s.check(t)
	}
}

func TestFences(t *testing.T) {
	for _, s := range []sample{
		doc("~~~~d2\n~~~\n\t~~~~\n~~~~", "d2:true:true:~~~\n\t~~~~\n"),
		doc("````mermaid\n```\n````x\n~~~~\n````` \t", "mermaid:true:true:```\n````x\n~~~~\n"),
		doc("> - ~~~d2\n> - a -> b\n> - ~~~", "d2:true:true:a -> b\n").in("> - "),
		doc("> ```d2\n> x\n```", "d2:false:false:x\n```\n").in("> "),
		doc("```d2\nx\n```,\n", "d2:false:false:x\n```,\n"),
		doc("```d2\nx\n```", "d2:true:false:x\n").forced(),
		doc("  ```math\n\tx\n    ```\n```\n", "math:true:false:  x\n  ```\n"),
		doc("```d`2", "prose"),
		doc("``d2\nx\n``\n", "prose"),
		doc("~~d2\nx\n~~\n", "prose"),
		doc("\t~~~d2", "prose"),
		doc("~~~d2\nx\n```\n", "d2:false:false:x\n```\n"),
		doc("````d2\nx\n```\n", "d2:false:false:x\n```\n"),
		doc("```d2\nx\n``` y\n", "d2:false:false:x\n``` y\n"),
		doc("``` d2\nx\n```\n", "d2:true:true:x\n"),
		doc("```D2\nx\n```\n", "D2:true:false:x\n"),
		doc("~~~ mermaid extra\nx\n~~~\n", "mermaid extra:true:true:x\n"),
		doc("```mermaid\tx\ny\n```\n", "mermaid\tx:true:true:y\n"),
		doc("```mermaid\n\n```\n", "mermaid:true:true:\n"),
		doc("> - > ```d2\n> - > x\n> - ```\n", "d2:false:false:x\n> - ```\n").in("> - > "),
		doc("- ```d2\n- \tx\n- ```\n", "d2:true:true:\tx\n").in("- "),
		doc("```math\n$$x$$\n```\n", "math:true:false:$$x$$\n"),
		doc("````mermaid\n```\nx\n````\n", "mermaid:true:true:```\nx\n"),
		doc("~~~d2\nx\n~~~ \n", "d2:true:true:x\n"),
		doc("~~~d2\nx\n ~~~\n", "d2:true:true:x\n"),
		doc("~~~ `d2`\nx\n~~~\n", "`d2`:true:false:x\n"),
		doc("```Mermaid\nx\n```\n", "Mermaid:true:false:x\n"),
		doc("```d2\nx\n```\n```mermaid\ny\n```\n", "d2:true:true:x\n; mermaid:true:true:y\n"),
		doc("```d2\nx\n```\n```mermaid\ny\n", "d2:true:true:x\n; mermaid:false:false:y\n"),
		doc("```\n```\n```\n", ":true:false:; :false:false:"),
	} {
		s.check(t)
	}
}

func TestTables(t *testing.T) {
	for _, s := range []sample{
		doc("| A | B |\n|:--|--:|\n| x |\n|a|b|c|\n", "true@0 [left right]/[A][B]/[x][]/![a][b][c]"),
		doc("A|B\n:-:|-\n`a|b`|c\\|d\n`x|y\na\\\\|z", "true@0 [center none]/[A][B]/[`a|b`][c\\|d]/[`x][y]/[a\\\\][z]"),
		doc("A|B\n1|2\n3|4", "false@0 []/[A][B]/[1][2]/[3][4]"),
		doc("A|B\n1|2", "prose"),
		doc("A|A\n1|2\n3|4", "prose"),
		doc("a|a|b\n1|2|3\n4|5|6\n", "prose"),
		doc("|a||b|\n|1||2|\n|3||4|\n", "prose"),
		doc("|a|b|c|\n|1|2|3|\n|4|5|6|\n", "false@0 []/[a][b][c]/[1][2][3]/[4][5][6]"),
		doc("A|B\n1|2\n|3|4|", "prose"),
		doc("A|B\n-|-|-", "prose"),
		doc("A|B\n1|2\n3|4\n5|6|7", "prose"),
		doc("A|B\n-|-\n\\``x|y`|z", "true@0 [none none]/[A][B]/[\\``x|y`][z]"),
		doc("A|B\n-|-\n|\nx|y", "true@0 [none none]/[A][B]/[][]/[x][y]"),
		doc("| a | b |\n| - | - |\n| 1 | 2 |\nbar\n| 3 | 4 |\n", "true@0 [none none]/[a][b]/[1][2]/[bar][]/[3][4]"),
		doc("A|B\n1|2\n| - | - |\n5|6\n", "true@4 [none none]/[1][2]/[5][6]"),
		doc("text\n| a | b |\n| - | - |\n| 1 | 2 |", "true@5 [none none]/[a][b]/[1][2]"),
		doc("a|b\n-|-|-\n-|-|-\n1|2|3\n", "true@4 [none none none]/[-][-][-]/[1][2][3]"),
		doc("| a | b |\n| c | d |\n| - | - |\n| e | f |\n", "true@10 [none none]/[c][d]/[e][f]"),
		doc("A|B|C\n-|-\n1|2\n3|4\n", "prose"),
		doc("A|B\n1|2\n3|4\nhello\n", "prose"),
		doc("A|B\n1|2\n3|4\n|\n", "prose"),
		doc("A|B\n1|2\n3|4\n\nA|B\n4|5\n6|7\n", "false@0 []/[A][B]/[1][2]/[3][4]; false@13 []/[A][B]/[4][5]/[6][7]"),
		doc("| a |\n| - |\n\n| b |\n| - |\n", "true@0 [none]/[a]; true@13 [none]/[b]"),
		doc("| a | b |\n| - | - |\n| 1 | 2 |\n\n| c | d |\n| - | - |\n", "true@0 [none none]/[a][b]/[1][2]; true@31 [none none]/[c][d]"),
		doc("abc\n|-|\n", "true@0 [none]/[abc]"),
		doc("a|b\n-|-|\n5|6\n", "true@0 [none none]/[a][b]/[5][6]"),
		doc("A|B\n1|2\n3|4\n-|-\n", "true@8 [none none]/[3][4]"),
		doc("A|B\n1|2\n3|4\n-|-\n7|8\n", "true@8 [none none]/[3][4]/[7][8]"),
		doc("| h |\n| - |\n|   |\n||\n", "true@0 [none]/[h]/[]/[]"),
		doc("a\t|b\n-\t|-\n1\t|\t2\n", "true@0 [none none]/[a][b]/[1][2]"),
		doc(" a | b \n - | - \n 1 | 2 \n", "true@0 [none none]/[a][b]/[1][2]"),
		doc("h\\|i|j\n-|-\n", "true@0 [none none]/[h\\|i][j]"),
		doc("Title\n---\n", "prose"),
		doc("| abc | def |\n| --- |\n| bar |\n", "prose"),
		doc("x|y\nz|w\n|-|-\n", "true@4 [none none]/[z][w]"),
		doc("text\n|-|-\n", "prose"),
		doc("a|b\n:--|::\n", "prose"),
	} {
		s.check(t)
	}
}

func TestContainers(t *testing.T) {
	for _, s := range []sample{
		doc("> | a | b |\n> | - | - |\n> | 1 | 2 |\n", "true@2 [none none]/[a][b]/[1][2]").in("> "),
		doc("> | a | b |\n> | - | - |\n> | 1 | 2 |\nlazy | 3 | 4 |\n", "true@2 [none none]/[a][b]/[1][2]").in("> "),
		doc("> | a | b |\n> | - | - |\n| 1 | 2 |\n", "true@2 [none none]/[a][b]").in("> "),
		doc("> - | a | b |\n>   | - | - |\n>   | 1 | 2 |\n", "true@4 [none none]/[a][b]/[1][2]").in("> - ", ">   "),
		doc("- | a | b |\n  | - | - |\n  | 1 | 2 |\n", "true@2 [none none]/[a][b]/[1][2]").in("- ", "  "),
		doc("> A|B\n> 1|2\n> 3|4\n", "false@2 []/[A][B]/[1][2]/[3][4]").in("> "),
		doc("> ```d2\n> x\n> ```\n| a | b |\n| - | - |\n", "d2:true:true:x\n; true@18 [none none]/[a][b]").in("> "),
		doc("> | a | b |\n> | - | - |\n> ```d2\n> x\n> ```\n", "true@2 [none none]/[a][b]; d2:true:true:x\n").in("> "),
		doc("-   ```d2\n- \tx\n-   ```\n", "d2:true:true:x\n").in("- "),
	} {
		s.check(t)
	}
}

func wide(n int, cell string) string {
	return "|" + strings.Repeat(cell+"|", n)
}

func labels(n int) string {
	var b strings.Builder
	for i := range n {
		b.WriteString("|" + strconv.Itoa(i))
	}
	return b.String() + "|"
}

func TestTableLimits(t *testing.T) {
	ragged := "|h|\n|-|\n" + strings.Repeat(wide(255, "x")+"\n", 16)
	for _, s := range []sample{
		doc(wide(255, "x")+"\n"+wide(255, "-")+"\n"+wide(255, "x")+"\n", "true@0 255x2").summary(),
		doc(wide(256, "x")+"\n"+wide(256, "-")+"\n"+wide(256, "x")+"\n", "true@0 256x2").summary(),
		doc(wide(257, "x")+"\n"+wide(257, "-")+"\n"+wide(257, "x")+"\n", "column-limit").summary(),
		doc(wide(257, "x")+"\n", "prose"),
		doc(wide(257, "x")+"\n"+wide(257, "y")+"\n"+wide(257, "z")+"\n", "prose"),
		doc(labels(257)+"\n"+wide(257, "x")+"\n"+wide(257, "x")+"\n", "column-limit").summary(),
		doc(ragged+wide(14, "x")+"\n", "true@0 1x18").summary(),
		doc(ragged+wide(14, "x")+"\n"+wide(1, "x")+"\n", "true@0 1x19").summary(),
		doc(ragged+wide(14, "x")+"\n"+wide(1, "x")+"\n"+wide(1, "x")+"\n", "cell-limit").summary(),
		doc("|a|b|\n|-|-|\n"+strings.Repeat(wide(3, "x")+"\n", 255), "true@0 2x256").summary(),
		doc("|a|b|\n|-|-|\n"+strings.Repeat(wide(3, "x")+"\n", 256), "diagnostic-limit").summary(),
		doc("|a|b|\n|-|-|\n"+wide(257, "x")+"\n", "column-limit").summary(),
		doc("|a|b|\n|-|-|\n"+strings.Repeat("x\n", 2047), "true@0 2x2048").summary(),
		doc("|a|b|\n|-|-|\n"+strings.Repeat("x\n", 2048), "cell-limit").summary(),
	} {
		s.check(t)
	}
}

func TestDiagramLimit(t *testing.T) {
	for _, extent := range []int{16383, 16384, 16385} {
		for _, c := range []config{{}, {prefixes: []string{"> "}}} {
			quoted := len(c.prefixes) != 0
			body := strings.Repeat("x", extent-10)
			input := "```d2\n" + body + "\n```\n"
			if quoted {
				input = "> ```d2\n> " + body[:len(body)-4] + "\n> ```\n"
			}
			o := c.whole(t, input)
			f := o.found[0]
			if o.reason != work.Running || !f.closed || f.diagram != (extent <= 16384) {
				t.Fatalf("extent %d quoted %t: closed %t diagram %t reason %v", extent, quoted, f.closed, f.diagram, o.reason)
			}
		}
	}
}

func checkPartialsHeld(t *testing.T, table *block.Table, m work.Meter, text string) {
	t.Helper()
	exact, rows := table.Exact, len(table.Rows)
	for i := 1; i < len(text); i++ {
		partial := block.Line{Text: text[:i], Partial: true}
		if table.Add(m, partial) || table.Exact != exact || len(table.Rows) != rows {
			t.Fatalf("partial %q became a row", text[:i])
		}
	}
}

func TestHoldsIncompleteLines(t *testing.T) {
	var b work.Budget
	m := b.Region()
	var table block.Table
	for _, stage := range []struct {
		text  string
		exact bool
		rows  int
	}{
		{"| a | b |", false, 0},
		{"| - | - |", true, 1},
		{"| 1 |", true, 2},
		{"| 2 |", true, 3},
	} {
		checkPartialsHeld(t, &table, m, stage.text)
		if !table.Add(m, block.Line{Text: stage.text}) || table.Exact != stage.exact || len(table.Rows) != stage.rows {
			t.Fatalf("complete %q was not held", stage.text)
		}
	}
	if table.Start != 0 {
		t.Fatalf("table starts at %d", table.Start)
	}
}

func TestClosedTable(t *testing.T) {
	var b work.Budget
	m := b.Region()
	var table block.Table
	for _, text := range []string{"| a | b |", "| - | - |", "| 1 | 2 |"} {
		table.Add(m, block.Line{Text: text})
	}
	lines := []block.Line{{Text: ""}, {Text: "| 3 |"}, {Text: "| 3 |", Container: 7}, {Text: "| 4 |"}, {Text: "  "}}
	for _, l := range lines {
		if table.Add(m, l) || len(table.Rows) != 2 {
			t.Fatalf("line %q in container %d joined a closed table", l.Text, l.Container)
		}
	}
	var next block.Table
	if !next.Add(m, block.Line{Text: "| 3 |"}) {
		t.Fatal("a fresh table refused the line after a closed one")
	}
	var quoted block.Table
	quoted.Add(m, block.Line{Text: "| a | b |", Container: 1})
	quoted.Add(m, block.Line{Text: "| - | - |", Container: 1})
	if quoted.Add(m, block.Line{Text: "| 1 | 2 |"}) || quoted.Add(m, block.Line{Text: "| 1 | 2 |", Container: 1}) {
		t.Fatal("a line from another container joined the table")
	}
}

func TestChargesBeforeWork(t *testing.T) {
	var b work.Budget
	m := b.Region()
	m.Advance()
	m.Charge(1052)
	var table block.Table
	if !table.Add(m, block.Line{Text: "|a|b|"}) {
		t.Fatalf("a six byte line costing 100 steps was refused with reason %v", m.Reason())
	}
	if table.Add(m, block.Line{Text: "|a|b|c"}) || m.Reason() != work.StepLimit || len(table.Rows) != 0 {
		t.Fatal("a row was held without work budget")
	}
	if table.Add(m, block.Line{Text: "|-|-|"}) {
		t.Fatal("a refused row left the table open")
	}
	if _, opened := block.OpenFence(m, block.Line{Text: "```d2"}); opened || (block.Fence{Mark: '`', Length: 3}).Closes(m, block.Line{Text: "```"}) {
		t.Fatal("a fence was recognized without work budget")
	}
}

type priced struct {
	name  string
	do    func() bool
	spent uint64
}

func TestPrices(t *testing.T) {
	var b work.Budget
	m := b.Region()
	m.Advance()
	fence, opened := block.OpenFence(m, block.Line{Text: "```d2"})
	var table block.Table
	body := func() bool {
		fence.Body(block.Line{Text: "x"})
		return true
	}
	steps := []priced{
		{"fence body", body, 21},
		{"fence closes", func() bool { return fence.Closes(m, block.Line{Text: "```"}) }, 28},
		{"fence diagram", func() bool { return fence.Diagram(m, block.Line{Text: "```"}) }, 35},
		{"header", func() bool { return table.Add(m, block.Line{Text: "|a|b|"}) }, 119},
		{"delimiter", func() bool { return table.Add(m, block.Line{Text: "|-|-|"}) }, 205},
		{"short row", func() bool { return table.Add(m, block.Line{Text: "|c|"}) }, 259},
		{"excess row", func() bool { return table.Add(m, block.Line{Text: "|d|e|f|"}) }, 379},
	}
	if !opened || b.Spent() != 21 {
		t.Fatalf("open fence: spent %d, want 21", b.Spent())
	}
	for _, step := range steps {
		if !step.do() || b.Spent() != step.spent {
			t.Fatalf("%s: spent %d, want %d", step.name, b.Spent(), step.spent)
		}
	}
}

func TestPaddedCells(t *testing.T) {
	var b work.Budget
	m := b.Region()
	var table block.Table
	start := 0
	for _, text := range []string{"| a | b |", "| - | - |", "| x |", "y |", "  |z|  |"} {
		table.Add(m, block.Line{Text: text, Start: start})
		start += len(text) + 1
	}
	if got := table.Rows[1].Cells[1]; got != (block.Span{24, 24}) {
		t.Fatalf("row %d padded cell %v", 1, got)
	}
	if got := table.Rows[2].Cells[1]; got != (block.Span{28, 28}) {
		t.Fatalf("row %d padded cell %v", 2, got)
	}
}

var kept block.Table

func allocations(lines ...string) float64 {
	return testing.AllocsPerRun(10, func() {
		var b work.Budget
		m := b.Region()
		var table block.Table
		for _, line := range lines {
			for range line {
				m.Advance()
			}
			table.Add(m, block.Line{Text: line})
		}
		kept = table
	})
}

func TestRefusedExpansion(t *testing.T) {
	blank := allocations("|a|b|", "|-|-|", "")
	if row := allocations("|a|b|", "|-|-|", wide(257, "x")); row != blank {
		t.Fatalf("a refused row of 257 cells allocated %v more than a blank line", row-blank)
	}
	mismatch := allocations(wide(257, "x"), wide(256, "-"))
	if refused := allocations(wide(257, "x"), wide(257, "-")); refused != mismatch {
		t.Fatalf("a table refused for 257 columns allocated %v, a rejected candidate %v", refused, mismatch)
	}
}
