package ai

import (
	"maps"
	"slices"
	"testing"
)

func TestNewestModels(t *testing.T) {
	for _, test := range []struct{ ids, want []string }{
		{nil, nil},
		{[]string{"claude-sonnet-4-20250514", "claude-sonnet-4-5-20250929"}, []string{"claude-sonnet-4-5-20250929"}},
		{[]string{"gpt-4.1", "gpt-5", "gpt-5-mini", "openai/gpt-5"}, []string{"gpt-5", "gpt-5-mini", "openai/gpt-5"}},
		{[]string{"gpt-4o", "gpt-4o-2024-08-06"}, []string{"gpt-4o-2024-08-06"}},
		{[]string{"model-20250101", "model-latest", "model"}, []string{"model-latest"}},
		// Two names of one rank: always the same one, whatever the order of the list.
		{[]string{"a_1", "a-1"}, []string{"a-1"}},
		{[]string{"a-1", "a_1"}, []string{"a-1"}},
	} {
		got := slices.Sorted(maps.Keys(NewestModels(test.ids)))
		if !slices.Equal(got, test.want) {
			t.Errorf("NewestModels(%q) = %q, want %q", test.ids, got, test.want)
		}
	}
}
