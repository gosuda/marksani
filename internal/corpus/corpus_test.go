package corpus

import (
	"strings"
	"testing"
	"testing/fstest"
)

const valid = `{"id":"sample","source":"original","license":"Apache-2.0","markdown":"","expected":{"kind":"document"}}`

func TestRejectDuplicate(t *testing.T) {
	files := fstest.MapFS{"a.jsonl": {Data: []byte(valid)}, "b.jsonl": {Data: []byte(valid)}}
	if _, err := Load(files); err == nil || !strings.Contains(err.Error(), "b.jsonl:1") {
		t.Fatalf("duplicate must identify the second row: %v", err)
	}
}

func TestRejectUnknownKind(t *testing.T) {
	bad := strings.Replace(valid, `"document"`, `"document","children":[{"kind":"paragraph","children":[{"kind":"mystery"}]}]`, 1)
	if _, err := Load(fstest.MapFS{"a.jsonl": {Data: []byte(bad)}}); err == nil {
		t.Fatal("accepted unknown inline kind")
	}
}

func TestRejectMalformed(t *testing.T) {
	for _, bad := range []string{
		`{`, valid + valid, ``, strings.Replace(valid, `"markdown":"",`, "", 1),
		strings.Replace(valid, `"source"`, `"sourc"`, 1),
		strings.Replace(valid, "original", "mislabelled", 1),
		strings.Replace(valid, `"document"`, `"paragraph"`, 1),
		strings.Replace(valid, `"document"`, `"document","children":[{"kind":"text","text":"x"}]`, 1),
		strings.Replace(valid, `"document"`, `"document","children":[{"kind":"code_block"}]`, 1),
		strings.Replace(valid, `"document"`, `"document","children":[{"kind":"paragraph","children":[{"kind":"link"}]}]`, 1),
		strings.Replace(valid, `"source"`, `"rule":"H2","confidence":"low","source"`, 1),
		strings.Replace(valid, `"source"`, `"rule":"H2","confidence":"high","role":"heal","source"`, 1),
	} {
		data := valid + "\n" + strings.Replace(bad, "sample", "other", 1) + "\n"
		if _, err := Load(fstest.MapFS{"a.jsonl": {Data: []byte(data)}}); err == nil || !strings.Contains(err.Error(), "a.jsonl:2") {
			t.Errorf("malformed row %q: %v", bad, err)
		}
	}
}
