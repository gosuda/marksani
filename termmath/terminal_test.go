package termmath_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tm "github.com/gosuda/marksani/termmath"
)

func TestCrop(t *testing.T) {
	pic := image.NewRGBA(image.Rect(0, 0, 9, 17))
	p, err := tm.Detect(env, kitty).Encode(pic, image.Pt(2, 1), 3)
	if !errors.Is(err, tm.ErrSize) || p.Graphics != "" {
		t.Fatal("cropped image")
	}
}

func TestRoundTrip(t *testing.T) {
	src := image.NewRGBA(image.Rect(3, 5, 132, 72))
	levels := [...]byte{0, 51, 102, 153, 204, 255}
	var seed [32]byte
	for i := range src.Pix {
		if i%32 == 0 {
			seed = sha256.Sum256(seed[:])
		}
		src.Pix[i] = levels[seed[i%32]%6]
	}
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i] = 255
	}
	e := env
	e.Tmux = true
	e.Passthrough = true
	e.TmuxFrameBytes = 1 << 20
	for protocol, response := range map[tm.Protocol]tm.Responses{tm.Kitty: kitty, tm.ITerm: inline, tm.Sixel: sixel} {
		t.Run(string(protocol), func(t *testing.T) {
			roundTrip(t, src, e, response, protocol)
		})
	}
}

func roundTrip(t *testing.T, src *image.RGBA, e tm.Environment, response tm.Responses, protocol tm.Protocol) {
	cap := tm.Detect(e, response)
	placement, err := cap.Encode(src, image.Pt(17, 5), 7)
	if err != nil || len(placement.Rows) != 5 || cap.Protocol != protocol {
		t.Fatalf("placement: %v %v", cap, err)
	}
	for _, row := range placement.Rows {
		if row != strings.Repeat(" ", 17) {
			t.Fatal("reservation")
		}
	}
	wire := unwrap(t, placement.Graphics, protocol)
	var decoded image.Image
	if protocol == tm.Sixel {
		decoded = decodeSixel(t, wire, src.Rect.Size())
	} else {
		decoded = decodePNG(t, wire, image.Pt(17, 5))
	}
	dst := image.NewRGBA(image.Rect(0, 0, 129, 67))
	draw.Draw(dst, dst.Bounds(), decoded, image.Point{}, draw.Src)
	if !bytes.Equal(dst.Pix, src.Pix) {
		t.Fatal("pixel mismatch")
	}
}

func unwrapTmux(t *testing.T, s string) string {
	t.Helper()
	frame := regexp.MustCompile(`^\x1bPtmux;((?:[^\x1b]|\x1b\x1b)*)\x1b\\$`).FindStringSubmatch(s)
	if frame == nil {
		t.Fatal("expected one envelope to prevent a cursor reset mid-image")
	}
	return strings.ReplaceAll(frame[1], "\x1b\x1b", "\x1b")
}

func unwrap(t *testing.T, s string, protocol tm.Protocol) string {
	raw := unwrapTmux(t, s)
	if protocol == tm.Sixel {
		return requireSingleSixel(t, raw)
	}
	end := "\x1b\\"
	if protocol == tm.ITerm {
		end = "\a"
	}
	parts := strings.Split(strings.TrimSuffix(raw, end), end)
	if len(parts) < 2 || !strings.HasSuffix(raw, end) {
		t.Fatal("missing inner chunks or terminator")
	}
	for i, part := range parts {
		checkFrame(t, protocol, part+end, i, len(parts))
	}
	return raw
}

func requireSingleSixel(t *testing.T, raw string) string {
	if _, ok := strings.CutSuffix(raw, "\x1b\\"); !ok || len(raw) <= 4096 || strings.Count(raw, "\x1bP") != 1 {
		t.Fatal("expected a continuous sixel DCS")
	}
	return raw
}

func decodePNG(t *testing.T, s string, cells image.Point) image.Image {
	var payload strings.Builder
	if strings.HasPrefix(s, "\x1b_G") {
		if !strings.HasPrefix(s, "\x1b_Ga=T,f=100,t=d,i=7,p=7,c="+strconv.Itoa(cells.X)+",r="+strconv.Itoa(cells.Y)+",C=1,q=2,") {
			t.Fatal("kitty geometry")
		}
		for frame := range strings.SplitSeq(strings.TrimSuffix(s, "\x1b\\"), "\x1b\\") {
			_, part, _ := strings.Cut(frame, ";")
			payload.WriteString(part)
		}
	} else {
		decodeParts(t, s, &payload)
	}
	img, err := png.Decode(base64.NewDecoder(base64.StdEncoding, strings.NewReader(payload.String())))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func decodeParts(t *testing.T, s string, payload *strings.Builder) {
	if !strings.HasPrefix(s, "\x1b]1337;MultipartFile=inline=1;width=17;height=5;") || !strings.HasSuffix(s, "\x1b]1337;FileEnd\a") {
		t.Fatal("OSC framing")
	}
	for frame := range strings.SplitSeq(s, "\a") {
		if part, ok := strings.CutPrefix(frame, "\x1b]1337;FilePart="); ok {
			payload.WriteString(part)
		}
	}
}

func number(t *testing.T, s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func sixelBody(t *testing.T, s string, size image.Point) string {
	t.Helper()
	prefix := "\x1bP0;1;0q\"1;1;" + strconv.Itoa(size.X) + ";" + strconv.Itoa(size.Y)
	body, ok := strings.CutPrefix(s, prefix)
	body, ended := strings.CutSuffix(body, "\x1b\\")
	if !ok || !ended {
		t.Fatal("sixel framing")
	}
	return body
}

func decodeSixel(t *testing.T, s string, size image.Point) *image.RGBA {
	dst := image.NewRGBA(image.Rectangle{Max: size})
	body := sixelBody(t, s, size)
	tokens := regexp.MustCompile(`#[0-9]+(?:;2;[0-9]+;[0-9]+;[0-9]+)?|![0-9]+\?|.`)
	colors := map[string]color.RGBA{}
	var ink color.RGBA
	x, y := 0, 0
	for _, tok := range tokens.FindAllString(body, -1) {
		switch tok[0] {
		case '$':
			x = 0
		case '-':
			x = 0
			y += 6
		case '!':
			x += sixelGap(t, tok)
		case '#':
			fields := strings.Split(tok, ";")
			if len(fields) == 5 {
				colors[fields[0]] = color.RGBA{channel(t, fields[2]), channel(t, fields[3]), channel(t, fields[4]), 255}
			}
			ink = colors[fields[0]]
		default:
			paint(dst, image.Pt(x, y), tok[0]-63, ink)
			x++
		}
	}
	return dst
}

func sixelGap(t *testing.T, tok string) int {
	t.Helper()
	n := number(t, tok[1:len(tok)-1])
	if n < 1 || n > 255 {
		t.Fatalf("invalid sixel repeat count %d", n)
	}
	return n
}

func TestSparseSixel(t *testing.T) {
	parent := image.NewRGBA(image.Rect(0, 0, 530, 25))
	src := parent.SubImage(image.Rect(3, 5, 514, 22)).(*image.RGBA)
	// The middle band is empty. The last band contains only five rows.
	src.SetRGBA(3, 5, color.RGBA{R: 127, A: 127})
	src.SetRGBA(3+255, 5, color.RGBA{R: 128, A: 128})
	src.SetRGBA(3+256, 5+1, color.RGBA{G: 255, A: 255})
	src.SetRGBA(3+510, 5+5, color.RGBA{B: 255, A: 255})
	src.SetRGBA(3+510, 5+16, color.RGBA{R: 255, A: 255})
	want := image.NewRGBA(image.Rect(0, 0, 511, 17))
	want.SetRGBA(255, 0, color.RGBA{R: 255, A: 255})
	want.SetRGBA(256, 1, color.RGBA{G: 255, A: 255})
	want.SetRGBA(510, 5, color.RGBA{B: 255, A: 255})
	want.SetRGBA(510, 16, color.RGBA{R: 255, A: 255})

	for _, tmux := range []bool{false, true} {
		e := env
		e.Tmux, e.Passthrough, e.TmuxFrameBytes = tmux, tmux, 1<<20
		p, err := tm.Detect(e, sixel).Encode(src, image.Pt(64, 2), 0)
		blank := strings.Repeat(" ", 64)
		if err != nil || len(p.Rows) != 2 || p.Rows[0] != blank || p.Rows[1] != blank {
			t.Fatalf("tmux=%t reservation %q, %v", tmux, p.Rows, err)
		}
		wire := p.Graphics
		if tmux {
			wire = unwrapTmux(t, wire)
		}
		got := decodeSixel(t, wire, want.Rect.Size())
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("tmux=%t sparse sixel pixel mismatch", tmux)
		}
	}
}

func channel(t *testing.T, s string) byte {
	return [...]byte{0, 51, 102, 153, 204, 255}[number(t, s)/20]
}

func paint(dst *image.RGBA, at image.Point, bits byte, ink color.RGBA) {
	for i := range 6 {
		if bits&(1<<i) != 0 {
			dst.SetRGBA(at.X, at.Y+i, ink)
		}
	}
}
