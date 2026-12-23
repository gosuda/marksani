package heal

import (
	"sort"

	"github.com/gosuda/marksani/internal/block"
)

type view struct {
	spans           []block.Span
	starts          []int
	size, at, added int
}

func newView(spans []block.Span) view {
	v := view{spans: spans, starts: make([]int, len(spans))}
	for i, s := range spans {
		v.starts[i] = v.size
		v.size += s.End - s.Start
	}
	v.at = v.size
	return v
}

func (v view) buffer(source []byte) []byte {
	if len(v.spans) == 1 {
		return source[v.spans[0].Start:v.spans[0].End:v.spans[0].End]
	}
	out := make([]byte, 0, v.size)
	for _, s := range v.spans {
		out = append(out, source[s.Start:s.End]...)
	}
	return out
}

func (v view) locate(source int) int {
	i := sort.Search(len(v.spans), func(i int) bool { return source <= v.spans[i].End })
	if i == len(v.spans) {
		return v.size
	}
	return v.starts[i] + max(0, source-v.spans[i].Start)
}

func (v view) inserted(off int) int {
	return min(max(off-v.at, 0), v.added)
}

func (v view) forward(off int) int {
	o := off - v.inserted(off)
	if o >= v.size {
		return v.spans[len(v.spans)-1].End
	}
	i := sort.SearchInts(v.starts, o+1) - 1
	return v.spans[i].Start + o - v.starts[i]
}

func (v view) backward(off int) int {
	o := off - v.inserted(off)
	i := sort.SearchInts(v.starts, o) - 1
	if i < 0 {
		return v.spans[0].Start
	}
	return v.spans[i].Start + o - v.starts[i]
}

func (v view) span(lo, hi int) (input, projected block.Span) {
	if lo-v.inserted(lo) < hi-v.inserted(hi) {
		input = block.Span{Start: v.forward(lo), End: v.backward(hi)}
	} else {
		p := v.backward(lo)
		input = block.Span{Start: p, End: p}
	}
	projected = block.Span{Start: input.Start + v.inserted(lo), End: input.End + v.inserted(hi)}
	return input, projected
}

func (v view) pieces(lo, hi int) []block.Span {
	a, b := lo-v.inserted(lo), hi-v.inserted(hi)
	var out []block.Span
	first := max(sort.SearchInts(v.starts, a+1)-1, 0)
	for i := first; i < len(v.spans); i++ {
		if v.starts[i] >= b {
			break
		}
		s := v.spans[i]
		from, to := max(a, v.starts[i]), min(b, v.starts[i]+s.End-s.Start)
		if from < to {
			out = append(out, block.Span{Start: s.Start + from - v.starts[i], End: s.Start + to - v.starts[i]})
		}
	}
	return out
}

func (v view) leaks(lo, hi int) bool {
	return lo < hi && hi > v.at && lo < v.at+v.added
}
