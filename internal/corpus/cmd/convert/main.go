package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/gosuda/marksani/internal/corpus"
)

const directory = "testdata/corpus/"

var pin = regexp.MustCompile(`(?m)^(https://[^\n]+)\n([a-f0-9]{64})$`)

type example struct {
	Number   int    `json:"example"`
	Markdown string `json:"markdown"`
	HTML     string `json:"html"`
}

func main() {
	notice, err := os.ReadFile(directory + "NOTICE")
	if err != nil {
		log.Fatal(err)
	}
	pins := pin.FindAllStringSubmatch(string(notice), -1)
	if len(pins) != 2 {
		log.Fatal("expected two source pins in NOTICE")
	}
	for i, family := range []string{"commonmark", "gfm"} {
		data, err := download(pins[i][1], pins[i][2])
		if err != nil {
			log.Fatal(err)
		}
		rows, err := generate(family, pins[i][1], data)
		if err != nil {
			log.Fatal(err)
		}
		if err := os.WriteFile(directory+family+".jsonl", rows, 0o600); err != nil {
			log.Fatal(err)
		}
	}
}

func download(url, digest string) ([]byte, error) {
	client := http.Client{Timeout: 30 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", url, err)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	closeErr := resp.Body.Close()
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	if closeErr != nil {
		return nil, fmt.Errorf("close %s: %w", url, closeErr)
	}
	if resp.StatusCode != http.StatusOK || fmt.Sprintf("%x", sha256.Sum256(data)) != digest {
		return nil, fmt.Errorf("%s: %s or unexpected SHA-256", url, resp.Status)
	}
	return data, nil
}

func generate(family, url string, data []byte) ([]byte, error) {
	var examples []example
	if family == "gfm" {
		examples = gfm(string(data))
	} else if err := json.Unmarshal(data, &examples); err != nil {
		return nil, fmt.Errorf("parse examples: %w", err)
	}
	var output bytes.Buffer
	for _, ex := range examples {
		id := fmt.Sprintf("%s-%d", family, ex.Number)
		answer := ex.HTML
		if family == "commonmark" {
			answer = protect(ex.Number, answer)
		}
		tree, err := convert(answer)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", id, err)
		}
		row := corpus.Case{ID: id, Source: fmt.Sprintf("%s#example-%d", url, ex.Number), License: "CC-BY-SA-4.0", Markdown: ex.Markdown, HTML: &ex.HTML, Expected: tree}
		if err := json.MarshalWrite(&output, row); err != nil {
			return nil, fmt.Errorf("encode %s: %w", id, err)
		}
		output.WriteByte('\n')
	}
	return output.Bytes(), nil
}

func gfm(spec string) []example {
	fence := strings.Repeat("`", 32)
	var rows []example
	for i, part := range strings.Split(spec, "\n"+fence+" example")[1:] {
		label, body, _ := strings.Cut(part, "\n")
		switch label {
		case " table", " disabled", " strikethrough", " autolink":
		default:
			continue
		}
		body, _, _ = strings.Cut(body, fence+"\n")
		md, answer, _ := strings.Cut(body, "\n.\n")
		rows = append(rows, example{i + 1, strings.ReplaceAll(md, "→", "\t") + "\n", answer})
	}
	return rows
}
