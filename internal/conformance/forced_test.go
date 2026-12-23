package conformance_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/gosuda/marksani"
)

const independentRegionLimit = 65536

func forcedSchedule(src []byte) (int, int) {
	firstEnd := independentRegionLimit
	for firstEnd > 0 && firstEnd < len(src) && src[firstEnd]&0xC0 == 0x80 {
		firstEnd--
	}
	idx := bytes.IndexByte(src[firstEnd:], '\n')
	return firstEnd, firstEnd + idx + 1
}

func forcedWant(src []byte, firstEnd, secondEnd int) []marksani.Block {
	headingStart := secondEnd + 1
	return []marksani.Block{
		{
			ID:   "oracle#0",
			Kind: marksani.Paragraph, Span: sp(0, firstEnd),
			Diagnostics: []marksani.Diagnostic{{Span: sp(0, firstEnd), Reason: marksani.ReasonRegionLimit}},
			Runs:        []marksani.Run{textRun(0, firstEnd, string(src[:firstEnd]))},
		},
		{
			ID:   fmt.Sprintf("oracle#%d", firstEnd),
			Kind: marksani.Literal, Span: sp(firstEnd, secondEnd),
			Diagnostics: []marksani.Diagnostic{{Span: sp(firstEnd, secondEnd), Reason: marksani.ReasonRegionLimit}},
			Runs: []marksani.Run{{
				Kind: marksani.Text, Span: sp(firstEnd, secondEnd), Text: string(src[firstEnd:secondEnd]),
				Reason: marksani.ReasonRegionLimit,
			}},
		},
		{
			ID:   fmt.Sprintf("oracle#%d", secondEnd),
			Kind: marksani.Trivia, Span: sp(secondEnd, headingStart),
		},
		{
			ID:   fmt.Sprintf("oracle#%d", headingStart),
			Kind: marksani.Heading, Span: sp(headingStart, len(src)), Level: 1,
			Runs: []marksani.Run{textRun(headingStart+2, len(src)-1, "after")},
		},
	}
}

func TestForcedCutAgainstIndependentSchedule(t *testing.T) {
	src := []byte(strings.Repeat("a", 70000) + "\n\n# after\n")
	firstEnd, secondEnd := forcedSchedule(src)
	want := canonicalString(forcedWant(src, firstEnd, secondEnd))
	chunksOf := func(size int) [][]byte {
		var chunks [][]byte
		for at := 0; at < len(src); at += size {
			chunks = append(chunks, src[at:min(at+size, len(src))])
		}
		return chunks
	}
	schedules := map[string][][]byte{
		"whole":       {src},
		"8k-chunks":   chunksOf(8192),
		"cut-before":  {src[:firstEnd-1], src[firstEnd-1:]},
		"cut-at":      {src[:firstEnd], src[firstEnd:]},
		"cut-after":   {src[:firstEnd+1], src[firstEnd+1:]},
		"single-byte": nil,
	}
	schedules["single-byte"] = singleByteChunks(src)
	for name, chunks := range schedules {
		t.Run(name, func(t *testing.T) {
			got, _ := runStream(t, src, chunks, oracleGeneration)
			if canonicalString(got) != want {
				t.Fatalf("forced-cut schedule %s differs from independent byte schedule\n got %s\nwant %s", name, canonicalString(got), want)
			}
		})
	}
	for _, cut := range []int{firstEnd - 1, firstEnd, firstEnd + 1} {
		got, _ := runStreamPreviewed(t, src, [][]byte{src[:cut], src[cut:]}, oracleGeneration)
		if canonicalString(got) != want {
			t.Fatalf("forced-cut previewed cut %d differs from independent byte schedule\n got %s\nwant %s", cut, canonicalString(got), want)
		}
	}
}
