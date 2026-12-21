package main

import (
	"strings"
	"testing"
)

const downloads = `[
	{"version":"go1.29rc1","stable":false},
	{"version":"go1.27.9","stable":true},
	{"version":"go1.27.10","stable":true},
	{"version":"go1.27.11","stable":false},
	{"version":"go1.28rc2","stable":true},
	{"version":"go1.26.15","stable":true}
]`

func TestProposal(t *testing.T) {
	for _, tc := range []struct {
		pins []string
		want string
	}{
		{[]string{"1.27.9", "1.27.9", "1.27.9"}, "go1.27.10"},
		{[]string{"1.27.10", "1.27.9", "1.27.10"}, "go1.27.10"},
		{[]string{"1.27.10", "1.27.10", "1.27.10"}, ""},
	} {
		got, err := proposal(strings.NewReader(downloads), tc.pins)
		if got != tc.want || err != nil {
			t.Errorf("proposal for %q = %q, %v, want %q", tc.pins, got, err, tc.want)
		}
	}
}

func TestProposalFailsBeforeEditing(t *testing.T) {
	current := []string{"1.27.9", "1.27.9", "1.27.9"}
	for _, tc := range []struct {
		index string
		pins  []string
	}{
		{"", current},
		{"[]", current},
		{downloads + "truncated", current},
		{`[{"version":"go1.28rc2","stable":true}]`, current},
		{downloads, current[:2]},
		{downloads, []string{"1.27.9", "1.27.9", "1.28.0"}},
		{downloads, []string{"1.27.9", "", "1.27.9"}},
		{downloads, []string{"1.27.9", "1.27.9", "1.28rc1"}},
	} {
		got, err := proposal(strings.NewReader(tc.index), tc.pins)
		if got != "" || err == nil {
			t.Errorf("index %q and pins %q yielded %q, %v, want refusal", tc.index, tc.pins, got, err)
		}
	}
}
