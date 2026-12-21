package marksani

import (
	"bytes"
	"strings"
	"unicode"
	"unicode/utf8"
)

type projection struct {
	src     []byte
	base    int
	offsets []int
}

func (r region) appendBlocks(dst []Block) []Block {
	src, root := r.parse()
	if len(r.raw) == 0 {
		return dst
	}
	if root == nil {
		span := Span{Start: r.base, End: r.base + len(r.raw)}
		return append(dst, literalBlock(span, src))
	}
	p := projection{src: src, base: r.base}
	if !bytes.Equal(src, r.raw) {
		p.offsets = originalOffsets(r.raw, len(src))
	}
	return p.appendChildren(dst, root, len(src))
}

func literalBlock(span Span, src []byte) Block {
	run := Run{Kind: Text, Span: span, Text: displayText(string(src))}
	return Block{Kind: Literal, Span: span, Runs: []Run{run}}
}

func originalOffsets(raw []byte, length int) []int {
	offsets := make([]int, 0, length+1)
	invalid := false
	for pos := 0; pos < len(raw); {
		if raw[pos] == '\r' && pos+1 < len(raw) && raw[pos+1] == '\n' {
			offsets = append(offsets, pos)
			pos += 2
			invalid = false
			continue
		}
		r, width := utf8.DecodeRune(raw[pos:])
		broken := r == utf8.RuneError && width == 1
		if !broken {
			for i := range width {
				offsets = append(offsets, pos+i)
			}
		} else if !invalid {
			offsets = append(offsets, pos, pos, pos)
		}
		pos += width
		invalid = broken
	}
	return append(offsets, len(raw))
}

func (p projection) span(start, end int) Span {
	if p.offsets != nil {
		start, end = p.offsets[start], p.offsets[end]
	}
	return Span{Start: p.base + start, End: p.base + end}
}

func displayText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.Map(func(r rune) rune {
		if r != '\t' && r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r)) {
			return utf8.RuneError
		}
		return r
	}, s)
}
