package termmath

import (
	"fmt"
	"image"
	"strings"
)

func (c Capability) kitty(out *strings.Builder, payload string, cells image.Point, id uint32) {
	header := fmt.Sprintf("a=T,f=100,t=d,i=%d,p=%d,c=%d,r=%d,C=1,q=2,", id, id, cells.X, cells.Y)
	for len(payload) > 0 {
		n := min(chunk, len(payload))
		more := "1"
		if n == len(payload) {
			more = "0"
		}
		out.WriteString("\x1b_G" + header + "m=" + more + ";" + payload[:n] + st)
		header = "q=2,"
		payload = payload[n:]
	}
}
