package conformance_test

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

func normalizeGeneration(text, generation string) string {
	return strings.ReplaceAll(text, generation+"#", "#")
}

func runBytes(blocks []marksani.Block) int {
	n := 0
	walkRuns(blocks, func(r marksani.Run) { n += len(r.Text) })
	return n
}

func livePatches(t *testing.T, src []byte, chunks []string) []marksani.Patch {
	t.Helper()
	var patches []marksani.Patch
	stream := marksani.NewStream("live-gen", bytes.NewReader(src), func(p marksani.Patch) error {
		patches = append(patches, p)
		return nil
	})
	for i, chunk := range chunks {
		if err := stream.Feed([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
		if i == len(chunks)-2 {
			if err := stream.Preview(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := stream.Finish(); err != nil {
		t.Fatal(err)
	}
	return patches
}

func appliedView(t *testing.T, generation string, patches []marksani.Patch) *clientView {
	t.Helper()
	view := &clientView{generation: generation}
	for _, p := range patches {
		if err := view.apply(p); err != nil {
			t.Fatalf("apply delivery: %v", err)
		}
	}
	return view
}

func resyncPatchesFor(t *testing.T, src []byte) []marksani.Patch {
	t.Helper()
	var patches []marksani.Patch
	stream := marksani.NewStream("resync-gen", bytes.NewReader(src), func(p marksani.Patch) error {
		patches = append(patches, p)
		return nil
	})
	if err := stream.Feed(src); err != nil {
		t.Fatal(err)
	}
	if err := stream.Finish(); err != nil {
		t.Fatal(err)
	}
	return patches
}

func resyncMeasurement(patches []marksani.Patch) (int, int) {
	blocks := 0
	runByteTotal := 0
	for _, p := range patches {
		blocks += len(p.Sealed) + len(p.Tail)
		runByteTotal += runBytes(slices.Concat(p.Sealed, p.Tail))
	}
	return blocks, runByteTotal
}

func checkResyncBounds(t *testing.T, src []byte, patches []marksani.Patch, control *clientView) {
	t.Helper()
	blocks, deliveredRunBytes := resyncMeasurement(patches)
	t.Logf("resync size: patches=%d blocks=%d runBytes=%d sourceBytes=%d", len(patches), blocks, deliveredRunBytes, len(src))
	if len(patches) > 2 {
		t.Fatalf("resync delivered %d patches for one chunk plus finish, want at most 2", len(patches))
	}
	if blocks > 2*len(control.sealed) {
		t.Fatalf("resync delivered %d blocks for a %d-block final view, want at most twice the final view", blocks, len(control.sealed))
	}
	if deliveredRunBytes > 3*len(src) {
		t.Fatalf("resync delivered %d run bytes for a %d byte source, want at most three times the source", deliveredRunBytes, len(src))
	}
}

func checkResyncFinal(t *testing.T, src []byte, patches []marksani.Patch, control, rebuilt *clientView) {
	t.Helper()
	if rebuilt.through != len(src) || !rebuilt.final || rebuilt.revision != uint64(len(patches)) {
		t.Fatalf("rebuilt view through=%d final=%v revision=%d patches=%d", rebuilt.through, rebuilt.final, rebuilt.revision, len(patches))
	}
	want := normalizeGeneration(canonicalString(control.sealed), "live-gen")
	got := normalizeGeneration(canonicalString(rebuilt.sealed), "resync-gen")
	if got != want {
		t.Fatalf("resync view differs from the live final view\n got %s\nwant %s", got, want)
	}
}

func checkStaleGeneration(t *testing.T, gapped *clientView, patches []marksani.Patch) {
	t.Helper()
	if err := gapped.apply(patches[0]); err == nil || !strings.Contains(err.Error(), "generation") {
		t.Fatalf("stale generation patch was not rejected: err=%v", err)
	}
}

func TestLiveLossDetectionAndResync(t *testing.T) {
	chunks := []string{"first\n\n", "second paragraph\n\n", "third\r\n\r\n", "tail **open"}
	src := []byte(strings.Join(chunks, ""))
	patches := livePatches(t, src, chunks)
	if len(patches) < 4 {
		t.Fatalf("live stream delivered %d patches, want at least 4 to lose one from the middle", len(patches))
	}
	control := appliedView(t, "live-gen", patches)
	gapped := &clientView{generation: "live-gen"}
	if err := gapped.apply(patches[0]); err != nil {
		t.Fatal(err)
	}
	before := gapped.revision
	if err := gapped.apply(patches[2]); err == nil || !strings.Contains(err.Error(), "base gap") {
		t.Fatalf("dropped patch was not detected as a base gap: err=%v", err)
	}
	if gapped.revision != before {
		t.Fatalf("rejected patch advanced the view revision %d to %d", before, gapped.revision)
	}
	if err := gapped.apply(patches[0]); err == nil {
		t.Fatalf("duplicated patch was accepted at revision %d", gapped.revision)
	}
	resynced := resyncPatchesFor(t, src)
	rebuilt := appliedView(t, "resync-gen", resynced)
	checkResyncBounds(t, src, resynced, control)
	checkResyncFinal(t, src, resynced, control, rebuilt)
	checkStaleGeneration(t, gapped, resynced)
}
