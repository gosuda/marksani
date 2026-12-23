package heal

import "strings"

type destination struct {
	b []byte
	i int
}

func (d *destination) spaces() bool {
	from := d.i
	for d.i < len(d.b) && strings.IndexByte(" \t\r\n", d.b[d.i]) >= 0 {
		d.i++
	}
	return d.i > from
}

func (d *destination) done() bool {
	return d.i >= len(d.b)
}

func (d *destination) angle() (string, bool) {
	for d.i++; !d.done(); d.i++ {
		switch d.b[d.i] {
		case '\\':
			d.i++
		case '\n', '<':
			return "", false
		case '>':
			d.i++
			return "", true
		}
	}
	return ">", true
}

func (d *destination) bare() (string, bool) {
	depth := 0
	for ; !d.done() && d.b[d.i] > ' '; d.i++ {
		switch d.b[d.i] {
		case '\\':
			d.i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return "", true
			}
			depth--
		}
	}
	if depth > 0 && !d.done() {
		return "", false
	}
	return strings.Repeat(")", depth), true
}

func (d *destination) title() (string, bool) {
	closer := d.b[d.i]
	if closer == '(' {
		closer = ')'
	}
	for d.i++; !d.done(); d.i++ {
		switch d.b[d.i] {
		case '\\':
			d.i++
		case closer:
			d.i++
			return "", true
		case '(':
			if closer == ')' {
				return "", false
			}
		}
	}
	return string(closer), true
}

func (d *destination) suffix() (string, bool) {
	spaced := d.spaces()
	if d.done() || !spaced || strings.IndexByte(`"'(`, d.b[d.i]) < 0 {
		return "", true
	}
	open, ok := d.title()
	if open != "" || !ok {
		return open, ok
	}
	d.spaces()
	return "", true
}

func (d *destination) target() (string, bool) {
	if d.b[d.i] == '<' {
		return d.angle()
	}
	return d.bare()
}

func scanTail(b []byte, open int) (end int, closers string, ok bool) {
	d := &destination{b: b, i: open + 1}
	d.spaces()
	if d.done() {
		return 0, "", false
	}
	inner, ok := d.target()
	if !ok {
		return 0, "", false
	}
	if inner == "" || inner == ">" {
		rest, ok := "", true
		if inner == "" {
			rest, ok = d.suffix()
		}
		if !ok {
			return 0, "", false
		}
		inner += rest
	}
	return d.close(inner)
}

func (d *destination) close(inner string) (int, string, bool) {
	if !d.done() {
		return d.i + 1, "", d.b[d.i] == ')' && inner == ""
	}
	if oddBackslashes(d.b, len(d.b)) {
		inner = `\` + inner
	}
	return len(d.b), inner + ")", true
}

func oddBackslashes(b []byte, end int) bool {
	n := 0
	for n < end && b[end-1-n] == '\\' {
		n++
	}
	return n%2 == 1
}
