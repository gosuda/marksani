package termmath_test

import (
	"strings"
	"testing"

	"github.com/clipperhouse/displaywidth"
	tm "github.com/gosuda/marksani/termmath"
)

type expr struct {
	kind, value string
	args        []tm.Expression
}

func (e expr) Parts() (string, string, []tm.Expression) { return e.kind, e.value, e.args }
func atom(s string) expr                                { return expr{"atom", s, nil} }
func node(kind string, args ...tm.Expression) expr      { return expr{kind, "", args} }

func TestProjection(t *testing.T) {
	x := atom("x")
	frac := node("fraction", node("row", x, atom("+"), expr{"symbol", `\alpha`, nil}), atom("2"))
	for _, tc := range []struct {
		tree    tm.Expression
		want    string
		verdict tm.Verdict
	}{
		{node("sup", node("row", node("sup", x, atom("2"))), atom("3")), "raw", tm.Cannot},
		{node("sub", node("sup", node("sub", x, atom("1")), atom("2")), atom("3")), "raw", tm.Cannot},
		{node("sup", node("group", node("sup", x, atom("2"))), atom("3")), "(x²)³", tm.Exact},
		{node("sub", node("sup", x, atom("2")), atom("i")), "x²ᵢ", tm.Exact},
		{node("sup", atom("e"), node("row", atom("i"), expr{"symbol", "pi", nil})), "e^(iπ)", tm.Approximate},
		{node("row", x, atom("/"), atom("b"), atom("c")), "raw", tm.Cannot},
		{node("row", node("fraction", x, atom("2")), atom("y")), "(x/2)y", tm.Approximate},
		{node("sup", node("sub", x, atom("12")), atom("n+1")), "x₁₂ⁿ⁺¹", tm.Exact},
		{node("sub", x, atom("1Q")), "x_(1Q)", tm.Approximate},
		{node("root", frac), "√((x+α)/2)", tm.Approximate},
		{node("fraction", x, frac), "x/((x+α)/2)", tm.Approximate},
		{node("matrix", x), "raw", tm.Cannot},
		{node("row", x, expr{"symbol", "bogus", nil}), "raw", tm.Cannot},
	} {
		if got := tm.Linearize("raw", tc.tree); got.Text != tc.want || got.Verdict != tc.verdict {
			t.Errorf("%v want %s %v", got, tc.want, tc.verdict)
		}
	}
}

func TestOperatorSpacing(t *testing.T) {
	for _, tc := range []struct {
		tree tm.Expression
		want string
	}{
		{node("row", expr{"symbol", "sin", nil}, atom("x")), "sin x"},
		{node("row", atom("2"), node("sup", node("row", expr{"symbol", "sin", nil}), atom("2")), atom("x")), "2 sin² x"},
		{node("row", atom("s"), atom("i"), atom("n"), atom("x")), "sinx"},
		{node("row", expr{"symbol", "sin", nil}, node("group", atom("x"))), "sin(x)"},
	} {
		if got := tm.Linearize("raw", tc.tree); got.Text != tc.want || got.Verdict != tm.Exact {
			t.Errorf("%v want %s %v", got, tc.want, tm.Exact)
		}
	}
}

func TestOperandBoundaries(t *testing.T) {
	a, b, c, x := atom("a"), atom("b"), atom("c"), atom("x")
	sum := node("row", a, atom("+"), b)
	product := node("row", b, atom("×"), c)
	pair := node("row", x, atom(","), a)
	for _, tc := range []struct {
		tree    tm.Expression
		want    string
		verdict tm.Verdict
	}{
		{node("row", node("group", sum), atom("×"), c), "(a+b)×c", tm.Exact},
		{node("row", a, atom("+"), product), "a+b×c", tm.Exact},
		{node("sup", node("group", node("group", sum)), atom("2")), "((a+b))²", tm.Exact},
		{node("root", pair, b), "root((x,a),b)", tm.Approximate},
		{node("root", x, node("row", a, atom(","), b)), "root(x,(a,b))", tm.Approximate},
		{node("root", node("group", pair), b), "root((x,a),b)", tm.Approximate},
		{node("root", x, node("fraction", sum, c)), "root(x,(a+b)/c)", tm.Approximate},
	} {
		if got := tm.Linearize("raw", tc.tree); got.Text != tc.want || got.Verdict != tc.verdict {
			t.Errorf("%v want %s %v", got, tc.want, tc.verdict)
		}
	}
}

func TestStabilityAmbiguousWidth(t *testing.T) {
	saved := displaywidth.DefaultOptions
	t.Cleanup(func() { displaywidth.DefaultOptions = saved })
	for _, wide := range []bool{false, true} {
		displaywidth.DefaultOptions.EastAsianWidth = wide
		for _, tc := range []struct {
			tree tm.Expression
			want tm.Reading
		}{
			{nil, tm.Reading{Text: "α", Cells: 1, Verdict: tm.Exact}},
			{expr{"symbol", "alpha", nil}, tm.Reading{Text: "α", Cells: 1, Verdict: tm.Exact}},
			{node("matrix", atom("x")), tm.Reading{Text: "α", Cells: 1, Verdict: tm.Cannot}},
			{nil, tm.Reading{Text: "e\u0301💻Ａ", Cells: 5, Verdict: tm.Exact}},
		} {
			if got := tm.Linearize(tc.want.Text, tc.tree); got != tc.want {
				t.Errorf("EastAsianWidth=%t, %v gave %+v, want %+v", wide, tc.tree, got, tc.want)
			}
		}
		if displaywidth.DefaultOptions.EastAsianWidth != wide {
			t.Fatal("Linearize changed the host width policy")
		}
	}
}

func TestLiteralWidths(t *testing.T) {
	for _, literal := range []string{"$5 and $6", "$x$5", "a_1^2", "C:\\prices"} {
		if got := tm.Linearize(literal, nil); got.Text != literal || got.Cells != len(literal) {
			t.Fatal(got)
		}
	}
	if got := tm.Linearize("raw", atom("界界")); got.Cells != 4 {
		t.Fatal(got)
	}
	for count := 1; count <= 64; count++ {
		text := strings.Repeat("e\u0301界💻", count)
		got := tm.Linearize(text, node("root", atom(text)))
		if got.Cells != 5*count+3 {
			t.Fatalf("%d clusters: %d", count, got.Cells)
		}
	}
}

func TestUnsafeAtoms(t *testing.T) {
	for _, ch := range []string{"\x00", "\x1b", "\u202e", "\u2066", "\u200d", "\u2028", "\u2029", "\xff"} {
		got := tm.Linearize("raw", node("row", atom("x"), atom("a"+ch+"b")))
		if got.Text != "raw" || got.Verdict != tm.Cannot {
			t.Errorf("%q: %+v", ch, got)
		}
	}
}

func TestArrowGlyphs(t *testing.T) {
	for name, glyph := range map[string]string{"to": "→", "rightarrow": "→", "leftarrow": "←", "leftrightarrow": "↔", "Rightarrow": "⇒", "iff": "⇔"} {
		got := tm.Linearize("raw", expr{"symbol", name, nil})
		if got.Text != glyph || got.Verdict != tm.Exact {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestTreeBudgets(t *testing.T) {
	deep := atom("x")
	for range 31 {
		deep = node("group", deep)
	}
	if got := tm.Linearize("raw", deep); got.Verdict != tm.Exact {
		t.Fatal("rejected depth 32")
	}
	wide := make([]tm.Expression, 2048)
	for i := range wide {
		wide[i] = atom("x")
	}
	for name, tree := range map[string]expr{
		"depth": node("group", deep),
		"nodes": node("row", wide...),
		"value": atom(strings.Repeat("x", 4096)),
	} {
		if got := tm.Linearize("raw", tree); got.Text != "raw" || got.Verdict != tm.Cannot {
			t.Errorf("%s: verdict %v", name, got.Verdict)
		}
	}
}

type unread struct{ t *testing.T }

func (u unread) Parts() (string, string, []tm.Expression) {
	u.t.Fatal("visited a child of an oversized node")
	return "", "", nil
}

func TestRejectBeforeDescent(t *testing.T) {
	children := make([]tm.Expression, 4096)
	children[0] = unread{t}
	for _, tree := range []expr{node("row", children...), node(strings.Repeat("x", 17), unread{t})} {
		if got := tm.Linearize("raw", tree); got.Text != "raw" || got.Verdict != tm.Cannot {
			t.Fatal(got)
		}
	}
}
