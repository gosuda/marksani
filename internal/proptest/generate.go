// Copyright 2026 The Marksani Authors
// SPDX-License-Identifier: Apache-2.0

package proptest

import (
	"bytes"
	"math/rand/v2"
	"strings"
	"testing"
)

func seeds(yield func(Case)) {
	rng := rand.NewChaCha8([32]byte{3, 4})
	for range 8 {
		src := markdown(rng)
		yield(Case{src, mask(rng, len(src), 4), mask(rng, len(src), 9)})
	}
	for _, s := range []string{
		"",
		"\x00\xff",
		"é\r\n***bold***\n```go\n雪\n```",
		"a\nb\nc",
		"$$\na+b\n$$\n\n| A | B |\n| `x|y` | $z+1",
		"Notes\r\n-\r\n\r\n> [port](/pa\n> \"title",
	} {
		yield(Case{[]byte(s), []byte{1}, []byte{0, 1}})
		for i := 1; i < len(s); i++ {
			mask := make([]byte, len(s))
			mask[i] = 1
			yield(Case{[]byte(s), mask, []byte{1}})
		}
	}
	for _, token := range []string{"> ", "*", "["} {
		for n := 8; n <= 2048; n *= 8 {
			yield(Case{bytes.Repeat([]byte(token), n), []byte{1}, nil})
		}
	}
}

func mask(rng *rand.ChaCha8, size int, stride uint64) []byte {
	m := make([]byte, size)
	for i := 1; i < size; i++ {
		if rng.Uint64()%stride == 0 {
			m[i] = 1
		}
	}
	return m
}

func markdown(rng *rand.ChaCha8) []byte {
	fence := strings.Repeat([]string{"`", "~"}[int(rng.Uint64()%2)], 3+int(rng.Uint64()%5))
	run := strings.Repeat("*", 1+int(rng.Uint64()%32))
	parts := []string{
		fence + "go\r\n雪\n" + fence + "\n",
		fence + "math\ny = x^2 + 1\n" + fence + "\n",
		run + "漢字" + run + "\r",
		"| a | b |\n| --- | --- |\r\n| `p|q` | `c\\|d` |\n",
		"$$\nu + v\n$$\n\nInline $x+7$ and \\(a-b\\).\n",
		"[雪][id]\n\n[id]: /path\r\n",
		"[link](a(b))\n\n- > 42 **km",
	}
	for i := range parts {
		j := rng.Uint64() % uint64(len(parts))
		parts[i], parts[j] = parts[j], parts[i]
	}
	return []byte(strings.Join(parts, "\n"))
}

func CheckProgress(t *testing.T, render Render, maxPending int) {
	t.Helper()
	for _, boundary := range []string{"text\n\n", "~~~\n雪\n~~~\n", "[later]\n\n"} {
		source := []byte(boundary + strings.Repeat("x", maxPending))
		cuts := make([]byte, len(source))
		if maxPending > 0 {
			cuts[len(boundary)] = 1
		}
		if err := Progress(maxPending)(render, Case{Source: source, A: cuts}); err != nil {
			t.Fatal(err)
		}
	}
}

func Check(t *testing.T, render Render, property Property) {
	t.Helper()
	check := func(c Case) {
		if err := property(render, c); err != nil {
			t.Fatalf("%v; reduced case: %#v", err, Shrink(property, render, c))
		}
	}
	seeds(check)
	rng := rand.NewChaCha8([32]byte{1, 2})
	for range 100 {
		raw := make([]byte, int(rng.Uint64()%128))
		for i := range raw {
			raw[i] = byte(rng.Uint64() & 255)
		}
		for _, src := range [][]byte{raw, markdown(rng)} {
			check(Case{src, mask(rng, len(src), 3), mask(rng, len(src), 11)})
		}
	}
}

func Fuzz(f *testing.F, render Render, properties ...Property) {
	seeds(func(c Case) { f.Add(c.Source, c.A, c.B) })
	f.Fuzz(func(t *testing.T, source, a, b []byte) {
		if len(source) > 4096 {
			t.Skip()
		}
		for _, p := range properties {
			if err := p(render, Case{source, a, b}); err != nil {
				t.Fatal(err)
			}
		}
	})
}
