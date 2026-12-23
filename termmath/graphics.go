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
	// MaxPlacementBytes is the longest escape sequence that a Placement carries.
	MaxPlacementBytes = 4 << 20
	// MaxImageSide is the widest or tallest image in pixels that can be placed.
	MaxImageSide = 16384
	// MaxImagePixels is the largest image area in pixels that can be placed.
	MaxImagePixels = 2_000_000
	// MaxPlacementRows is the tallest placement in terminal rows.
	MaxPlacementRows = 4096
	chunk            = 4096
	st               = "\x1b\\"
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
	return size.X > 0 && size.Y > 0 && size.X <= MaxImageSide && size.Y <= MaxImageSide && size.X <= MaxImagePixels/size.Y
}

func (c Capability) footprint(size, available image.Point) (image.Point, error) {
	if !validSize(size) {
		return image.Point{}, ErrSize
	}
	if c.Protocol == Sixel && (size.X > c.sixelRaster.X || size.Y > c.sixelRaster.Y) {
		return image.Point{}, ErrSize
	}
	cells := image.Pt(1+(size.X-1)/c.cell.X, 1+(size.Y-1)/c.cell.Y)
	if cells.X > available.X || cells.Y > available.Y || cells.Y > MaxPlacementRows {
		return image.Point{}, ErrSize
	}
	return cells, nil
}

func (c Capability) Encode(src *image.RGBA, available image.Point, id uint32) (Placement, error) {
	if src == nil || c.detected == Unicode || c.Protocol != c.detected {
		return Placement{}, ErrUnsupported
	}
	cells, err := c.footprint(src.Rect.Size(), available)
	if err != nil {
		return Placement{}, err
	}
	data, err := c.encode(src, cells, id)
	if err != nil {
		return Placement{}, err
	}
	if c.tmux {
		data, err = c.passthrough(data)
		if err != nil {
			return Placement{}, err
		}
	}
	rows := make([]string, cells.Y)
	line := strings.Repeat(" ", cells.X)
	for i := range rows {
		rows[i] = line
	}
	return Placement{rows, data}, nil
}

func (c Capability) passthrough(data string) (string, error) {
	const prefix = "\x1bPtmux;"
	n := len(prefix) + len(data) + strings.Count(data, "\x1b") + len(st)
	if n > min(MaxPlacementBytes, c.tmuxFrameBytes) {
		return "", ErrSize
	}
	var out strings.Builder
	out.Grow(n)
	out.WriteString(prefix)
	for len(data) > 0 {
		part, rest, found := strings.Cut(data, "\x1b")
		out.WriteString(part)
		if found {
			out.WriteString("\x1b\x1b")
		}
		data = rest
	}
	out.WriteString(st)
	return out.String(), nil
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
	if out.Len() == 0 || out.Len() > MaxPlacementBytes {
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
	if n > MaxPlacementBytes {
		return "", ErrSize
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes()), nil
}
