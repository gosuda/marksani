package termmath_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"regexp"
	"strings"
	"testing"

	tm "github.com/gosuda/mendmark/termmath"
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
	for protocol, response := range map[tm.Protocol]tm.Responses{tm.Kitty: kitty, tm.ITerm: inline} {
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
	decoded := decodePNG(t, wire)
	dst := image.NewRGBA(image.Rect(0, 0, 129, 67))
	draw.Draw(dst, dst.Bounds(), decoded, image.Point{}, draw.Src)
	if !bytes.Equal(dst.Pix, src.Pix) {
		t.Fatal("pixel mismatch")
	}
}

func unwrap(t *testing.T, s string, protocol tm.Protocol) string {
	var raw strings.Builder
	frames := regexp.MustCompile(`\x1bPtmux;((?:[^\x1b]|\x1b\x1b)*)\x1b\\`).FindAllStringSubmatch(s, -1)
	if len(frames) < 2 {
		t.Fatal("not chunked")
	}
	for i, frame := range frames {
		checkFrame(t, protocol, strings.ReplaceAll(frame[1], "\x1b\x1b", "\x1b"), i, len(frames))
		raw.WriteString(strings.ReplaceAll(frame[1], "\x1b\x1b", "\x1b"))
		s = strings.TrimPrefix(s, frame[0])
	}
	if s != "" {
		t.Fatal("malformed passthrough")
	}
	return raw.String()
}

func decodePNG(t *testing.T, s string) image.Image {
	var payload strings.Builder
	if strings.HasPrefix(s, "\x1b_G") {
		if !strings.HasPrefix(s, "\x1b_Ga=T,f=100,t=d,i=7,p=7,c=17,r=5,C=1,q=2,") {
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
