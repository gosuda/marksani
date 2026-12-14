package main

import (
	"encoding/xml"
	"fmt"
	"html"
	"regexp"
	"strings"

	"github.com/gosuda/mendmark/internal/corpus"
)

var (
	generated  = regexp.MustCompile(`(?s)<p>.*?</p>\n|<pre><code>.*?</code></pre>\n`)
	containers = regexp.MustCompile(`</?blockquote>\n|</?ul>\n|</?li>\n|<li>foo</li>\n|<p>bar</p>\n`)
	markup     = regexp.MustCompile(`(?s)<!--(?:-?>|.*?-->)|<!\[CDATA\[.*?\]\]>|<\?.*?\?>|<(?:[^>"']|"[^"]*"|'[^']*')*>`)
	input      = regexp.MustCompile(`<input [^>]+>`)
)

var tableBlocks = regexp.MustCompile(`(?ms)^ *</?(?:table|tr)>\n|^<td>\n.*?</td>\n`)

func protect(number int, s string) string {
	switch number {
	case 308, 309:
		return strings.ReplaceAll(s, "<!-- -->\n", "<block>&lt;!-- --&gt;\n</block>")
	case 148:
		return inline(blocks(s, generated))
	case 174, 175:
		return blocks(s, containers)
	case 168, 187, 201, 344, 475, 476, 477, 491, 494, 524, 536, 642, 643:
		return inline(s)
	case 21, 31:
		return blocks(s, generated)
	}
	return protectRange(number, s)
}

func protectRange(number int, s string) string {
	if number == 190 || number == 191 {
		return tableBlocks.ReplaceAllStringFunc(s, func(block string) string {
			return "<block>" + html.EscapeString(block) + "</block>"
		})
	}
	if number >= 149 && number <= 189 {
		return blocks(s, generated)
	}
	if number >= 613 && number <= 632 {
		return inline(s)
	}
	return s
}

func blocks(s string, re *regexp.Regexp) string {
	var out strings.Builder
	last := 0
	for _, span := range re.FindAllStringIndex(s, -1) {
		if span[0] > last {
			out.WriteString("<block>" + html.EscapeString(s[last:span[0]]) + "</block>")
		}
		out.WriteString(s[span[0]:span[1]])
		last = span[1]
	}
	if last < len(s) {
		out.WriteString("<block>" + html.EscapeString(s[last:]) + "</block>")
	}
	return out.String()
}

func inline(s string) string {
	return markup.ReplaceAllStringFunc(s, func(tag string) string {
		switch tag {
		case "<p>", "</p>", "<em>", "</em>", "<block>", "</block>":
			return tag
		}
		return "<raw>" + html.EscapeString(tag) + "</raw>"
	})
}

var kinds = map[string]string{
	"p": "paragraph", "em": "emphasis", "strong": "strong", "br": "break", "hr": "rule", "blockquote": "quote", "ol": "ordered_list", "ul": "list", "li": "item", "a": "link", "img": "image", "code": "code", "pre": "code_block", "table": "table", "thead": "head", "tbody": "body", "tr": "row", "th": "header", "td": "cell", "input": "checkbox", "del": "strike", "raw": "html", "block": "html_block", "h1": "heading1", "h2": "heading2", "h3": "heading3", "h4": "heading4", "h5": "heading5", "h6": "heading6",
}

func convert(s string) (corpus.Node, error) {
	s = input.ReplaceAllStringFunc(s, func(tag string) string { return strings.TrimSuffix(tag, ">") + "/>" })
	s = strings.ReplaceAll(strings.ReplaceAll(s, "<pre><code", "<pre"), "</code></pre>", "</pre>")
	root := corpus.Node{Kind: "document"}
	decoder := xml.NewDecoder(strings.NewReader("<doc>" + s + "</doc>"))
	if _, err := decoder.Token(); err != nil {
		return root, fmt.Errorf("open document: %w", err)
	}
	if err := contents(decoder, &root); err != nil {
		return root, fmt.Errorf("convert document: %w", err)
	}
	return root, nil
}

func contents(decoder *xml.Decoder, parent *corpus.Node) error {
	for {
		token, err := decoder.Token()
		if err != nil {
			return fmt.Errorf("read %s: %w", parent.Kind, err)
		}
		switch t := token.(type) {
		case xml.EndElement:
			return nil
		case xml.CharData:
			appendText(parent, string(t))
		case xml.StartElement:
			child := corpus.Node{Kind: kinds[t.Name.Local]}
			if child.Kind == "" {
				return fmt.Errorf("unknown tag %s", t.Name.Local)
			}
			attributes(&child, t.Attr)
			if err := contents(decoder, &child); err != nil {
				return fmt.Errorf("%s: %w", child.Kind, err)
			}
			parent.Children = append(parent.Children, child)
		}
	}
}

func attributes(n *corpus.Node, attrs []xml.Attr) {
	switch n.Kind {
	case "checkbox":
		n.Checked = new(false)
	case "code", "code_block", "html", "html_block", "image":
		n.Text = new(string)
	}
	setFields(n, attrs)
}

func setFields(n *corpus.Node, attrs []xml.Attr) {
	for _, a := range attrs {
		switch a.Name.Local {
		case "alt":
			n.Text = &a.Value
		case "class":
			n.Info = new(strings.TrimPrefix(a.Value, "language-"))
		case "href", "src":
			n.Destination = &a.Value
		case "title":
			n.Title = &a.Value
		case "align":
			n.Align = &a.Value
		case "start":
			n.Start = &a.Value
		case "checked":
			n.Checked = new(true)
		}
	}
}

func appendText(n *corpus.Node, s string) {
	if n.Text != nil {
		*n.Text += s
		return
	}
	switch n.Kind {
	case "document", "list", "ordered_list", "quote", "table", "head", "body", "row", "item":
		s = strings.Trim(s, "\n")
	}
	if count := len(n.Children); count > 0 && n.Children[count-1].Kind == "break" {
		s = strings.TrimPrefix(s, "\n")
	}
	if s != "" {
		n.Children = append(n.Children, corpus.Node{Kind: "text", Text: &s})
	}
}
