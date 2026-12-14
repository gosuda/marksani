package main

import (
	"reflect"
	"testing"

	"github.com/gosuda/mendmark/internal/corpus"
)

func TestCommentBoundaries(t *testing.T) {
	type node = corpus.Node
	paragraph := func(comment string) node {
		return node{Kind: "paragraph", Children: []node{{Kind: "text", Text: new("foo ")}, {Kind: "html", Text: &comment}, {Kind: "text", Text: new(" foo -->")}}}
	}
	for _, pair := range [][2]string{{"<!-->", "<!--->"}, {"<!--->", "<!-- a > b -->"}} {
		answer := "<p>foo " + pair[0] + " foo --&gt;</p>\n<p>foo " + pair[1] + " foo --&gt;</p>\n"
		got, err := convert(protect(626, answer))
		want := node{Kind: "document", Children: []node{paragraph(pair[0]), paragraph(pair[1])}}
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v, %v; want %+v", answer, got, err, want)
		}
	}
}

func TestTableBlockBoundaries(t *testing.T) {
	type node = corpus.Node
	raw := func(s string) node { return node{Kind: "html_block", Text: &s} }
	for _, tc := range []struct {
		number int
		html   string
		want   []node
	}{
		{190, "<table>\n<tr>\n<td>\nHi\n</td>\n</tr>\n</table>\n", []node{raw("<table>\n"), raw("<tr>\n"), raw("<td>\nHi\n</td>\n"), raw("</tr>\n"), raw("</table>\n")}},
		{191, "<table>\n  <tr>\n<pre><code>&lt;td&gt;\n  Hi\n&lt;/td&gt;\n</code></pre>\n  </tr>\n</table>\n", []node{raw("<table>\n"), raw("  <tr>\n"), {Kind: "code_block", Text: new("<td>\n  Hi\n</td>\n")}, raw("  </tr>\n"), raw("</table>\n")}},
	} {
		got, err := convert(protect(tc.number, tc.html))
		if err != nil || !reflect.DeepEqual(got.Children, tc.want) {
			t.Errorf("example %d: got %+v, %v; want %+v", tc.number, got.Children, err, tc.want)
		}
	}
}

func TestReferenceHTML(t *testing.T) {
	type node = corpus.Node
	text := func(s string) node { return node{Kind: "text", Text: &s} }
	branch := func(kind string, children ...node) node { return node{Kind: kind, Children: children} }
	p := func(children ...node) node { return branch("paragraph", children...) }
	for _, tc := range []struct {
		number int
		html   string
		want   node
	}{
		{0, "<h1>A</h1>", branch("heading1", text("A"))},
		{0, "<h2>B</h2>", branch("heading2", text("B"))},
		{0, "<h3>C</h3>", branch("heading3", text("C"))},
		{0, "<h4>D</h4>", branch("heading4", text("D"))},
		{0, "<h5>E</h5>", branch("heading5", text("E"))},
		{0, "<h6>F</h6>", branch("heading6", text("F"))},
		{0, "<hr />", branch("rule")},
		{0, "<p>a\nb</p>", p(text("a\nb"))},
		{0, "<p>a<br />\nb</p>", p(text("a"), branch("break"), text("b"))},
		{0, "<p>&amp; &lt; &quot;</p>", p(text(`& < "`))},
		{0, "<p><em>a</em> b</p>", p(branch("emphasis", text("a")), text(" b"))},
		{0, "<p><strong><em>x</em></strong></p>", p(branch("strong", branch("emphasis", text("x"))))},
		{0, "<p><del>gone</del></p>", p(branch("strike", text("gone")))},
		{0, "<p><code>*x*</code></p>", p(node{Kind: "code", Text: new("*x*")})},
		{0, "<pre><code></code></pre>", node{Kind: "code_block", Text: new("")}},
		{0, "<pre><code class=\"language-go\">&lt;x&gt;\n</code></pre>", node{Kind: "code_block", Info: new("go"), Text: new("<x>\n")}},
		{0, "<blockquote>\n<p>Q</p>\n</blockquote>", branch("quote", p(text("Q")))},
		{0, "<ul><li>a</li></ul>", branch("list", branch("item", text("a")))},
		{0, `<ol start="42"><li><p>b</p></li></ol>`, node{Kind: "ordered_list", Start: new("42"), Children: []node{branch("item", p(text("b")))}}},
		{0, `<p><a href="">x</a></p>`, p(node{Kind: "link", Destination: new(""), Children: []node{text("x")}})},
		{0, "<p><a href=\"u\" title=\"a\nb\">t</a></p>", p(node{Kind: "link", Destination: new("u"), Title: new("a\nb"), Children: []node{text("t")}})},
		{0, `<p><img src="u" alt="a&amp;b" title="" /></p>`, p(node{Kind: "image", Destination: new("u"), Text: new("a&b"), Title: new("")})},
		{0, `<ul><li><input checked="" disabled="" type="checkbox"> ok</li></ul>`, branch("list", branch("item", node{Kind: "checkbox", Checked: new(true)}, text(" ok")))},
		{0, `<ul><li><input disabled="" type="checkbox"> no</li></ul>`, branch("list", branch("item", node{Kind: "checkbox", Checked: new(false)}, text(" no")))},
		{0, `<table><thead><tr><th align="right">x</th></tr></thead><tbody><tr><td>y</td></tr></tbody></table>`, branch("table", branch("head", branch("row", node{Kind: "header", Align: new("right"), Children: []node{text("x")}})), branch("body", branch("row", branch("cell", text("y")))))},
		{150, " <div>\n  *hello*\n         <foo><a>\n", node{Kind: "html_block", Text: new(" <div>\n  *hello*\n         <foo><a>\n")}},
		{168, "<p><del><em>foo</em></del></p>\n", p(node{Kind: "html", Text: new("<del>")}, branch("emphasis", text("foo")), node{Kind: "html", Text: new("</del>")})},
		{174, "<blockquote>\n<div>\nfoo\n</blockquote>\n", branch("quote", node{Kind: "html_block", Text: new("<div>\nfoo\n")})},
		{308, "<!-- -->\n", node{Kind: "html_block", Text: new("<!-- -->\n")}},
		{629, "<p>foo <![CDATA[>&<]]></p>\n", p(text("foo "), node{Kind: "html", Text: new("<![CDATA[>&<]]>")})},
	} {
		got, err := convert(protect(tc.number, tc.html))
		want := branch("document", tc.want)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Errorf("%q: got %+v, %v; want %+v", tc.html, got, err, want)
		}
	}
}
