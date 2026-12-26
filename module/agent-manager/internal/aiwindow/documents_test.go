package aiwindow

import (
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// changesSince are the changes the window asked of agents after the first n, read under the lock.
func changesSince(source *fakeSource, n int) []appliedChange {
	source.mu.Lock()
	defer source.mu.Unlock()
	return slices.Clone(source.changes[n:])
}

// changeCount is how many changes the window asked of agents, read under the lock.
func changeCount(source *fakeSource) int {
	source.mu.Lock()
	defer source.mu.Unlock()
	return len(source.changes)
}

// lastSave is the library the latest save gave, read under the lock.
func lastSave(t *testing.T, source *fakeSource) agents.Library {
	t.Helper()
	source.mu.Lock()
	defer source.mu.Unlock()
	if len(source.saves) == 0 {
		t.Fatal("nothing was saved")
	}
	return source.saves[len(source.saves)-1].library
}

func sameChanges(got, want []appliedChange) bool {
	return slices.EqualFunc(got, want, func(a, b appliedChange) bool {
		return a.agent == b.agent && a.change.Category == b.change.Category && a.change.Op == b.change.Op && a.change.Name == b.change.Name
	})
}

// Each document tab lists the library's documents of its category, with the switches of the agents
// that keep the category, and names the documents agents hold outside the library; an agent that
// keeps no folder of the category has no switch.
func TestDocumentTabsListTheLibrarysDocuments(t *testing.T) {
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	w.model.loadLibrary()
	settle(t, w.model)

	w.model.showLibraryTab(librarySubagents)
	paint(t, driver)
	for _, text := range []string{"code-reviewer", "Reviews a change for bugs, missing tests and unclear names", "release-writer", "3 tools", "3 subagents found only in agents"} {
		if !paints(driver, text) {
			t.Errorf("the subagents tab does not show %q", text)
		}
	}
	if hits := hitsOf(driver, "On in Alpha Agent. Click to turn off."); len(hits) != 1 {
		t.Errorf("%d switches say the subagent is on in Alpha, want 1", len(hits))
	}

	w.model.showLibraryTab(libraryCommands)
	paint(t, driver)
	for _, text := range []string{"/review-pr", "<number>", "1 command found only in agents"} {
		if !paints(driver, text) {
			t.Errorf("the commands tab does not show %q", text)
		}
	}

	w.model.showLibraryTab(libraryRules)
	paint(t, driver)
	for _, text := range []string{"go-style", "commit-messages", "1 path"} {
		if !paints(driver, text) {
			t.Errorf("the rules tab does not show %q", text)
		}
	}
	// Alpha keeps no rules, so neither rule has its switch.
	if hits := hitsOf(driver, "Off in Alpha Agent. Click to turn on."); len(hits) != 0 {
		t.Errorf("Alpha has %d switches on the rules tab", len(hits))
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// A document the dialog describes is checked as Core checks it: a name that names the same file
// everywhere, a subagent's description, a text, and fields of one line each.
func TestTheDocumentDialogChecksWhatCoreChecks(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	saves := len(source.saves)
	cases := []struct {
		category, name, description, body, tools, problem string
	}{
		{agents.CategorySubagents, "Code Reviewer", "Reviews", "Review.", "", "desktop.aiWindow.library.documents.problem.name"},
		{agents.CategorySubagents, "-reviewer", "Reviews", "Review.", "", "desktop.aiWindow.library.documents.problem.name"},
		{agents.CategoryRules, "com1", "", "Rule.", "", "desktop.aiWindow.library.documents.problem.name"},
		{agents.CategorySubagents, "reviewer", " ", "Review.", "", "desktop.aiWindow.library.documents.problem.descriptionRequired"},
		{agents.CategoryCommands, "ship", "", "  ", "", "desktop.aiWindow.library.documents.problem.body"},
		{agents.CategorySubagents, "reviewer", "Reviews", "Review.", strings.Repeat("x", maxDocumentField+1), "desktop.aiWindow.library.documents.problem.field"},
		{agents.CategorySubagents, "code-reviewer", "Reviews", "Review.", "", "desktop.aiWindow.library.documents.problem.nameTaken"},
	}
	for _, c := range cases {
		m.openDocument(c.category, "")
		d := &l.document
		d.name, d.description, d.body, d.tools = c.name, c.description, c.body, c.tools
		m.saveDocument()
		if d.problem != c.problem || !d.open {
			t.Fatalf("%s %q: problem %q, open %v; want %q", c.category, c.name, d.problem, d.open, c.problem)
		}
	}
	settle(t, m)
	if len(source.saves) != saves {
		t.Fatal("a document the dialog refused was saved")
	}

	// A rule takes no description, which it would not keep, and its fields drop blank and repeated
	// lines.
	m.openDocument(agents.CategoryRules, "")
	d := &l.document
	d.name, d.description, d.body, d.paths = "  docs-style ", "ignored", "  Write in plain English.\n", "docs/**\n\ndocs/**\n*.md"
	m.saveDocument()
	settle(t, m)
	rules := lastSave(t, source).Rules
	want := agents.LibraryDocument{Name: "docs-style", Body: "Write in plain English.", Fields: agents.DocumentFields{Paths: []string{"docs/**", "*.md"}}}
	if got := rules[len(rules)-1]; !sameDocument(got, want) {
		t.Fatalf("saved %+v, want %+v", got, want)
	}
}

// An edited document is written again into the agents that held it, since Core tells a document by
// what it wrote; a renamed one leaves them under its old name first. The library is saved first.
func TestAnEditedDocumentIsWrittenAgainWhereItWasOn(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library
	n := changeCount(source)

	m.openDocument(agents.CategorySubagents, "code-reviewer")
	l.document.body = "Review the diff, then run the tests."
	m.saveDocument()
	settle(t, m)
	saved, _ := (&libraryModel{view: agents.LibraryView{Library: lastSave(t, source)}}).libraryDocument(agents.CategorySubagents, "code-reviewer")
	if saved.Body != "Review the diff, then run the tests." || !slices.Equal(saved.Fields.Tools, []string{"Read", "Grep", "Glob"}) || saved.Fields.Model != "sonnet" {
		t.Fatalf("saved %+v", saved)
	}
	want := []appliedChange{{alphaKey, agents.LibraryChange{Category: agents.CategorySubagents, Op: "put", Name: "code-reviewer"}}}
	if got := changesSince(source, n); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}

	n = changeCount(source)
	m.openDocument(agents.CategorySubagents, "code-reviewer")
	l.document.name = "reviewer"
	m.saveDocument()
	settle(t, m)
	want = []appliedChange{
		{alphaKey, agents.LibraryChange{Category: agents.CategorySubagents, Op: "remove", Name: "code-reviewer"}},
		{alphaKey, agents.LibraryChange{Category: agents.CategorySubagents, Op: "put", Name: "reviewer"}},
	}
	if got := changesSince(source, n); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}

	// Saving without a change writes nothing into the agents.
	n = changeCount(source)
	m.openDocument(agents.CategoryCommands, "review-pr")
	m.saveDocument()
	settle(t, m)
	if got := changesSince(source, n); len(got) != 0 {
		t.Fatalf("an unchanged document was written again: %+v", got)
	}
	wantActionsInclude(t, log, "aiWindow.library.subagents.save", "aiWindow.library.commands.save")
}

// Removing a document takes it out of the agents that hold it as the library wrote it, then out of
// the library.
func TestRemovingADocumentTakesItOutOfItsAgentsFirst(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	n := changeCount(source)
	m.removeDocuments(agents.CategoryRules, []string{"go-style"}, "aiWindow.library.rules.remove")
	settle(t, m)
	want := []appliedChange{{betaKey, agents.LibraryChange{Category: agents.CategoryRules, Op: "remove", Name: "go-style"}}}
	if got := changesSince(source, n); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}
	if rules := lastSave(t, source).Rules; len(rules) != 1 || rules[0].Name != "commit-messages" {
		t.Fatalf("saved rules %+v", rules)
	}
	wantActionsInclude(t, log, "aiWindow.library.rules.remove")
}

// An agent's switch puts the document in or takes it out; over the agent's own version it asks
// first. A switch that cannot be used says why.
func TestDocumentSwitchesPutTheDocumentInOrTakeItOut(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	w := &window{lang: i18n.English, model: m}
	n := changeCount(source)
	w.documentChip(agents.CategoryCommands, "review-pr", betaKey, agents.ItemOff)
	settle(t, m)
	w.documentChip(agents.CategoryCommands, "review-pr", alphaKey, agents.ItemOn)
	settle(t, m)
	w.documentChip(agents.CategorySubagents, "release-writer", betaKey, agents.ItemConflict)
	if got := changeCount(source) - n; got != 2 {
		t.Fatalf("%d changes before the replace was confirmed, want 2", got)
	}
	m.library.confirm.run()
	settle(t, m)
	want := []appliedChange{
		{betaKey, agents.LibraryChange{Category: agents.CategoryCommands, Op: "put", Name: "review-pr"}},
		{alphaKey, agents.LibraryChange{Category: agents.CategoryCommands, Op: "remove", Name: "review-pr"}},
		{betaKey, agents.LibraryChange{Category: agents.CategorySubagents, Op: "put", Name: "release-writer"}},
	}
	if got := changesSince(source, n); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}

	beta, _ := m.library.libraryAgent(betaKey)
	tip, usable := w.documentChipTip(agents.CategorySubagents, beta, agents.ItemUnsupported,
		agents.ItemDetail{Reason: "agentLibrary.fieldUnsupported", UnsupportedFields: []string{agents.FieldTools}})
	if usable || !strings.Contains(tip, "can't limit tools or paths") || !strings.Contains(tip, "Tools") {
		t.Fatalf("tip %q, usable %v", tip, usable)
	}
	tips := map[string]bool{}
	for _, reason := range []string{"agentLibrary.noTarget", "agentLibrary.fieldUnsupported", "agentLibrary.fileTaken", ""} {
		tip, _ := w.documentChipTip(agents.CategoryRules, beta, agents.ItemUnsupported, agents.ItemDetail{Reason: reason})
		tips[tip] = true
	}
	if len(tips) != 4 {
		t.Fatalf("the reasons say the same: %v", tips)
	}

	// A folder Core could not list leaves the agent's switch unusable.
	beta.Rules = &agents.AgentDocuments{Path: beta.Rules.Path, Error: "agentLibrary.unreadable"}
	if _, usable := w.documentChipTip(agents.CategoryRules, beta, agents.ItemOff, agents.ItemDetail{}); usable {
		t.Fatal("an agent whose folder was not read takes the rule")
	}
	if allUsable(categoryRules, beta, agents.ItemOff) {
		t.Fatal("the All button changes an agent whose folder was not read")
	}
}

// The documents agents hold outside the library are Core's groups: one per name, its copies in the
// agents' order. Only a group Core can take in is brought in, from the agent Core names.
func TestFoundDocumentsComeInFromTheAgentCoreNames(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	l := &m.library
	groups := l.foundDocumentGroups(agents.CategorySubagents)
	var names []string
	for _, group := range groups {
		names = append(names, group.key)
	}
	if !slices.Equal(names, []string{"db-migrator", "explorer", "release-writer"}) {
		t.Fatalf("groups %v", names)
	}
	migrator := groups[0]
	if len(migrator.holders) != 2 || migrator.holders[1].agent.Agent != betaKey || migrator.holders[0].group.Variants != 2 {
		t.Fatalf("db-migrator %+v", migrator)
	}
	if source, ok := documentImport(migrator); !ok || source != (documentSource{alphaKey, "db-migrator"}) {
		t.Fatalf("import %+v, %v", source, ok)
	}
	for _, group := range groups[1:] {
		if _, ok := documentImport(group); ok {
			t.Fatalf("%s can be brought in", group.key)
		}
	}
	if keys := l.importableKeys(librarySubagents); !slices.Equal(keys, []string{"db-migrator"}) {
		t.Fatalf("importable %v", keys)
	}

	n := changeCount(source)
	m.importFound(librarySubagents, nil)
	settle(t, m)
	got := changesSince(source, n)
	if len(got) != 1 || got[0].agent != alphaKey || got[0].change.Op != "import" || got[0].change.Name != "db-migrator" || got[0].change.Revision != "rev-1" {
		t.Fatalf("imports %+v", got)
	}
	if _, ok := l.libraryDocument(agents.CategorySubagents, "db-migrator"); !ok {
		t.Fatal("the library read after the import does not hold db-migrator")
	}
	wantActionsInclude(t, log, "aiWindow.library.batch.bringIn")
}

// The batch bar of a document tab turns the selected documents on only where they are off and the
// agent can take them, and removes them from the library.
func TestTheBatchBarChangesSelectedDocuments(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	m.showLibraryTab(libraryRules)
	l.pickAll(libraryRules, true)
	if keys := l.pickedKeys(libraryRules); !slices.Equal(keys, []string{"go-style", "commit-messages"}) {
		t.Fatalf("picked %v", keys)
	}
	items, changes := m.batchChanges(libraryRules, l.pickedKeys(libraryRules), true)
	if !slices.Equal(items, []string{"rules:commit-messages"}) || len(changes) != 1 || changes[0].agent != betaKey {
		t.Fatalf("items %v, changes %+v", items, changes)
	}
	n := changeCount(source)
	m.batchRemove(libraryRules, l.pickedKeys(libraryRules))
	settle(t, m)
	if rules := lastSave(t, source).Rules; len(rules) != 0 {
		t.Fatalf("saved rules %+v", rules)
	}
	want := []appliedChange{{betaKey, agents.LibraryChange{Category: agents.CategoryRules, Op: "remove", Name: "go-style"}}}
	if got := changesSince(source, n); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}
	if l.pickCount(libraryRules) != 0 {
		t.Fatal("the selection outlived the removal")
	}
}
