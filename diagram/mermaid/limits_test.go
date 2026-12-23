package mermaid

import "testing"

func TestLimitValues(t *testing.T) {
	for _, c := range []struct {
		name      string
		got, want int
	}{
		{"MaxNodes", MaxNodes, 1000},
		{"MaxEdges", MaxEdges, 2000},
		{"MaxTextBytes", MaxTextBytes, 64 << 10},
	} {
		if c.got != c.want {
			t.Errorf("%s = %d, want %d", c.name, c.got, c.want)
		}
	}
}
