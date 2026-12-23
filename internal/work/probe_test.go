package work_test

import (
	"io"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gosuda/marksani"
)

const maxSlope = 1.25

const (
	slopeRounds   = 25
	previewRounds = 15
	previewChunk  = 1024
)

const (
	scannerTakeCost = 1
	scannerLineCost = 7
)

type countedSource struct {
	data       []byte
	read       int64
	outOfRange int
}

func (s *countedSource) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 || off >= int64(len(s.data)) {
		s.outOfRange++
		return 0, io.EOF
	}
	n := copy(p, s.data[off:])
	s.read += int64(n)
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

type outcome struct {
	readBytes  int64
	outOfRange int
	alloc      uint64
	elapsed    time.Duration
	patches    int
	sealed     int
	through    int
	limits     map[marksani.Reason]int
	view       []marksani.Block
}

var limitReasons = []marksani.Reason{
	marksani.ReasonStepLimit,
	marksani.ReasonRegionLimit,
	marksani.ReasonPreviewLimit,
	marksani.ReasonDepthLimit,
	marksani.ReasonNodeLimit,
	marksani.ReasonColumnLimit,
	marksani.ReasonCellLimit,
	marksani.ReasonDiagnosticLimit,
	marksani.ReasonDefinitionLimit,
	marksani.ReasonSourceLimit,
}

func collectLimits(blocks []marksani.Block, into map[marksani.Reason]int) {
	for _, block := range blocks {
		for _, diagnostic := range block.Diagnostics {
			if slices.Contains(limitReasons, diagnostic.Reason) {
				into[diagnostic.Reason]++
			}
		}
		collectLimits(block.Children, into)
	}
}

type runner func([]byte) (outcome, error)

func runWhole(src []byte) (outcome, error) {
	source := &countedSource{data: src}
	out := outcome{limits: map[marksani.Reason]int{}}
	sink := func(patch marksani.Patch) error {
		out.patches++
		out.sealed += len(patch.Sealed)
		out.through = patch.Through
		out.view = append(out.view, patch.Sealed...)
		return nil
	}
	stream := marksani.NewStream("probe", source, sink)
	if err := stream.Feed(src); err != nil {
		return out, err
	}
	if err := stream.Preview(); err != nil {
		return out, err
	}
	if err := stream.Finish(); err != nil {
		return out, err
	}
	collectLimits(out.view, out.limits)
	out.readBytes = source.read
	out.outOfRange = source.outOfRange
	return out, nil
}

func runChunkedPreview(src []byte) (outcome, error) {
	source := &countedSource{data: src}
	out := outcome{limits: map[marksani.Reason]int{}}
	sink := func(patch marksani.Patch) error {
		out.patches++
		out.sealed += len(patch.Sealed)
		out.through = patch.Through
		out.view = append(out.view, patch.Sealed...)
		return nil
	}
	stream := marksani.NewStream("probe", source, sink)
	for start := 0; start < len(src); start += previewChunk {
		end := min(start+previewChunk, len(src))
		if err := stream.Feed(src[start:end]); err != nil {
			return out, err
		}
		if err := stream.Preview(); err != nil {
			return out, err
		}
	}
	if err := stream.Finish(); err != nil {
		return out, err
	}
	collectLimits(out.view, out.limits)
	out.readBytes = source.read
	out.outOfRange = source.outOfRange
	return out, nil
}

func measure(src []byte, run runner) (outcome, error) {
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	prev := debug.SetGCPercent(-1)
	start := time.Now()
	out, err := run(src)
	out.elapsed = time.Since(start)
	debug.SetGCPercent(prev)
	runtime.ReadMemStats(&after)
	out.alloc = after.TotalAlloc - before.TotalAlloc
	return out, err
}

func medianDuration(values []time.Duration) time.Duration {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func medianUint64(values []uint64) uint64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func medianFloat64(values []float64) float64 {
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	return sorted[len(sorted)/2]
}

func medianPairedRatio(base, point *scalePoint) float64 {
	rounds := min(len(base.elapsedAll), len(point.elapsedAll))
	if rounds == 0 {
		return 0
	}
	ratios := make([]float64, 0, rounds)
	for i := range rounds {
		basePerByte := float64(base.elapsedAll[i]) / float64(base.bytes())
		pointPerByte := float64(point.elapsedAll[i]) / float64(point.bytes())
		ratios = append(ratios, pointPerByte/basePerByte)
	}
	return medianFloat64(ratios)
}

func checkPairedSlope(t *testing.T, path string, base, point *scalePoint) {
	t.Helper()
	ratio := medianPairedRatio(base, point)
	rounds := min(len(base.elapsedAll), len(point.elapsedAll))
	t.Logf("%s: median paired elapsed per byte %.3fx from %dx to %dx (base median elapsed %s, point median elapsed %s, rounds %d)", path, ratio, base.scale, point.scale, base.elapsed, point.elapsed, rounds)
	if ratio <= 0 {
		t.Errorf("%s: median paired elapsed per byte nonpositive ratio %.2fx from %dx to %dx (base median elapsed %s, point median elapsed %s, rounds %d), limit %.2f",
			path, ratio, base.scale, point.scale, base.elapsed, point.elapsed, rounds, maxSlope)
		return
	}
	if ratio > maxSlope {
		t.Errorf("%s: median paired elapsed per byte grew %.2fx from %dx to %dx (base median elapsed %s, point median elapsed %s, rounds %d), limit %.2f",
			path, ratio, base.scale, point.scale, base.elapsed, point.elapsed, rounds, maxSlope)
	}
}

func projectedText(blocks []marksani.Block, into *strings.Builder) {
	for _, block := range blocks {
		for _, run := range block.Runs {
			into.WriteString(run.Text)
		}
		projectedText(block.Children, into)
	}
}

func checkTiling(t *testing.T, name string, scale int, fix fixture, out outcome) {
	t.Helper()
	pos := 0
	for _, block := range out.view {
		if block.Span.Start != pos {
			t.Errorf("%s %dx: sealed view gap or overlap at %d, block starts %d", name, scale, pos, block.Span.Start)
			return
		}
		pos = block.Span.End
	}
	if pos != len(fix.src) {
		t.Errorf("%s %dx: sealed view tiles %d bytes, want %d", name, scale, pos, len(fix.src))
	}
}

func checkContent(t *testing.T, name string, scale int, fix fixture, out outcome) {
	t.Helper()
	var text strings.Builder
	projectedText(out.view, &text)
	if got := strings.Count(text.String(), fix.marker); got != fix.want {
		t.Errorf("%s %dx: projected text has %d %q markers, want %d", name, scale, got, fix.marker, fix.want)
	}
}

func checkOutcome(t *testing.T, name string, point *scalePoint, out outcome) {
	t.Helper()
	if out.through != len(point.fix.src) {
		t.Errorf("%s %dx: final through %d, want %d", name, point.scale, out.through, len(point.fix.src))
	}
	if out.sealed == 0 {
		t.Errorf("%s %dx: no sealed blocks", name, point.scale)
	}
	if out.outOfRange != 0 {
		t.Errorf("%s %dx: %d source reads outside the retained input", name, point.scale, out.outOfRange)
	}
	for reason, count := range out.limits {
		t.Errorf("%s %dx: %d %q limits, fixture left its budget regime", name, point.scale, count, reason)
	}
	checkTiling(t, name, point.scale, point.fix, out)
	checkContent(t, name, point.scale, point.fix, out)
}

type fixture struct {
	src    []byte
	marker string
	want   int
}

type scalePoint struct {
	scale      int
	fix        fixture
	read       int64
	alloc      uint64
	elapsed    time.Duration
	first      outcome
	elapsedAll []time.Duration
	allocAll   []uint64
}

func (p *scalePoint) bytes() int { return len(p.fix.src) }

func measurePoint(t *testing.T, name string, point *scalePoint, run runner) {
	t.Helper()
	out, runErr := measure(point.fix.src, run)
	if runErr != nil {
		t.Fatalf("%s %dx: %v", name, point.scale, runErr)
	}
	checkOutcome(t, name, point, out)
	if point.first.patches == 0 {
		point.first = out
		point.read = out.readBytes
	} else if out.readBytes != point.read {
		t.Errorf("%s %dx: source bytes examined changed between runs: %d, want %d", name, point.scale, out.readBytes, point.read)
	}
	point.elapsedAll = append(point.elapsedAll, out.elapsed)
	point.allocAll = append(point.allocAll, out.alloc)
}

type slopeCheck struct {
	metric    string
	baseBytes int
	base      float64
	bytes     int
	value     float64
}

func checkSlope(t *testing.T, path string, check slopeCheck) {
	t.Helper()
	if check.base <= 0 || check.value <= 0 {
		t.Errorf("%s %s: nonpositive measurement base=%v value=%v", path, check.metric, check.base, check.value)
		return
	}
	ratio := (check.value / float64(check.bytes)) / (check.base / float64(check.baseBytes))
	if ratio > maxSlope {
		t.Errorf("%s: %s per byte grew %.2fx from 1x (base %v over %d bytes, now %v over %d bytes), limit %.2f",
			path, check.metric, ratio, check.base, check.baseBytes, check.value, check.bytes, maxSlope)
	}
}

func checkSlopes(t *testing.T, name string, points []*scalePoint) {
	t.Helper()
	base := points[0]
	for _, point := range points[1:] {
		checkSlope(t, name, slopeCheck{"source bytes examined", base.bytes(), float64(base.read), point.bytes(), float64(point.read)})
		checkSlope(t, name, slopeCheck{"allocated bytes", base.bytes(), float64(base.alloc), point.bytes(), float64(point.alloc)})
		checkPairedSlope(t, name, base, point)
	}
	checkPairedSlope(t, name+" 4x to 8x", points[len(points)-2], points[len(points)-1])
}

type pathSpec struct {
	name      string
	build     func(int) fixture
	run       runner
	rounds    int
	readBound float64
}

func probePath(t *testing.T, spec pathSpec) {
	t.Helper()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	prevProcs := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(prevProcs)
	var points []*scalePoint
	for _, scale := range []int{1, 2, 4, 8} {
		points = append(points, &scalePoint{scale: scale, fix: spec.build(scale)})
	}
	warmupPoints(t, spec, points)
	for range spec.rounds {
		for _, point := range points {
			measurePoint(t, spec.name, point, spec.run)
		}
	}
	for _, point := range points {
		finishPoint(t, spec, point)
	}
	checkSlopes(t, spec.name, points)
}

func warmupPoints(t *testing.T, spec pathSpec, points []*scalePoint) {
	t.Helper()
	for _, point := range points {
		for range 2 {
			if _, err := measure(point.fix.src, spec.run); err != nil {
				t.Fatalf("%s %dx warmup: %v", spec.name, point.scale, err)
			}
		}
	}
}

func finishPoint(t *testing.T, spec pathSpec, point *scalePoint) {
	t.Helper()
	point.alloc = medianUint64(point.allocAll)
	point.elapsed = medianDuration(point.elapsedAll)
	t.Logf("%s %dx: bytes=%d sourceRead=%d alloc=%d medianElapsed=%s patches=%d sealed=%d",
		spec.name, point.scale, point.bytes(), point.read, point.alloc, point.elapsed, point.first.patches, point.first.sealed)
	if spec.readBound > 0 && float64(point.read) > spec.readBound*float64(point.bytes()) {
		t.Errorf("%s %dx: source bytes examined %d exceed %.2f x input %d", spec.name, point.scale, point.read, spec.readBound, point.bytes())
	}
}

func stormFixture(scale int) fixture {
	unit := "*open **strong [label `code ~~strike "
	para := strings.Repeat(unit, 14*scale) + "\n\n"
	return fixture{src: []byte(strings.Repeat(para, 2)), marker: "open", want: 28 * scale}
}

func deepFixture(scale int) fixture {
	depth := min(2*scale, 14)
	var block strings.Builder
	for level := range depth {
		block.WriteString(strings.Repeat("  ", level))
		block.WriteString("- item ")
		block.WriteString(strings.Repeat("word ", 24))
		block.WriteString("\n")
	}
	return fixture{
		src:    []byte(strings.Repeat(block.String()+"\n", 8)),
		marker: "word",
		want:   8 * depth * 24,
	}
}

func tableFixture(scale int) fixture {
	cols := 24 * scale
	var b strings.Builder
	b.WriteString("|" + strings.Repeat("head|", cols) + "\n")
	b.WriteString("|" + strings.Repeat("---|", cols) + "\n")
	cells := 0
	for row := range 8 {
		rowCells := cols
		switch row % 3 {
		case 0:
			rowCells = cols * 3 / 4
		case 1:
			rowCells = cols + cols/4
		}
		text := "cell"
		if row%2 == 0 {
			text = "longer cell text"
		}
		cells += rowCells
		b.WriteString(strings.Repeat("|"+text, rowCells) + "|\n")
	}
	b.WriteString("\n")
	return fixture{src: []byte(b.String()), marker: "cell", want: cells}
}

func definitionFixture(scale int) fixture {
	var b strings.Builder
	b.WriteString(strings.Repeat("word ", 128*scale))
	b.WriteString("[ref] cited words\n\n[ref]: https://example.org/")
	b.WriteString(strings.Repeat("segment/", 16*scale))
	b.WriteString(" \"")
	b.WriteString(strings.Repeat("title ", 128*scale))
	b.WriteString("\"\n")
	return fixture{src: []byte(b.String()), marker: "word", want: 128*scale + 1}
}

func previewFixture(scale int) fixture {
	para := strings.Repeat("word ", 1200) + "\n\n"
	return fixture{src: []byte(strings.Repeat(para, 4*scale)), marker: "word", want: 4800 * scale}
}

func TestRealParserSlopes(t *testing.T) {
	specs := []pathSpec{
		{name: "delimiter storms", build: stormFixture, run: runWhole, rounds: slopeRounds},
		{name: "deep lists", build: deepFixture, run: runWhole, rounds: slopeRounds},
		{name: "wide ragged tables", build: tableFixture, run: runWhole, rounds: slopeRounds},
		{name: "long definitions", build: definitionFixture, run: runWhole, rounds: slopeRounds},
		{name: "repeated previews", build: previewFixture, run: runChunkedPreview, rounds: previewRounds, readBound: 3},
	}
	for _, spec := range specs {
		t.Run(spec.name, func(t *testing.T) {
			probePath(t, spec)
		})
	}
}

type citationCase struct {
	src       []byte
	destBytes int
	titleByte int
}

func citationOf(refs, segments, titleWords int) citationCase {
	dest := "https://example.org/" + strings.Repeat("segment/", segments)
	title := strings.Repeat("title ", titleWords)
	src := strings.Repeat("[ref] cited words ", refs) + "\n\n[ref]: " + dest + " \"" + title + "\"\n"
	return citationCase{src: []byte(src), destBytes: len(dest), titleByte: len(title)}
}

type stepHit struct {
	count  int
	kind   marksani.BlockKind
	region marksani.Span
}

func findStepLimit(blocks []marksani.Block) stepHit {
	hit := stepHit{}
	for _, block := range blocks {
		for _, diagnostic := range block.Diagnostics {
			if diagnostic.Reason == marksani.ReasonStepLimit {
				hit.count++
				hit.kind = block.Kind
				hit.region = block.Span
			}
		}
	}
	return hit
}

func runCitation(t *testing.T, cc citationCase) outcome {
	t.Helper()
	out, err := runWhole(cc.src)
	if err != nil {
		t.Fatalf("citation stream: %v", err)
	}
	fix := fixture{src: cc.src}
	checkTiling(t, "citation", 0, fix, out)
	return out
}

func TestGoldmarkPrechargeCharged(t *testing.T) {
	pass := citationOf(8, 48, 160)
	trip := citationOf(8, 64, 160)
	passOut := runCitation(t, pass)
	tripOut := runCitation(t, trip)
	if hit := findStepLimit(passOut.view); hit.count != 0 {
		t.Fatalf("pass fixture unexpectedly hit the step limit: %+v", hit)
	}
	hit := findStepLimit(tripOut.view)
	if hit.count != 1 || hit.kind != marksani.Literal {
		t.Fatalf("trip fixture: step-limit hits=%d kind=%s, want one literal region", hit.count, hit.kind)
	}
	regionBytes := hit.region.End - hit.region.Start
	delta := 8 * (trip.destBytes - pass.destBytes)
	allowance := marksani.BaseSteps + (marksani.StepsPerByte+marksani.CitationStepsPerByte)*regionBytes
	t.Logf("region=%d allowance=%d resolver bracket width=%d precharge swing=%d", regionBytes, allowance, delta, 2*marksani.CitationStepsPerByte*regionBytes)
	if delta >= 2*marksani.CitationStepsPerByte*regionBytes {
		t.Fatalf("bracket width %d not below the two-parse precharge swing", delta)
	}
}

func TestScannerChargeCharged(t *testing.T) {
	pass := citationOf(8, 48, 160)
	trip := citationOf(8, 52, 160)
	passOut := runCitation(t, pass)
	tripOut := runCitation(t, trip)
	if hit := findStepLimit(passOut.view); hit.count != 0 {
		t.Fatalf("pass fixture unexpectedly hit the step limit: %+v", hit)
	}
	hit := findStepLimit(tripOut.view)
	if hit.count != 1 || hit.kind != marksani.Literal {
		t.Fatalf("trip fixture: step-limit hits=%d kind=%s, want one literal region", hit.count, hit.kind)
	}
	regionBytes := hit.region.End - hit.region.Start
	delta := 8 * (trip.destBytes - pass.destBytes)
	scannerSwing := (scannerTakeCost + scannerLineCost) * regionBytes
	t.Logf("region=%d resolver bracket width=%d scanner swing=%d", regionBytes, delta, scannerSwing)
	if delta >= scannerSwing {
		t.Fatalf("bracket width %d not below the scanner charge swing %d", delta, scannerSwing)
	}
}

func checkPreviewTail(t *testing.T, tail []marksani.Block, wantBytes int) {
	t.Helper()
	pos := 0
	previewLimits := 0
	for _, block := range tail {
		if block.Span.Start != pos {
			t.Fatalf("preview tail gap at %d, block starts %d", pos, block.Span.Start)
		}
		pos = block.Span.End
		previewLimits += previewLimitCount(t, block, wantBytes)
	}
	if pos != wantBytes || previewLimits != 1 {
		t.Fatalf("preview tail tiles %d bytes with %d preview limits, want %d bytes and 1", pos, previewLimits, wantBytes)
	}
}

func previewLimitCount(t *testing.T, block marksani.Block, wantBytes int) int {
	t.Helper()
	count := 0
	for _, diagnostic := range block.Diagnostics {
		if diagnostic.Reason == marksani.ReasonPreviewLimit {
			count++
			want := marksani.Span{Start: marksani.MaxPreviewBytes, End: wantBytes}
			if block.Span != want || block.Kind != marksani.Literal {
				t.Fatalf("preview-limit block = %s %v, want literal %v", block.Kind, block.Span, want)
			}
		}
	}
	return count
}

func TestPreviewAllowance(t *testing.T) {
	src := []byte(strings.Repeat("word ", 1800))
	var tail []marksani.Block
	sink := func(patch marksani.Patch) error {
		if len(patch.Tail) != 0 {
			tail = patch.Tail
		}
		return nil
	}
	stream := marksani.NewStream("probe", &countedSource{data: src}, sink)
	if err := stream.Feed(src); err != nil {
		t.Fatalf("feed: %v", err)
	}
	if err := stream.Preview(); err != nil {
		t.Fatalf("preview: %v", err)
	}
	hit := findStepLimit(tail)
	if hit.count != 0 {
		t.Fatalf("preview tail unexpectedly hit the step limit: %+v", hit)
	}
	checkPreviewTail(t, tail, len(src))
}

func cellTableOf(cols, rows int) []byte {
	var b strings.Builder
	b.WriteString("|" + strings.Repeat("head|", cols) + "\n")
	b.WriteString("|" + strings.Repeat("---|", cols) + "\n")
	for range rows {
		b.WriteString("|" + strings.Repeat("cell|", cols) + "\n")
	}
	b.WriteString("\n")
	return []byte(b.String())
}

func countDiagnostics(blocks []marksani.Block, reason marksani.Reason) int {
	count := 0
	for _, block := range blocks {
		for _, diagnostic := range block.Diagnostics {
			if diagnostic.Reason == reason {
				count++
			}
		}
	}
	return count
}

func TestCellAllowance(t *testing.T) {
	const cols = 200
	const rows = 30
	src := cellTableOf(cols, rows)
	cells := (rows + 1) * cols
	if cells <= marksani.MaxCells || cols > marksani.MaxColumns {
		t.Fatalf("fixture cells=%d cols=%d, want cells over %d with cols at most %d", cells, cols, marksani.MaxCells, marksani.MaxColumns)
	}
	out, err := runWhole(src)
	if err != nil {
		t.Fatalf("cell stream: %v", err)
	}
	if len(out.view) != 1 || out.view[0].Kind != marksani.Literal {
		t.Fatalf("cell-limit view = %+v, want one literal block", out.view)
	}
	block := out.view[0]
	if block.Span.Start != 0 || block.Span.End != len(src) {
		t.Fatalf("cell-limit literal span=%v, want [0,%d)", block.Span, len(src))
	}
	if found := countDiagnostics(out.view, marksani.ReasonCellLimit); found != 1 {
		t.Fatalf("cell-limit diagnostics=%d, want 1", found)
	}
}
