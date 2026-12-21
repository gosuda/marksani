package diagram

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

func TestExactOutputLimit(t *testing.T) {
	// This checks the size boundary. Keep scheduler load and race
	// instrumentation from consuming the wall-clock layout budget.
	synctest.Test(t, func(t *testing.T) {
		svg := bytes.Repeat([]byte(" "), 16<<20)
		copy(svg, `<svg viewBox="0 0 1 1"/>`)
		r := Renderer{D2: engineFunc(func(context.Context, []byte) ([]byte, error) {
			return svg, nil
		})}
		got, err := r.Render(t.Context(), Fence{"d2", nil, true})
		if err != nil || !bytes.Equal(got.SVG, svg) {
			t.Fatalf("exact limit: %d bytes, %v", len(got.SVG), err)
		}
	})
}

func TestTrailingData(t *testing.T) {
	for _, tail := range []string{"garbage", "<svg/>", "</svg>"} {
		r := Renderer{D2: engineFunc(func(context.Context, []byte) ([]byte, error) {
			return []byte(`<svg viewBox="0 0 1 1"/>` + tail), nil
		})}
		got, err := r.Render(t.Context(), Fence{"d2", nil, true})
		checkLiteral(t, got, err, nil, ErrViewBox)
	}
}

func TestEarlierDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		seen := make(chan time.Time, 1)
		finished := make(chan struct{})
		defer func() { <-finished }()
		r := Renderer{D2: engineFunc(func(ctx context.Context, _ []byte) ([]byte, error) {
			deadline, _ := ctx.Deadline()
			seen <- deadline
			defer close(finished)
			time.Sleep(3 * time.Second)
			return []byte(`<svg viewBox="0 0 1 1"/>`), nil
		})}
		got, err := r.Render(ctx, Fence{"d2", nil, true})
		checkLiteral(t, got, err, nil, context.DeadlineExceeded)
		if time.Since(start) != time.Second || !(<-seen).Equal(start.Add(time.Second)) {
			t.Error("caller deadline did not govern both layout and return")
		}
	})
}

func TestD2Budget(t *testing.T) {
	src := make([]byte, 8193)
	r := Renderer{D2: engineFunc(func(context.Context, []byte) ([]byte, error) {
		return nil, errors.New("unexpected layout")
	})}
	got, err := r.Render(t.Context(), Fence{"d2", src, true})
	checkLiteral(t, got, err, src, ErrSourceLimit)
}
