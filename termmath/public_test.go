package termmath_test

import (
	"errors"
	"image"
	"strings"
	"testing"

	"github.com/gosuda/marksani/math"
	"github.com/gosuda/marksani/termmath"
)

func publicKitty() termmath.Capability {
	return termmath.Detect(termmath.Environment{
		Term: "xterm-kitty", Foreground: true, Cell: image.Pt(8, 16),
	}, termmath.Responses{
		QueryID: 7, Graphics: "\x1b_Gi=7;OK\x1b\\", Scrolling: true,
	})
}

func TestPublicDetectProtocols(t *testing.T) {
	unicode := termmath.Detect(termmath.Environment{
		Term: "xterm-256color", Foreground: true, Cell: image.Pt(8, 16),
	}, termmath.Responses{Scrolling: true})
	if unicode.Protocol != termmath.Unicode {
		t.Fatalf("plain terminal protocol = %q, want Unicode", unicode.Protocol)
	}
	if got := publicKitty().Protocol; got != termmath.Kitty {
		t.Fatalf("kitty protocol = %q, want %q", got, termmath.Kitty)
	}
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	if _, err := unicode.Encode(img, image.Pt(10, 10), 1); !errors.Is(err, termmath.ErrUnsupported) {
		t.Fatalf("unicode Encode err = %v, want ErrUnsupported", err)
	}
	if _, err := (termmath.Capability{}).Encode(img, image.Pt(10, 10), 1); !errors.Is(err, termmath.ErrUnsupported) {
		t.Fatalf("zero Encode err = %v, want ErrUnsupported", err)
	}
	dumb := termmath.Detect(termmath.Environment{
		Term: "dumb", Foreground: true, Cell: image.Pt(8, 16),
	}, termmath.Responses{Scrolling: true})
	if _, err := dumb.Encode(img, image.Pt(10, 10), 1); !errors.Is(err, termmath.ErrUnsupported) {
		t.Fatalf("dumb Encode err = %v, want ErrUnsupported", err)
	}
}

func TestPublicEncodeKitty(t *testing.T) {
	placement, err := publicKitty().Encode(image.NewRGBA(image.Rect(0, 0, 2, 2)), image.Pt(10, 10), 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(placement.Rows) != 1 || !strings.HasPrefix(placement.Graphics, "\x1b_G") || !strings.Contains(placement.Graphics, "i=42") {
		t.Fatalf("placement = %d rows, graphics %.20q", len(placement.Rows), placement.Graphics)
	}
}

func TestPublicEncodeSizeLimit(t *testing.T) {
	wide := image.NewRGBA(image.Rect(0, 0, termmath.MaxImageSide+1, 1))
	if _, err := publicKitty().Encode(wide, image.Pt(1<<20, 10), 1); !errors.Is(err, termmath.ErrSize) {
		t.Fatalf("oversize Encode err = %v, want ErrSize", err)
	}
	if _, err := publicKitty().Encode(nil, image.Pt(10, 10), 1); !errors.Is(err, termmath.ErrUnsupported) {
		t.Fatalf("nil Encode err = %v, want ErrUnsupported", err)
	}
}

func TestPublicCellsAndLinearize(t *testing.T) {
	for text, want := range map[string]int{"hello": 5, "지도": 4, "": 0} {
		if got := termmath.Cells(text); got != want {
			t.Errorf("Cells(%q) = %d, want %d", text, got, want)
		}
	}
	formula, err := math.Parse("x+1")
	if err != nil {
		t.Fatal(err)
	}
	reading := termmath.Linearize(formula)
	if reading.Text != "x+1" || reading.Cells != 3 || reading.Verdict != termmath.Exact {
		t.Fatalf("Linearize(x+1) = %+v", reading)
	}
	if fallback := termmath.Fallback("a\tb\nc"); fallback.Text != "a b c" || fallback.Verdict != termmath.Cannot {
		t.Fatalf("Fallback = %+v", fallback)
	}
}
