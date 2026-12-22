package diagram

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
)

func svgRenderer(svg string) Renderer {
	return Renderer{Mermaid: engineFunc(func(context.Context, []byte) ([]byte, error) {
		return []byte(svg), nil
	})}
}

func TestStabilityViewBox(t *testing.T) {
	fence := Fence{"mermaid", []byte("graph LR"), true}
	for _, tc := range []struct {
		svg           string
		width, height float64
	}{
		{`<svg xmlns:m="urn:meta" m:viewBox="0 0 3 4" viewBox="0 0 7 8"/>`, 7, 8},
		{`<svg xmlns:m="urn:meta" viewBox="0 0 7 8" m:viewBox="0 0 3 4"/>`, 7, 8},
		{`<s:svg xmlns:s="http://www.w3.org/2000/svg" viewBox="-2 0 1e2 5.5"/>`, 100, 5.5},
		{`<svg xmlns="http://www.w3.org/2000/svg" viewBox=" .5&#x9;+2&#xA;7.&#xD;8E-1 "/>`, 7, 0.8},
	} {
		got, err := svgRenderer(tc.svg).Render(t.Context(), fence)
		if err != nil || got.Width != tc.width || got.Height != tc.height {
			t.Errorf("%s: dimensions %g by %g, error %v", tc.svg, got.Width, got.Height, err)
		}
	}
}

func TestInvalidViewBox(t *testing.T) {
	fence := Fence{"mermaid", []byte("graph LR"), true}
	for _, svg := range []string{
		`<svg xmlns:m="urn:meta" m:viewBox="0 0 3 4"/>`,
		`<svg xmlns="urn:other" viewBox="0 0 3 4"/>`,
		`<svg viewBox="0 0 3 4" viewBox="0 0 7 8"/>`,
		`<svg viewBox="0 0 3 4" id="a" id="b"/>`,
		`<svg viewBox="0 0 0x1p+2 4"/>`,
		`<svg viewBox="0 0 4 1_2"/>`,
		`<svg viewBox="0 0&#xa0;4 5"/>`,
		`<svg viewBox="0 0 3 4 5"/>`,
		`<svg viewBox="0 0 4"/>`,
		`<svg viewBox="0 0 -4 5"/>`,
		`<svg viewBox="0 0 4 1e999"/>`,
	} {
		figure, err := svgRenderer(svg).Render(t.Context(), fence)
		checkLiteral(t, figure, err, fence.Source, ErrViewBox)
		if figure.Width != 0 || figure.Height != 0 {
			t.Errorf("%s: got dimensions on failure", svg)
		}
	}
}

func TestMalformedSVG(t *testing.T) {
	fence := Fence{"mermaid", []byte("graph LR"), true}
	for _, tc := range []struct {
		svg       string
		want      error
		syntaxErr bool
	}{
		{"", io.EOF, false},
		{"<svg", ErrInvalidSVG, true},
		{`<svg viewBox="0 0 1 2"><g></svg>`, ErrViewBox, true},
		{`<svg viewBox="0 0 1 2">`, ErrViewBox, true},
		{`<svg viewBox="0 0 1 2"/>tail`, ErrViewBox, false},
		{`<svg/>`, ErrViewBox, false},
	} {
		figure, err := svgRenderer(tc.svg).Render(t.Context(), fence)
		checkLiteral(t, figure, err, fence.Source, tc.want)
		_, syntaxErr := errors.AsType[*xml.SyntaxError](err)
		if !errors.Is(err, ErrInvalidSVG) || syntaxErr != tc.syntaxErr {
			t.Errorf("%q: invalid output or decoder cause lost in %v", tc.svg, err)
		}
	}
}

type cancelReader struct {
	src    *strings.Reader
	cancel context.CancelFunc
	reads  int
}

func (r *cancelReader) Read(data []byte) (int, error) {
	r.reads++
	if r.reads == 2 {
		r.cancel()
	}
	return r.src.Read(data)
}

func TestStopReadingSVG(t *testing.T) {
	body := strings.Repeat("x", 8*readSize) + "</svg>"
	invalid := strings.NewReader(`<svg viewBox="0 0 0 1">` + body)
	_, _, err := readSVG(t.Context(), invalid)
	if !errors.Is(err, ErrViewBox) || invalid.Len() < len(body)-readSize {
		t.Fatalf("invalid viewport left %d bytes, error %v", invalid.Len(), err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	src := &cancelReader{src: strings.NewReader(`<svg viewBox="0 0 1 1">` + body), cancel: cancel}
	_, _, err = readSVG(ctx, src)
	if !errors.Is(err, context.Canceled) || errors.Is(err, ErrInvalidSVG) || src.reads != 2 || src.src.Len() == 0 {
		t.Fatalf("validation made %d reads, %d bytes remain, error %v", src.reads, src.src.Len(), err)
	}
}
