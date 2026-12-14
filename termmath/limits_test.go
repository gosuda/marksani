package termmath_test

import (
	"crypto/sha256"
	"errors"
	"image"
	"strings"
	"testing"

	tm "github.com/gosuda/mendmark/termmath"
)

func checkFrame(t *testing.T, protocol tm.Protocol, part string, index, count int) {
	t.Helper()
	if protocol == tm.Sixel {
		if len(part) == 0 || len(part) > 4096 {
			t.Fatalf("sixel chunk %d: %d bytes", index, len(part))
		}
		return
	}
	if protocol == tm.ITerm {
		checkOSC(t, part, index, count)
		return
	}
	header, data, ok := strings.Cut(strings.TrimSuffix(part, "\x1b\\"), ";")
	more := "m=1"
	if index == count-1 {
		more = "m=0"
	}
	if !ok || !strings.HasPrefix(header, "\x1b_G") || !strings.HasSuffix(header, more) {
		t.Fatalf("%s: invalid chunk %d", protocol, index)
	}
	checkPayload(t, data)
}

func checkPayload(t *testing.T, data string) {
	t.Helper()
	if len(data) > 4096 || len(data) == 0 || len(data)%4 != 0 || strings.ContainsAny(data, "\x1b\a") {
		t.Fatalf("invalid base64 chunk (%d bytes)", len(data))
	}
}

func rejectSize(t *testing.T, c tm.Capability, src *image.RGBA) {
	t.Helper()
	got, err := c.Encode(src, src.Bounds().Size(), 7)
	if !errors.Is(err, tm.ErrSize) || got.Graphics != "" || len(got.Rows) != 0 {
		t.Fatalf("%s %v: %v, %d bytes, %d rows", c.Protocol, src.Bounds(), err, len(got.Graphics), len(got.Rows))
	}
}

func TestPlacementLimits(t *testing.T) {
	for _, size := range []image.Point{image.Pt(16385, 1), image.Pt(1, 16385), image.Pt(2001, 1000), image.Pt(1, 4097)} {
		e := env
		if size.Y == 4097 {
			e.Cell.Y = 1
		}
		rejectSize(t, tm.Detect(e, kitty), image.NewRGBA(image.Rectangle{Max: size}))
	}
}

func noise(side int) *image.RGBA {
	src := image.NewRGBA(image.Rect(0, 0, side, side))
	var seed [32]byte
	for i := 0; i < len(src.Pix); i += len(seed) {
		seed = sha256.Sum256(seed[:])
		copy(src.Pix[i:], seed[:])
	}
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	return src
}

func TestGraphicsLimit(t *testing.T) {
	src := noise(1022)
	for protocol, response := range map[tm.Protocol]tm.Responses{tm.Kitty: kitty, tm.ITerm: inline, tm.Sixel: sixel} {
		t.Run(string(protocol), func(t *testing.T) {
			rejectSize(t, tm.Detect(env, response), src)
		})
	}
}
