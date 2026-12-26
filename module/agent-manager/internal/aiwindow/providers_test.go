package aiwindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

func wantProviderChanges(t *testing.T, source *fakeSource, want ...appliedProviderChange) {
	t.Helper()
	source.mu.Lock()
	defer source.mu.Unlock()
	if !reflect.DeepEqual(source.providerChanges, want) && !(len(source.providerChanges) == 0 && len(want) == 0) {
		t.Fatalf("provider changes = %+v, want %+v", source.providerChanges, want)
	}
}

// Agent value changes (model, provider, profile) validate inputs, send one change to Core, and
// report refusals without staying busy.
func TestAgentValueChangesAndRefusals(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageAgents)

	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, " "); problem != "desktop.aiWindow.providers.problem.model" {
		t.Fatalf("an empty model gave %q", problem)
	}
	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetModel, "test-model-small"); problem != "" {
		t.Fatalf("valid model refused with %q", problem)
	}
	settle(t, m)

	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetCurrent, "default-provider"); problem != "" {
		t.Fatalf("valid provider refused with %q", problem)
	}
	settle(t, m)

	if problem := m.setAgentValue(alphaKey, agents.ProviderOpSetProfile, "review"); problem != "" {
		t.Fatalf("valid profile refused with %q", problem)
	}
	settle(t, m)

	wantProviderChanges(t, source,
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "test-model-small"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetCurrent, ID: "default-provider"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetProfile, Name: "review"}},
	)
	wantActions(t, log, "aiWindow.providers.setModel", "aiWindow.providers.setProvider", "aiWindow.providers.setProfile")

	reads := source.providerReads
	source.fail["ApplyProviders"] = &core.Error{Command: "agentProviders.apply", Code: core.CodeInvalidRequest,
		Details: "agentProviders.overridden", Message: "private detail"}
	m.setAgentValue(betaKey, agents.ProviderOpSetModel, "test-model-large")
	settle(t, m)
	if m.providers.notice != "agentProviders.overridden" || source.providerReads != reads+1 {
		t.Fatalf("a refusal left notice %q after %d reads", m.providers.notice, source.providerReads-reads)
	}
	if m.providers.busy(betaKey + "\x00" + agents.ProviderOpSetModel) {
		t.Fatal("a refused change is still marked busy")
	}
}

// A provider read that fails shows its code; retrying recovers the agents snapshot.
func TestProvidersReadFailureRecoversOnRetry(t *testing.T) {
	source := newFakeSource()
	source.fail["ReadProviders"] = &core.Error{Command: "agentProviders.read", Code: core.CodeProcessFailed, Message: "private detail"}
	m, _ := startedModel(t, source, PageAgents)
	if m.providers.err == "" || m.providers.answered {
		t.Fatalf("a failed read left err %q, answered %v", m.providers.err, m.providers.answered)
	}
	delete(source.fail, "ReadProviders")
	m.loadProviders(true)
	settle(t, m)
	if m.providers.err != "" || len(m.providers.view.Agents) != 2 {
		t.Fatalf("the read again left err %q and %d agents", m.providers.err, len(m.providers.view.Agents))
	}
}

// Every layer a value comes from has words; a layer the window does not know, and a source the
// plugin left out, say nothing.
func TestSourceTextNamesEveryLayer(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageAgents)
	seen := map[string]bool{}
	for _, layer := range []string{agents.LayerUser, agents.LayerProfile, agents.LayerDefault, agents.LayerEnvironment} {
		text := w.sourceText(&agents.ValueSource{Layer: layer, Profile: "fast", Variable: "KEY"})
		if text == "" || seen[text] {
			t.Fatalf("layer %q reads %q", layer, text)
		}
		seen[text] = true
	}
	if w.sourceText(&agents.ValueSource{Layer: "someLaterLayer"}) != "" || w.sourceText(nil) != "" || w.sourceText(&agents.ValueSource{}) != "" {
		t.Fatal("an unknown layer or a source the plugin left out says something")
	}
}

// The checks of provider IDs and value names follow Core's rules.
func TestProviderFieldChecks(t *testing.T) {
	for _, test := range []struct {
		check func(string) bool
		good  []string
		bad   []string
	}{
		{isProviderID, []string{"a", "test-provider", "a.b_c-1"}, []string{"", "a b", "a/b", string(make([]byte, 129))}},
		{isValueName, []string{"Gateway", "模型 A", "a"}, []string{"", " a", "a ", "a\tb"}},
	} {
		for _, value := range test.good {
			if !test.check(value) {
				t.Errorf("%q refused", value)
			}
		}
		for _, value := range test.bad {
			if test.check(value) {
				t.Errorf("%q taken", value)
			}
		}
	}
}

// The library's filter goes to Core: the text once typing stops, the agent with its presence,
// and the order; the rows are Core's matches in their order.
func TestLibraryFilterReadsCoresMatches(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	l.filter.query = "  "
	m.typedLibraryQuery()
	settle(t, m)
	l.filter.query = "SEARCH"
	m.typedLibraryQuery()
	l.filter.query = "docs"
	m.typedLibraryQuery()
	settle(t, m)
	m.filterLibrary(alphaKey, agents.PresencePresent)
	settle(t, m)
	m.sortLibrary(agents.SortByAgents)
	settle(t, m)

	source.mu.Lock()
	queries := slices.Clone(source.libraryQueries)
	source.mu.Unlock()
	want := []agents.LibraryQuery{
		{},
		{},
		{Query: "docs"},
		{Query: "docs", Agent: alphaKey, Presence: agents.PresencePresent},
		{Query: "docs", Agent: alphaKey, Presence: agents.PresencePresent, Sort: agents.SortByAgents},
	}
	if !reflect.DeepEqual(queries, want) {
		t.Fatalf("library reads = %+v, want %+v", queries, want)
	}
	if !l.filtered() {
		t.Fatal("a filtered read shows every item")
	}
	shown := matched(l.view.Library.MCPServers, func(s agents.LibraryServer) string { return s.Name }, l.view.Matches.MCPServers, true)
	if len(shown) != len(l.view.Matches.MCPServers) {
		t.Fatalf("%d servers shown for %d matches", len(shown), len(l.view.Matches.MCPServers))
	}
	for i, server := range shown {
		if server.Name != l.view.Matches.MCPServers[i] {
			t.Fatalf("server %d is %q, want Core's %q", i, server.Name, l.view.Matches.MCPServers[i])
		}
	}

	m.clearLibraryFilter()
	settle(t, m)
	if l.libraryQuery() != (agents.LibraryQuery{Sort: agents.SortByAgents}) || len(l.view.Matches.MCPServers) != len(l.view.Library.MCPServers) {
		t.Fatalf("clearing the filter left %+v", l.libraryQuery())
	}
}
