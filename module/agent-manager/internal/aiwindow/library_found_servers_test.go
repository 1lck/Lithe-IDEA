package aiwindow

import (
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// The servers agents hold outside the library are grouped as Core groups them: the window takes the
// copies Core lists, leaves out one the read does not list, and imports from the agent Core names,
// or not at all when Core says the library cannot take the group in.
func TestFoundServersAreCoresGroups(t *testing.T) {
	source := &foundSource{fakeSource: newFakeSource()}
	source.library = threeAgentLibrary()
	source.servers = []agents.FoundServer{
		{Name: "notes", Variants: 1, Importable: true, ImportFrom: gammaKey, ValuesMissing: true,
			Copies: []agents.FoundServerCopy{{Agent: betaKey, Index: 1}, {Agent: gammaKey, Index: 2}, {Agent: alphaKey, Index: 40}}},
		{Name: "issue-tracker", Variants: 2, InLibrary: true, Reason: "agentLibrary.serverExists",
			Copies: []agents.FoundServerCopy{{Agent: betaKey, Index: 0, DiffersFromLibrary: true}, {Agent: "dev.lithe.test/none", Index: 0, Variant: 1}}},
	}
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	groups := l.foundServerGroups()
	if !slices.Equal(keysOf(groups), []string{"notes", "issue-tracker"}) {
		t.Fatalf("groups = %v", keysOf(groups))
	}
	notes := groups[0]
	if len(notes.holders) != 2 || notes.holders[0].agent.Agent != betaKey || notes.holders[1].agent.Agent != gammaKey ||
		notes.holders[1].server.Command != "notes-mcp" || notes.holders[1].copy.Index != 2 {
		t.Fatalf("notes = %+v", notes.holders)
	}
	if from, ok := l.serverImport(notes); !ok || from != (serverSource{gammaKey, "notes"}) {
		t.Fatalf("notes import = %+v, %v", from, ok)
	}
	tracker := groups[1]
	if len(tracker.holders) != 1 || !tracker.holders[0].copy.DiffersFromLibrary {
		t.Fatalf("issue-tracker = %+v", tracker.holders)
	}
	if _, ok := l.serverImport(tracker); ok {
		t.Fatal("a group Core cannot take in has an import")
	}
	if keys := l.importableKeys(libraryServers); !slices.Equal(keys, []string{"notes"}) {
		t.Fatalf("importable = %v", keys)
	}
}

// A server with environment variables or headers comes into the library like any other: Core
// copies it with their values, which the window never holds.
func TestAServerWithSecretsComesInThroughCore(t *testing.T) {
	source := newFakeSource()
	source.library = threeAgentLibrary()
	beta := &source.library.Agents[1]
	beta.MCPServers = append([]agents.AgentServer{{Name: "vault", Transport: "http", URL: "https://mcp.example.test/vault",
		HeaderNames: []string{"Authorization"}, Origin: agents.OriginUser}}, beta.MCPServers...)
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library

	var vault foundGroup[heldServer]
	for _, group := range l.foundServerGroups() {
		if group.key == "vault" {
			vault = group
		}
	}
	from, ok := l.serverImport(vault)
	if !ok || from != (serverSource{betaKey, "vault"}) {
		t.Fatalf("vault import = %+v, %v", from, ok)
	}
	m.bringServer(from.agent, from.name)
	settle(t, m)
	wantChanges(t, source, appliedChange{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "import", Name: "vault", Revision: "rev-1"}})
	wantActions(t, log, "aiWindow.library.mcpServers.bringIn")
	if len(log.failures) != 0 {
		t.Fatalf("failures = %v", log.failures)
	}
}

// A found server's row says what Core says of it: values an import would lack, how many versions
// its copies are in and which one each is, a copy that differs from the library's server of its
// name, and why the library cannot take a group in.
func TestFoundServerRowsSayWhatCoreSays(t *testing.T) {
	w, driver, _, _ := libraryWindow(t, libraryServers)
	source := &foundSource{fakeSource: w.model.opts.Source.(*fakeSource)}
	w.model.opts.Source = source
	source.servers = []agents.FoundServer{
		{Name: "notes", Variants: 2, Importable: true, ImportFrom: betaKey, ValuesMissing: true,
			Copies: []agents.FoundServerCopy{{Agent: betaKey, Index: 1}, {Agent: gammaKey, Index: 2, Variant: 1}}},
		{Name: "issue-tracker", Variants: 1, InLibrary: true, Reason: "agentLibrary.serverExists",
			Copies: []agents.FoundServerCopy{{Agent: betaKey, Index: 0, DiffersFromLibrary: true}}},
		{Name: "browser", Variants: 1, Reason: "agentLibrary.invalidLibrary",
			Copies: []agents.FoundServerCopy{{Agent: gammaKey, Index: 1}}},
	}
	w.model.refresh()
	settle(t, w.model)
	l := &w.model.library
	l.foundOpen[libraryServers] = true
	l.foundDetail[foundDetailKey(libraryServers, "notes")] = true
	l.foundDetail[foundDetailKey(libraryServers, "issue-tracker")] = true
	paint(t, driver)
	paint(t, driver)

	en := i18n.English
	for _, text := range []string{
		i18n.Shared(en, "desktop.aiWindow.library.servers.valuesMissing"),
		i18n.SharedFormat(en, "desktop.aiWindow.library.found.variants", map[string]string{"count": "2"}),
		i18n.SharedFormat(en, "desktop.aiWindow.library.found.variant", map[string]string{"number": "1"}),
		i18n.SharedFormat(en, "desktop.aiWindow.library.found.variant", map[string]string{"number": "2"}),
		i18n.Shared(en, "desktop.aiWindow.library.servers.nameTaken"),
		i18n.Shared(en, "desktop.aiWindow.library.servers.differsFromLibrary"),
		i18n.Shared(en, "desktop.aiWindow.library.found.notImportable"),
	} {
		if !paints(driver, text) {
			t.Fatalf("the found servers do not say %q", text)
		}
	}
	// The tag of a group Core refuses for another reason names the reason in its tooltip.
	if hits := hitsOf(driver, w.failureText("agentLibrary.invalidLibrary")); len(hits) != 1 {
		t.Fatalf("%d hits name the reason", len(hits))
	}
	if !reflect.DeepEqual(l.importableKeys(libraryServers), []string{"notes"}) {
		t.Fatalf("importable = %v", l.importableKeys(libraryServers))
	}
}

// Of an agent's copies of a server, the import is offered on the one Core takes from it: its own
// before one its CLI plugin brings.
func TestFoundServerOffersTheImportOnTheCopyCoreTakes(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	for _, group := range m.library.foundServerGroups() {
		if group.key != "browser" {
			continue
		}
		taken := importedCopies(group)
		var offered []string
		for i, held := range group.holders {
			if taken[i] {
				offered = append(offered, held.agent.Agent+" "+held.server.Origin)
			}
		}
		want := []string{alphaKey + " " + agents.OriginUser, betaKey + " " + agents.OriginUser, gammaKey + " " + agents.OriginUser}
		if !slices.Equal(offered, want) {
			t.Fatalf("offered on %v, want %v", offered, want)
		}
		return
	}
	t.Fatal("no group for browser")
}
