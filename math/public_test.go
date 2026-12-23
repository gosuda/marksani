package math_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/gosuda/marksani/math"
)

func TestPublicParseStructure(t *testing.T) {
	formula, err := math.Parse(`\frac{1}{2}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(formula.Body) != 1 {
		t.Fatalf("body = %d nodes, want 1", len(formula.Body))
	}
	if _, ok := formula.Body[0].(*math.Fraction); !ok {
		t.Fatalf("body[0] = %T, want *math.Fraction", formula.Body[0])
	}
	if formula.Source != `\frac{1}{2}` || formula.Body[0].Range() != (math.Span{0, len(formula.Source)}) {
		t.Fatalf("source span = %q %v", formula.Source, formula.Body[0].Range())
	}
	if got := formula.Spoken(); got != "fraction 1 over 2 end fraction" {
		t.Fatalf("Spoken() = %q", got)
	}
}

func TestPublicParseSpoken(t *testing.T) {
	formula, err := math.Parse("x+1")
	if err != nil {
		t.Fatal(err)
	}
	if formula.Nodes != 3 {
		t.Fatalf("Nodes = %d, want 3", formula.Nodes)
	}
	if got := formula.Spoken(); got != "x + 1" {
		t.Fatalf("Spoken() = %q, want %q", got, "x + 1")
	}
}

func TestPublicParseErrors(t *testing.T) {
	for _, tc := range []struct {
		source string
		code   math.Code
	}{
		{`\frac{1`, math.CodeSyntax},
		{strings.Repeat("x", math.MaxSourceBytes+1), math.CodeSourceLimit},
		{strings.Repeat("x", math.MaxNodes+1), math.CodeLimit},
	} {
		_, err := math.Parse(tc.source)
		diagnostic, ok := errors.AsType[*math.Error](err)
		if !ok || diagnostic.Code != tc.code {
			t.Errorf("Parse(%d bytes): err = %v, want code %d", len(tc.source), err, tc.code)
		}
	}
}

func TestPublicParseFontRejectsGarbage(t *testing.T) {
	for _, data := range [][]byte{nil, []byte("not a font")} {
		if _, err := math.ParseFont(data); err == nil {
			t.Errorf("ParseFont(%d bytes) succeeded, want error", len(data))
		}
	}
}

func TestPublicNewTextFontNeedsFaces(t *testing.T) {
	if _, err := math.NewTextFont(); err == nil {
		t.Error("NewTextFont() succeeded without faces")
	}
	if _, err := math.NewTextFont([]byte("not a font")); err == nil {
		t.Error("NewTextFont(garbage) succeeded")
	}
}
