package marksani

import (
	"bytes"
	"strings"
	"testing"

	"github.com/gosuda/marksani/internal/work"
)

func TestOrdinaryBlocksHealWithinTheRegionAllowance(t *testing.T) {
	for name, tc := range budgetCases() {
		t.Run(name, func(t *testing.T) {
			runBudget(t, tc)
		})
	}
}

type budgetCase struct {
	src     string
	regions uint64
	repairs int
}

func budgetCases() map[string]budgetCase {
	words := strings.Repeat("plain words with `code` and *emphasis* ", 100)
	shortWords := strings.Repeat("plain words with `code` and *emphasis* ", 20)
	return map[string]budgetCase{
		"paragraph":              {src: words + "**bold", regions: 1, repairs: 1},
		"heading":                {src: "# " + words + "**bold", regions: 1, repairs: 1},
		"quote":                  {src: "> " + strings.ReplaceAll(words, "and", "and\n> ") + "**bold", regions: 1, repairs: 1},
		"list item":              {src: "- " + words + "**bold", regions: 1, repairs: 1},
		"table cell":             {src: "| a |\n|---|\n| " + words + "**bold |", regions: 1, repairs: 1},
		"crlf":                   {src: strings.ReplaceAll(words, "and", "and\r\n") + "**bold", regions: 1, repairs: 1},
		"brackets":               {src: "array[i] and [citation needed] " + words + "**bold", regions: 1, repairs: 1},
		"reference":              {src: "[r] **bold\n\n[r]: https://example.org/", regions: 2, repairs: 1},
		"lists then paragraphs":  {src: strings.Repeat("- item\n\n"+shortWords+"**bold\n\n", 40), regions: 80, repairs: 40},
		"quotes then paragraphs": {src: strings.Repeat("> q\n\n"+shortWords+"**bold\n\n", 40), regions: 80, repairs: 40},
	}
}

func runBudget(t *testing.T, tc budgetCase) {
	steps, repairs := meterStream(t, tc.src)
	t.Logf("%d bytes, %d steps, %.1f per byte", len(tc.src), steps, float64(steps)/float64(len(tc.src)))
	limit := work.StepsPerByte*uint64(len(tc.src)) + work.BaseSteps*tc.regions
	if steps > limit {
		t.Errorf("%d steps exceed the %d allowed for %d regions", steps, limit, tc.regions)
	}
	if repairs != tc.repairs {
		t.Errorf("healed %d dangling emphases, want %d", repairs, tc.repairs)
	}
}

func meterStream(t *testing.T, src string) (steps uint64, repairs int) {
	var sealed []Block
	s := NewStream("g", bytes.NewReader([]byte(src)), func(p Patch) error {
		sealed = append(sealed, p.Sealed...)
		return nil
	}).(*stream)
	if err := s.Feed([]byte(src)); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(); err != nil {
		t.Fatal(err)
	}
	return s.scanner.Work(), healed(sealed)
}

func TestWorkAndRepairsGrowWithTheBytes(t *testing.T) {
	short := strings.Repeat("plain words with `code` and *emphasis* ", 4)
	units := map[string]string{
		"lists then paragraphs":    "- item\n\n" + short + "**bold\n\n",
		"quotes then paragraphs":   "> q\n\n" + short + "**bold\n\n",
		"cited lists and headings": "- see [r] **bold\n\n## Head [r]\n\n",
	}
	for name, unit := range units {
		t.Run(name, func(t *testing.T) {
			const definition = "[r]: https://example.org/\n"
			few := strings.Repeat(unit, 10) + definition
			many := strings.Repeat(unit, 80) + definition
			fewSteps, fewRepairs := meterStream(t, few)
			manySteps, manyRepairs := meterStream(t, many)
			if fewRepairs != 10 || manyRepairs != 80 {
				t.Errorf("healed %d of 10 and %d of 80 dangling emphases", fewRepairs, manyRepairs)
			}
			if manySteps*uint64(len(few))*20 > fewSteps*uint64(len(many))*21 {
				t.Errorf("steps per byte grew from %d/%d to %d/%d", fewSteps, len(few), manySteps, len(many))
			}
		})
	}
}

func healed(blocks []Block) int {
	count := 0
	for _, b := range blocks {
		for _, r := range b.Runs {
			if r.Reason == ReasonUnclosedEmphasis && r.Text == "bold" {
				count++
			}
		}
		count += healed(b.Children)
	}
	return count
}
