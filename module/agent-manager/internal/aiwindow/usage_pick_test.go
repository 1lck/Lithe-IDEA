package aiwindow

import (
	"reflect"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// A click on a row of a list narrows the page to the group the row is, by the dimensions the list
// divides by and no others; a second click on it takes the narrowing off.
func TestUsageClickOnAGroupNarrowsAndCancels(t *testing.T) {
	key := agents.GroupKey{Agent: alphaKey, Model: "test-model-small", Provider: "test-provider", Purpose: "main"}
	for name, test := range map[string]struct {
		split usageSplit
		want  usageFilter
	}{
		"by model":              {splitModel, usageFilter{models: []string{"test-model-small"}}},
		"by provider":           {splitProvider, usageFilter{providers: []string{"test-provider"}}},
		"by model and provider": {splitModelProvider, usageFilter{models: []string{"test-model-small"}, providers: []string{"test-provider"}}},
		"by agent":              {splitAgent, usageFilter{agents: []string{alphaKey}}},
		"by purpose":            {splitPurpose, usageFilter{purposes: []string{"main"}}},
	} {
		m, _ := startedModel(t, newFakeSource(), PageUsage)
		m.toggleGroup(key, test.split)
		settle(t, m)
		if got := m.usage.filter; !reflect.DeepEqual(got, test.want) || !got.holds(key, test.split) {
			t.Fatalf("%s: filter = %+v, want %+v", name, got, test.want)
		}
		m.toggleGroup(key, test.split)
		settle(t, m)
		if !m.usage.filter.none() {
			t.Fatalf("%s: a second click left %+v", name, m.usage.filter)
		}
	}
}

// A click changes only the dimensions of its group: the other parts of the filter stay, and a click
// on another group of the list moves the narrowing to it.
func TestUsageClickOnAGroupKeepsTheRestOfTheFilter(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageUsage)
	m.setFilter(usageFilter{providers: []string{"test-provider"}, outcome: outcomeSucceeded, search: "atlas"})
	settle(t, m)
	small, large := agents.GroupKey{Model: "test-model-small"}, agents.GroupKey{Model: "test-model-large"}
	m.toggleGroup(small, splitModel)
	settle(t, m)
	m.toggleGroup(large, splitModel)
	settle(t, m)
	want := usageFilter{models: []string{"test-model-large"}, providers: []string{"test-provider"}, outcome: outcomeSucceeded, search: "atlas"}
	if got := m.usage.filter; !reflect.DeepEqual(got, want) {
		t.Fatalf("filter = %+v, want %+v", got, want)
	}
	// The read that follows has the whole filter, and the cards and the list are for it.
	stats := source.statsQueries[len(source.statsQueries)-1]
	if !reflect.DeepEqual(stats.Models, []string{"test-model-large"}) || !reflect.DeepEqual(stats.Providers, []string{"test-provider"}) || stats.Search != "atlas" {
		t.Fatalf("stats query = %+v", stats)
	}
	m.toggleGroup(large, splitModel)
	settle(t, m)
	if got := m.usage.filter; len(got.models) != 0 || !reflect.DeepEqual(got.providers, []string{"test-provider"}) || got.outcome != outcomeSucceeded {
		t.Fatalf("after cancelling: %+v", got)
	}
}

// A model with a menu of several chosen is narrowed to the one clicked, and a click on it again
// takes the models off, which is what "cancel" means for the row that is the only one kept.
func TestUsageClickOnAModelAmongSeveralKeepsOnlyThatOne(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageUsage)
	m.setFilter(usageFilter{models: []string{"test-model-small", "test-model-large"}})
	settle(t, m)
	key := agents.GroupKey{Model: "test-model-small"}
	if m.usage.filter.holds(key, splitModel) {
		t.Fatal("two models chosen hold one of them alone")
	}
	m.toggleModel("test-model-small")
	settle(t, m)
	if !reflect.DeepEqual(m.usage.filter.models, []string{"test-model-small"}) || !m.usage.filter.keepsModel("test-model-small") {
		t.Fatalf("models = %v", m.usage.filter.models)
	}
	m.toggleModel("test-model-small")
	settle(t, m)
	if len(m.usage.filter.models) != 0 {
		t.Fatalf("models = %v", m.usage.filter.models)
	}
}

// A model that no request names is a group too: the empty name is a filter of its own, so its row can
// be clicked and cancelled like the others.
func TestUsageClickOnTheGroupWithNoModel(t *testing.T) {
	m, _ := startedModel(t, newFakeSource(), PageUsage)
	m.toggleGroup(agents.GroupKey{}, splitModel)
	if got := m.usage.filter.models; len(got) != 1 || got[0] != "" {
		t.Fatalf("models = %q", got)
	}
	m.toggleGroup(agents.GroupKey{}, splitModel)
	if len(m.usage.filter.models) != 0 {
		t.Fatalf("models = %q", m.usage.filter.models)
	}
}
