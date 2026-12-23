package math_test

import (
	"fmt"
	"os"

	"github.com/gosuda/marksani/math"
)

func ExampleParse() {
	formula, err := math.Parse("x+1")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	_, _ = fmt.Fprintln(os.Stdout, formula.Source, formula.Nodes, formula.Spoken())
	// Output:
	// x+1 3 x + 1
}
