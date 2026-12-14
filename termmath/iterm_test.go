package termmath_test

import (
	"image"
	"strings"
	"testing"

	tm "github.com/gosuda/mendmark/termmath"
)

func TestLegacyOSCSize(t *testing.T) {
	legacy := inline
	legacy.Multipart = false
	c := tm.Detect(env, legacy)
	small, err := c.Encode(noise(480), image.Pt(60, 30), 0)
	if err != nil || !strings.HasPrefix(small.Graphics, "\x1b]1337;File=") || len(small.Graphics) >= 1<<20 {
		t.Fatalf("single OSC: %d bytes, %v", len(small.Graphics), err)
	}
	large := noise(520)
	rejectSize(t, c, large)
	multi, err := tm.Detect(env, inline).Encode(large, image.Pt(65, 33), 0)
	if err != nil || len(multi.Graphics) <= 1<<20 {
		t.Fatalf("multipart OSC: %d bytes, %v", len(multi.Graphics), err)
	}
}

func checkOSC(t *testing.T, part string, index, count int) {
	t.Helper()
	if strings.Count(part, "\a") != 1 || !strings.HasSuffix(part, "\a") {
		t.Fatal("expected one OSC per envelope")
	}
	switch index {
	case 0:
		if !strings.HasPrefix(part, "\x1b]1337;MultipartFile=") {
			t.Fatal("missing multipart header")
		}
	case count - 1:
		if part != "\x1b]1337;FileEnd\a" {
			t.Fatal("missing multipart terminator")
		}
	default:
		data, ok := strings.CutPrefix(strings.TrimSuffix(part, "\a"), "\x1b]1337;FilePart=")
		if !ok {
			t.Fatal("missing file part")
		}
		checkPayload(t, data)
	}
}
