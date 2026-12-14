package diagram

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"
)

const (
	MaxSourceBytes = 16 << 10
	MaxSVGBytes    = 16 << 20
	Timeout        = 2 * time.Second
)

var (
	ErrOpenFence   = errors.New("diagram fence still open")
	ErrUnsupported = errors.New("unsupported diagram language")
	ErrSourceLimit = errors.New("diagram source too large")
	ErrOutputLimit = errors.New("diagram SVG too large")
	ErrViewBox     = errors.New("invalid diagram SVG viewBox")
)

type Engine interface {
	SVG(ctx context.Context, source []byte) ([]byte, error)
}

type Renderer struct {
	D2      Engine
	Mermaid Engine
}

type Fence struct {
	Language string
	Source   []byte
	Closed   bool
}

type Figure struct {
	SVG           []byte
	Width, Height float64
}

type LiteralError struct {
	Source []byte
	Cause  error
}

func (e *LiteralError) Error() string { return e.Cause.Error() }
func (e *LiteralError) Unwrap() error { return e.Cause }

func (r Renderer) Render(ctx context.Context, fence Fence) (Figure, error) {
	if !fence.Closed {
		return Figure{}, &LiteralError{fence.Source, ErrOpenFence}
	}
	if len(fence.Source) > MaxSourceBytes {
		return Figure{}, &LiteralError{fence.Source, ErrSourceLimit}
	}
	var engine Engine
	switch fence.Language {
	case "d2":
		engine = r.D2
	case "mermaid":
		engine = r.Mermaid
	}
	if engine == nil {
		return Figure{}, &LiteralError{fence.Source, ErrUnsupported}
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	figure, err := render(ctx, engine, fence.Source)
	if err != nil {
		return Figure{}, &LiteralError{fence.Source, err}
	}
	return figure, nil
}

func render(ctx context.Context, engine Engine, source []byte) (Figure, error) {
	if err := ctx.Err(); err != nil {
		return Figure{}, fmt.Errorf("before diagram layout: %w", err)
	}
	svg, err := engine.SVG(ctx, source)
	if cause := ctx.Err(); cause != nil {
		return Figure{}, fmt.Errorf("after diagram layout: %w", cause)
	}
	if err != nil {
		return Figure{}, fmt.Errorf("render diagram: %w", err)
	}
	if len(svg) > MaxSVGBytes {
		return Figure{}, ErrOutputLimit
	}
	root, err := xml.NewDecoder(bytes.NewReader(svg)).Token()
	if err != nil {
		return Figure{}, fmt.Errorf("read diagram root: %w", err)
	}
	start, ok := root.(xml.StartElement)
	if !ok || start.Name.Local != "svg" {
		return Figure{}, ErrViewBox
	}
	return dimensions(start, svg)
}

func dimensions(root xml.StartElement, svg []byte) (Figure, error) {
	var fields []string
	for _, attr := range root.Attr {
		if attr.Name.Local == "viewBox" {
			fields = strings.Fields(attr.Value)
			break
		}
	}
	if len(fields) != 4 {
		return Figure{}, ErrViewBox
	}
	var size [2]float64
	for i, field := range fields[2:] {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil || !(value > 0) || math.IsInf(value, 1) {
			return Figure{}, ErrViewBox
		}
		size[i] = value
	}
	return Figure{SVG: svg, Width: size[0], Height: size[1]}, nil
}
