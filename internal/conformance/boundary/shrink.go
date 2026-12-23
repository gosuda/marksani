package boundary

import (
	"fmt"

	"github.com/gosuda/marksani/internal/proptest"
)

// Replay re-judges a Witness. It returns nil when the scanner no longer fails
// that way.
func (o *Oracle) Replay(new func() Scanner, w Witness) *Witness {
	d := o.drive(new, Session{Source: w.Source, Split: w.Split}, o.strategy(w.Suffix), &w)
	if d.matched != nil {
		d.matched.Source, d.matched.Split = w.Source, w.Split
	}
	return d.matched
}

// Shrink removes bytes from a Witness while its cut stays refuted for the same
// reason by the same suffix.
func Shrink(o *Oracle, new func() Scanner, w Witness) (Witness, error) {
	if o.Replay(new, w) == nil {
		return Witness{}, fmt.Errorf("witness does not replay: %s", w.Error())
	}
	property := func(_ proptest.Render, c proptest.Case) error {
		if again := o.Replay(new, witnessIn(c, w)); again != nil {
			return *again
		}
		return nil
	}
	shrunk := proptest.Shrink(property, nil, proptest.Case{Source: w.Source, A: w.Split})
	again := o.Replay(new, witnessIn(shrunk, w))
	if again == nil {
		return Witness{}, fmt.Errorf("shrunk witness does not replay: %#v", shrunk)
	}
	return *again, nil
}

func witnessIn(c proptest.Case, w Witness) Witness {
	return Witness{Source: c.Source, Split: c.A, Reason: w.Reason, Suffix: w.Suffix}
}
