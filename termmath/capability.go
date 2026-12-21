package termmath

import (
	"fmt"
	"image"
	"strconv"
	"strings"
)

type Protocol string

const (
	Unicode Protocol = ""
	Kitty   Protocol = "kitty"
	ITerm   Protocol = "iterm2"
	Sixel   Protocol = "sixel"
)

type Environment struct {
	Term, Program                                         string
	Foreground, Remote, Screen, Nested, Tmux, Passthrough bool
	Cell                                                  image.Point
	TmuxFrameBytes                                        int
}
type Responses struct {
	QueryID                      uint32
	Graphics, PrimaryDA          string
	Inline, Multipart, Scrolling bool
	SixelRaster                  image.Point
	SixelRegisters               int
}
type Capability struct {
	// Protocol reports the detected protocol. Changing it invalidates Encode.
	Protocol        Protocol
	detected        Protocol
	cell            image.Point
	tmux, multipart bool
	tmuxFrameBytes  int
	sixelRaster     image.Point
}

func Detect(env Environment, replies Responses) Capability {
	if !env.Foreground || !replies.Scrolling || env.Term == "dumb" || env.Term == "" || env.Cell.X <= 0 || env.Cell.Y <= 0 {
		return Capability{}
	}
	if !transport(env) {
		return Capability{}
	}
	protocol := choose(env, replies)
	return Capability{
		Protocol: protocol, detected: protocol, cell: env.Cell,
		tmux: env.Tmux, multipart: replies.Multipart,
		tmuxFrameBytes: env.TmuxFrameBytes, sixelRaster: replies.SixelRaster,
	}
}

func transport(env Environment) bool {
	if env.Screen || env.Nested {
		return false
	}
	if env.Tmux {
		return env.Passthrough && env.TmuxFrameBytes > 0
	}
	return !strings.HasPrefix(env.Term, "screen") && !strings.HasPrefix(env.Term, "tmux")
}

func choose(env Environment, r Responses) Protocol {
	if r.QueryID != 0 && r.Graphics == fmt.Sprintf("\x1b_Gi=%d;OK\x1b\\", r.QueryID) {
		return Kitty
	}
	if !env.Remote && env.Program == "iTerm.app" && r.Inline {
		return ITerm
	}
	if r.SixelRegisters >= paletteSize && min(r.SixelRaster.X, r.SixelRaster.Y) > 0 && sixelDA(r.PrimaryDA) {
		return Sixel
	}
	return Unicode
}

func sixelDA(reply string) bool {
	if len(reply) > 256 || !strings.HasPrefix(reply, "\x1b[?") || !strings.HasSuffix(reply, "c") {
		return false
	}
	found := false
	for i, field := range strings.Split(reply[3:len(reply)-1], ";") {
		n, err := strconv.ParseUint(field, 10, 16)
		if err != nil {
			return false
		}
		if i > 0 && n == 4 {
			found = true
		}
	}
	return found
}
