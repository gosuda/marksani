package corpus

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestCorpus(t *testing.T) {
	cases, err := Load(os.DirFS("../../testdata/corpus"))
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]bool)
	rows := make(map[string]Case)
	for _, c := range cases {
		ids[c.ID] = true
		ids[c.Rule+":"+c.Role] = true
		rows[c.ID] = c
		reference := strings.HasPrefix(c.ID, "commonmark-") || strings.HasPrefix(c.ID, "gfm-")
		if reference != (c.HTML != nil) || reference != (c.License == "CC-BY-SA-4.0") {
			t.Errorf("%s: wrong answer provenance", c.ID)
		}
		if strings.HasPrefix(c.ID, "healing-") != (c.Role != "") {
			t.Errorf("%s: role %q", c.ID, c.Role)
		}
	}
	checkCoverage(t, ids)
	checkAnswers(t, rows)
}

func checkAnswers(t *testing.T, rows map[string]Case) {
	for _, sample := range []struct {
		id, markdown, value string
		path                []string
	}{
		{"commonmark-1", "\tfoo\tbaz\t\tbim\n", "foo\tbaz\t\tbim\n", []string{"code_block"}},
		{"gfm-621", "www.commonmark.org\n", "www.commonmark.org", []string{"paragraph", "link", "text"}},
		{"cjk-1", "**안녕**하세요", "안녕", []string{"paragraph", "strong", "text"}},
		{"math-1", "$x+7$", "x+7", []string{"paragraph", "math"}},
		{"fences-1", "```\nopen", "open\n", []string{"code_block"}},
		{"tables-1", "| A | B |\n| x | y |", "A", []string{"table", "head", "row", "header", "text"}},
		{"healing-64", "Notes\n-", "Notes", []string{"paragraph", "text"}},
		{"healing-65", "Notes\n---", "Notes", []string{"heading2", "text"}},
	} {
		c := rows[sample.id]
		n := c.Expected
		var path []string
		for len(n.Children) > 0 {
			n = n.Children[0]
			path = append(path, n.Kind)
		}
		if c.Markdown != sample.markdown || !reflect.DeepEqual(path, sample.path) || n.Text == nil || *n.Text != sample.value {
			t.Errorf("%s: %q yielded %v, want %v ending in %q", sample.id, c.Markdown, path, sample.path, sample.value)
		}
	}
}

func checkCoverage(t *testing.T, ids map[string]bool) {
	for _, r := range []struct {
		family      string
		first, last int
	}{
		{"commonmark", 1, 652}, {"gfm", 198, 205}, {"gfm", 279, 280}, {"gfm", 491, 492}, {"gfm", 621, 631}, {"cjk", 1, 32}, {"math", 1, 28}, {"fences", 1, 7}, {"tables", 1, 4}, {"healing", 1, 72},
	} {
		for i := r.first; i <= r.last; i++ {
			if !ids[fmt.Sprintf("%s-%d", r.family, i)] {
				t.Errorf("missing %s-%d", r.family, i)
			}
		}
	}
	for i := 1; i <= 24; i++ {
		for _, role := range []string{"heal", "keep", "opaque"} {
			if !ids[fmt.Sprintf("H%d:%s", i, role)] {
				t.Errorf("missing H%d %s", i, role)
			}
		}
	}
}
