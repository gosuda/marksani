package termmath

import (
	"fmt"
	"image"
	"strings"
)

func (c Capability) iterm(out *strings.Builder, payload string, cells image.Point) {
	options := fmt.Sprintf("inline=1;width=%d;height=%d;preserveAspectRatio=1", cells.X, cells.Y)
	if !c.multipart {
		if len(payload) < (1<<20)-128 {
			out.WriteString("\x1b]1337;File=" + options + ":" + payload + "\a")
		}
		return
	}
	out.WriteString("\x1b]1337;MultipartFile=" + options + "\a")
	for len(payload) > 0 {
		n := min(chunk, len(payload))
		out.WriteString("\x1b]1337;FilePart=" + payload[:n] + "\a")
		payload = payload[n:]
	}
	out.WriteString("\x1b]1337;FileEnd\a")
}
