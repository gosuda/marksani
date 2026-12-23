package diagram

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"testing/synctest"
	"time"
)

func TestExactOutputLimit(t *testing.T) {
	// This checks the size boundary. Keep scheduler load and race
	// instrumentation from consuming the wall-clock layout budget.
	synctest.Test(t, func(t *testing.T) {
		svg := bytes.Repeat([]byte(" "), MaxSVGBytes)
		copy(svg, sampleSVG)
		engine := engineFunc(func(context.Context, []byte) ([]byte, error) {
			return svg, nil
		})
		for _, language := range languages {
			got, err := renderer(language, engine).Render(t.Context(), fence(language, nil))
			if err != nil || !bytes.Equal(got.SVG, svg) {
				t.Fatalf("%s: exact limit: %d bytes, %v", language, len(got.SVG), err)
			}
		}
	})
}

func TestTrailingData(t *testing.T) {
	for _, language := range languages {
		for _, tail := range []string{"garbage", "<svg/>", "</svg>"} {
			r := renderer(language, engineFunc(func(context.Context, []byte) ([]byte, error) {
				return []byte(`<svg viewBox="0 0 1 1"/>` + tail), nil
			}))
			got, err := r.Render(t.Context(), fence(language, nil))
			checkLiteral(t, got, err, nil, ErrViewBox)
		}
	}
}

func TestEarlierDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, language := range languages {
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			seen := make(chan time.Time, 1)
			finished := make(chan struct{})
			r := renderer(language, engineFunc(func(ctx context.Context, _ []byte) ([]byte, error) {
				deadline, _ := ctx.Deadline()
				seen <- deadline
				defer close(finished)
				time.Sleep(3 * time.Second)
				return []byte(`<svg viewBox="0 0 1 1"/>`), nil
			}))
			got, err := r.Render(ctx, fence(language, nil))
			checkLiteral(t, got, err, nil, context.DeadlineExceeded)
			if time.Since(start) != time.Second || !(<-seen).Equal(start.Add(time.Second)) {
				t.Errorf("%s: caller deadline did not govern both layout and return", language)
			}
			cancel()
			<-finished
		}
	})
}

func TestEngineIgnoresDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, language := range languages {
			start := time.Now()
			finished := make(chan struct{})
			r := renderer(language, engineFunc(func(context.Context, []byte) ([]byte, error) {
				defer close(finished)
				time.Sleep(Timeout + time.Second)
				return []byte(sampleSVG), nil
			}))
			got, err := r.Render(t.Context(), fence(language, []byte("a -> b")))
			checkLiteral(t, got, err, []byte("a -> b"), context.DeadlineExceeded)
			if elapsed := time.Since(start); elapsed != Timeout {
				t.Errorf("%s: without a caller deadline Render returned after %v, want %v", language, elapsed, Timeout)
			}
			select {
			case <-finished:
				t.Errorf("%s: the engine that ignored its deadline had finished when Render returned", language)
			default:
			}
			<-finished
			if elapsed := time.Since(start); elapsed != Timeout+time.Second {
				t.Errorf("%s: the render that outlived Render ended after %v, want %v", language, elapsed, Timeout+time.Second)
			}
		}
	})
}

func TestAbandonedRenderHoldsItsSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		finished := make(chan struct{}, 2*len(languages))
		entered := make(chan time.Time, 3*len(languages))
		engine := Limit(engineFunc(func(_ context.Context, source []byte) ([]byte, error) {
			entered <- time.Now()
			if bytes.Contains(source, []byte("slow")) {
				defer func() { finished <- struct{}{} }()
				time.Sleep(Timeout + time.Second)
			}
			return []byte(fmt.Sprintf(`<svg viewBox="0 0 %d 1"/>`, len(source))), nil
		}), 1)
		for _, language := range languages {
			abandonThenRecover(t, language, engine, entered, finished)
		}
	})
}

func abandonThenRecover(t *testing.T, language string, engine Engine, entered <-chan time.Time, finished <-chan struct{}) {
	t.Helper()
	start := abandonSlowPair(t, language, engine)
	<-finished
	<-finished
	r := renderer(language, engine)
	got, err := r.Render(t.Context(), fence(language, []byte("ccc")))
	if err != nil || got.Width != 3 {
		t.Fatalf("%s: render after the abandoned renders = %+v, %v", language, got, err)
	}
	for i, want := range []time.Duration{0, Timeout + time.Second, 2 * (Timeout + time.Second)} {
		if elapsed := (<-entered).Sub(start); elapsed != want {
			t.Errorf("%s: layout %d started %v after the first render, want %v", language, i, elapsed, want)
		}
	}
}

func abandonSlowPair(t *testing.T, language string, engine Engine) time.Time {
	t.Helper()
	r := renderer(language, engine)
	start := time.Now()
	for _, source := range []string{"slow a", "slow bb"} {
		got, err := r.Render(t.Context(), fence(language, []byte(source)))
		checkLiteral(t, got, err, []byte(source), context.DeadlineExceeded)
	}
	if elapsed := time.Since(start); elapsed != 2*Timeout {
		t.Errorf("%s: a request waiting behind an abandoned render returned after %v, want %v", language, elapsed, 2*Timeout)
	}
	return start
}

func TestLimitValues(t *testing.T) {
	if MaxSourceBytes != 16<<10 {
		t.Errorf("MaxSourceBytes = %d, want %d", MaxSourceBytes, 16<<10)
	}
	if Timeout != 2*time.Second {
		t.Errorf("Timeout = %v, want %v", Timeout, 2*time.Second)
	}
}
