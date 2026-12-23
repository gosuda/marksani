package termmath_test

import (
	"fmt"
	"image"
	"os"

	"github.com/gosuda/marksani/termmath"
)

func ExampleDetect() {
	capability := termmath.Detect(termmath.Environment{
		Term: "xterm-kitty", Foreground: true, Cell: image.Pt(8, 16),
	}, termmath.Responses{
		QueryID: 7, Graphics: "\x1b_Gi=7;OK\x1b\\", Scrolling: true,
	})
	_, _ = fmt.Fprintln(os.Stdout, capability.Protocol)
	// Output:
	// kitty
}

func ExampleCells() {
	_, _ = fmt.Fprintln(os.Stdout, termmath.Cells("hello 지도"))
	// Output:
	// 10
}
