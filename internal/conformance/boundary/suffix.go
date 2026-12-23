package boundary

import (
	"bytes"
	"fmt"
	"slices"
	"strings"
)

type suffix struct {
	Name  string
	Bytes []byte
}

var adversarial = []suffix{
	{"text", []byte("x\n")},
	{"crlf text", []byte("x\r\n")},
	{"blank", []byte("\n")},
	{"blank text", []byte("\nx\n")},
	{"setext dash", []byte("---\n")},
	{"setext equals", []byte("===\n")},
	{"item text after blank", []byte("\n  x\n")},
	{"item code after blank", []byte("\n    x\n")},
	{"item after blank", []byte("\n- x\n")},
	{"subitem after blank", []byte("\n  - x\n")},
	{"indented text 2", []byte("  x\n")},
	{"indented text 3", []byte("   x\n")},
	{"indented text 4", []byte("    x\n")},
	{"indented text 5", []byte("     x\n")},
	{"indented text 6", []byte("      x\n")},
	{"tab text", []byte("\tx\n")},
	{"bullet", []byte("- x\n")},
	{"star bullet", []byte("* x\n")},
	{"plus bullet", []byte("+ x\n")},
	{"ordered item", []byte("1. x\n")},
	{"parenthesized item", []byte("1) x\n")},
	{"empty item", []byte("-\n")},
	{"subitem", []byte("  - x\n")},
	{"item setext 2", []byte("  ---\n")},
	{"item setext 3", []byte("   ---\n")},
	{"item setext 4", []byte("    ---\n")},
	{"quote", []byte("> x\n")},
	{"empty quote line", []byte(">\n")},
	{"nested quote", []byte("> > x\n")},
	{"item quote", []byte("  > x\n")},
	{"quote setext", []byte("> ---\n")},
	{"quote setext equals", []byte("> ===\n")},
	{"fence", []byte("```\n")},
	{"long fence", []byte("````\n")},
	{"tilde fence", []byte("~~~\n")},
	{"fence with info", []byte("```a\n")},
	{"item fence", []byte("  ```\n")},
	{"quote fence", []byte("> ```\n")},
	{"comment end", []byte("-->\n")},
	{"pre end", []byte("</pre>\n")},
	{"table row", []byte("| x |\n")},
	{"one column delimiter", []byte("| --- |\n")},
	{"two column delimiter", []byte("| --- | --- |\n")},
	{"tight delimiter", []byte("|-|-|\n")},
	{"header without pipes", []byte("x | y\n")},
	{"item table row", []byte("  | x |\n")},
	{"title", []byte("\"t\"\n")},
	{"open title", []byte("more\"\n")},
	{"closing quote", []byte("\"\n")},
	{"closing apostrophe", []byte("'\n")},
	{"closing parenthesis", []byte(")\n")},
	{"definition", []byte("[d]: /d\n")},
	{"item definition", []byte("  [d]: /d\n")},
	{"quote definition", []byte("> [d]: /d\n")},
	{"label completion", []byte("]:/x\n")},
	{"heading", []byte("# h\n")},
	{"rule", []byte("***\n")},
}

var containerBodies = []string{"x\n", "\nx\n", "- x\n", "---\n", "```\n"}

const maxLabels = 6

func (o *Oracle) family(prefix []byte, first string) []suffix {
	family := append([]suffix{{seenName, nil}}, adversarial...)
	family = append(family, o.labeled(prefix)...)
	family = append(family, o.bracketCompletions(prefix)...)
	family = append(family, insideOpenContainers(prefix, family)...)
	if i := slices.IndexFunc(family, func(s suffix) bool { return s.Name == first }); i > 0 {
		family[0], family[i] = family[i], family[0]
	}
	return family
}

func (o *Oracle) extended(source []byte, seen int) []suffix {
	return append(o.family(source[:seen], ""), suffix{restName, source[seen:]})
}

func (o *Oracle) labeled(prefix []byte) []suffix {
	var out []suffix
	for _, label := range o.Model(prefix).pending {
		def := []byte("[" + label + "]:/x\n")
		out = append(out,
			suffix{"definition of " + label + " on the next line", def},
			suffix{"definition of " + label + " after a blank line", append([]byte("\n"), def...)},
			suffix{"definition of " + label + " inside an item", append([]byte("  "), def...)},
			suffix{"definition of " + label + " inside a quote", append([]byte("> "), def...)},
			suffix{"completion into a definition of " + label, []byte(":/x\n")},
		)
	}
	return out
}

func (o *Oracle) bracketCompletions(prefix []byte) []suffix {
	lines := strings.Split(string(bareCarriageReturnsAsLineFeeds(prefix)), "\n")
	last := lines[len(lines)-1]
	i := strings.LastIndex(last, "[")
	if i < 0 {
		return nil
	}
	content := last[i+1:]
	if strings.Contains(content, "]") {
		return nil
	}
	var out []suffix
	for _, label := range o.Model(prefix).pending {
		if strings.HasPrefix(label, content) {
			out = append(out, suffix{"definition completed from open bracket for " + label, []byte(label[len(content):] + "]:/x\n")})
		}
	}
	return out
}

func insideOpenContainers(prefix []byte, family []suffix) []suffix {
	line := openLine(prefix)
	indent := containerIndent(line)
	pad := indent
	switch width := listMarker(line[len(indent):]); {
	case width > 0:
		pad += strings.Repeat(" ", width)
	case !strings.Contains(indent, ">"):
		return nil
	}
	var out []suffix
	for _, body := range containerBodies {
		s := suffix{fmt.Sprintf("inside %q: %q", pad, strings.TrimSuffix(body, "\n")), []byte(pad + body)}
		if !slices.ContainsFunc(family, func(other suffix) bool { return bytes.Equal(other.Bytes, s.Bytes) }) {
			out = append(out, s)
		}
	}
	return out
}

func openLine(prefix []byte) string {
	lines := strings.Split(string(bareCarriageReturnsAsLineFeeds(prefix)), "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-3; i-- {
		if strings.TrimSpace(lines[i]) != "" {
			return lines[i]
		}
	}
	return ""
}

func containerIndent(line string) string {
	return line[:len(line)-len(strings.TrimLeft(line, " \t>"))]
}

func listMarker(rest string) int {
	mark := marker(rest)
	switch {
	case mark == "":
		return 0
	case len(rest) == len(mark):
		return len(mark) + 1
	case rest[len(mark)] != ' ' && rest[len(mark)] != '\t':
		return 0
	}
	return len(mark) + leadingSpaces(rest[len(mark):])
}

func marker(rest string) string {
	if rest == "" {
		return ""
	}
	if strings.ContainsRune("*-+", rune(rest[0])) {
		return rest[:1]
	}
	for i := 1; i < len(rest) && i <= 9 && rest[i-1] >= '0' && rest[i-1] <= '9'; i++ {
		if rest[i] == '.' || rest[i] == ')' {
			return rest[:i+1]
		}
	}
	return ""
}

func leadingSpaces(rest string) int {
	return len(rest) - len(strings.TrimLeft(rest, " \t"))
}
