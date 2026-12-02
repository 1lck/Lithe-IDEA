package aiwindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

func wantProviderChanges(t *testing.T, source *fakeSource, want ...appliedProviderChange) {
	t.Helper()
	source.mu.Lock()
	defer source.mu.Unlock()
	if !reflect.DeepEqual(source.providerChanges, want) && !(len(source.providerChanges) == 0 && len(want) == 0) {
		t.Fatalf("provider changes = %+v, want %+v", source.providerChanges, want)
	}
}

// The requests go on the provider each agent configures, by its ID or name, with its models; a
// provider no agent configures is listed apart; together they hold every request of the 30 days.
func TestProvidersPagePutsTheRequestsOnTheConfiguredProviders(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageProviders)
	p := &m.providers
	if len(p.view.Agents) != 2 {
		t.Fatalf("%d agents report providers, want 2", len(p.view.Agents))
	}

	var summed uint64
	for _, agent := range p.view.Agents {
		for _, provider := range agent.Providers {
			usage, ok := p.usageOf(agent.Agent, provider)
			if !ok {
				continue
			}
			if len(usage.models) == 0 {
				t.Fatalf("%s's %s has requests but no models", agent.Agent, provider.ID)
			}
			summed += usage.summary.Calls
		}
	}
	if _, ok := p.usageOf(alphaKey, agents.ModelProvider{ID: "relay", Name: "Relay"}); ok {
		t.Fatal("a provider no request went to has requests")
	}
	byName := agents.ModelProvider{ID: "other-id", Name: "test-provider"}
	if _, ok := p.usageOf(betaKey, byName); !ok {
		t.Fatal("a provider the records name by its name has no requests")
	}

	unmatched := p.unmatchedUsage()
	if len(unmatched) != 1 || unmatched[0].summary.Key.Provider != "second-provider" || unmatched[0].summary.Split.Agent != alphaKey {
		t.Fatalf("unmatched requests = %+v, want Alpha's second-provider", unmatched)
	}
	summed += unmatched[0].summary.Calls
	calls, _ := callsSince(since(period30d, testNow))
	if summed != calls {
		t.Fatalf("the providers hold %d requests, want %d", summed, calls)
	}
}

// Adding a provider is checked as Core checks it before it is sent, names only the variable of
// the key, and is read back; an edit keeps the provider's switch.
func TestProviderDialogChecksAndWritesTheProvider(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageProviders)
	reads := source.providerReads

	m.openProvider(alphaKey, "")
	d := &m.providers.edit
	for _, test := range []struct {
		id, name, url, protocol, key, problem string
	}{
		{"bad id", "Gateway", "", "", "", "desktop.aiWindow.providers.problem.id"},
		{"test-provider", "Gateway", "", "", "", "desktop.aiWindow.providers.problem.idTaken"},
		{"gateway", "  ", "", "", "", "desktop.aiWindow.providers.problem.name"},
		{"gateway", "Gate\tway", "", "", "", "desktop.aiWindow.providers.problem.name"},
		{"gateway", "Gateway", "https://user@example.test", "", "", "desktop.aiWindow.providers.problem.baseUrl"},
		{"gateway", "Gateway", "https://example.test/v1?key=1", "", "", "desktop.aiWindow.providers.problem.baseUrl"},
		{"gateway", "Gateway", "ftp://example.test", "", "", "desktop.aiWindow.providers.problem.baseUrl"},
		{"gateway", "Gateway", "https://example.test", "chat completions", "", "desktop.aiWindow.providers.problem.protocol"},
		{"gateway", "Gateway", "https://example.test", "chat", "1KEY", "desktop.aiWindow.providers.problem.keyVariable"},
	} {
		d.id, d.name, d.baseURL, d.protocol, d.keyVariable = test.id, test.name, test.url, test.protocol, test.key
		m.saveProvider()
		if d.problem != test.problem || !d.open {
			t.Fatalf("%+v: problem %q, open %v", test, d.problem, d.open)
		}
	}
	wantProviderChanges(t, source)

	d.id, d.name, d.baseURL, d.protocol, d.keyVariable = " gateway ", "Gateway", "https://[::1]:8443/v1", "chat+v2", "GATEWAY_KEY"
	m.saveProvider()
	settle(t, m)
	if d.open || d.problem != "" {
		t.Fatalf("a valid provider left the dialog open with %q", d.problem)
	}
	add := agents.ProviderChange{Op: agents.ProviderOpAdd, Provider: &agents.ProviderInput{
		ID: "gateway", Name: "Gateway", BaseURL: "https://[::1]:8443/v1", Protocol: "chat+v2", KeyVariable: "GATEWAY_KEY",
	}}
	wantProviderChanges(t, source, appliedProviderChange{alphaKey, add})
	wantActions(t, log, "aiWindow.providers.addProvider")
	if source.providerReads != reads+1 || m.toaster.Len() != 1 {
		t.Fatalf("%d provider reads after the change and %d toasts, want %d and 1", source.providerReads, m.toaster.Len(), reads+1)
	}

	m.openProvider(alphaKey, "relay")
	if d.editing != "relay" || d.baseURL != "https://relay.example.test" || d.enabled == nil || *d.enabled {
		t.Fatalf("the edit of relay opened on %+v", *d)
	}
	d.name = "Relay 2"
	m.saveProvider()
	settle(t, m)
	off := false
	update := agents.ProviderChange{Op: agents.ProviderOpUpdate, Provider: &agents.ProviderInput{
		ID: "relay", Name: "Relay 2", BaseURL: "https://relay.example.test", Protocol: "chat", Enabled: &off,
	}}
	wantProviderChanges(t, source, appliedProviderChange{alphaKey, add}, appliedProviderChange{alphaKey, update})
}

// A removal asks first; the switch, the model, the provider and the profile each write one change.
// A refusal shows its code over the page and the page reads the providers again.
func TestProvidersPageWritesEachChangeAndShowsRefusals(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageProviders)

	m.askRemoveProvider(alphaKey, "relay", "Relay")
	if !m.library.confirm.open {
		t.Fatal("removing a provider did not ask first")
	}
	wantProviderChanges(t, source)
	m.library.confirm.run()
	settle(t, m)

	m.setProviderEnabled(alphaKey, "relay", true)
	settle(t, m)

	m.openValue(alphaKey, agents.ProviderOpSetModel)
	if m.providers.pick.value != "test-model-large" {
		t.Fatalf("the model dialog opened on %q", m.providers.pick.value)
	}
	m.providers.pick.value = " "
	m.saveValue()
	if m.providers.pick.problem != "desktop.aiWindow.providers.problem.model" {
		t.Fatalf("an empty model gave %q", m.providers.pick.problem)
	}
	m.providers.pick.value = "test-model-small"
	m.saveValue()
	settle(t, m)

	m.openValue(alphaKey, agents.ProviderOpSetCurrent)
	m.providers.pick.value = "default-provider"
	m.saveValue()
	settle(t, m)

	m.openValue(alphaKey, agents.ProviderOpSetProfile)
	if m.providers.pick.value != "fast" {
		t.Fatalf("the profile dialog opened on %q", m.providers.pick.value)
	}
	m.providers.pick.value = "review"
	m.saveValue()
	settle(t, m)

	on := true
	wantProviderChanges(t, source,
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpRemove, ID: "relay"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetEnabled, ID: "relay", Enabled: &on}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetModel, Model: "test-model-small"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetCurrent, ID: "default-provider"}},
		appliedProviderChange{alphaKey, agents.ProviderChange{Op: agents.ProviderOpSetProfile, Name: "review"}},
	)
	wantActions(t, log, "aiWindow.providers.removeProvider", "aiWindow.providers.setProviderEnabled",
		"aiWindow.providers.setModel", "aiWindow.providers.setProvider", "aiWindow.providers.setProfile")

	reads := source.providerReads
	source.fail["ApplyProviders"] = &core.Error{Command: "agentProviders.apply", Code: core.CodeInvalidRequest,
		Details: "agentProviders.overridden", Message: "private detail"}
	m.openValue(betaKey, agents.ProviderOpSetModel)
	m.providers.pick.value = "test-model-large"
	m.saveValue()
	settle(t, m)
	if m.providers.notice != "agentProviders.overridden" || source.providerReads != reads+1 {
		t.Fatalf("a refusal left notice %q after %d reads", m.providers.notice, source.providerReads-reads)
	}
	if m.providers.busy(betaKey + "\x00" + agents.ProviderOpSetModel) {
		t.Fatal("a refused change is still marked busy")
	}
}

// A provider read that fails shows its code; an agent whose read failed or that is not granted
// keeps its place, and the other agents still show.
func TestProvidersPageShowsFailedReads(t *testing.T) {
	source := newFakeSource()
	source.fail["ReadProviders"] = &core.Error{Command: "agentProviders.read", Code: core.CodeProcessFailed, Message: "private detail"}
	m, _ := startedModel(t, source, PageProviders)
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
	w, _ := openScenario(t, i18n.English, false, PageProviders)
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

// The checks of a provider's fields follow Core's rules.
func TestProviderFieldChecks(t *testing.T) {
	for _, test := range []struct {
		check func(string) bool
		good  []string
		bad   []string
	}{
		{isProviderID, []string{"a", "test-provider", "a.b_c-1"}, []string{"", "a b", "a/b", string(make([]byte, 129))}},
		{isProtocol, []string{"chat", "chat+v2", "a.b_c-1"}, []string{"", "chat completions", "a/b"}},
		{isVariableName, []string{"KEY", "_KEY", "a1_B"}, []string{"", "1KEY", "KEY-1", "KEY NAME"}},
		{isValueName, []string{"Gateway", "模型 A", "a"}, []string{"", " a", "a ", "a\tb"}},
		{isEndpoint, []string{"https://example.test", "http://localhost:8080/v1", "https://[::1]/v1"},
			[]string{"", "example.test", "https://", "https://u:p@example.test", "https://example.test?a=1", "https://example.test/#a", "https://example.test/a b"}},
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
