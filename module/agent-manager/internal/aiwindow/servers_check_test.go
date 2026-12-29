package aiwindow

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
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

// checkingAllModel is a model over four library servers whose checks the test lets go one by one
// with next, which applies the answer of the one that ran.
func checkingAllModel(t *testing.T) (m *Model, source *fakeSource, log *hostLog, next func()) {
	t.Helper()
	source = newFakeSource()
	m, log = startedModel(t, source, PageLibrary)
	withServersToCheck(m)
	settle(t, m)
	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["CheckServer"] = gate
	source.mu.Unlock()
	return m, source, log, func() {
		t.Helper()
		select {
		case gate <- struct{}{}:
		case <-time.After(5 * time.Second):
			t.Fatal("no check runs")
		}
		m.running.Wait()
		m.drain()
	}
}

// running are the servers whose check runs now.
func running(m *Model) []string {
	var names []string
	for name := range m.library.checks {
		if m.library.checking(name) {
			names = append(names, name)
		}
	}
	return names
}

// Check All checks the library's servers in its order and starts each only once the one before it
// ended, whatever that one found; asking again meanwhile does nothing.
func TestCheckAllChecksOneServerAfterAnother(t *testing.T) {
	m, source, log, next := checkingAllModel(t)
	m.checkAllServers()
	order := []string{"docs-search", "issue-tracker", "notes", "files"}
	for _, name := range order {
		m.checkAllServers()
		if got := running(m); !slices.Equal(got, []string{name}) || !m.library.checkingAll {
			t.Fatalf("checking %v, want only %s; checking all %v", got, name, m.library.checkingAll)
		}
		next()
	}
	if got := running(m); len(got) != 0 || m.library.checkingAll {
		t.Fatalf("checking %v after the last one, checking all %v", got, m.library.checkingAll)
	}
	serversOf(source, func(s *serversFake) {
		var asked []string
		for _, call := range s.checks {
			asked = append(asked, call.name)
			if call.stderr {
				t.Errorf("the check of %s asked for the server's standard error, which no row shows", call.name)
			}
		}
		if !slices.Equal(asked, order) {
			t.Errorf("checked %v, want %v", asked, order)
		}
	})
	if m.library.check.open || len(log.failures) != 0 {
		t.Fatalf("dialog open %v, failures %v", m.library.check.open, log.failures)
	}
	wantActionsInclude(t, log, "aiWindow.library.mcpServers.checkAll")
}

// A check Core could not make does not keep the next server from being checked.
func TestCheckAllGoesOnAfterAFailure(t *testing.T) {
	m, source, log, next := checkingAllModel(t)
	source.mu.Lock()
	source.fail["CheckServer"] = refusal("agentLibrary.invalidServerEnvironment")
	source.mu.Unlock()
	m.checkAllServers()
	next()
	source.mu.Lock()
	delete(source.fail, "CheckServer")
	source.mu.Unlock()
	next()
	next()
	next()
	if first := m.library.checks["docs-search"]; first.err != "agentLibrary.invalidServerEnvironment" || first.result != nil {
		t.Fatalf("docs-search %+v", first)
	}
	if last := m.library.checks["files"]; last.err != "" || last.result == nil || m.library.checkingAll {
		t.Fatalf("files %+v, checking all %v", last, m.library.checkingAll)
	}
	if len(log.failures) != 1 {
		t.Fatalf("failures %v", log.failures)
	}
}

// Check All passes over a server the user removed since it began, one that misses a value, which
// Core would refuse, and one already being checked.
func TestCheckAllPassesOverServersItCannotCheck(t *testing.T) {
	m, source, _, _ := checkingAllModel(t)
	source.mu.Lock()
	servers := slices.Clone(source.library.Library.MCPServers)
	servers[1].Headers = []agents.ServerVariable{{Name: "Authorization"}}
	source.library.Library.MCPServers = servers
	source.mu.Unlock()
	m.loadLibrary()
	settle(t, m)
	m.checkServer("docs-search")
	m.closeServerCheck()
	m.checkAllServers()
	// A read of the library that no longer holds files, while notes is checked.
	m.library.view.Library.MCPServers = slices.Delete(slices.Clone(servers), 3, 4)
	close(source.hold["CheckServer"])
	settle(t, m)
	serversOf(source, func(s *serversFake) {
		var asked []string
		for _, call := range s.checks {
			asked = append(asked, call.name)
		}
		slices.Sort(asked)
		if want := []string{"docs-search", "notes"}; !slices.Equal(asked, want) {
			t.Fatalf("checked %v, want %v once each", asked, want)
		}
	})
	if m.library.checkingAll {
		t.Fatal("still checking")
	}
}

// What a check found holds for the settings it ran with: a server changed since, here or
// elsewhere, shows nothing of it, and turning tools off keeps it.
func TestAChangedServerForgetsItsCheck(t *testing.T) {
	m, source, _ := checkedModel(t)
	m.closeServerCheck()
	shown := func() *rowCheck {
		server, ok := m.library.libraryServer("docs-search")
		if !ok {
			t.Fatal("docs-search is not in the library")
		}
		return m.library.checkOf(server)
	}
	withDisabledTools(m, "docs-search", "search")
	settle(t, m)
	if check := shown(); check == nil || check.result == nil || check.result.ToolCount != 4 {
		t.Fatalf("check %+v after turning a tool off, want the one that found 4 tools", check)
	}
	source.mu.Lock()
	servers := slices.Clone(source.library.Library.MCPServers)
	servers[0].Args = append(slices.Clone(servers[0].Args), "--verbose")
	source.library.Library.MCPServers = servers
	source.mu.Unlock()
	m.loadLibrary()
	settle(t, m)
	if check := shown(); check != nil {
		t.Fatalf("a server started with other arguments still shows %+v", check)
	}

	m.checkServer("docs-search")
	settle(t, m)
	m.closeServerCheck()
	m.openServer("docs-search")
	m.saveServer()
	if check := shown(); check != nil {
		t.Fatalf("a server saved in its dialog, perhaps with a new value, still shows %+v", check)
	}
}

// The tab offers Check All, which cannot be clicked while it runs, and each row says in a word what
// its check found; a server Core did not contact is said not checked.
func TestCheckAllShowsWhatItFoundOnEachRow(t *testing.T) {
	w, driver, source, _ := libraryWindow(t, libraryServers)
	withServersToCheck(w.model)
	settle(t, w.model)
	paint(t, driver)
	gate := make(chan struct{})
	source.mu.Lock()
	source.hold["CheckServer"] = gate
	source.mu.Unlock()
	clickNamed(t, driver, "Check All")
	if !paintsLine(driver, "Checking…") || paintsLine(driver, "Check All") {
		t.Error("the tab does not say that it checks")
	}
	clickNamed(t, driver, "Checking…")
	close(gate)
	settle(t, w.model)
	paint(t, driver)
	for _, word := range []string{"4 tools", "Not checked", "Couldn’t start", "1 tool", "Check All"} {
		if !paintsLine(driver, word) {
			t.Errorf("the tab does not show %q", word)
		}
	}
	for _, tip := range []string{"Agents can reach this server. It lists 4 tools.", "The server exited with code 1 before it answered."} {
		if !hasHit(driver, tip) {
			t.Errorf("no row says in full %q", tip)
		}
	}
	held := len(w.model.library.view.Library.MCPServers)
	serversOf(source, func(s *serversFake) {
		if len(s.checks) != held {
			t.Errorf("%d checks, want one for each of the %d servers", len(s.checks), held)
		}
	})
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
