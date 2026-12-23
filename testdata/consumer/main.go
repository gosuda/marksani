package main

import (
	"bytes"
	"fmt"
	"io"
	"os"

	"github.com/gosuda/marksani"
)

func main() {
	if err := run(os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(out io.Writer) error {
	text := []byte("# Walk\n\nTake the **train**.\n")
	stream := marksani.NewStream("walk:1", bytes.NewReader(text), func(patch marksani.Patch) error {
		for _, block := range patch.Sealed {
			if _, err := fmt.Fprintln(out, block.ID, block.Kind, block.Span); err != nil {
				return err
			}
		}
		return nil
	})
	if err := stream.Feed(text); err != nil {
		return err
	}
	return stream.Finish()
}
