package boundary

import (
	"github.com/gosuda/marksani/internal/commit"
	"github.com/gosuda/marksani/internal/grammar"
)

func init() {
	Register(Candidate{Name: "commit scanner", New: func() Scanner {
		c := &committed{}
		c.scanner.Math = grammar.DisplayMath{}
		return c
	}})
}

type committed struct {
	scanner commit.Scanner
	through int
}

func (c *committed) Feed(chunk []byte) ([]int, error) {
	var cuts []int
	c.scanner.Feed(chunk, c.record(&cuts))
	return cuts, nil
}

func (c *committed) Finish() ([]int, error) {
	var cuts []int
	c.scanner.Finish(c.record(&cuts))
	return cuts, nil
}

func (c *committed) record(cuts *[]int) func(commit.Cut) {
	return func(cut commit.Cut) {
		if !cut.Deferred && cut.End > c.through {
			c.through = cut.End
			*cuts = append(*cuts, cut.End)
		}
	}
}
