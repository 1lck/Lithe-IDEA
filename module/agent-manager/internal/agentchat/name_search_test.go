package agentchat

import (
	"slices"
	"testing"
)

func TestSearchNames(t *testing.T) {
	names := []string{"GPT Mini", "Claude Opus 5", "Opus", "opus-4", "Octopus", "GLM"}
	for query, want := range map[string][]string{
		"opus":   {"Opus", "opus-4", "Claude Opus 5", "Octopus"},
		"co5":    {"Claude Opus 5"},
		"gm":     {"GPT Mini"},
		"clopus": {"Claude Opus 5"},
		"laude5": {"Claude Opus 5"},
		" glm ":  {"GLM"},
		"g":      {"GPT Mini", "GLM"},
		"sup":    nil,
		"opus 6": nil,
	} {
		var got []string
		for _, i := range searchNames(query, names) {
			got = append(got, names[i])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q finds %q, want %q", query, got, want)
		}
	}
}
