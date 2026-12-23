package boundary

import (
	"strconv"
	"strings"
	"testing"
)

func TestHardCases(t *testing.T) {
	for _, c := range HardCases() {
		o := New(c.Window)
		t.Run(c.Name, func(t *testing.T) {
			for _, s := range c.Steps {
				prefix := []byte(c.Source[:s.Seen])
				if got := o.Furthest(prefix); got != s.Safe {
					t.Errorf("after %d bytes: furthest safe cut %d, want %d\nrefuters of the wanted cut: %v\n%s",
						s.Seen, got, s.Safe, o.Refuters(prefix, s.Safe), c.Why)
				}
			}
		})
	}
}

func TestModelExtents(t *testing.T) {
	o := New(0)
	for _, tc := range []struct {
		source string
		blocks string
		defs   string
	}{
		{"- a\n\n  b\n\nx\n", "[[0,9) <ul>\n<li>\n<p>a</p>\n<p>b</p>\n</li>\n</ul>\n [10,12) <p>x</p>\n]", ""},
		{"title\n---\n", "[[0,10) <h2>title</h2>\n]", ""},
		{"```\nc\n```\nx\n", "[[0,10) <pre><code>c\n</code></pre>\n [10,12) <p>x</p>\n]", ""},
		{"[a]: /u\n", "[]", "[0,7 a /u ]"},
		{"[a]: /u \"t1\nt2\"\n\nx\n", "[[17,19) <p>x</p>\n]", "[0,15 a /u t1\nt2]"},
		{"a\r\n\rx\n", "[[0,3) <p>a</p>\n [4,6) <p>x</p>\n]", ""},
		{"# a\rb\n", "[[0,4) <h1>a</h1>\n [4,6) <p>b</p>\n]", ""},
		{"- [a]: /u\n", "[[0,10) <ul>\n<li>\n</li>\n</ul>\n]", "[2,9 a /u ]"},
	} {
		m := o.Model([]byte(tc.source))
		if got := blocksString(m); got != tc.blocks {
			t.Errorf("%q: blocks\n%s\nwant\n%s", tc.source, got, tc.blocks)
		}
		if got := defsString(m); got != tc.defs {
			t.Errorf("%q: definitions %s, want %s", tc.source, got, tc.defs)
		}
	}
}

func blocksString(m Model) string {
	var out []string
	for _, b := range m.Blocks {
		out = append(out, "["+strconv.Itoa(b.Start)+","+strconv.Itoa(b.End)+") "+b.HTML)
	}
	return "[" + strings.Join(out, " ") + "]"
}

func defsString(m Model) string {
	var out []string
	for _, d := range m.Definitions {
		out = append(out, "["+strconv.Itoa(d.Start)+","+strconv.Itoa(d.End)+" "+d.Label+" "+d.Destination+" "+d.Title+"]")
	}
	return strings.Join(out, " ")
}

func TestWindowBinds(t *testing.T) {
	const source = "[a]\n\n[a]:/uu\n\n"
	for _, tc := range []struct {
		window int
		bound  bool
	}{{0, true}, {11, false}, {12, true}, {13, true}} {
		m := New(tc.window).Model([]byte(source))
		if got := strings.Contains(m.Blocks[0].HTML, `href="/uu"`); got != tc.bound {
			t.Errorf("window %d: bound %t, want %t: %s", tc.window, got, tc.bound, m.Blocks[0].HTML)
		}
	}
}
