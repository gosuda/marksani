package boundary

import (
	"fmt"
	"hash/maphash"
	"slices"
	"sort"
	"strings"
	"sync"
)

const (
	seenName = "the seen prefix"
	restName = "the rest of the document"

	reasonCross    = "block crosses the cut"
	reasonDefCross = "definition crosses the cut"
	reasonChanged  = "sealed rendering changes"
	reasonCR       = "cut waits for the byte after a carriage return"
	reasonOrder    = "cuts not ascending"
	reasonOutside  = "cut outside the fed bytes"
	reasonUnsealed = "EOF leaves bytes unsealed"
	reasonScanner  = "scanner error"

	cacheShards = 16
	cacheLimit  = 1 << 12
)

// A Witness is one wrong cut with everything needed to replay it.
type Witness struct {
	Source []byte
	Split  []byte
	Seen   int
	Cut    int
	Reason string
	Suffix string
	Detail string
}

// Error keeps the reason and the suffix before " at byte ", which is the
// signature Shrink keeps.
func (w Witness) Error() string {
	if w.Suffix == "" {
		return fmt.Sprintf("%s at byte %d", w.Reason, w.Cut)
	}
	return fmt.Sprintf("%s under %s at byte %d", w.Reason, w.Suffix, w.Cut)
}

// GoString returns source for an equal Witness, so a failing test prints a
// fixture with %#v.
func (w Witness) GoString() string {
	return fmt.Sprintf("boundary.Witness{Source: []byte(%q), Split: []byte(%q), Seen: %d, Cut: %d, Reason: %q, Suffix: %q, Detail: %q}",
		string(w.Source), string(w.Split), w.Seen, w.Cut, w.Reason, w.Suffix, w.Detail)
}

func (w Witness) signature() string {
	return w.Reason + " under " + w.Suffix
}

// An Oracle decides where a Markdown prefix may be committed. It parses with
// the pinned goldmark and the extensions of the main renderer, and is safe for
// concurrent use.
type Oracle struct {
	window   int
	seed     maphash.Seed
	shards   [cacheShards]cacheShard
	furthest [cacheShards]cutShard
}

type cacheShard struct {
	mu     sync.Mutex
	models map[string]Model
}

// cutShard caches Furthest cuts by prefix. Its entries clear wholesale
// at cacheLimit, the same policy as Model.
type cutShard struct {
	mu   sync.Mutex
	cuts map[string]int
}

// New returns an Oracle with the given forward reference window: a reference
// binds only to a definition whose extent ends at most window bytes after the
// reference's opening byte. Zero means unlimited.
func New(window int) *Oracle {
	o := &Oracle{window: window, seed: maphash.MakeSeed()}
	for i := range o.shards {
		o.shards[i].models = map[string]Model{}
		o.furthest[i].cuts = map[string]int{}
	}
	return o
}

func (o *Oracle) shard(src []byte) *cacheShard {
	return &o.shards[maphash.Bytes(o.seed, src)%cacheShards]
}

func (o *Oracle) Model(src []byte) Model {
	shard := o.shard(src)
	shard.mu.Lock()
	m, ok := shard.models[string(src)]
	shard.mu.Unlock()
	if ok {
		return m
	}
	m = interpret(src, o.window)
	shard.mu.Lock()
	defer shard.mu.Unlock()
	if len(shard.models) >= cacheLimit {
		shard.models = map[string]Model{}
	}
	shard.models[string(src)] = m
	return m
}

type lookahead struct {
	o        *Oracle
	prefix   []byte
	suffixes []suffix
	frozen   Model
	views    []Model
	loaded   []bool
}

func (o *Oracle) lookahead(prefix []byte, suffixes []suffix) *lookahead {
	return &lookahead{o: o, prefix: prefix, suffixes: suffixes, frozen: o.Model(prefix), views: make([]Model, len(suffixes)), loaded: make([]bool, len(suffixes))}
}

func (l *lookahead) view(i int) Model {
	if !l.loaded[i] {
		l.views[i] = l.frozen
		if len(l.suffixes[i].Bytes) > 0 {
			l.views[i] = l.o.Model(slices.Concat(l.prefix, l.suffixes[i].Bytes))
		}
		l.loaded[i] = true
	}
	return l.views[i]
}

func (l *lookahead) refuted(i, cut int) *Witness {
	if w := crossing(l.view(i), cut, l.suffixes[i].Name); w != nil {
		return w
	}
	if detail := difference(l.frozen, l.view(i), cut); detail != "" {
		return &Witness{Reason: reasonChanged, Suffix: l.suffixes[i].Name, Detail: detail}
	}
	return nil
}

func (l *lookahead) refute(cut int) *Witness {
	if w := misplaced(l.prefix, cut); w != nil {
		return w
	}
	for i := range l.suffixes {
		if w := l.refuted(i, cut); w != nil {
			return w
		}
	}
	return nil
}

func misplaced(prefix []byte, cut int) *Witness {
	switch {
	case cut < 0 || cut > len(prefix):
		return &Witness{Reason: reasonOutside, Suffix: seenName}
	case afterCarriageReturn(prefix, cut):
		return &Witness{Reason: reasonCR, Suffix: seenName}
	}
	return nil
}

// Refute returns why cut is unsafe after prefix was seen, or nil when every
// adversarial suffix leaves the bytes before it unchanged.
func (o *Oracle) Refute(prefix []byte, cut int) *Witness {
	return o.lookahead(prefix, o.family(prefix, "")).refute(cut)
}

// Refuters names every adversarial suffix that refutes cut after prefix was
// seen, the seen prefix itself first when a block already crosses the cut.
func (o *Oracle) Refuters(prefix []byte, cut int) []string {
	if w := misplaced(prefix, cut); w != nil {
		return []string{w.Suffix}
	}
	l := o.lookahead(prefix, o.family(prefix, ""))
	var names []string
	for i := range l.suffixes {
		if l.refuted(i, cut) != nil {
			names = append(names, l.suffixes[i].Name)
		}
	}
	return names
}

// Furthest returns the greatest cut of prefix that no continuation refutes.
// Furthest is a pure function of the prefix for a fixed window, so results
// are memoized by string(prefix).
func (o *Oracle) Furthest(prefix []byte) int {
	shard := &o.furthest[maphash.Bytes(o.seed, prefix)%cacheShards]
	shard.mu.Lock()
	if cut, ok := shard.cuts[string(prefix)]; ok {
		shard.mu.Unlock()
		return cut
	}
	shard.mu.Unlock()
	result := 0
	l := o.lookahead(prefix, o.family(prefix, ""))
	for cut := len(prefix); cut > 0; cut-- {
		if l.refute(cut) == nil {
			result = cut
			break
		}
	}
	shard.mu.Lock()
	defer shard.mu.Unlock()
	if len(shard.cuts) >= cacheLimit {
		shard.cuts = map[string]int{}
	}
	shard.cuts[string(prefix)] = result
	return result
}

// Schedule returns, for every length of a prefix of src, the Furthest cut of
// that prefix; the last entry seals everything, as EOF does.
func (o *Oracle) Schedule(src []byte) []int {
	schedule := make([]int, len(src)+1)
	for seen := 1; seen <= len(src); seen++ {
		schedule[seen] = o.Furthest(src[:seen])
	}
	schedule[len(src)] = len(src)
	return schedule
}

func afterCarriageReturn(prefix []byte, cut int) bool {
	return cut > 0 && prefix[cut-1] == '\r' && (cut == len(prefix) || prefix[cut] == '\n')
}

func crossing(m Model, cut int, name string) *Witness {
	for _, b := range m.Blocks {
		if b.Start < cut && cut < b.End {
			return &Witness{Reason: reasonCross, Suffix: name, Detail: fmt.Sprintf("[%d,%d) %s", b.Start, b.End, tag(b.HTML))}
		}
	}
	for _, d := range m.Definitions {
		if d.Start < cut && cut < d.End {
			return &Witness{Reason: reasonDefCross, Suffix: name, Detail: fmt.Sprintf("[%d,%d) %s", d.Start, d.End, d.Label)}
		}
	}
	return nil
}

func tag(html string) string {
	name, _, _ := strings.Cut(strings.TrimPrefix(html, "<"), ">")
	return name
}

func difference(frozen, extended Model, cut int) string {
	if detail := changedBlocks(frozen.Blocks, extended.Blocks, cut); detail != "" {
		return detail
	}
	return changedDefinitions(frozen.Definitions, extended.Definitions, cut)
}

func changedBlocks(frozen, extended []Block, cut int) string {
	n, other := sealedBlocks(frozen, cut), sealedBlocks(extended, cut)
	if n != other {
		return fmt.Sprintf("%d sealed blocks became %d", n, other)
	}
	for i := range n {
		if x, y := frozen[i], extended[i]; x != y {
			return fmt.Sprintf("block [%d,%d): %s became %s", x.Start, x.End, x.HTML, y.HTML)
		}
	}
	return ""
}

func sealedBlocks(blocks []Block, cut int) int {
	return sort.Search(len(blocks), func(i int) bool { return blocks[i].End > cut })
}

func changedDefinitions(frozen, extended []Definition, cut int) string {
	n, other := sealedDefinitions(frozen, cut), sealedDefinitions(extended, cut)
	if n != other {
		return fmt.Sprintf("%d sealed definitions became %d", n, other)
	}
	for i := range n {
		if x, y := frozen[i], extended[i]; x != y {
			return fmt.Sprintf("definition [%d,%d) %s became [%d,%d) %s", x.Start, x.End, x.Label, y.Start, y.End, y.Label)
		}
	}
	return ""
}

func sealedDefinitions(defs []Definition, cut int) int {
	return sort.Search(len(defs), func(i int) bool { return defs[i].End > cut })
}
