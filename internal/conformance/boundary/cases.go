package boundary

import (
	"strings"
)

// A HardCase is a document whose safe cuts were derived by hand from the
// CommonMark 0.31.2 rules, independently of goldmark.
type HardCase struct {
	Name string
	// Why names the rule that explains the Steps.
	Why string
	// Source is the document.
	Source string
	// Window is the forward reference window in bytes; zero means unlimited.
	Window int
	// Steps maps a length of seen prefix to the furthest cut it makes safe.
	Steps []Step
}

// A Step is one answer of a HardCase: after Seen bytes, Safe is the furthest
// cut no continuation refutes.
type Step struct {
	Seen, Safe int
}

// HardCases returns the fixed hand-made cases: every block construct, the
// reference forms, the window boundary and line endings.
func HardCases() []HardCase {
	return []HardCase{
		{"setext underline", "CommonMark 4.3: a line of dashes after paragraph text is a Setext underline, so the paragraph is not final until the next line rules that out.", "title\n---\n", 0, afterLines("title\n---\n", 0, 2)},
		{"atx heading then rule", "CommonMark 4.2: an ATX heading closes on its own line, so the following dashes are a thematic break (4.1), a new block.", "# H\n---\n", 0, afterLines("# H\n---\n", 1, 2)},
		{"blank then rule", "CommonMark 4.8: a blank line ends the paragraph, so dashes after it are a thematic break (4.1), not a Setext underline.", "title\n\n---\n", 0, afterLines("title\n\n---\n", 0, 2, 3)},
		{"paragraph at EOF", "CommonMark 4.8: a paragraph ends at a blank line or at EOF, so EOF alone seals it.", "a\n", 0, afterLines("a\n", 0)},
		{"heading then paragraph", "CommonMark 4.2: the heading closes on its line while the paragraph after it stays open.", "# h\nx\n", 0, afterLines("# h\nx\n", 1, 1)},
		{"rule variants", "CommonMark 4.1: a thematic break closes on its line.", "***\n\n___\n", 0, afterLines("***\n\n___\n", 1, 2, 3)},
		{"hard break", "CommonMark 6.9: trailing spaces are a hard line break, not the end of a paragraph.", "a  \nb\n\n", 0, afterLines("a  \nb\n\n", 0, 0, 3)},
		{"spaces then blank", "CommonMark 4.8: a line of spaces is blank only once it ends; until then it continues the paragraph.", "a\n  \n", 0, afterLines("a\n  \n", 0, 2)},
		{"indented code after blank", "CommonMark 4.4: a blank line does not end an indented code block while an indented line may follow, so only a line outside it proves the end.", "a\n\n    code\n\nx\n", 0, afterLines("a\n\n    code\n\nx\n", 0, 2, 2, 2, 4)},
		{"indented code cannot interrupt", "CommonMark 4.4 and 4.8: an indented code block cannot interrupt a paragraph, so the indented line continues it.", "a\n    b\n\n", 0, afterLines("a\n    b\n\n", 0, 0, 3)},
		{"blank inside fence", "CommonMark 4.5: a fenced code block ends only at a closing fence, so a blank line inside it is content.", "```\n\nx\n```\nx\n", 0, afterLines("```\n\nx\n```\nx\n", 0, 0, 0, 4, 4)},
		{"short closing fence", "CommonMark 4.5: the closing fence must be at least as long as the opening fence, so three backticks inside a four-backtick fence are content.", "````\nc\n```\n````\n", 0, afterLines("````\nc\n```\n````\n", 0, 0, 0, 4)},
		{"closed fence then paragraph", "CommonMark 4.5: the closing fence alone closes the code block; 4.8: the paragraph after it stays open.", "```\nc\n```\nx\n\n", 0, afterLines("```\nc\n```\nx\n\n", 0, 0, 3, 3, 5)},
		{"tilde fence with backticks", "CommonMark 4.5: the info string of a tilde fence may contain backticks, so this line opens a fence.", "~~~ a `b` ~~~\nc\n~~~\n", 0, afterLines("~~~ a `b` ~~~\nc\n~~~\n", 0, 0, 3)},
		{"backtick fence with backtick info", "CommonMark 4.5: the info string of a backtick fence cannot contain backticks, so the first two lines are a paragraph, which the fence then interrupts.", "``` a`b ```\nc\n```\nx\n```\n", 0, afterLines("``` a`b ```\nc\n```\nx\n```\n", 0, 0, 2, 2, 5)},
		{"comment ignores blank", "CommonMark 4.6 type 2: an HTML comment ends only at its closing delimiter, so a blank line inside it is not evidence of closure.", "<!-- a\n\n b -->\n", 0, afterLines("<!-- a\n\n b -->\n", 0, 0, 3)},
		{"pre ignores blank", "CommonMark 4.6 type 1: a pre block ends at its closing tag, not at a blank line.", "<pre>\n\na\n</pre>\n", 0, afterLines("<pre>\n\na\n</pre>\n", 0, 0, 0, 4)},
		{"script ignores blank", "CommonMark 4.6 type 1: a script block ends at its closing tag, not at a blank line.", "<script>\n\nx\n</script>\n", 0, afterLines("<script>\n\nx\n</script>\n", 0, 0, 0, 4)},
		{"processing instruction ignores blank", "CommonMark 4.6 type 3: a processing instruction ends at its closing delimiter.", "<?php\n\necho\n?>\n", 0, afterLines("<?php\n\necho\n?>\n", 0, 0, 0, 4)},
		{"cdata ignores blank", "CommonMark 4.6 type 5: a CDATA block ends at its closing delimiter.", "<![CDATA[\n\nx\n]]>\n", 0, afterLines("<![CDATA[\n\nx\n]]>\n", 0, 0, 0, 4)},
		{"declaration closes on its line", "CommonMark 4.6 type 4: a declaration ends on the line that holds its closing angle bracket.", "<!DOCTYPE html>\n\nx\n", 0, afterLines("<!DOCTYPE html>\n\nx\n", 1, 2, 2)},
		{"division ends at blank", "CommonMark 4.6 type 6: a block that starts with a block-level tag ends at a blank line, and the paragraph after it is a new block.", "<div>\n\nx\n</div>\n\n", 0, []Step{{6, 0}, {7, 7}, {9, 7}, {16, 9}, {17, 17}}},
		{"html block continues to blank", "CommonMark 4.6 type 6: the block continues until a blank line, so the text between the tags is HTML, not a paragraph.", "<div>\nx\n</div>\n\n", 0, afterLines("<div>\nx\n</div>\n\n", 0, 0, 0, 4)},
		{"inline tag cannot interrupt", "CommonMark 4.6 type 7: a complete open tag on its own line cannot start an HTML block inside a paragraph, so the tag is paragraph text.", "text\n<span>\n\n", 0, afterLines("text\n<span>\n\n", 0, 0, 3)},
		{"comment interrupts", "CommonMark 4.6 type 2: an HTML comment can interrupt a paragraph, so the text before it is complete once the comment is closed.", "text\n<!-- c -->\n", 0, afterLines("text\n<!-- c -->\n", 0, 2)},
		{"table holds rows", "GFM tables: a delimiter row turns the header line into a table and later rows extend it, so nothing is safe until a blank line ends the table.", "| a | b |\n| --- | --- |\n| c | d |\n\n", 0, afterLines("| a | b |\n| --- | --- |\n| c | d |\n\n", 0, 0, 0, 4)},
		{"table from paragraph", "GFM tables: a delimiter row turns a paragraph line into a table header, so a paragraph line that could be a header stays open.", "a | b\n| --- | --- |\n| c | d\n\n", 0, afterLines("a | b\n| --- | --- |\n| c | d\n\n", 0, 0, 0, 4)},
		{"definition waits for title line", "CommonMark 4.7: a title may follow the definition on the next line, so the definition's extent is open until the next line is seen.", "[a]: /u\n\nx\n", 0, afterLines("[a]: /u\n\nx\n", 0, 2, 2)},
		{"title spans lines", "CommonMark 4.7: a title may span lines, so the definition is complete only once its closing quote is seen.", "[a]: /u \"t1\nt2\"\n\nx\n", 0, afterLines("[a]: /u \"t1\nt2\"\n\nx\n", 0, 2, 3, 3)},
		{"junk after title", "CommonMark 4.7: text after the title disqualifies the definition and leaves a paragraph, whose bracket label is then a pending reference (6.3) that a later definition binds.", "[a]: /u \"t\" junk\n\n[a]: /v\n\n", 0, afterLines("[a]: /u \"t\" junk\n\n[a]: /v\n\n", 0, 0, 0, 4)},
		{"definition cannot interrupt paragraph", "CommonMark 4.7 and 4.8: a link reference definition cannot interrupt a paragraph, so [d]: /u after paragraph text is paragraph text holding a pending shortcut reference (6.3) that a later definition binds; no cut through or after it is safe while the label is unresolved.", "text\n[d]: /u\n\n\n", 0, afterLines("text\n[d]: /u\n\n\n", 0, 0, 0, 0)},
		{"lazy list item", "CommonMark 5.2: paragraph continuation text continues a list item lazily.", "- a\nb\n\nx\n", 0, afterLines("- a\nb\n\nx\n", 0, 0, 0, 3)},
		{"lazy quote", "CommonMark 5.1: a lazy continuation line belongs to the block quote.", "> a\nb\n\nx\n", 0, afterLines("> a\nb\n\nx\n", 0, 0, 3, 3)},
		{"blank between quotes", "CommonMark 5.1: a blank line ends a block quote and a later marker opens a separate one.", "> a\n\n> b\n\nx\n", 0, afterLines("> a\n\n> b\n\nx\n", 0, 2, 2, 4, 4)},
		{"quote marker keeps open", "CommonMark 5.1: an empty marker line continues the block quote.", "> a\n>\n> b\n\nx\n", 0, afterLines("> a\n>\n> b\n\nx\n", 0, 0, 0, 4, 4)},
		{"list in quote", "CommonMark 5.1: the quote ends at the blank line even though it holds a list.", "> - a\n>   b\n\nx\n", 0, afterLines("> - a\n>   b\n\nx\n", 0, 0, 3, 3)},
		{"setext in quote", "CommonMark 4.3: an underline inside a quote turns its paragraph into a heading.", "> a\n> ---\n\nx\n", 0, afterLines("> a\n> ---\n\nx\n", 0, 0, 3, 3)},
		{"list blank continuation", "CommonMark 5.2: a line indented to the item's content column continues the item after a blank line, and 5.3 makes the list loose, so a blank line inside a list is not a top-level separator.", "- a\n\n  b\n\nx\n", 0, afterLines("- a\n\n  b\n\nx\n", 0, 0, 0, 0, 4)},
		{"blank between items", "CommonMark 5.3: items separated by blank lines form one loose list, which later items may still extend.", "- a\n\n- b\n\nx\n", 0, afterLines("- a\n\n- b\n\nx\n", 0, 0, 0, 0, 4)},
		{"blank then subitem", "CommonMark 5.2: an indented item after a blank line continues the parent item.", "- a\n\n  - b\n\nx\n", 0, afterLines("- a\n\n  - b\n\nx\n", 0, 0, 0, 0, 4)},
		{"ordered item indent three", "CommonMark 5.2: the content column of `1. ` is three, so three spaces continue the item.", "1. a\n\n   b\n\nx\n", 0, afterLines("1. a\n\n   b\n\nx\n", 0, 0, 0, 0, 4)},
		{"ordered item indent four", "CommonMark 5.2: the content column of `10. ` is four, so four spaces continue the item.", "10. a\n\n    b\n\nx\n", 0, afterLines("10. a\n\n    b\n\nx\n", 0, 0, 0, 0, 4)},
		{"one space ends list", "CommonMark 5.2: one space of indentation is below the content column, so the paragraph that follows closes the list; the blank line alone cannot know that.", "- a\n\n b\n", 0, []Step{{4, 0}, {5, 0}, {8, 6}}},
		{"nested list", "CommonMark 5.2: a nested item keeps the outer list open.", "- a\n  - b\n\nx\n", 0, afterLines("- a\n  - b\n\nx\n", 0, 0, 0, 3)},
		{"quote in item", "CommonMark 5.2: the list stays open across the blank line until a line outside the item arrives.", "- > a\n  > b\n\nx\n", 0, afterLines("- > a\n  > b\n\nx\n", 0, 0, 0, 3)},
		{"task list", "GFM task lists are list items, so the list stays open like any other.", "- [ ] a\n- [x] b\n\nx\n", 0, afterLines("- [ ] a\n- [x] b\n\nx\n", 0, 0, 0, 3)},
		{"empty item content", "CommonMark 5.2: an empty item takes its content from the indented lines that follow.", "-\n  a\n\nx\n", 0, afterLines("-\n  a\n\nx\n", 0, 0, 0, 3)},
		{"setext in item", "CommonMark 4.3: an underline indented to the item's content column turns the item's paragraph into a heading.", "- a\n  ---\n\nx\n", 0, afterLines("- a\n  ---\n\nx\n", 0, 0, 0, 3)},
		{"bullet interrupts", "CommonMark 5.2: a list item can interrupt a paragraph, and the list then stays open across the blank line.", "a\n- b\n\nx\n", 0, afterLines("a\n- b\n\nx\n", 0, 1, 1, 3)},
		{"ordered list from two", "CommonMark 5.3: only an ordered list that starts with 1 can interrupt a paragraph.", "a\n2. b\n\n", 0, afterLines("a\n2. b\n\n", 0, 0, 3)},
		{"forward definition", "CommonMark 4.7 and 6.5: a reference binds to a definition anywhere later in the document, so with an unlimited window nothing before the last blank line is safe.", "[a]\n\n[a]: /u\n\n", 0, afterLines("[a]\n\n[a]: /u\n\n", 0, 0, 0, 4)},
		{"first definition wins", "CommonMark 4.7: the first definition of a label wins, so a later duplicate cannot change a bound reference; the blank line after the first definition fixes its title.", "[a]\n\n[a]: /one\n\n[a]: /two\n\n", 0, afterLines("[a]\n\n[a]: /one\n\n[a]: /two\n\n", 0, 0, 0, 4, 4, 6)},
		{"inline link needs no definition", "CommonMark 6.5: an inline link carries its destination and never consults definitions, so it must not wait for the reference window.", "[t](dest)\n\nprose line\n", 0, afterLines("[t](dest)\n\nprose line\n", 0, 2, 2)},
		{"escaped bracket", "CommonMark 2.4: a backslash escapes the bracket, so the text is not a pending reference.", "\\[a]\n\n[a]: /u\n\n", 0, afterLines("\\[a]\n\n[a]: /u\n\n", 0, 2, 2, 4)},
		{"code span reference", "CommonMark 6.3 and 6.5: code spans take precedence over reference links.", "`[a]`\n\n[a]: /u\n\n", 0, afterLines("`[a]`\n\n[a]: /u\n\n", 0, 2, 2, 4)},
		{"collapsed reference", "CommonMark 6.5: a collapsed reference still needs its definition.", "[a][]\n\n[a]: /u\n\n", 0, afterLines("[a][]\n\n[a]: /u\n\n", 0, 0, 0, 4)},
		{"full reference", "CommonMark 6.5: a full reference still needs its definition.", "[x][a]\n\n[a]: /u\n\n", 0, afterLines("[x][a]\n\n[a]: /u\n\n", 0, 0, 0, 4)},
		{"image reference", "CommonMark 6.6: an image reference still needs its definition.", "![a]\n\n[a]: /u\n\n", 0, afterLines("![a]\n\n[a]: /u\n\n", 0, 0, 0, 4)},
		{"bare carriage return", "CommonMark 2.1: a carriage return not followed by a line feed is a line ending, but the next byte must show that.", "# a\rb\n", 0, []Step{{4, 0}, {6, 4}}},
		{"carriage return and line feed", "CommonMark 2.1: a carriage return and a line feed are one line ending, so a cut right after a carriage return waits for the next byte.", "a\r\n\r\nb\r\n", 0, []Step{{3, 0}, {4, 3}, {5, 5}, {8, 5}}},
		{"crlf inside a paragraph", "CommonMark 2.1 and 4.8: a carriage return and a line feed are one line ending, and adjacent lines form one paragraph.", "# a\r\nb\r\n", 0, []Step{{3, 0}, {4, 0}, {5, 5}, {8, 5}}},
		{"window one byte short", "A definition that ends one byte past the window does not bind: expiry fixes the unresolved label as text, and only the definition itself still waits for its title.", "[a]\n\n[a]:/uu\n\n", 11, afterLines("[a]\n\n[a]:/uu\n\n", 0, 0, 2, 4)},
		{"definition ends one byte before expiry", "A definition that ends one byte before the window closes still binds.", "[a]\n\n[a]:/u\n\n", 12, afterLines("[a]\n\n[a]:/u\n\n", 0, 0, 0, 4)},
		{"definition ends exactly at expiry", "A definition that ends exactly at the window closes still binds.", "[a]\n\n[a]:/uu\n\n", 12, afterLines("[a]\n\n[a]:/uu\n\n", 0, 0, 0, 4)},
		{"definition ends one byte after expiry", "A definition that ends one byte after the window closes does not bind.", "[a]\n\n[a]:/uuu\n\n", 12, afterLines("[a]\n\n[a]:/uuu\n\n", 0, 0, 2, 4)},
	}
}

// afterLines maps safe, the number of leading lines that are safe after each
// whole line of source was seen, to byte offsets.
func afterLines(source string, safe ...int) []Step {
	var steps []Step
	bounds := []int{0}
	seen := 0
	for _, line := range strings.SplitAfter(source, "\n") {
		seen += len(line)
		bounds = append(bounds, seen)
		if i := len(bounds) - 2; i < len(safe) {
			steps = append(steps, Step{seen, bounds[safe[i]]})
		}
	}
	return steps
}
