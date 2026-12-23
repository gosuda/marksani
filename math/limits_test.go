package math

import "testing"

func TestLimitValues(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want int
	}{
		{"MaxDepth", MaxDepth, 64},
		{"MaxNodes", MaxNodes, 10_000},
		{"MaxRows", MaxRows, 256},
		{"MaxLayoutItems", MaxLayoutItems, 200_000},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}
