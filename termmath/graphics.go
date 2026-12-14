package termmath

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/png"
	"strings"
)

const (
	maxBytes = 4 << 20
	chunk    = 4096
	st       = "\x1b\\"
)

var (
	ErrUnsupported = errors.New("unsupported terminal image")
	ErrSize        = errors.New("terminal image exceeds placement limits")
)

type Placement struct {
	Rows     []string
	Graphics string
}

func validSize(size image.Point) bool {
	return size.X > 0 && size.Y > 0 && size.X <= 16384 && size.Y <= 16384 && size.X <= 2_000_000/size.Y
}

func (c Capability) Encode(src *image.RGBA, available image.Point, id uint32) (Placement, error) {
	if src == nil || c.cell == (image.Point{}) {
		return Placement{}, ErrUnsupported
	}
	size := src.Rect.Size()
	if !validSize(size) {
		return Placement{}, ErrSize
	}
	cells := image.Pt(1+(size.X-1)/c.cell.X, 1+(size.Y-1)/c.cell.Y)
	if cells.X > available.X || cells.Y > available.Y || cells.Y > 4096 {
		return Placement{}, ErrSize
	}
	data, err := c.encode(src, cells, id)
	if err != nil {
		return Placement{}, err
	}
	rows := make([]string, cells.Y)
	line := strings.Repeat(" ", cells.X)
	for i := range rows {
		rows[i] = line
	}
	return Placement{rows, data}, nil
}

func (c Capability) acceptsPNG(id uint32) bool {
	return c.Protocol == ITerm || (c.Protocol == Kitty && id != 0)
}

func (c Capability) encode(src *image.RGBA, cells image.Point, id uint32) (string, error) {
	if c.Protocol == Sixel {
		return c.sixel(src)
	}
	if !c.acceptsPNG(id) {
		return "", ErrUnsupported
	}
	payload, err := encodePNG(src)
	if err != nil {
		return "", err
	}
	var out strings.Builder
	if c.Protocol == Kitty {
		c.kitty(&out, payload, cells, id)
	} else {
		c.iterm(&out, payload, cells)
	}
	if out.Len() == 0 || out.Len() > maxBytes {
		return "", ErrSize
	}
	return out.String(), nil
}

func encodePNG(src *image.RGBA) (string, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		return "", fmt.Errorf("encode formula: %w", err)
	}
	n := base64.StdEncoding.EncodedLen(buf.Len())
	if n > maxBytes {
		return "", ErrSize
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}

func (c Capability) emit(out *strings.Builder, s string) {
	if !c.tmux {
		out.WriteString(s)
		return
	}
	out.WriteString("\x1bPtmux;")
	out.WriteString(strings.ReplaceAll(s, "\x1b", "\x1b\x1b"))
	out.WriteString(st)
}
