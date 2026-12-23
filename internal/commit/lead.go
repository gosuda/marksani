package commit

const noWidth = 1 << 30

type lead struct {
	indent, width, mark int
	quote               bool
}

func leadOf(line string) lead {
	i, column := 0, 0
	for i < len(line) {
		switch line[i] {
		case ' ':
			column++
		case '\t':
			column += 4 - column%4
		default:
			return markerLead(line[i:], column)
		}
		i++
	}
	if i < len(line) {
		return markerLead(line[i:], column)
	}
	return lead{indent: column}
}

func listStart(rest string, column int) (int, int) {
	end := markerEnd(rest)
	if column > 3 || end == 0 || strike(rest) {
		return 0, 0
	}
	if end < len(rest) && rest[end] != ' ' && rest[end] != '\t' {
		return 0, 0
	}
	return end, column + end + padding(rest[end:], column+end)
}

func markerLead(rest string, column int) lead {
	l := lead{indent: column}
	l.mark, l.width = listStart(rest, column)
	switch {
	case l.mark != 0:
	case column <= 3 && rest[0] == '>':
		l.quote = true
	case column >= 4:
		l.width = 4
	}
	return l
}

func markerEnd(rest string) int {
	if rest[0] == '-' || rest[0] == '*' || rest[0] == '+' {
		return 1
	}
	return ordered(rest)
}

func ordered(rest string) int {
	i := 0
	for i < len(rest) && i < 9 && rest[i] >= '0' && rest[i] <= '9' {
		i++
	}
	if i == 0 || i == len(rest) || rest[i] != '.' && rest[i] != ')' {
		return 0
	}
	return i + 1
}

func strike(rest string) bool {
	if len(rest) == 0 || (rest[0] != '-' && rest[0] != '*' && rest[0] != '_') {
		return false
	}
	n := 0
	for i := 0; i < len(rest); i++ {
		switch rest[i] {
		case rest[0]:
			n++
		case ' ', '\t':
		default:
			return false
		}
	}
	return n >= 3
}

func padding(rest string, column int) int {
	n := 0
	for _, c := range []byte(rest) {
		switch c {
		case ' ':
			n++
		case '\t':
			n += 4 - (column+n)%4
		default:
			return n
		}
		if n >= 5 {
			return 1
		}
	}
	return 1
}

func (s *Scanner) content(l lead) bool {
	return l.quote || l.mark != 0 || l.indent >= s.width
}
