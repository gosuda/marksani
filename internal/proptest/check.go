// Copyright 2026 The mendmark Authors
// SPDX-License-Identifier: Apache-2.0

package proptest

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"
)

type ID struct {
	Generation uint64
	Offset     int
}

type Block struct {
	ID          ID
	Start, End  int
	Kind, Value string
	Copy        string
}

type Patch struct {
	Generation, Base, Revision uint64
	Through                    int
	Final                      bool
}

type Snapshot struct {
	Committed []Block
	Tail      []Block
	Patches   []Patch
	Work      uint64
}

type Render func(chunks [][]byte, emit func(Snapshot))

type Case struct {
	Source []byte
	A, B   []byte
}

func (c Case) chunks(mask []byte) [][]byte {
	var chunks [][]byte
	start := 0
	for i := 0; i < len(c.Source) && len(mask) != 0; i++ {
		if mask[i%len(mask)]&1 != 0 {
			chunks = append(chunks, c.Source[start:i:i])
			start = i
		}
	}
	return append(chunks, c.Source[start:])
}

type Property func(Render, Case) error

type observe func(current Snapshot, consumed int, eof bool) error

func run(render Render, chunks [][]byte, check observe) (final Snapshot, err error) {
	deadline := time.AfterFunc(2*time.Second, func() { panic("renderer deadline exceeded") })
	defer deadline.Stop()
	defer func() {
		if fault := recover(); fault != nil {
			err = fmt.Errorf("panic: %v", fault)
		}
	}()
	feeds, consumed := 0, 0
	render(chunks, func(current Snapshot) {
		if err != nil {
			return
		}
		if feeds < len(chunks) {
			consumed += len(chunks[feeds])
		}
		feeds++
		if check != nil {
			err = check(current, consumed, feeds > len(chunks))
		}
		final = current
	})
	if err == nil && feeds != len(chunks)+1 {
		err = fmt.Errorf("wrong observation count at byte %d: got %d, want %d including EOF", consumed, feeds, len(chunks)+1)
	}
	if err == nil && len(final.Tail) != 0 {
		err = fmt.Errorf("open tail at EOF")
	}
	return final, err
}

func compare(render Render, left, right [][]byte) error {
	type boundary struct {
		sealed int
		tail   []Block
	}
	cuts := make(map[int]boundary)
	a, err := run(render, left, func(s Snapshot, n int, eof bool) error {
		if !eof {
			cuts[n] = boundary{len(s.Committed), slices.Clone(s.Tail)}
		}
		return nil
	})
	if err != nil {
		return err
	}
	blocks := slices.Clone(a.Committed)
	b, err := run(render, right, func(s Snapshot, n int, eof bool) error {
		cut, ok := cuts[n]
		if eof || !ok {
			return nil
		}
		if cut.sealed != len(s.Committed) {
			return fmt.Errorf("different sealed cuts at byte %d", n)
		}
		if !slices.Equal(cut.tail, s.Tail) {
			return fmt.Errorf("different preview at byte %d", n)
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !slices.Equal(blocks, b.Committed) {
		return fmt.Errorf("different final blocks")
	}
	return nil
}

func Determinism(render Render, c Case) error {
	return compare(render, c.chunks(c.A), c.chunks(c.B))
}

func Convergence(render Render, c Case) error {
	return compare(render, c.chunks(c.A), [][]byte{c.Source})
}

func Stability(render Render, c Case) error {
	var committed []Block
	_, err := run(render, c.chunks(c.A), func(now Snapshot, n int, _ bool) error {
		k := len(committed)
		if len(now.Committed) < k || !slices.Equal(committed, now.Committed[:k]) {
			return fmt.Errorf("committed prefix changed at byte %d", n)
		}
		committed = append(committed, now.Committed[k:]...)
		return nil
	})
	return err
}

func Totality(render Render, c Case) error {
	_, err := run(render, c.chunks(c.A), nil)
	return err
}

func (p *Patch) apply(next Patch, n int) error {
	if p.Final || next.Generation != p.Generation || next.Base != p.Revision || next.Revision <= next.Base {
		return fmt.Errorf("invalid patch sequence at byte %d", n)
	}
	if next.Through < p.Through || next.Through > n {
		return fmt.Errorf("invalid coverage revision at byte %d", n)
	}
	*p = next
	return nil
}

func Losslessness(render Render, c Case) error {
	state := Patch{Generation: 1}
	source := string(c.Source)
	_, err := run(render, c.chunks(c.A), func(s Snapshot, n int, eof bool) error {
		for _, p := range s.Patches {
			if err := state.apply(p, n); err != nil {
				return err
			}
		}
		if state.Through != n || state.Final != eof {
			return fmt.Errorf("incomplete preview or wrong final flag at byte %d", n)
		}
		return coverage(s, source[:n], nil)
	})
	return err
}

func (b Block) validate(source string, offset int, expected func(raw, kind string) string) error {
	if b.Start != offset || b.End <= offset || b.End > len(source) {
		return fmt.Errorf("invalid span at byte %d: [%d,%d)", offset, b.Start, b.End)
	}
	if b.ID != (ID{1, offset}) {
		return fmt.Errorf("wrong identity at byte %d", offset)
	}
	if b.Copy != source[offset:b.End] {
		return fmt.Errorf("wrong copy at byte %d", offset)
	}
	if expected != nil && b.Value != expected(source[offset:b.End], b.Kind) {
		return fmt.Errorf("wrong block value at byte %d", offset)
	}
	return nil
}

func coverage(s Snapshot, source string, expected func(raw, kind string) string) error {
	if len(s.Tail) > 1 {
		return fmt.Errorf("multiple mutable blocks at byte %d", len(source))
	}
	offset := 0
	for _, group := range [][]Block{s.Committed, s.Tail} {
		for _, b := range group {
			if err := b.validate(source, offset, expected); err != nil {
				return err
			}
			offset = b.End
		}
	}
	if offset != len(source) {
		return fmt.Errorf("covered %d of %d bytes", offset, len(source))
	}
	return nil
}

func Values(expected func(raw, kind string) string) Property {
	return func(render Render, c Case) error {
		source := string(c.Source)
		_, err := run(render, c.chunks(c.A), func(s Snapshot, n int, _ bool) error {
			return coverage(s, source[:n], expected)
		})
		return err
	}
}

func Progress(maxPending int) Property {
	return func(render Render, c Case) error {
		_, err := run(render, c.chunks(c.A), func(s Snapshot, n int, _ bool) error {
			sealed := 0
			if k := len(s.Committed); k > 0 {
				sealed = s.Committed[k-1].End
			}
			if n-sealed > maxPending {
				return fmt.Errorf("pending window exceeded at byte %d: sealed %d, limit %d", n, sealed, maxPending)
			}
			return nil
		})
		return err
	}
}

func Boundedness(perByte, fixed uint64) Property {
	return func(render Render, c Case) error {
		chunks := c.chunks(c.A)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		var previous uint64
		_, err := run(render, chunks, func(now Snapshot, n int, _ bool) error {
			if now.Work < previous || (n > 0 && now.Work == 0) {
				return fmt.Errorf("invalid work counter at byte %d", n)
			}
			previous = now.Work
			if now.Work > fixed && (n <= 0 || (now.Work-fixed-1)/uint64(n) >= perByte) {
				return fmt.Errorf("work exceeded at byte %d: %d exceeds %d * %d + %d", n, now.Work, perByte, n, fixed)
			}
			return nil
		})
		runtime.ReadMemStats(&after)
		allocated := after.TotalAlloc - before.TotalAlloc
		if err == nil && allocated > 8<<20+4096*uint64(len(c.Source)) {
			return fmt.Errorf("allocation budget exceeded at byte %d: %d bytes", len(c.Source), allocated)
		}
		return err
	}
}

func Shrink(p Property, render Render, c Case) Case {
	failure := p(render, c)
	if failure == nil {
		return c
	}
	kind, _, _ := strings.Cut(failure.Error(), " at byte ")
	for {
		before := len(c.Source) + len(c.A) + len(c.B)
		for _, field := range []*[]byte{&c.Source, &c.A, &c.B} {
			shrinkField(field, func() bool {
				err := p(render, c)
				if err == nil {
					return false
				}
				got, _, _ := strings.Cut(err.Error(), " at byte ")
				return got == kind
			})
		}
		if before == len(c.Source)+len(c.A)+len(c.B) {
			return c
		}
	}
}

func shrinkField(field *[]byte, keep func() bool) {
	for size := len(*field); size > 0; size /= 2 {
		for i := 0; i+size <= len(*field); {
			old := *field
			*field = slices.Concat(old[:i], old[i+size:])
			if !keep() {
				*field = old
				i += size
			}
		}
	}
}
