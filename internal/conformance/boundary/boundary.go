// Package boundary judges where a commit scanner may seal a Markdown prefix.
//
// A cut is safe when no continuation can change the rendering of the bytes
// before it. The reference here never consults the scanner it judges: it reads
// the seen prefix as a complete document, extends it with the actual rest and
// with a fixed family of adversarial suffixes, and requires that no top-level
// block or link definition crosses the cut and that every block and definition
// before the cut renders the same. A wrong cut fails; too few cuts only raise
// the reported cost.
//
// A candidate implements Scanner. A test plugs the production scanner in with
// Register and runs TestTier1 and TestTier2; every other test here judges toy
// scanners, so the oracle itself is under test too. Failures are Witnesses
// that shrink and replay.
//
// MARKSANI_BOUNDARY_DEPTH sets the depth of both tiers, range 0 to
// maxTierDepth (6); unset means default depth 3 from tier_test.go, and
// set values used exactly. Exact session totals are 161539 at depth 3,
// 3138289 at depth 4, and 1051835164 at depth 6, pinned by
// TestTierSessionCounts. Depth 6 is run by no target because the
// measured depth 4 timings extrapolate to days and cache turnover
// grows faster than session count. Closing the gap needs an oracle
// sharing parse state across prefixes. Depth 4 Tier1 passes, but
// depth 4 Tier2 fails the production scanner, so no CI job runs
// depth 4.
package boundary

import (
	"bytes"
	"runtime"
	"slices"
	"sync"
)

// Scanner is a candidate commit scanner. Offsets count bytes from the start
// of the input and never repeat: an empty input yields none, a cut never
// passes the bytes fed so far, never splits a carriage return from the line
// feed after it, and EOF seals the rest.
type Scanner interface {
	// Feed delivers the next chunk and returns the offsets it makes final,
	// ascending.
	Feed(chunk []byte) ([]int, error)
	// Finish reports the offsets EOF makes final, ascending and ending with
	// the total length.
	Finish() ([]int, error)
}

// Reference returns a Scanner that commits at the Furthest safe cut of every
// feed. It is the oracle in the shape of a candidate and the baseline of the
// Ideal cost.
func Reference(o *Oracle) Scanner { return &reference{o: o} }

type reference struct {
	o       *Oracle
	source  []byte
	through int
}

func (r *reference) Feed(chunk []byte) ([]int, error) {
	r.source = append(r.source, chunk...)
	cut := r.o.Furthest(r.source)
	if cut <= r.through {
		return nil, nil
	}
	r.through = cut
	return []int{cut}, nil
}

func (r *reference) Finish() ([]int, error) {
	if r.through == len(r.source) {
		return nil, nil
	}
	r.through = len(r.source)
	return []int{r.through}, nil
}

// A Session is one document and how it is fed. A feed starts at byte i when
// Split[i%len(Split)]&1 is set; an empty Split is one feed.
type Session struct {
	Source []byte
	Split  []byte
}

// Whole returns a Session that feeds src in one feed.
func Whole(src []byte) Session { return Session{Source: src} }

// ByteByByte returns a Session that feeds src one byte at a time.
func ByteByByte(src []byte) Session { return Session{Source: src, Split: []byte{1}} }

// SplitAt returns a Session that feeds src in two feeds, the first n long.
func SplitAt(src []byte, n int) Session {
	split := make([]byte, len(src))
	split[n] = 1
	return Session{Source: src, Split: split}
}

// EverySplit returns every way to feed src: one feed, single bytes and each
// cut into two feeds.
func EverySplit(src []byte) []Session {
	sessions := []Session{Whole(src), ByteByByte(src)}
	for n := 1; n < len(src); n++ {
		sessions = append(sessions, SplitAt(src, n))
	}
	return sessions
}

// A Report sums one scanner over the sessions of a Check.
type Report struct {
	Sessions int
	Cuts     int
	// Cost sums, over every byte, the later bytes fed before a cut covered it.
	Cost int
	// Ideal is the Cost of a scanner that always commits at the furthest safe
	// cut, or negative when Check did not measure it.
	Ideal int
	// Worst is the Cost of a scanner that commits only at EOF.
	Worst    int
	Failures []Witness
}

func (r *Report) add(other Report) {
	r.Sessions += other.Sessions
	r.Cuts += other.Cuts
	r.Cost += other.Cost
	r.Ideal += other.Ideal
	r.Worst += other.Worst
	r.Failures = append(r.Failures, other.Failures...)
}

// CheckOptions selects how Check judges cuts.
type CheckOptions struct {
	// Adversarial extends each seen prefix by the suffix family, not only by
	// the rest of the document.
	Adversarial bool
	// Ideal measures the Cost of a scanner that always commits at the furthest
	// safe cut.
	Ideal bool
}

// Check feeds every session to a fresh scanner and judges every cut it
// reports, once at its first claim. Sessions that share a source should be
// adjacent, since Check shares their Schedule.
func (o *Oracle) Check(new func() Scanner, sessions []Session, options CheckOptions) Report {
	groups := make([][]Session, 0, len(sessions))
	for start := 0; start < len(sessions); {
		end := start + 1
		for end < len(sessions) && bytes.Equal(sessions[end].Source, sessions[start].Source) {
			end++
		}
		groups = append(groups, sessions[start:end])
		start = end
	}
	reports := make([]Report, len(groups))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), len(groups)) {
		workers.Go(func() {
			for i := range jobs {
				reports[i] = o.group(new, groups[i], options)
			}
		})
	}
	for i := range groups {
		jobs <- i
	}
	close(jobs)
	workers.Wait()
	var total Report
	for _, rep := range reports {
		total.add(rep)
	}
	if !options.Ideal {
		total.Ideal = -1
	}
	return total
}

func (o *Oracle) group(new func() Scanner, sessions []Session, options CheckOptions) Report {
	var schedule []int
	if options.Ideal {
		schedule = o.Schedule(sessions[0].Source)
	}
	results := make([]result, len(sessions))
	for i := range sessions {
		results[i] = o.run(new, sessions[i], options)
	}
	return o.tally(sessions, results, schedule)
}

func (o *Oracle) tally(sessions []Session, results []result, schedule []int) Report {
	rep := Report{Sessions: len(sessions)}
	for i, r := range results {
		rep.Cuts += r.cuts
		rep.Cost += r.cost
		rep.Worst += costOf(sessions[i], onlyAtEOF(len(sessions[i].Source)))
		if schedule != nil {
			rep.Ideal += costOf(sessions[i], func(seen int) int { return schedule[seen] })
		}
		for _, w := range r.failures {
			w.Source, w.Split = sessions[i].Source, sessions[i].Split
			rep.Failures = append(rep.Failures, w)
		}
	}
	return rep
}

type result struct {
	cuts     int
	cost     int
	failures []Witness
}

func (o *Oracle) run(new func() Scanner, s Session, options CheckOptions) result {
	extend := restOnly
	if options.Adversarial {
		extend = o.extended
	}
	d := o.drive(new, s, extend, nil)
	return result{d.cuts, d.cost, d.failures}
}

type drive struct {
	o        *Oracle
	source   []byte
	extend   func(source []byte, seen int) []suffix
	want     *Witness
	trials   map[int]*lookahead
	known    map[int]bool
	through  int
	cuts     int
	cost     int
	failures []Witness
	matched  *Witness
}

func restOnly(source []byte, seen int) []suffix {
	return []suffix{{restName, source[seen:]}}
}

func (o *Oracle) drive(new func() Scanner, s Session, extend func([]byte, int) []suffix, want *Witness) *drive {
	d := &drive{o: o, source: s.Source, extend: extend, want: want, trials: map[int]*lookahead{}, known: map[int]bool{}}
	sc := new()
	visitFeeds(s, func(chunk []byte, seen int) {
		if d.halted() {
			return
		}
		cuts, err := sc.Feed(chunk)
		d.deliver(cuts, seen, err)
	})
	if d.halted() {
		return d
	}
	cuts, err := sc.Finish()
	d.deliver(cuts, len(s.Source), err)
	if !d.halted() && d.through < len(s.Source) {
		d.fail(Witness{Reason: reasonUnsealed}, len(s.Source), d.through)
	}
	d.charge(len(s.Source), len(s.Source))
	return d
}

func (d *drive) halted() bool {
	return d.matched != nil || d.want == nil && len(d.failures) > 0
}

func (d *drive) deliver(cuts []int, seen int, err error) {
	if err != nil {
		d.fail(Witness{Reason: reasonScanner, Detail: err.Error()}, seen, 0)
		return
	}
	for _, cut := range cuts {
		d.cuts++
		if !d.accepts(cut, seen) {
			return
		}
		d.charge(cut, seen)
	}
}

func (d *drive) accepts(cut, seen int) bool {
	switch {
	case cut <= d.through:
		d.fail(Witness{Reason: reasonOrder}, seen, cut)
		return false
	case cut > seen:
		d.fail(Witness{Reason: reasonOutside}, seen, cut)
		return false
	case cut < len(d.source) && d.source[cut-1] == '\r' && d.source[cut] == '\n':
		d.fail(Witness{Reason: reasonCR, Suffix: seenName, Detail: "carriage return and line feed"}, seen, cut)
		return false
	}
	return d.judged(cut, seen)
}

func (d *drive) judged(cut, seen int) bool {
	if seen == len(d.source) && cut == seen || d.known[cut] {
		return true
	}
	d.known[cut] = true
	look := d.at(seen)
	w := look.refute(cut)
	if w == nil {
		return true
	}
	d.fail(*w, seen, cut)
	return d.want != nil
}

func (d *drive) at(seen int) *lookahead {
	if look, ok := d.trials[seen]; ok {
		return look
	}
	suffixes := d.extend(d.source, seen)
	look := d.o.lookahead(d.source[:seen], suffixes)
	d.trials[seen] = look
	return look
}

func (d *drive) fail(w Witness, seen, cut int) {
	if d.want != nil && w.signature() != d.want.signature() {
		return
	}
	w.Seen, w.Cut = seen, cut
	if d.want != nil {
		d.matched = &w
		return
	}
	d.failures = append(d.failures, w)
}

func (d *drive) charge(cut, seen int) {
	d.cost += heldBytes(d.through, cut, seen)
	d.through = max(d.through, cut)
}

func heldBytes(sealed, cut, seen int) int {
	n := max(cut-sealed, 0)
	return n*seen - (sealed+1+cut)*n/2
}

func costOf(s Session, through func(seen int) int) int {
	cost, sealed := 0, 0
	visitFeeds(s, func(_ []byte, seen int) {
		cost += heldBytes(sealed, through(seen), seen)
		sealed = max(sealed, through(seen))
	})
	return cost
}

func onlyAtEOF(n int) func(seen int) int {
	return func(seen int) int {
		if seen == n {
			return n
		}
		return 0
	}
}

func visitFeeds(s Session, visit func(chunk []byte, seen int)) {
	n := len(s.Source)
	if len(s.Split) == 0 {
		visit(s.Source, n)
		return
	}
	start := 0
	for seen := 1; seen < n; seen++ {
		if s.Split[seen%len(s.Split)]&1 != 0 {
			visit(s.Source[start:seen], seen)
			start = seen
		}
	}
	visit(s.Source[start:], n)
}

// A Candidate is a scanner under judgment and the name its failures carry.
type Candidate struct {
	Name string
	New  func() Scanner
}

var registry struct {
	sync.Mutex
	list []Candidate
}

// Register adds a scanner to TestTier1 and TestTier2.
func Register(c Candidate) {
	registry.Lock()
	defer registry.Unlock()
	registry.list = append(registry.list, c)
}

func registered() []Candidate {
	registry.Lock()
	defer registry.Unlock()
	return slices.Clone(registry.list)
}

func (o *Oracle) strategy(name string) func([]byte, int) []suffix {
	if name == restName {
		return restOnly
	}
	return func(source []byte, seen int) []suffix { return o.family(source[:seen], name) }
}
