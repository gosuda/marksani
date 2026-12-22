package diagram

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	svgNamespace = "http://www.w3.org/2000/svg"
	xmlSpace     = " \t\r\n"
	readSize     = 4096
)

type svgReader struct {
	ctx context.Context
	src io.Reader
}

// Implement only io.Reader so the XML decoder cannot bypass the context
// check through bytes.Reader.ReadByte, even inside a long text node.
func (r svgReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p[:min(len(p), readSize)])
}

func validateSVG(ctx context.Context, svg []byte) (Figure, error) {
	box, end, err := readSVG(ctx, bytes.NewReader(svg))
	if err != nil {
		return Figure{}, err
	}
	// Check the suffix directly to avoid building a large XML text token.
	for tail := svg[end:]; len(tail) > 0; {
		if cause := cancellation(ctx); cause != nil {
			return Figure{}, cause
		}
		n := min(len(tail), readSize)
		if !onlyXMLSpace(tail[:n]) {
			return Figure{}, ErrViewBox
		}
		tail = tail[n:]
	}
	return Figure{SVG: svg, Width: box.width, Height: box.height}, nil
}

type viewport struct {
	width, height float64
}

func readSVG(ctx context.Context, src io.Reader) (viewport, int64, error) {
	decoder := xml.NewDecoder(svgReader{ctx, src})
	box, err := readRoot(decoder)
	if cause := cancellation(ctx); cause != nil {
		return viewport{}, 0, cause
	}
	return box, decoder.InputOffset(), err
}

func readRoot(decoder *xml.Decoder) (viewport, error) {
	root, err := decoder.Token()
	if err != nil {
		return viewport{}, fmt.Errorf("%w: read diagram root: %w", ErrInvalidSVG, err)
	}
	start, ok := root.(xml.StartElement)
	if !ok || start.Name.Local != "svg" || start.Name.Space != "" && start.Name.Space != svgNamespace {
		return viewport{}, ErrViewBox
	}
	box, err := dimensions(start)
	if err != nil {
		return viewport{}, err
	}
	if err := decoder.Skip(); err != nil {
		return viewport{}, fmt.Errorf("%w: %w", ErrViewBox, err)
	}
	return box, nil
}

func dimensions(root xml.StartElement) (viewport, error) {
	// encoding/xml resolves namespaces but accepts duplicate attributes.
	seen := make(map[xml.Name]struct{}, len(root.Attr))
	var value string
	for _, attr := range root.Attr {
		if _, duplicate := seen[attr.Name]; duplicate {
			return viewport{}, ErrViewBox
		}
		seen[attr.Name] = struct{}{}
		if attr.Name == (xml.Name{Local: "viewBox"}) {
			value = attr.Value
		}
	}
	return parseViewBox(value)
}

func parseViewBox(value string) (viewport, error) {
	var box [4]float64
	for i := range box {
		value = strings.TrimLeft(value, xmlSpace)
		end := strings.IndexAny(value, xmlSpace)
		if end < 0 {
			end = len(value)
		}
		field := value[:end]
		// Restrict ParseFloat to decimal syntax, excluding Go literals,
		// infinities and NaN. ParseFloat checks grammar and overflow.
		if strings.Trim(field, "+-.0123456789eE") != "" {
			return viewport{}, ErrViewBox
		}
		number, err := strconv.ParseFloat(field, 64)
		if err != nil {
			return viewport{}, ErrViewBox
		}
		box[i], value = number, value[end:]
	}
	if strings.TrimLeft(value, xmlSpace) != "" || box[2] <= 0 || box[3] <= 0 {
		return viewport{}, ErrViewBox
	}
	return viewport{box[2], box[3]}, nil
}

func onlyXMLSpace(data []byte) bool {
	for _, b := range data {
		switch b {
		case ' ', '\t', '\r', '\n':
		default:
			return false
		}
	}
	return true
}
