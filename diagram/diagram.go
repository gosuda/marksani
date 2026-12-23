package diagram

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"time"
)

const (
	// MaxSourceBytes is the longest diagram source that Render passes to an engine.
	MaxSourceBytes = 16 << 10
	// MaxSVGBytes is the longest SVG that Render accepts from an engine.
	MaxSVGBytes = 16 << 20
	// MaxD2SourceBytes is the longest D2 source that Render passes to the D2
	// engine. It divides MaxSVGBytes by 2,048 SVG bytes per source byte.
	MaxD2SourceBytes = MaxSVGBytes / 2048
	// Timeout is how long Render waits for an engine.
	Timeout = 2 * time.Second
)

var (
	ErrOpenFence   = errors.New("diagram fence still open")
	ErrUnsupported = errors.New("unsupported diagram language")
	ErrSourceLimit = errors.New("diagram source too large")
	ErrOutputLimit = errors.New("diagram SVG too large")
	ErrInvalidSVG  = errors.New("invalid diagram SVG")
	ErrViewBox     = fmt.Errorf("%w viewBox", ErrInvalidSVG)
)

type Engine interface {
	// SVG transfers ownership of the returned bytes on success. The engine
	// must not reuse the buffer, even when the caller stops waiting.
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
	// SVG belongs to the caller. The renderer retains no mutable aliases.
	SVG           []byte
	Width, Height float64
}

type LiteralError struct {
	// Source borrows the original fence bytes.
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
		if len(fence.Source) > MaxD2SourceBytes {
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
	if err := cancellation(ctx); err != nil {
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
		return Figure{}, fmt.Errorf("diagram deadline: %w", cancellation(ctx))
	case out := <-done:
		if err := cancellation(ctx); err != nil {
			return Figure{}, fmt.Errorf("after diagram layout: %w", err)
		}
		return out.figure, out.err
	}
}

func layout(ctx context.Context, engine Engine, source []byte) (Figure, error) {
	svg, err := engine.SVG(ctx, source)
	if cause := cancellation(ctx); cause != nil {
		return Figure{}, fmt.Errorf("after diagram layout: %w", cause)
	}
	if err != nil {
		return Figure{}, fmt.Errorf("render diagram: %w", err)
	}
	if len(svg) > MaxSVGBytes {
		return Figure{}, ErrOutputLimit
	}
	return validateSVG(ctx, svg)
}

// Keep errors.Is matches for context cancellation alongside custom causes.
func cancellation(ctx context.Context) error {
	err := ctx.Err()
	if err == nil {
		return nil
	}
	cause := context.Cause(ctx)
	if errors.Is(cause, err) {
		return cause
	}
	return fmt.Errorf("%w: %w", err, cause)
}
