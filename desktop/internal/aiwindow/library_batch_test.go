package aiwindow

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// threeAgentModel is a started model on the Library page over the library of three agents.
func threeAgentModel(t *testing.T) (*Model, *fakeSource, *hostLog) {
	t.Helper()
	source := newFakeSource()
	source.library = threeAgentLibrary()
	m, log := startedModel(t, source, PageLibrary)
	return m, source, log
}

func keysOf[T any](groups []foundGroup[T]) []string {
	keys := make([]string, len(groups))
	for i, group := range groups {
		keys[i] = group.key
	}
	return keys
}

// An item that agents hold outside the library is one row however many agents hold it, however
// many configurations it is held in.
func TestLibraryFoundItemsAreOneGroupForAllTheAgentsThatHoldThem(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	l := &m.library

	servers := l.foundServerGroups()
	if want := []string{"browser", "files", "issue-tracker", "notes"}; !slices.Equal(keysOf(servers), want) {
		t.Fatalf("server groups = %v, want %v", keysOf(servers), want)
	}
	// Alpha holds two of "browser" (its CLI plugin's and its own), Beta and Gamma one each.
	if got := len(servers[0].holders); got != 4 {
		t.Fatalf("browser is held %d times, want 4", got)
	}
	holders := heldAgents(servers[0], func(held heldServer) agents.LibraryAgent { return held.agent })
	if len(holders) != 3 || holders[0].Agent != alphaKey || holders[1].Agent != betaKey || holders[2].Agent != gammaKey {
		t.Fatalf("browser is held by %+v", holders)
	}
	if got := len(servers[3].holders); got != 2 {
		t.Fatalf("notes is held %d times, want 2", got)
	}

	// The library takes the first copy without variables or headers; it already holds a server of
	// the name issue-tracker.
	browser, ok := l.serverImport(servers[0])
	if !ok || browser.Command != "browser-mcp" || browser.Origin != agents.OriginAgent {
		t.Fatalf("browser import = %+v, %v", browser, ok)
	}
	if _, ok := l.serverImport(servers[2]); ok {
		t.Fatal("issue-tracker is importable although the library holds the name")
	}
	if got := l.importableKeys(libraryServers); !slices.Equal(got, []string{"browser", "files", "notes"}) {
		t.Fatalf("importable servers = %v", got)
	}

	// Two agents that run one command on one event run one hook.
	hooks := l.foundHookGroups()
	if len(hooks) != 1 || len(hooks[0].holders) != 2 || hooks[0].holders[0].hook.Event != "Stop" {
		t.Fatalf("hook groups = %+v", hooks)
	}

	// The skill both Alpha and Gamma keep is one, a link and the provided skills are not importable.
	skills := l.foundSkillGroups()
	if want := []string{"team-style", "local-notes", "review"}; !slices.Equal(keysOf(skills), want) {
		t.Fatalf("skill groups = %v, want %v", keysOf(skills), want)
	}
	if got := len(skills[1].holders); got != 2 {
		t.Fatalf("local-notes is held %d times, want 2", got)
	}
	if got := l.importableKeys(librarySkills); !slices.Equal(got, []string{"local-notes"}) {
		t.Fatalf("importable skills = %v", got)
	}
	if skill, _ := l.skillImport(skills[1]); skill != (agents.SkillImport{Agent: alphaKey, Name: "local-notes"}) {
		t.Fatalf("local-notes import = %+v", skill)
	}
}

// The library takes no variables and no headers: a server that has some is not a group the library
// can take in, unless another agent holds a copy without.
func TestLibraryFoundServerWithSecretsIsNotImportable(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	l := &m.library
	beta := &l.view.Agents[1]
	beta.MCPServers = append([]agents.AgentServer{{Name: "vault", Transport: "http", URL: "https://mcp.example.test/vault", HeaderNames: []string{"Authorization"}}}, beta.MCPServers...)

	for _, group := range l.foundServerGroups() {
		if group.key != "vault" {
			continue
		}
		if _, ok := l.serverImport(group); ok {
			t.Fatal("a server with headers is importable")
		}
		group.holders = append(group.holders, heldServer{agent: l.view.Agents[2], server: agents.AgentServer{Name: "vault", Transport: "http", URL: "https://mcp.example.test/vault"}})
		if server, ok := l.serverImport(group); !ok || len(server.HeaderNames) != 0 {
			t.Fatalf("the copy without headers is not taken: %+v, %v", server, ok)
		}
		return
	}
	t.Fatal("no group for vault")
}

func TestLibraryImportFoundCopiesTheGroupsInOneSave(t *testing.T) {
	m, source, log := threeAgentModel(t)
	l := &m.library

	// Servers: the two selected, by their first importable copy, in one save of the library.
	l.setFoundPicked(libraryServers, "files", true)
	l.setFoundPicked(libraryServers, "notes", true)
	m.importFound(libraryServers, []string{"files", "notes"})
	if !l.busy("servers") || !l.busy("server:files") || l.pickCount(libraryServers) != 0 {
		t.Fatalf("busy %v, %d selected", l.pending, l.pickCount(libraryServers))
	}
	settle(t, m)
	if len(source.saves) != 1 || source.saves[0].revision != "rev-1" {
		t.Fatalf("saves = %+v", source.saves)
	}
	servers := source.saves[0].library.MCPServers
	if len(servers) != 5 || servers[3].Name != "files" || !reflect.DeepEqual(servers[3].Args, []string{"--root", testHome + "/work"}) ||
		servers[4].Name != "notes" || servers[4].Command != "notes-mcp" {
		t.Fatalf("saved servers = %+v", servers)
	}

	// Nil keys name every group the library can take in; the hook gets a new ID.
	m.importFound(libraryHooks, nil)
	settle(t, m)
	hooks := source.saves[1].library.Hooks
	if len(hooks) != 3 || hooks[2].ID != "hook-3" || hooks[2].Event != "Stop" || hooks[2].Command != "notify-send done" {
		t.Fatalf("saved hooks = %+v", hooks)
	}

	m.importFound(librarySkills, nil)
	settle(t, m)
	if want := []agents.SkillImport{{Agent: alphaKey, Name: "local-notes"}}; !reflect.DeepEqual(source.imports, want) {
		t.Fatalf("imports = %+v", source.imports)
	}
	wantActions(t, log, "aiWindow.library.batch.bringIn", "aiWindow.library.batch.bringIn", "aiWindow.library.batch.bringIn")
}

func TestLibraryImportFoundStopsWhenTheLibraryWouldOverflow(t *testing.T) {
	m, source, _ := threeAgentModel(t)
	l := &m.library
	for i := len(l.view.Library.MCPServers); i < maxLibraryItems-1; i++ {
		l.view.Library.MCPServers = append(l.view.Library.MCPServers, agents.LibraryServer{Name: "filler-" + string(rune('a'+i%26)) + string(rune('a'+i/26)), Transport: "http", URL: "https://x.test"})
	}
	m.importFound(libraryServers, nil)
	settle(t, m)
	if len(source.saves) != 0 || l.notice != "agentLibrary.invalidLibrary" {
		t.Fatalf("%d saves, notice %q", len(source.saves), l.notice)
	}
}

// The turn on and turn off buttons of the batch bar change every selected item for every agent of
// the scope that can take it and does not have it as asked.
func TestLibraryBatchTurnsSelectedItemsOnAndOffAcrossAgents(t *testing.T) {
	m, source, log := threeAgentModel(t)
	l := &m.library
	l.setPicked(libraryServers, "docs-search", true)
	l.setPicked(libraryServers, "issue-tracker", true)
	l.setPicked(libraryServers, "web-fetch", true)
	keys := l.pickedKeys(libraryServers)
	if !slices.Equal(keys, []string{"docs-search", "issue-tracker", "web-fetch"}) {
		t.Fatalf("picked = %v", keys)
	}

	// On: docs-search lacks Beta, issue-tracker lacks Alpha and Gamma (Beta holds another of the
	// name, which only its own switch replaces after asking), web-fetch lacks Gamma.
	items, changes := m.batchChanges(libraryServers, keys, true)
	put := func(name string) agents.LibraryChange {
		return agents.LibraryChange{Category: "mcpServers", Op: "put", Name: name}
	}
	wantOn := []agentChange{
		{betaKey, put("docs-search")},
		{alphaKey, put("issue-tracker")},
		{gammaKey, put("issue-tracker")},
		{gammaKey, put("web-fetch")},
	}
	if !reflect.DeepEqual(changes, wantOn) || !slices.Equal(items, []string{"server:docs-search", "server:issue-tracker", "server:web-fetch"}) {
		t.Fatalf("turn on = %+v for %v", changes, items)
	}

	// Off: the items an agent has, whichever it is.
	_, changes = m.batchChanges(libraryServers, keys, false)
	remove := func(name string) agents.LibraryChange {
		return agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name}
	}
	wantOff := []agentChange{
		{alphaKey, remove("docs-search")},
		{gammaKey, remove("docs-search")},
		{alphaKey, remove("web-fetch")},
		{betaKey, remove("web-fetch")},
	}
	if !reflect.DeepEqual(changes, wantOff) {
		t.Fatalf("turn off = %+v", changes)
	}

	// One agent only.
	l.pick.scope = betaKey
	_, changes = m.batchChanges(libraryServers, keys, true)
	if want := []agentChange{{betaKey, put("docs-search")}}; !reflect.DeepEqual(changes, want) {
		t.Fatalf("turn on in Beta = %+v", changes)
	}
	_, changes = m.batchChanges(libraryServers, keys, false)
	if want := []agentChange{{betaKey, remove("web-fetch")}}; !reflect.DeepEqual(changes, want) {
		t.Fatalf("turn off in Beta = %+v", changes)
	}

	l.pick.scope = ""
	m.batchApply(libraryServers, true)
	if !m.batchBusy(libraryServers) {
		t.Fatalf("not busy while the changes run: %v", l.pending)
	}
	settle(t, m)
	var applied []agentChange
	for _, change := range source.changes {
		applied = append(applied, agentChange{change.agent, change.change})
	}
	if !reflect.DeepEqual(applied, wantOn) {
		t.Fatalf("applied %+v, want %+v", applied, wantOn)
	}
	wantActions(t, log, "aiWindow.library.batch.apply")
	if m.toaster.Len() != 1 {
		t.Fatalf("%d toasts, want 1", m.toaster.Len())
	}
}

func TestLibraryBatchSkillsAndHooks(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	l := &m.library

	// Skills: release-notes is off in Beta only, triage in all three.
	_, changes := m.batchChanges(librarySkills, []string{"release-notes", "triage"}, true)
	link := func(name string) agents.LibraryChange {
		return agents.LibraryChange{Category: "skills", Op: "link", Name: name}
	}
	want := []agentChange{
		{betaKey, link("release-notes")},
		{alphaKey, link("triage")},
		{betaKey, link("triage")},
		{gammaKey, link("triage")},
	}
	if !reflect.DeepEqual(changes, want) {
		t.Fatalf("link = %+v", changes)
	}

	// Hooks: Beta cannot run hooks, so it has no switch and no change; turning a hook off carries
	// the hook's text, which is what the agent's file holds.
	_, changes = m.batchChanges(libraryHooks, []string{"hook-1", "hook-2"}, false)
	if len(changes) != 2 || changes[0].agent != alphaKey || changes[0].change.Op != "remove" || changes[0].change.Hook == nil ||
		changes[0].change.Hook.Command != "make fmt" || changes[1].agent != gammaKey || changes[1].change.Hook.Command != "scripts/guard.sh" {
		t.Fatalf("hooks off = %+v", changes)
	}
	_, changes = m.batchChanges(libraryHooks, []string{"hook-1", "hook-2"}, true)
	if len(changes) != 2 || changes[0] != (agentChange{gammaKey, agents.LibraryChange{Category: "hooks", Op: "put", ID: "hook-1"}}) ||
		changes[1] != (agentChange{alphaKey, agents.LibraryChange{Category: "hooks", Op: "put", ID: "hook-2"}}) {
		t.Fatalf("hooks on = %+v", changes)
	}

	// An agent whose files could not be read is left alone.
	l.view.Agents[0].ReadError = "agentLibrary.unreadable"
	_, changes = m.batchChanges(libraryServers, []string{"web-fetch"}, false)
	if len(changes) != 1 || changes[0].agent != betaKey {
		t.Fatalf("with Alpha unreadable: %+v", changes)
	}
}

func TestLibraryBatchRemoveTakesTheItemsOutOfTheAgentsThenSavesOnce(t *testing.T) {
	m, source, log := threeAgentModel(t)
	l := &m.library

	m.batchRemove(libraryServers, []string{"docs-search", "web-fetch"})
	if !l.busy("server:docs-search") || !l.busy("server:web-fetch") {
		t.Fatalf("busy %v", l.pending)
	}
	settle(t, m)
	remove := func(agent, name string) appliedChange {
		return appliedChange{agent, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: name}}
	}
	wantChanges(t, source, remove(alphaKey, "docs-search"), remove(gammaKey, "docs-search"), remove(alphaKey, "web-fetch"), remove(betaKey, "web-fetch"))
	if len(source.saves) != 1 || len(source.saves[0].library.MCPServers) != 1 || source.saves[0].library.MCPServers[0].Name != "issue-tracker" {
		t.Fatalf("saves = %+v", source.saves)
	}

	// Hooks: an ID the library does not hold is left out.
	source.changes = nil
	m.batchRemove(libraryHooks, []string{"hook-1", "hook-2", "hook-9"})
	settle(t, m)
	if len(source.changes) != 2 || source.changes[0].agent != alphaKey || source.changes[1].agent != gammaKey {
		t.Fatalf("hook changes = %+v", source.changes)
	}
	if len(source.saves) != 2 || len(source.saves[1].library.Hooks) != 0 {
		t.Fatalf("saves = %+v", source.saves)
	}

	m.batchRemove(librarySkills, []string{"release-notes", "triage"})
	settle(t, m)
	if !slices.Equal(source.removedSkills, []string{"release-notes", "triage"}) {
		t.Fatalf("removed skills = %v", source.removedSkills)
	}
	wantActions(t, log, "aiWindow.library.batch.remove", "aiWindow.library.batch.remove", "aiWindow.library.batch.remove")
}

// The first failure of a batch stops the rest, and the library read after it shows where each
// agent stands.
func TestLibraryBatchStopsAtTheFirstFailure(t *testing.T) {
	m, source, log := threeAgentModel(t)
	source.fail["ApplyLibrary"] = refusal("agentLibrary.fileChanged")
	m.library.setPicked(libraryServers, "docs-search", true)
	m.library.setPicked(libraryServers, "web-fetch", true)
	m.batchApply(libraryServers, true)
	settle(t, m)
	if len(source.changes) != 1 || m.library.notice != "agentLibrary.fileChanged" || len(m.library.pending) != 0 {
		t.Fatalf("%d changes, notice %q, busy %v", len(source.changes), m.library.notice, m.library.pending)
	}
	wantActions(t, log)
}

// What the user selected follows what the page shows: an item that goes, or that the filter hides,
// leaves the selection, and a row and a found group are never selected together.
func TestLibrarySelectionFollowsWhatThePageShows(t *testing.T) {
	m, source, _ := threeAgentModel(t)
	l := &m.library

	l.pickAll(libraryServers, true)
	if got := l.pickedKeys(libraryServers); !slices.Equal(got, []string{"docs-search", "issue-tracker", "web-fetch"}) {
		t.Fatalf("select all = %v", got)
	}
	l.pickAll(libraryServers, false)
	if l.pickCount(libraryServers) != 0 {
		t.Fatal("clearing left a selection")
	}

	l.setPicked(libraryServers, "docs-search", true)
	l.setPicked(librarySkills, "triage", true)
	l.setFoundPicked(libraryServers, "notes", true)
	if l.picked(libraryServers, "docs-search") || !l.foundPicked(libraryServers, "notes") || !l.picked(librarySkills, "triage") {
		t.Fatalf("pick = %+v", l.pick)
	}
	l.setPicked(libraryServers, "docs-search", true)
	if l.foundPicked(libraryServers, "notes") {
		t.Fatal("a row and a group of found items are selected together")
	}

	// The filter keeps the servers Beta has off; the selection keeps only what is shown.
	l.setPicked(libraryServers, "web-fetch", true)
	l.pick.scope = gammaKey
	m.filterLibrary(betaKey, agents.PresenceMissing)
	settle(t, m)
	if got := l.pickedKeys(libraryServers); !slices.Equal(got, []string{"docs-search"}) || l.picked(libraryServers, "web-fetch") {
		t.Fatalf("after the filter: picked %v, %v", got, l.pick.rows[libraryServers])
	}
	if !l.picked(librarySkills, "triage") {
		t.Fatal("the filter of the servers dropped a selected skill")
	}
	m.clearLibraryFilter()
	settle(t, m)

	// An agent that is gone leaves the scope.
	source.library.Agents = source.library.Agents[:2]
	m.refresh()
	settle(t, m)
	if l.pick.scope != "" {
		t.Fatalf("scope = %q", l.pick.scope)
	}
}

func TestLibraryNewServerGoesInTheAgentsTheUserTicked(t *testing.T) {
	m, source, _ := threeAgentModel(t)
	l := &m.library

	m.openServer("")
	if l.server.give != nil {
		t.Fatalf("a new dialog starts with ticks %v", l.server.give)
	}
	// Alpha takes it, Beta holds a server of the name (its own settings a put would replace), Gamma
	// is not ticked.
	l.server.name, l.server.command = "notes", "notes-mcp"
	l.server.give = map[string]bool{alphaKey: true, betaKey: true}
	m.saveServer()
	settle(t, m)
	if len(source.saves) != 1 || len(source.saves[0].library.MCPServers) != 4 {
		t.Fatalf("saves = %+v", source.saves)
	}
	wantChanges(t, source, appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "notes"}})

	// An agent whose files are not editable or could not be read is left out, though ticked.
	source.changes = nil
	l.view.Agents[1].Editable = false
	l.view.Agents[2].ReadError = "agentLibrary.unreadable"
	m.openServer("")
	l.server.name, l.server.command = "scratch", "scratch-mcp"
	l.server.give = map[string]bool{alphaKey: true, betaKey: true, gammaKey: true}
	if got := l.giveTargets("scratch"); !slices.Equal(got, []string{alphaKey}) {
		t.Fatalf("targets = %v", got)
	}

	// Editing a server does not give it to agents: its row's switches do.
	m.openServer("docs-search")
	l.server.give = map[string]bool{betaKey: true}
	m.saveServer()
	settle(t, m)
	for _, change := range source.changes {
		if change.agent == betaKey {
			t.Fatalf("an edited server was given to Beta: %+v", source.changes)
		}
	}
}

func TestLibraryServerNotSavedGivesNothing(t *testing.T) {
	m, source, _ := threeAgentModel(t)
	m.openServer("")
	m.library.server.name = "issue-tracker"
	m.library.server.command = "x"
	m.library.server.give = map[string]bool{alphaKey: true}
	m.saveServer()
	settle(t, m)
	if m.library.server.problem != "desktop.aiWindow.library.problem.nameTaken" || len(source.saves) != 0 || len(source.changes) != 0 {
		t.Fatalf("problem %q, %d saves, %d changes", m.library.server.problem, len(source.saves), len(source.changes))
	}
}

// A window that is asked to close with instructions not saved asks first, over the instructions;
// the close goes on only when the user says to drop them.
func TestLibraryCloseAsksWhileTheInstructionsAreNotSaved(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	l := &m.library

	closed := 0
	m.closeAsked(func() { closed++ })
	if closed != 1 || l.confirm.open {
		t.Fatalf("a window with nothing to lose: closed %d, asked %v", closed, l.confirm.open)
	}

	m.show(PageUsage)
	l.tab = libraryServers
	l.draft.sets[0].Text = "Changed"
	m.closeAsked(func() { closed++ })
	if closed != 1 || !l.confirm.open || m.page != PageLibrary || l.tab != libraryInstructions {
		t.Fatalf("closed %d, asked %v, page %v, tab %v", closed, l.confirm.open, m.page, l.tab)
	}
	if want := i18n.Shared(m.lang(), "desktop.aiWindow.library.instructions.leaveAction"); l.confirm.action != want {
		t.Fatalf("action %q, want %q", l.confirm.action, want)
	}
	l.confirm.run()
	if closed != 2 {
		t.Fatalf("closed %d after the user confirmed", closed)
	}

	// While the instructions are being written the close asks too.
	l.draft = draftOf(l.view.Library.Instructions)
	l.confirm = confirmDialog{}
	l.saving = true
	m.closeAsked(func() { closed++ })
	if closed != 2 || !l.confirm.open {
		t.Fatalf("closed %d, asked %v while saving", closed, l.confirm.open)
	}
}

func TestLibraryDiscardAsksBeforeDroppingTheChanges(t *testing.T) {
	m, _, _ := threeAgentModel(t)
	l := &m.library
	l.draft.sets[0].Text = "Changed"
	m.askDiscard()
	if !l.confirm.open || !l.dirty() {
		t.Fatalf("asked %v, dirty %v", l.confirm.open, l.dirty())
	}
	l.confirm.run()
	if l.dirty() || l.draft.sets[0].Text == "Changed" {
		t.Fatal("the changes were not dropped")
	}
}

func TestLibraryBatchRemoveAskSaysWhatGoes(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageLibrary)
	withThreeAgents(w.model)
	w.model.start()
	settle(t, w.model)
	w.lang = i18n.English

	w.batchRemoveAsk(libraryServers, []string{"docs-search", "web-fetch"})
	d := w.model.library.confirm
	if !d.open || d.title != "Remove 2 servers from the library?" || d.text != "They are also turned off in Alpha Agent, Beta Agent, Gamma Agent." {
		t.Fatalf("dialog = %+v", d)
	}
	w.batchRemoveAsk(librarySkills, []string{"triage"})
	if d := w.model.library.confirm; d.title != "Remove this skill?" || d.text != "Their folders are deleted from the library." {
		t.Fatalf("skills dialog = %+v", d)
	}
	w.batchRemoveAsk(libraryServers, []string{"web-fetch"})
	if d := w.model.library.confirm; d.title != "Remove this server from the library?" {
		t.Fatalf("one server dialog = %+v", d)
	}
	w.batchRemoveAsk(libraryHooks, []string{"hook-one"})
	if d := w.model.library.confirm; d.title != "Remove this hook from the library?" {
		t.Fatalf("one hook dialog = %+v", d)
	}
}

func TestLibraryRevealShowsTheFileAwayFromTheWindowThread(t *testing.T) {
	m, _, log := threeAgentModel(t)
	m.reveal(testHome + "/.alpha/AGENTS.md")
	settle(t, m)
	if !slices.Equal(log.revealed, []string{testHome + "/.alpha/AGENTS.md"}) || m.library.notice != "" {
		t.Fatalf("revealed %v, notice %q", log.revealed, m.library.notice)
	}

	m.opts.Reveal = func(string) error { return errors.New("no such file") }
	m.reveal(testHome + "/.alpha/AGENTS.md")
	settle(t, m)
	if m.library.notice != "unknown" || len(log.failures) != 1 || log.failures[0] != [2]string{"aiWindow.reveal", "unknown"} {
		t.Fatalf("notice %q, failures %v", m.library.notice, log.failures)
	}
}
