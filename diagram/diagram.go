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
		if len(fence.Source) > MaxSVGBytes/2048 {
			return Figure{}, &LiteralError{fence.Source, ErrSourceLimit}
		}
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
	type result struct {
		figure Figure
		err    error
	}
	done := make(chan result, 1)
	input := bytes.Clone(source)
	go func() {
		figure, err := layout(ctx, engine, input)
		done <- result{figure, err}
	}()
	select {
	case <-ctx.Done():
		return Figure{}, fmt.Errorf("diagram deadline: %w", ctx.Err())
	case out := <-done:
		if err := ctx.Err(); err != nil {
			return Figure{}, fmt.Errorf("after diagram layout: %w", err)
		}
		return out.figure, out.err
	}
}

func layout(ctx context.Context, engine Engine, source []byte) (Figure, error) {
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
	decoder := xml.NewDecoder(bytes.NewReader(svg))
	root, err := decoder.Token()
	if err != nil {
		return Figure{}, fmt.Errorf("read diagram root: %w", err)
	}
	start, ok := root.(xml.StartElement)
	if !ok || start.Name.Local != "svg" {
		return Figure{}, ErrViewBox
	}
	if err := decoder.Skip(); err != nil {
		return Figure{}, fmt.Errorf("%w: %w", ErrViewBox, err)
	}
	if len(bytes.TrimSpace(svg[decoder.InputOffset():])) != 0 {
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
	return parseViewBox(fields, svg)
}

func parseViewBox(fields []string, svg []byte) (Figure, error) {
	if len(fields) != 4 {
		return Figure{}, ErrViewBox
	}
	var box [4]float64
	for i, field := range fields {
		value, err := strconv.ParseFloat(field, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return Figure{}, ErrViewBox
		}
		box[i] = value
	}
	if box[2] <= 0 || box[3] <= 0 {
		return Figure{}, ErrViewBox
	}
	return Figure{SVG: svg, Width: box[2], Height: box[3]}, nil
}
