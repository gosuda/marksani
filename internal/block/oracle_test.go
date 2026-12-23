package block_test

import (
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/block"
	"github.com/gosuda/marksani/internal/proptest"
	"github.com/gosuda/marksani/internal/work"
)

var dashCell = regexp.MustCompile(`^:?-+:?$`)

const alphabet = "ab|\\`:;- "

type reading struct {
	exact bool
	start int
	align []string
	rows  [][]string
}

type cells struct {
	text  []string
	pipes int
	edges [2]bool
}

func run(text string) int {
	return len(text) - len(strings.TrimLeft(text, "`"))
}

func paired(row string, i int, cell *strings.Builder) int {
	n := run(row[i:])
	cell.WriteString(row[i : i+n])
	for j := i + n; j < len(row); {
		k := run(row[j:])
		if k == 0 {
			j++
			continue
		}
		if k == n {
			cell.WriteString(row[i+n : j+n])
			return j + n
		}
		j += k
	}
	return i + n
}

func split(row string) cells {
	row = strings.Trim(row, " \t")
	var out cells
	var cell strings.Builder
	for i := 0; i < len(row); {
		switch row[i] {
		case '\\':
			cell.WriteString(row[i:min(i+2, len(row))])
			i += 2
		case '`':
			i = paired(row, i, &cell)
		case '|':
			out.text, out.pipes = append(out.text, strings.Trim(cell.String(), " \t")), out.pipes+1
			cell.Reset()
			i++
		default:
			cell.WriteByte(row[i])
			i++
		}
	}
	out.text = append(out.text, strings.Trim(cell.String(), " \t"))
	return trimEdges(out)
}

func trimEdges(out cells) cells {
	out.edges = [2]bool{len(out.text) > 1 && out.text[0] == "", len(out.text) > 1 && out.text[len(out.text)-1] == ""}
	if out.edges[0] {
		out.text = out.text[1:]
	}
	if out.edges[1] {
		out.text = out.text[:len(out.text)-1]
	}
	return out
}

func delimit(row string) ([]string, bool) {
	c := split(row)
	if c.pipes == 0 {
		return nil, false
	}
	align := make([]string, len(c.text))
	for i, cell := range c.text {
		if !dashCell.MatchString(cell) {
			return nil, false
		}
		_, left := strings.CutPrefix(cell, ":")
		_, right := strings.CutSuffix(cell, ":")
		switch {
		case left && right:
			align[i] = "center"
		case left:
			align[i] = "left"
		case right:
			align[i] = "right"
		default:
			align[i] = "none"
		}
	}
	return align, true
}

func distinct(row string) bool {
	c := split(row)
	if len(c.text) < 2 {
		return false
	}
	seen := make(map[string]bool, len(c.text))
	for _, cell := range c.text {
		if cell == "" || seen[cell] {
			return false
		}
		seen[cell] = true
	}
	return true
}

func uniform(shapes [3]cells) bool {
	return shapes[0].edges == shapes[1].edges && shapes[1].edges == shapes[2].edges && len(shapes[0].text) == len(shapes[1].text) && len(shapes[1].text) == len(shapes[2].text)
}

func texts(src string, spans []block.Span) []string {
	out := make([]string, len(spans))
	for i, span := range spans {
		out[i] = src[span.Start:span.End]
	}
	return out
}

func tables(o outcome) []block.Table {
	var out []block.Table
	for _, f := range o.found {
		if f.table.Exact || f.table.Inferred {
			out = append(out, f.table)
		}
	}
	return out
}

func width(want reading) int {
	if want.exact {
		return len(want.align)
	}
	return len(want.rows[0])
}

func checkShape(t *testing.T, o outcome, table block.Table, want reading) {
	t.Helper()
	if table.Exact != want.exact || table.Start != want.start || !slices.Equal(table.Align, want.align) || len(table.Rows) != len(want.rows) {
		t.Fatalf("%q: table %t@%d %v with %d rows, want %t@%d %v with %d rows", o.src, table.Exact, table.Start, table.Align, len(table.Rows), want.exact, want.start, want.align, len(want.rows))
	}
}

func checkRows(t *testing.T, o outcome, table block.Table, want reading) {
	t.Helper()
	for j, row := range table.Rows {
		expected := append(slices.Clone(want.rows[j]), make([]string, max(0, width(want)-len(want.rows[j])))...)
		if !slices.Equal(texts(o.src, row.Cells), expected) || row.Excess != (j > 0 && len(want.rows[j]) > width(want)) {
			t.Fatalf("%q: row %d is %q excess %t, want %q", o.src, j, texts(o.src, row.Cells), row.Excess, expected)
		}
	}
}

func compare(t *testing.T, o outcome, want []reading) {
	t.Helper()
	found := tables(o)
	if o.reason != work.Running || len(found) != len(want) {
		t.Fatalf("%q: reason %v and %d tables, want %d", o.src, o.reason, len(found), len(want))
	}
	for i, expected := range want {
		checkShape(t, o, found[i], expected)
		checkRows(t, o, found[i], expected)
	}
}

func converge(t *testing.T, doc string) {
	t.Helper()
	err := proptest.Convergence((config{}).render(t), proptest.Case{Source: []byte(doc), A: []byte{1}})
	if err != nil {
		t.Fatalf("%q: %v", doc, err)
	}
}

func random(rng *rand.Rand) string {
	b := make([]byte, 0, 16)
	if rng.IntN(3) == 0 {
		b = append(b, '|')
	}
	b = append(b, 'a')
	for range rng.IntN(14) {
		b = append(b, alphabet[rng.IntN(len(alphabet))])
	}
	if rng.IntN(7) == 0 {
		b = append(b, '|')
	}
	return string(b)
}

func exactReading(lines []string, at int, align []string) reading {
	held := [][]string{split(lines[at]).text}
	for _, line := range lines[at+2:] {
		held = append(held, split(line).text)
	}
	return reading{exact: true, start: at, align: align, rows: held}
}

func oracle(lines []string, at []int) []reading {
	for i := range 2 {
		if align, ok := delimit(lines[i+1]); ok && len(split(lines[i]).text) == len(align) {
			return []reading{exactReading(lines, at[i], align)}
		}
	}
	shapes := [3]cells{split(lines[0]), split(lines[1]), split(lines[2])}
	if distinct(lines[0]) && uniform(shapes) {
		return []reading{{rows: [][]string{shapes[0].text, shapes[1].text, shapes[2].text}}}
	}
	return nil
}

func TestGeneratedExactTables(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 11)) //nolint:gosec // G404: seeded so failures replay
	for range 400 {
		lines := []string{random(rng)}
		n := len(split(lines[0]).text)
		lines = append(lines, wide(n, "-"))
		for range rng.IntN(4) {
			lines = append(lines, random(rng))
		}
		align, _ := delimit(lines[1])
		doc := strings.Join(lines, "\n") + "\n"
		compare(t, (config{}).whole(t, doc), []reading{exactReading(lines, 0, align)})
		converge(t, doc)
	}
}

func TestGeneratedCandidates(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 5)) //nolint:gosec // G404: seeded so failures replay
	for range 600 {
		lines := []string{random(rng), random(rng), random(rng)}
		doc := strings.Join(lines, "\n") + "\n"
		at := []int{0, len(lines[0]) + 1, len(lines[0]) + len(lines[1]) + 2}
		compare(t, (config{}).whole(t, doc), oracle(lines, at))
		converge(t, doc)
	}
}

func TestArbitraryBytes(t *testing.T) {
	proptest.Check(t, (config{}).render(t), proptest.Convergence)
	proptest.Check(t, (config{}).render(t), proptest.Totality)
}
