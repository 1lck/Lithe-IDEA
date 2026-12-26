package aiwindow

import (
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
)

// The Environment tab lists the library's variables with the switches of the agents whose plugin
// names a file for them, says which has no value, and names the variables agents hold outside the
// library; no value is ever painted.
func TestEnvironmentTabListsTheLibrarysVariables(t *testing.T) {
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	w.model.loadLibrary()
	settle(t, w.model)
	w.model.showLibraryTab(libraryEnvironment)
	paint(t, driver)
	for _, text := range []string{"API_TOKEN", "Shared token of the docs search", "PROXY_URL", "No value", "3 variables found only in agents"} {
		if !paints(driver, text) {
			t.Errorf("the environment tab does not show %q", text)
		}
	}
	for _, secret := range []string{"library-token", "beta-token", "alpha-github"} {
		if paints(driver, secret) {
			t.Errorf("the environment tab shows the value %q", secret)
		}
	}
	if hits := hitsOf(driver, "On in Alpha Agent. Click to turn off."); len(hits) != 1 {
		t.Errorf("%d switches say the variable is on in Alpha, want 1", len(hits))
	}
	if hits := hitsOf(driver, "The library has no value for this variable to put in Beta Agent."); len(hits) != 1 {
		t.Errorf("%d switches say PROXY_URL has no value for Beta, want 1", len(hits))
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// A variable the dialog describes is checked as Core checks it, and a new one needs a value. An
// edit that leaves the value blank keeps the library's and writes no agent; a new value or a new
// name is put again where the variable was on, a renamed one taken out under its old name first.
func TestTheVariableDialogKeepsValuesAndRewritesWhereOn(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	saves := len(source.saves)
	for _, c := range []struct{ name, value, note, problem string }{
		{"1TOKEN", "x", "", "desktop.aiWindow.library.environment.problem.name"},
		{"MY-TOKEN", "x", "", "desktop.aiWindow.library.environment.problem.name"},
		{"NEW_TOKEN", "", "", "desktop.aiWindow.library.environment.problem.valueRequired"},
		{"NEW_TOKEN", "a\x00b", "", "desktop.aiWindow.library.environment.problem.value"},
		{"NEW_TOKEN", "x", strings.Repeat("n", maxDescriptionRune+1), "desktop.aiWindow.library.environment.problem.note"},
		{"API_TOKEN", "x", "", "desktop.aiWindow.library.environment.problem.nameTaken"},
	} {
		m.openVariable("")
		d := &l.variable
		d.name, d.value, d.note = c.name, c.value, c.note
		m.saveVariable()
		if d.problem != c.problem || !d.open {
			t.Fatalf("%q: problem %q, open %v; want %q", c.name, d.problem, d.open, c.problem)
		}
	}
	settle(t, m)
	if len(source.saves) != saves {
		t.Fatal("a variable the dialog refused was saved")
	}

	// The note alone: the value stays the library's and no agent is written.
	changes := changeCount(source)
	m.openVariable("API_TOKEN")
	if !l.variable.held || l.variable.value != "" {
		t.Fatalf("the dialog opens on %+v", l.variable)
	}
	l.variable.note = "Docs search token"
	m.saveVariable()
	settle(t, m)
	saved := lastSave(t, source).Environment[0]
	if saved.Name != "API_TOKEN" || saved.Value != nil || !saved.ValueSet || saved.Note != "Docs search token" {
		t.Fatalf("saved %+v", saved)
	}
	if got := changesSince(source, changes); len(got) != 0 {
		t.Fatalf("a note's edit wrote agents: %+v", got)
	}

	// A new value and a new name: Alpha had it on, so it loses the old name and gets the new one.
	m.openVariable("API_TOKEN")
	l.variable.name, l.variable.value = "DOCS_TOKEN", "rotated"
	m.saveVariable()
	settle(t, m)
	saved = lastSave(t, source).Environment[0]
	if saved.Name != "DOCS_TOKEN" || saved.RenamedFrom != "API_TOKEN" || saved.Value == nil || *saved.Value != "rotated" {
		t.Fatalf("saved %+v", saved)
	}
	want := []appliedChange{
		{alphaKey, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: "API_TOKEN"}},
		{alphaKey, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "put", Name: "DOCS_TOKEN"}},
	}
	if got := changesSince(source, changes); !sameChanges(got, want) {
		t.Fatalf("changes %+v, want %+v", got, want)
	}
	if l.view.States.Environment["DOCS_TOKEN"][alphaKey] != agents.ItemOn {
		t.Fatalf("states %+v", l.view.States.Environment)
	}
}

// Removing a variable takes it out of the agents that hold the library's value first, then saves
// the library without it; a switch puts it in or takes it out, and a found variable comes in from
// the agent Core names, value included.
func TestVariablesGoInAndOutOfAgentsAndTheLibrary(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	changes := changeCount(source)
	m.toggleVariable("API_TOKEN", betaKey, agents.ItemConflict)
	settle(t, m)
	want := []appliedChange{{betaKey, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "put", Name: "API_TOKEN"}}}
	if got := changesSince(source, changes); !sameChanges(got, want) {
		t.Fatalf("changes %+v", got)
	}

	groups := l.foundVariableGroups()
	var github foundGroup[heldVariable]
	for _, group := range groups {
		if group.key == "GITHUB_TOKEN" {
			github = group
		}
	}
	source2, ok := variableImport(github)
	if !ok || source2.agent != alphaKey || github.holders[0].group.Variants != 2 {
		t.Fatalf("GITHUB_TOKEN imports from %+v (%v), groups %+v", source2, ok, groups)
	}
	changes = changeCount(source)
	m.importFound(libraryEnvironment, []string{"GITHUB_TOKEN"})
	settle(t, m)
	if got := changesSince(source, changes); len(got) != 1 || got[0].change.Op != "import" || got[0].change.Category != agents.CategoryEnvironment || got[0].agent != alphaKey {
		t.Fatalf("import changes %+v", got)
	}
	if _, ok := l.libraryVariable("GITHUB_TOKEN"); !ok {
		t.Fatal("the library does not hold the imported variable")
	}

	changes = changeCount(source)
	m.removeVariables([]string{"API_TOKEN"}, "aiWindow.library.environment.remove")
	settle(t, m)
	want = []appliedChange{
		{alphaKey, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: "API_TOKEN"}},
		{betaKey, agents.LibraryChange{Category: agents.CategoryEnvironment, Op: "remove", Name: "API_TOKEN"}},
	}
	if got := changesSince(source, changes); !sameChanges(got, want) {
		t.Fatalf("remove changes %+v, want %+v", got, want)
	}
	if _, ok := l.libraryVariable("API_TOKEN"); ok {
		t.Fatal("the library still holds the removed variable")
	}
}
