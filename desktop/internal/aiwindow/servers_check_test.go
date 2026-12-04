package aiwindow

import (
	"maps"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
)

// serversOf is the fake's servers part, read under its lock.
func serversOf(source *fakeSource, read func(s *serversFake)) {
	source.mu.Lock()
	defer source.mu.Unlock()
	read(&source.serversFake)
}

// checkedModel is a model on the Library page whose docs-search leaves reindex and search_v1 out,
// once the check of docs-search answered. The host adds the login shell's PATH.
func checkedModel(t *testing.T) (*Model, *fakeSource, *hostLog) {
	t.Helper()
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	m.opts.ServerEnvironment = func() map[string]string { return map[string]string{"PATH": "/opt/homebrew/bin:/usr/bin"} }
	withDisabledTools(m, "docs-search", "reindex", "search_v1")
	settle(t, m)
	m.checkServer("docs-search")
	settle(t, m)
	return m, source, log
}

// A check asks Core as the user, with the variables the host adds and for the server's standard
// error, and shows which tools the library leaves out and which of those the server no longer
// lists.
func TestCheckingAServerAsksCoreAsTheUser(t *testing.T) {
	m, source, log := checkedModel(t)
	serversOf(source, func(s *serversFake) {
		want := []serverCheckCall{{"docs-search", map[string]string{"PATH": "/opt/homebrew/bin:/usr/bin"}, true}}
		if len(s.checks) != 1 || s.checks[0].name != want[0].name || !maps.Equal(s.checks[0].environment, want[0].environment) || !s.checks[0].stderr {
			t.Fatalf("checks %+v, want %+v", s.checks, want)
		}
	})
	c := &m.library.check
	if !c.open || c.running || c.err != "" || c.result == nil || c.result.Result != agents.ServerCheckOK {
		t.Fatalf("open %v, running %v, err %q, result %+v", c.open, c.running, c.err, c.result)
	}
	var off []string
	for _, tool := range c.result.Tools {
		if tool.Disabled {
			off = append(off, tool.Name)
		}
	}
	if !slices.Equal(off, []string{"reindex"}) || !slices.Equal(c.result.UnlistedDisabledTools, []string{"search_v1"}) {
		t.Fatalf("disabled %v, unlisted %v", off, c.result.UnlistedDisabledTools)
	}
	if !slices.Equal(c.disabled, []string{"reindex", "search_v1"}) || c.changed() {
		t.Fatalf("draft %v, changed %v", c.disabled, c.changed())
	}
	wantActionsInclude(t, log, "aiWindow.library.mcpServers.check")
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// The tools the user turns on or off in the check are saved as the server's disabledTools, then
// put in the agents that hold the server, as saving the server's dialog does.
func TestToolsTurnedOffInTheCheckAreSaved(t *testing.T) {
	m, source, log := checkedModel(t)
	c := &m.library.check
	m.switchCheckedTool("search", false)
	m.switchCheckedTool("reindex", true)
	m.dropUnlistedTools()
	if !slices.Equal(c.disabled, []string{"search"}) || !c.changed() {
		t.Fatalf("draft %v, changed %v", c.disabled, c.changed())
	}
	source.mu.Lock()
	saves, changes := len(source.saves), len(source.changes)
	source.mu.Unlock()
	m.saveCheckedTools()
	settle(t, m)
	source.mu.Lock()
	saved := source.saves[len(source.saves)-1].library
	puts := slices.Clone(source.changes[changes:])
	if len(source.saves) != saves+1 {
		t.Errorf("%d saves, want 1", len(source.saves)-saves)
	}
	source.mu.Unlock()
	for _, server := range saved.MCPServers {
		switch server.Name {
		case "docs-search":
			if !slices.Equal(server.DisabledTools, []string{"search"}) {
				t.Fatalf("saved disabledTools %v", server.DisabledTools)
			}
		default:
			if len(server.DisabledTools) != 0 {
				t.Fatalf("%s changed: %v", server.Name, server.DisabledTools)
			}
		}
	}
	want := []appliedChange{{alphaKey, agents.LibraryChange{Category: "mcpServers", Op: "put", Name: "docs-search"}}}
	if !slices.EqualFunc(puts, want, func(a, b appliedChange) bool {
		return a.agent == b.agent && a.change.Op == b.change.Op && a.change.Name == b.change.Name
	}) {
		t.Fatalf("applied %+v, want %+v", puts, want)
	}
	if c.changed() || c.saving || !c.open {
		t.Fatalf("changed %v, saving %v, open %v", c.changed(), c.saving, c.open)
	}
	wantActionsInclude(t, log, "aiWindow.library.mcpServers.saveTools")
}

// A check Core refuses for a reason the user can act on says so in the dialog and is not a
// failure of the window; any other refusal is.
func TestARefusedCheckSaysWhyInTheDialog(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	source.mu.Lock()
	source.fail["CheckServer"] = refusal("agentLibrary.valueMissing")
	source.mu.Unlock()
	m.checkServer("docs-search")
	settle(t, m)
	c := &m.library.check
	if c.err != "agentLibrary.valueMissing" || c.result != nil || len(log.failures) != 0 {
		t.Fatalf("err %q, result %v, failures %v", c.err, c.result, log.failures)
	}
	source.mu.Lock()
	source.fail["CheckServer"] = refusal("agentLibrary.invalidServerEnvironment")
	source.mu.Unlock()
	m.runServerCheck()
	settle(t, m)
	if c.err != "agentLibrary.invalidServerEnvironment" || len(log.failures) != 1 {
		t.Fatalf("err %q, failures %v", c.err, log.failures)
	}
}

// Closing the dialog while the check runs drops its answer.
func TestClosingTheCheckDropsItsAnswer(t *testing.T) {
	source := newFakeSource()
	m, _ := startedModel(t, source, PageLibrary)
	m.checkServer("docs-search")
	m.closeServerCheck()
	settle(t, m)
	if c := &m.library.check; c.open || c.result != nil {
		t.Fatalf("open %v, result %v", c.open, c.result)
	}
}

// A check that failed says how and shows what the server wrote, and lists no tools.
func TestAFailedCheckShowsWhatTheServerWrote(t *testing.T) {
	w, log := openScenario(t, i18n.English, false, PageLibrary)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	w.model.loadLibrary()
	settle(t, w.model)
	withCheck(w.model, exitedCheck())
	w.model.checkServer("docs-search")
	settle(t, w.model)
	paint(t, driver)
	for _, text := range []string{"The server exited with code 1 before it answered.", "Starting the MCP session", "npm error code E404"} {
		if !paints(driver, text) {
			t.Errorf("the check does not show %q", text)
		}
	}
	if paints(driver, "Tools") {
		t.Error("a failed check lists tools")
	}
	if len(log.failures) != 0 {
		t.Fatalf("failures %v", log.failures)
	}
}

// The processes dialog asks Core as the user with the agents' CLIs the host found, and ends a
// process only once the user confirms; the list is read again after.
func TestServerProcessesEndOnlyOnceConfirmed(t *testing.T) {
	source := newFakeSource()
	m, log := startedModel(t, source, PageLibrary)
	m.cli.probes = map[string]CLIProbe{alphaKey: {Path: cliPath("alpha")}, betaKey: {Missing: true}}
	m.openServerProcesses()
	settle(t, m)
	p := &m.library.processes
	serversOf(source, func(s *serversFake) {
		want := []agents.AgentTool{{PluginID: testPlugin, AgentID: "alpha", Path: cliPath("alpha")}}
		if len(s.processReads) != 1 || !slices.Equal(s.processReads[0], want) {
			t.Fatalf("reads %v, want %v", s.processReads, want)
		}
	})
	if len(p.list.Processes) != 2 || p.err != "" {
		t.Fatalf("processes %v, err %q", p.list.Processes, p.err)
	}
	first := p.list.Processes[0]
	m.askEndServerProcess(first)
	serversOf(source, func(s *serversFake) {
		if len(s.ends) != 0 {
			t.Fatal("a process was ended before the user confirmed")
		}
	})
	m.library.confirm.run()
	settle(t, m)
	serversOf(source, func(s *serversFake) {
		if want := []processEndCall{{48213, "1764812345123"}}; !slices.Equal(s.ends, want) {
			t.Fatalf("ends %v, want %v", s.ends, want)
		}
		if len(s.processReads) != 2 {
			t.Fatalf("%d reads, want the list read again", len(s.processReads))
		}
	})
	if len(p.list.Processes) != 1 || m.toaster.Len() != 1 || p.ending != "" {
		t.Fatalf("processes %v, toasts %d, ending %q", p.list.Processes, m.toaster.Len(), p.ending)
	}
	wantActionsInclude(t, log, "aiWindow.library.mcpServers.endProcess")

	// A process that ended meanwhile is said in the dialog, not over the page.
	m.endServerProcess(first)
	settle(t, m)
	if p.problem != "agentLibrary.processGone" || len(log.failures) != 0 {
		t.Fatalf("problem %q, failures %v", p.problem, log.failures)
	}
}

// The servers tab offers the processes only when the library holds a server Core starts on this
// computer, and each server row offers its check.
func TestServersTabOffersChecksAndProcesses(t *testing.T) {
	w, _ := openScenario(t, i18n.English, false, PageLibrary)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	settle(t, w.model)
	w.model.showLibraryTab(libraryServers)
	w.model.loadLibrary()
	settle(t, w.model)
	paint(t, driver)
	if !paints(driver, "Processes") {
		t.Error("the servers tab does not offer the processes")
	}
	if hits := hitsOf(driver, "Check server docs-search"); len(hits) != 1 {
		t.Errorf("%d buttons check docs-search, want 1", len(hits))
	}

	source := w.model.opts.Source.(*fakeSource)
	source.mu.Lock()
	servers := slices.DeleteFunc(slices.Clone(source.library.Library.MCPServers), func(server agents.LibraryServer) bool {
		return server.Transport == "stdio"
	})
	source.library.Library.MCPServers = servers
	source.mu.Unlock()
	w.model.loadLibrary()
	settle(t, w.model)
	paint(t, driver)
	if paints(driver, "Processes") {
		t.Error("the processes show without a stdio server")
	}
}
