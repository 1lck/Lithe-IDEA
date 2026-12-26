package aiwindow

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// pastedText stands for what the user pastes; the fake Core answers what the test set whatever it
// is, and the test checks the text went to Core as pasted.
const pastedText = `{"mcpServers": {"notes": {"command": "notes-server"}}}`

// One server read from a pasted configuration, with nothing Core could not read, fills the form:
// every field, the values of its variables typed in. The server goes into the library switched on
// with those values once the user saves it. An empty field asks for a text and calls nothing.
func TestAPastedServerFillsTheForm(t *testing.T) {
	source := newFakeSource()
	token, off := "secret-token", false
	source.parsed = agents.ParsedServers{Servers: []agents.LibraryServer{{
		Name: "notes", Transport: "stdio", Command: "notes-server", Args: []string{"--port", "4000"},
		Environment: []agents.ServerVariable{{Name: "NOTES_TOKEN", Value: &token}},
		Note:        "Team notes", DisabledTools: []string{"delete_note"}, StartupTimeoutSeconds: 15, Enabled: &off,
	}}}
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	m.openServer("")
	d := &l.server
	d.showPaste(true)
	d.pasted = "  \n"
	m.readPasted()
	if d.problem != "desktop.aiWindow.library.problem.pasteEmpty" || d.reading || len(source.pastes) != 0 {
		t.Fatalf("an empty text: problem %q, reading %v, pastes %d", d.problem, d.reading, len(source.pastes))
	}

	d.pasted = pastedText
	m.readPasted()
	settle(t, m)
	if !reflect.DeepEqual(source.pastes, []string{pastedText}) {
		t.Fatalf("pastes = %q", source.pastes)
	}
	if d.pasting || !d.filled || d.problem != "" || d.name != "notes" || serverTransports[d.transport] != "stdio" ||
		d.command != "notes-server" || d.args != "--port\n4000" || d.note != "Team notes" ||
		d.disabledTools != "delete_note" || d.startupTimeout != "15" || d.callTimeout != "" ||
		!reflect.DeepEqual(d.environment, []variableDraft{{name: "NOTES_TOKEN", value: token}}) || d.headers != nil {
		t.Fatalf("dialog = %+v", *d)
	}

	m.saveServer()
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatalf("saves = %d", len(source.saves))
	}
	saved := source.saves[0].library.MCPServers
	notes := saved[len(saved)-1]
	if notes.Name != "notes" || notes.Enabled != nil || len(notes.Environment) != 1 ||
		notes.Environment[0].Value == nil || *notes.Environment[0].Value != token {
		t.Fatalf("saved = %+v", fieldsOf(t, notes))
	}
}

// A text that names no server keeps the name the user typed.
func TestAPastedServerWithoutANameKeepsTheTypedOne(t *testing.T) {
	source := newFakeSource()
	source.parsed = agents.ParsedServers{Servers: []agents.LibraryServer{{Transport: "http", URL: "https://wiki.example.test/mcp"}}}
	m, _ := startedModel(t, source, PageLibrary)
	d := &m.library.server
	m.openServer("")
	d.name = "wiki"
	d.showPaste(true)
	d.pasted = `{"url": "https://wiki.example.test/mcp"}`
	m.readPasted()
	settle(t, m)
	if d.name != "wiki" || serverTransports[d.transport] != "http" || d.url != "https://wiki.example.test/mcp" || !d.filled {
		t.Fatalf("dialog = %+v", *d)
	}
}

// Several servers read from a pasted text are listed with what Core could not read. One the library
// has a server of, or without a name, starts unchecked; the user names it to add it, and two checked
// servers of one name cannot both go in. The checked servers go into the library in one save, values
// included, then into the agents ticked; an agent that cannot take one is left as it was, the others
// go on, and the toast names it.
func TestPastedServersAreAddedTogether(t *testing.T) {
	w, driver, log := paintedWindow(t, PageLibrary)
	m := w.model
	source := m.opts.Source.(*fakeSource)
	key := "secret-key"
	source.parsed = agents.ParsedServers{
		Servers: []agents.LibraryServer{
			{Name: "journal", Transport: "stdio", Command: "journal-server", Environment: []agents.ServerVariable{{Name: "JOURNAL_KEY", Value: &key}}},
			{Name: "events", Transport: "sse", URL: "https://events.example.test/sse"},
			{Transport: "http", URL: "https://wiki.example.test/mcp"},
			{Name: "docs-search", Transport: "stdio", Command: "docs"},
		},
		Problems: []agents.ParseProblem{{Reason: "noCommandOrUrl", Path: "/mcpServers/broken"}},
	}
	before := len(source.library.Library.MCPServers)
	l := &m.library
	m.openServer("")
	d := &l.server
	d.showPaste(true)
	d.pasted = pastedText
	m.readPasted()
	settle(t, m)
	paint(t, driver)
	var picks []bool
	for _, row := range d.found {
		picks = append(picks, row.pick)
	}
	if !d.pasting || d.filled || !reflect.DeepEqual(picks, []bool{true, true, false, false}) || len(d.problems) != 1 {
		t.Fatalf("pasting %v, filled %v, picks %v, problems %+v", d.pasting, d.filled, picks, d.problems)
	}
	if !paints(driver, "/mcpServers/broken: no command or URL.") || !paints(driver, "Servers read: 4") {
		t.Fatal("the dialog does not list what Core read and could not read")
	}

	d.found[2].name, d.found[2].pick = "journal", true
	m.addPasted()
	if d.problem != "desktop.aiWindow.library.problem.pastedRows" || !d.open || len(source.saves) != 0 {
		t.Fatalf("two servers of one name: problem %q, open %v, saves %d", d.problem, d.open, len(source.saves))
	}
	d.found[2].name = " wiki "
	d.give = map[string]bool{alphaKey: true, betaKey: true}
	m.addPasted()
	settle(t, m)
	paint(t, driver)
	if len(source.saves) != 1 {
		t.Fatalf("saves = %d", len(source.saves))
	}
	saved := source.saves[0].library.MCPServers
	var names []string
	for _, server := range saved[before:] {
		names = append(names, server.Name)
	}
	if !reflect.DeepEqual(names, []string{"journal", "events", "wiki"}) || len(saved) != before+3 {
		t.Fatalf("added = %v of %d", names, len(saved))
	}
	if value := saved[before].Environment[0].Value; value == nil || *value != key {
		t.Fatal("the pasted value did not go into the save")
	}
	var puts []string
	for _, change := range source.changes {
		if change.change.Op == "put" {
			puts = append(puts, change.agent+" "+change.change.Name)
		}
	}
	// Beta does not connect over SSE: Core refuses that put, and Beta still gets wiki.
	want := []string{alphaKey + " journal", betaKey + " journal", alphaKey + " events", betaKey + " events", alphaKey + " wiki", betaKey + " wiki"}
	if !reflect.DeepEqual(puts, want) {
		t.Fatalf("puts = %v\nwant %v", puts, want)
	}
	if !slices.Contains(log.actions, "aiWindow.library.mcpServers.paste") || len(log.failures) != 0 {
		t.Fatalf("actions %v, failures %v", log.actions, log.failures)
	}
	if !paints(driver, "Servers added: 3") || !paints(driver, "Not put into Beta Agent") {
		t.Fatal("the toast does not count the servers or name the agent left out")
	}

	// Beta holds a server named notes of its own: while a server of that name is checked, Beta is
	// not ticked, and gets none of the servers.
	source.changes = nil
	m.openServer("")
	d.showPaste(true)
	d.pasted = pastedText
	source.parsed = agents.ParsedServers{Servers: []agents.LibraryServer{
		{Name: "notes", Transport: "stdio", Command: "notes-server"},
		{Name: "tasks", Transport: "stdio", Command: "tasks-server"},
	}}
	m.readPasted()
	settle(t, m)
	d.give = map[string]bool{alphaKey: true, betaKey: true}
	m.addPasted()
	settle(t, m)
	puts = nil
	for _, change := range source.changes {
		puts = append(puts, change.agent+" "+change.change.Name)
	}
	if !reflect.DeepEqual(puts, []string{alphaKey + " notes", alphaKey + " tasks"}) {
		t.Fatalf("puts = %v", puts)
	}
	for _, text := range driver.Snapshot().Texts {
		if strings.Contains(text.Value, key) {
			t.Fatal("a value was painted")
		}
	}
}

// A read Core refuses for its size says so in the dialog; another failure shows its code there and
// goes to the host's log. A read the dialog no longer waits for, as when the user closed it and
// opened a new one, changes nothing.
func TestAPasteReadThatFailsOrIsLeftBehindChangesNothing(t *testing.T) {
	source := newFakeSource()
	source.parsed = agents.ParsedServers{Servers: []agents.LibraryServer{{Name: "notes", Transport: "stdio", Command: "notes-server"}}}
	m, log := startedModel(t, source, PageLibrary)
	d := &m.library.server
	m.openServer("")
	d.showPaste(true)
	d.pasted = strings.Repeat(" ", 256*1024+1) + "{}"
	m.readPasted()
	settle(t, m)
	if d.problem != "desktop.aiWindow.library.problem.pasteTooLarge" || d.reading || !d.pasting {
		t.Fatalf("too large: problem %q, reading %v", d.problem, d.reading)
	}

	source.fail["ParseServers"] = refusal("agentLibrary.invalidPayload")
	d.pasted = pastedText
	m.readPasted()
	settle(t, m)
	if d.failure != "agentLibrary.invalidPayload" || d.filled || len(log.failures) != 1 || log.failures[0][0] != "agentLibrary.parseServers" {
		t.Fatalf("failure %q, filled %v, log %v", d.failure, d.filled, log.failures)
	}
	delete(source.fail, "ParseServers")

	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["ParseServers"] = gate
	source.mu.Unlock()
	m.readPasted()
	if !d.reading || d.failure != "" {
		t.Fatalf("reading %v, failure %q", d.reading, d.failure)
	}
	d.open = false
	m.openServer("")
	close(gate)
	settle(t, m)
	if d.filled || d.name != "" || d.reading || d.pasting {
		t.Fatalf("a read left behind changed the new dialog: %+v", *d)
	}
}

// Every reason Core gives for what it could not read of a pasted text is said in words, with where
// it is.
func TestParseProblemsAreSaidInWords(t *testing.T) {
	w := &window{lang: i18n.English}
	for _, problem := range []agents.ParseProblem{
		{Reason: "syntax", Line: 3, Column: 7}, {Reason: "end", Line: 9, Column: 1}, {Reason: "noServers"}, {Reason: "tooMany"},
		{Reason: "noCommandOrUrl", Path: "/mcpServers/a"}, {Reason: "invalidName", Path: "/mcpServers/a"},
		{Reason: "duplicateName", Path: "/servers/1"}, {Reason: "invalidField", Path: "/mcpServers/a", Field: "args[2]"},
		{Reason: "somethingNew"},
	} {
		text := w.parseProblemText(problem)
		if text == "" || strings.Contains(text, "{") {
			t.Fatalf("%+v reads %q", problem, text)
		}
		if problem.Path != "" && !strings.Contains(text, problem.Path) {
			t.Fatalf("%+v does not say where: %q", problem, text)
		}
	}
	if text := w.parseProblemText(agents.ParseProblem{Reason: "syntax", Line: 3, Column: 7}); !strings.Contains(text, "line 3, column 7") {
		t.Fatalf("syntax reads %q", text)
	}
}
