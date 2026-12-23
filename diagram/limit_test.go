package diagram

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"testing/synctest"
)

func TestLimitAfterCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		entered := make(chan string, 3)
		engine := engineFunc(func(_ context.Context, input []byte) ([]byte, error) {
			entered <- string(input)
			<-release
			if string(input) == "changed" {
				t.Error("caller mutation reached worker")
			}
			return []byte(`<svg viewBox="0 0 2 3"/>`), nil
		})
		shared := Limit(engine, 1)
		cancelBlockedRender(t, "d2", shared, []byte("initial"))
		cancelBlockedRender(t, "mermaid", shared, []byte("waiting"))
		close(release)
		synctest.Wait()
		got, err := renderer("mermaid", shared).Render(t.Context(), fence("mermaid", []byte("next")))
		if err != nil || got.Width != 2 || got.Height != 3 {
			t.Fatalf("render after release = %+v, %v", got, err)
		}
		if len(entered) != 2 || <-entered != "initial" || <-entered != "next" {
			t.Error("expected only initial and next to reach the engine")
		}
	})
}

func cancelBlockedRender(t *testing.T, language string, engine Engine, source []byte) {
	t.Helper()
	r := renderer(language, engine)
	ctx, cancel := context.WithCancelCause(t.Context())
	stop := errors.New("user changed document")
	done := make(chan struct{})
	var figure Figure
	var err error
	go func() {
		defer close(done)
		figure, err = r.Render(ctx, fence(language, source))
	}()
	// Wait until the worker is blocked in SVG or waiting for a slot.
	synctest.Wait()
	cancel(stop)
	<-done
	checkLiteral(t, figure, err, source, context.Canceled)
	if !errors.Is(err, stop) || errors.Is(err, ErrInvalidSVG) {
		t.Errorf("cancellation cause = %v", err)
	}
	copy(source, "changed")
}

func TestLimitReleasesAfterErrorAndSuccess(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		refusal := errors.New("layout refused")
		engine := Limit(engineFunc(func(_ context.Context, src []byte) ([]byte, error) {
			if len(src) == 0 {
				return nil, refusal
			}
			return []byte(`<svg viewBox="0 0 2 3"/>`), nil
		}), 1)
		for _, language := range languages {
			checkReleases(t, language, engine, refusal)
		}
	})
}

func checkReleases(t *testing.T, language string, engine Engine, refusal error) {
	t.Helper()
	r := renderer(language, engine)
	figure, err := r.Render(t.Context(), fence(language, nil))
	checkLiteral(t, figure, err, nil, refusal)
	if errors.Is(err, ErrInvalidSVG) {
		t.Error("engine error classified as malformed SVG")
	}
	for range 2 {
		got, err := r.Render(t.Context(), fence(language, []byte("a")))
		if err != nil || !bytes.Contains(got.SVG, []byte("viewBox")) {
			t.Fatalf("expected successful render, got %v", err)
		}
	}
}
