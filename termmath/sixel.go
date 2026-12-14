package termmath

import (
	"fmt"
	"image"
	"image/color"
	"strings"
)

type plane struct {
	last int
	mask byte
	data strings.Builder
}

func (p *plane) flush() {
	if p.mask != 0 {
		p.data.WriteByte('?' + p.mask)
		p.mask = 0
	}
}

func (p *plane) add(x, bit int) {
	if x != p.last {
		p.flush()
		for gap := x - p.last - 1; gap > 0; {
			n := min(gap, 255)
			fmt.Fprintf(&p.data, "!%d?", n)
			gap -= n
		}
		p.last = x
	}
	p.mask |= 1 << bit
}

func palette(pixel color.RGBA) int {
	a := int(pixel.A)
	return (min(a, int(pixel.R))*5+a/2)/a*36 + (min(a, int(pixel.G))*5+a/2)/a*6 + (min(a, int(pixel.B))*5+a/2)/a
}

func band(src *image.RGBA, y int, planes []plane) {
	for x := range src.Rect.Dx() {
		for bit := range min(6, src.Rect.Max.Y-y) {
			pixel := src.RGBAAt(src.Rect.Min.X+x, y+bit)
			if pixel.A >= 128 {
				planes[palette(pixel)].add(x, bit)
			}
		}
	}
}

func (c Capability) sixel(src *image.RGBA) (string, error) {
	var out, buf strings.Builder
	fmt.Fprintf(&buf, "\x1bP0;1;0q\"1;1;%d;%d", src.Rect.Dx(), src.Rect.Dy())
	planes := make([]plane, 216)
	for i := range planes {
		planes[i].last = -1
	}
	for offset := 0; offset < src.Rect.Dy(); offset += 6 {
		if offset > 0 {
			buf.WriteByte('-')
		}
		band(src, src.Rect.Min.Y+offset, planes)
		writePlanes(&buf, planes)
		if out.Len()+buf.Len() > maxBytes {
			return "", ErrSize
		}
		if buf.Len() >= chunk {
			c.drain(&out, &buf)
		}
	}
	buf.WriteString(st)
	c.drain(&out, &buf)
	if out.Len() > maxBytes {
		return "", ErrSize
	}
	return out.String(), nil
}

func writePlanes(buf *strings.Builder, planes []plane) {
	for i := range planes {
		p := &planes[i]
		if p.last < 0 {
			continue
		}
		p.flush()
		fmt.Fprintf(buf, "$#%d;2;%d;%d;%d#%d", i, i/36*20, i/6%6*20, i%6*20, i)
		buf.WriteString(p.data.String())
		*p = plane{last: -1}
	}
}

func (c Capability) drain(out, buf *strings.Builder) {
	data := buf.String()
	for len(data) > 0 {
		n := min(chunk, len(data))
		c.emit(out, data[:n])
		data = data[n:]
	}
	buf.Reset()
}
