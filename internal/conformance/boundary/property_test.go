package boundary

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

var noiseLines = []string{
	"", " ", "  ", "text", "---", "===", "-", "- a", "- - -", "1. a", "1) a", "10. a", ">", "> a", ">>", "> -",
	"```", "````", "~~~", "`x`", "<!-- a", "-->", "<pre>", "</pre>", "<div>", "<span>", "<?x", "]]>",
	"[a]: /u", `[a]: /u "t`, `"t"`, "[a]", "[a][]", "[x][a]", "![a]", `\[a]`, "| a | b |", "| --- | --- |", "|-|-|",
	"a | b", "    code", "\tcode", "# h", "***", "  x", "   x", "    x", "  - x", "  ---", "  >", "> ```", "> ---",
	"  [a]: /x", "> [a]: /x", "[a]:", ":/x", "]", `"`, "'", ")", "]:/x", "+ x", "* x", "~~a~~", "*a*",
}

var lineEndings = []string{"\n", "\r\n", "\r"}

type churn struct {
	rng     *rand.ChaCha8
	letters []byte
}

func newChurn() *churn {
	return &churn{rng: rand.NewChaCha8([32]byte{7, 7, 7}), letters: []byte("\n\r \t<>`~*_-+=[]()|!:\"'\\/#?$x é\xff\x00")}
}

func (c *churn) ending() string { return lineEndings[c.rng.Uint64()%uint64(len(lineEndings))] }

func (c *churn) line() string {
	if c.rng.Uint64()%3 != 0 {
		return noiseLines[c.rng.Uint64()%uint64(len(noiseLines))]
	}
	raw := make([]byte, c.rng.Uint64()%10)
	for i := range raw {
		raw[i] = c.letters[c.rng.Uint64()%uint64(len(c.letters))]
	}
	return string(raw)
}

func (c *churn) text(maxLines uint64) []byte {
	count := c.rng.Uint64()%maxLines + 1
	lines := make([]string, count)
	for i := range lines {
		lines[i] = c.line()
	}
	joined := strings.Join(lines, c.ending())
	if c.rng.Uint64()%4 == 0 {
		return []byte(joined)
	}
	return []byte(joined + c.ending())
}

func TestSafeCutsSurviveArbitraryContinuations(t *testing.T) {
	o := New(9)
	c := newChurn()
	for range 2500 {
		assertUnchanged(t, o, c.text(3), c.text(1))
	}
}

func assertUnchanged(t *testing.T, o *Oracle, prefix, continuation []byte) {
	t.Helper()
	furthest := o.Furthest(prefix)
	if furthest == 0 {
		return
	}
	frozen, extended := o.Model(prefix), o.Model(slices.Concat(prefix, continuation))
	for cut := 1; cut <= furthest; cut++ {
		if crossing(frozen, cut, "") == nil && (crossing(extended, cut, "") != nil || difference(frozen, extended, cut) != "") {
			t.Fatalf("cut %d of %q is called safe, but %q changes it: %v %s", cut, prefix, continuation, crossing(extended, cut, ""), difference(frozen, extended, cut))
		}
	}
}
