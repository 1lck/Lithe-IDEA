package aiwindow

import (
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// withServerFields gives the library's docs-search server a variable whose value the library
// holds, a note, a disabled tool and a startup timeout, as Core reads them back.
func withServerFields(source *fakeSource) {
	docs := &source.library.Library.MCPServers[0]
	docs.Environment = []agents.ServerVariable{{Name: "DOCS_TOKEN", ValueSet: true}}
	docs.Note = "Searches the docs"
	docs.DisabledTools = []string{"write_page"}
	docs.StartupTimeoutSeconds = 20
}

// The dialog shows every field of a server and saves them back: a variable left blank keeps the
// value the library holds, a value typed in replaces it, a blank row is dropped and a new variable
// without a value goes without one. Only the variables of the transport chosen are saved.
func TestServerDialogEditsEveryField(t *testing.T) {
	source := newFakeSource()
	withServerFields(source)
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library

	m.openServer("docs-search")
	d := &l.server
	if !reflect.DeepEqual(d.environment, []variableDraft{{name: "DOCS_TOKEN"}}) || !d.held[heldKey(false, "DOCS_TOKEN")] ||
		d.note != "Searches the docs" || d.disabledTools != "write_page" || d.startupTimeout != "20" || d.callTimeout != "" {
		t.Fatalf("dialog = %+v", *d)
	}
	d.environment = append(d.environment, variableDraft{name: "  DOCS_URL ", value: "https://docs.example.test"}, variableDraft{}, variableDraft{name: "DOCS_LANG"})
	d.headers = []variableDraft{{name: "Authorization", value: "Bearer kept-out"}}
	d.note = "  Searches the team docs \n"
	d.disabledTools = "write_page\n\n delete_page \nwrite_page"
	d.callTimeout = " 45 "
	m.saveServer()
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatalf("saves = %+v", source.saves)
	}
	saved := source.saves[0].library.MCPServers[0]
	url := "https://docs.example.test"
	want := agents.LibraryServer{
		Name: "docs-search", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-search-server"},
		Environment: []agents.ServerVariable{{Name: "DOCS_TOKEN", ValueSet: true}, {Name: "DOCS_URL", Value: &url}, {Name: "DOCS_LANG"}},
		Note:        "Searches the team docs", DisabledTools: []string{"write_page", "delete_page"},
		StartupTimeoutSeconds: 20, CallTimeoutSeconds: 45,
	}
	if got, wanted := fieldsOf(t, saved), fieldsOf(t, want); !reflect.DeepEqual(got, wanted) {
		t.Fatalf("saved = %v\nwant %v", got, wanted)
	}

	// Moving the server to http saves the headers and drops the environment; a header's held value
	// is matched ignoring case, as Core matches it.
	source.library.Library.MCPServers[1].Headers = []agents.ServerVariable{{Name: "Authorization", ValueSet: true}}
	m.loadLibrary()
	settle(t, m)
	m.openServer("issue-tracker")
	if !l.server.held[heldKey(true, "authorization")] {
		t.Fatalf("held = %v", l.server.held)
	}
	l.server.environment = []variableDraft{{name: "IGNORED", value: "x"}}
	l.server.headers = append(l.server.headers, variableDraft{name: "X-Team", value: "core"})
	m.saveServer()
	settle(t, m)
	tracker := source.saves[1].library.MCPServers[1]
	team := "core"
	if tracker.Environment != nil || !reflect.DeepEqual(fieldsOf(t, tracker)["headers"], fieldsOf(t, agents.LibraryServer{
		Headers: []agents.ServerVariable{{Name: "Authorization", ValueSet: true}, {Name: "X-Team", Value: &team}},
	})["headers"]) {
		t.Fatalf("saved tracker = %v", fieldsOf(t, tracker))
	}
}

// What the dialog cannot save, it says, field by field; nothing is saved.
func TestServerDialogSaysWhichFieldIsWrong(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	l := &m.library
	many := make([]variableDraft, maxServerVariables+1)
	for i := range many {
		many[i] = variableDraft{name: "VAR_" + strings.Repeat("A", i+1)}
	}
	for _, test := range []struct {
		name  string
		edit  func(d *serverDialog)
		wants string
	}{
		{"variable name", func(d *serverDialog) { d.environment = []variableDraft{{name: "HAS SPACE", value: "x"}} }, "desktop.aiWindow.library.problem.variableName"},
		{"value without name", func(d *serverDialog) { d.environment = []variableDraft{{value: "x"}} }, "desktop.aiWindow.library.problem.variableName"},
		{"long name", func(d *serverDialog) { d.environment = []variableDraft{{name: strings.Repeat("A", maxVariableName+1)}} }, "desktop.aiWindow.library.problem.variableName"},
		{"same name", func(d *serverDialog) { d.environment = []variableDraft{{name: "TOKEN"}, {name: "TOKEN"}} }, "desktop.aiWindow.library.problem.variableTaken"},
		{"too many", func(d *serverDialog) { d.environment = many }, "desktop.aiWindow.library.problem.variables"},
		{"header case", func(d *serverDialog) {
			d.transport, d.url = 1, "https://mcp.example.test/new"
			d.headers = []variableDraft{{name: "Authorization"}, {name: "authorization"}}
		}, "desktop.aiWindow.library.problem.variableTaken"},
		{"header line", func(d *serverDialog) {
			d.transport, d.url = 1, "https://mcp.example.test/new"
			d.headers = []variableDraft{{name: "Authorization", value: "Bearer a\nb"}}
		}, "desktop.aiWindow.library.problem.variableValue"},
		{"long value", func(d *serverDialog) {
			d.environment = []variableDraft{{name: "TOKEN", value: strings.Repeat("x", maxVariableValue+1)}}
		}, "desktop.aiWindow.library.problem.variableValue"},
		{"note", func(d *serverDialog) { d.note = strings.Repeat("备", maxDescriptionRune+1) }, "desktop.aiWindow.library.problem.note"},
		{"tool", func(d *serverDialog) { d.disabledTools = "ok\nbad\x01tool" }, "desktop.aiWindow.library.problem.disabledTools"},
		{"zero timeout", func(d *serverDialog) { d.startupTimeout = "0" }, "desktop.aiWindow.library.problem.timeout"},
		{"long timeout", func(d *serverDialog) { d.callTimeout = "86401" }, "desktop.aiWindow.library.problem.timeout"},
		{"words", func(d *serverDialog) { d.callTimeout = "ten" }, "desktop.aiWindow.library.problem.timeout"},
	} {
		m.openServer("")
		l.server.name, l.server.command = "local", "run"
		test.edit(&l.server)
		m.saveServer()
		if l.server.problem != test.wants || !l.server.open {
			t.Fatalf("%s: problem %q, want %q (open %v)", test.name, l.server.problem, test.wants, l.server.open)
		}
		w := &window{lang: i18n.English, model: m}
		if w.problemText(test.wants) == "" {
			t.Fatalf("%s: %s has no words", test.name, test.wants)
		}
	}
	settle(t, m)
	if len(source.saves) != 0 {
		t.Fatalf("an invalid server was saved: %+v", source.saves)
	}
}

// Switching a server off saves it off first, then switches it off in the agents that keep the
// switch and takes it out of the others, which the library notes as paused; switching it on puts
// it back into both.
func TestServerSwitchBringsTheAgentsAlong(t *testing.T) {
	source := newFakeSource()
	source.library.States.MCPServers["docs-search"] = map[string]string{alphaKey: agents.ItemOn, betaKey: agents.ItemOn}
	m, log := startedModel(t, source, PageLibrary)

	m.switchServer("docs-search", false)
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatalf("saves = %+v", source.saves)
	}
	off := source.saves[0].library.MCPServers[0]
	if !off.Off() || !reflect.DeepEqual(off.PausedAgents, []string{betaKey}) {
		t.Fatalf("saved off = %+v", off)
	}
	wantChanges(t, source,
		appliedChange{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs-search"}},
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
	)

	// Switching an off server off again does nothing.
	m.switchServer("docs-search", false)
	settle(t, m)
	if len(source.saves) != 1 {
		t.Fatalf("switched off twice: %+v", source.saves)
	}

	m.switchServer("docs-search", true)
	settle(t, m)
	on := source.saves[1].library.MCPServers[0]
	if on.Off() || on.Enabled != nil || on.PausedAgents != nil {
		t.Fatalf("saved on = %+v", on)
	}
	wantChanges(t, source,
		appliedChange{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "remove", Name: "docs-search"}},
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
		appliedChange{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
		appliedChange{betaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}},
	)
	wantActions(t, log, "aiWindow.library.mcpServers.switchOff", "aiWindow.library.mcpServers.switchOn")

	// An edit keeps the switch and the paused agents, which the dialog does not edit.
	m.switchServer("docs-search", false)
	settle(t, m)
	m.openServer("docs-search")
	m.library.server.note = "Off for now"
	m.saveServer()
	settle(t, m)
	edited := source.saves[len(source.saves)-1].library.MCPServers[0]
	if !edited.Off() || edited.Note != "Off for now" || !reflect.DeepEqual(edited.PausedAgents, []string{betaKey}) {
		t.Fatalf("edited off server = %+v", edited)
	}
}

// A failed save leaves every agent as it was: the switch saves the library before it touches one.
func TestAFailedServerSwitchTouchesNoAgent(t *testing.T) {
	source := newFakeSource()
	source.fail["SaveLibrary"] = refusal("agentLibrary.revisionChanged")
	m, _ := startedModel(t, source, PageLibrary)

	m.switchServer("docs-search", false)
	settle(t, m)
	wantChanges(t, source)
	if m.library.notice != "agentLibrary.revisionChanged" {
		t.Fatalf("notice = %q", m.library.notice)
	}
}

// Each reason Core gives for a server an agent cannot take has words of its own on the agent's
// switch, as does a conflict the library's server cannot replace; the fields an agent does not
// keep are named under it. A refusal of each reason has words too.
func TestServerSwitchesSayWhyAndWhatIsLeftOut(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	reasons := []string{"agentLibrary.transportUnsupported", "agentLibrary.fieldUnsupported", "agentLibrary.valueMissing", "agentLibrary.serverOff"}
	for _, language := range []i18n.Language{i18n.English, i18n.Chinese} {
		w := &window{lang: language, model: m}
		beta, _ := m.library.libraryAgent(betaKey)
		seen, tips := map[string]string{}, map[string]string{}
		for _, reason := range append([]string{""}, reasons...) {
			tip, usable := w.serverChipTip(beta, agents.ItemUnsupported, agents.ItemDetail{Reason: reason})
			if usable || !strings.Contains(tip, "Beta Agent") || seen[tip] != "" {
				t.Fatalf("%s: the switch of %q says %q (usable %v), as %q does", language.Code(), reason, tip, usable, seen[tip])
			}
			seen[tip], tips[reason] = reason, tip
			if reason == "" {
				continue
			}
			if text := w.failureText(reason); strings.Contains(text, reason) {
				t.Fatalf("%s: the refusal %s has no words: %q", language.Code(), reason, text)
			}
		}
		conflict, usable := w.serverChipTip(beta, agents.ItemConflict, agents.ItemDetail{Reason: "agentLibrary.fieldUnsupported"})
		if usable || conflict != tips["agentLibrary.fieldUnsupported"] {
			t.Fatalf("%s: a conflict that cannot be replaced says %q (usable %v)", language.Code(), conflict, usable)
		}
		if replace, usable := w.serverChipTip(beta, agents.ItemConflict, agents.ItemDetail{}); !usable || replace == conflict {
			t.Fatalf("%s: a conflict that can be replaced says %q (usable %v)", language.Code(), replace, usable)
		}
		on, usable := w.serverChipTip(beta, agents.ItemOn, agents.ItemDetail{UnsupportedFields: []string{"disabledTools", "callTimeout"}})
		names := w.serverFieldNames([]string{"disabledTools", "callTimeout"})
		if !usable || !strings.Contains(on, "\n") || !strings.Contains(on, names) {
			t.Fatalf("%s: an agent that keeps less says %q (usable %v)", language.Code(), on, usable)
		}
		all := []string{"environment", "headers", "enabled", "disabledTools", "startupTimeout", "callTimeout"}
		for _, field := range all {
			if name := w.serverFieldNames([]string{field}); name == field {
				t.Fatalf("%s: the field %s has no words", language.Code(), field)
			}
		}
	}
}
