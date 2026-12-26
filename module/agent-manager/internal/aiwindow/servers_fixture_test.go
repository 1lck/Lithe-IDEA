package aiwindow

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
)

// serversFake is the server checks and processes part of fakeSource: what a check of each library
// server finds, the processes that run them, and every request the window made.
type serversFake struct {
	// found is what checking each server finds, before the fake marks the tools the library leaves
	// out, as Core does.
	found     map[string]agents.ServerCheck
	processes agents.ServerProcesses

	checks       []serverCheckCall
	processReads [][]agents.AgentTool
	ends         []processEndCall
}

type serverCheckCall struct {
	name        string
	environment map[string]string
	stderr      bool
}

type processEndCall struct {
	processID uint32
	startKey  string
}

// testServerChecks are the checks of the library's servers: docs-search answers with four tools;
// issue-tracker is not on this computer, so Core does not reach it.
func testServerChecks() map[string]agents.ServerCheck {
	return map[string]agents.ServerCheck{
		"docs-search": {
			Server: "docs-search", Transport: "stdio", Result: agents.ServerCheckOK, DurationMs: 1840,
			ProtocolVersion: "2025-06-18", ServerInfo: &agents.ServerInfo{Name: "docs-search-server", Version: "2.3.1"},
			ToolCount: 4,
			Tools: []agents.ServerTool{
				{Name: "search", Description: "Searches the documentation index for pages that match a query"},
				{Name: "fetch_page", Description: "Reads one documentation page as Markdown"},
				{Name: "list_sections", Description: "Lists the sections of the documentation"},
				{Name: "reindex", Description: "Rebuilds the search index from the source files"},
			},
			Stderr: &agents.ServerStderr{Text: "docs-search-server 2.3.1 listening on stdio\nindex: 1204 pages loaded from [redacted]"},
		},
		"issue-tracker": {Server: "issue-tracker", Transport: "http", Result: agents.ServerCheckUnsupported, Reason: "remoteAddress", Tools: []agents.ServerTool{}},
	}
}

// exitedCheck is a check of docs-search whose program exited before it answered, saying why on its
// standard error.
func exitedCheck() agents.ServerCheck {
	code := int64(1)
	return agents.ServerCheck{
		Server: "docs-search", Transport: "stdio", Result: agents.ServerCheckExited, Step: "initialize", ExitCode: &code,
		DurationMs: 2310, Tools: []agents.ServerTool{},
		Stderr: &agents.ServerStderr{Text: "npm error code E404\nnpm error 404 Not Found - GET https://registry.npmjs.org/docs-search-server\nnpm error 404 'docs-search-server@*' is not in this registry."},
	}
}

// testServerProcesses are two processes of docs-search: one Alpha Agent's session started, with
// the processes it started, and one a terminal started.
func testServerProcesses() agents.ServerProcesses {
	return agents.ServerProcesses{Processes: []agents.ServerProcess{
		{
			ProcessID: 48213, StartKey: "1764812345123", StartedAtMs: testNow.Add(-25 * time.Minute).UnixMilli(),
			Servers: []string{"docs-search"}, Descendants: 2, Parent: &agents.ProcessParent{ProcessID: 48102, Name: "alpha"},
			Agent: &agents.ProcessAgent{PluginID: testPlugin, AgentID: "alpha", Session: "session-1"},
		},
		{
			ProcessID: 51877, StartKey: "1764803400456", StartedAtMs: testNow.Add(-3 * time.Hour).UnixMilli(),
			Servers: []string{"docs-search"}, Parent: &agents.ProcessParent{ProcessID: 51800, Name: "zsh"},
		},
	}}
}

func newServersFake() serversFake {
	return serversFake{found: testServerChecks(), processes: testServerProcesses()}
}

func (f *fakeSource) CheckServer(ctx context.Context, name string, environment map[string]string, stderr bool) (agents.ServerCheck, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ServerCheck{}, err
	}
	f.mu.Lock()
	f.serversFake.checks = append(f.serversFake.checks, serverCheckCall{name, maps.Clone(environment), stderr})
	f.mu.Unlock()
	if err := f.held(ctx, "CheckServer"); err != nil {
		return agents.ServerCheck{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("CheckServer"); err != nil {
		return agents.ServerCheck{}, err
	}
	at := slices.IndexFunc(f.library.Library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == name })
	if at < 0 {
		return agents.ServerCheck{}, refusal("agentLibrary.unknownItem")
	}
	server := f.library.Library.MCPServers[at]
	found, ok := f.serversFake.found[name]
	if !ok {
		found = agents.ServerCheck{Server: name, Transport: server.Transport, Result: agents.ServerCheckOK, Tools: []agents.ServerTool{}}
	}
	found.Tools = slices.Clone(found.Tools)
	var listed []string
	for i := range found.Tools {
		found.Tools[i].Disabled = slices.Contains(server.DisabledTools, found.Tools[i].Name)
		listed = append(listed, found.Tools[i].Name)
	}
	if found.Result == agents.ServerCheckOK && !found.ToolsTruncated {
		found.UnlistedDisabledTools = []string{}
		for _, tool := range server.DisabledTools {
			if !slices.Contains(listed, tool) {
				found.UnlistedDisabledTools = append(found.UnlistedDisabledTools, tool)
			}
		}
	}
	if !stderr {
		found.Stderr = nil
	}
	return found, nil
}

func (f *fakeSource) ServerProcesses(ctx context.Context, tools []agents.AgentTool) (agents.ServerProcesses, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ServerProcesses{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.serversFake.processReads = append(f.serversFake.processReads, slices.Clone(tools))
	if err := f.failure("ServerProcesses"); err != nil {
		return agents.ServerProcesses{}, err
	}
	list := f.serversFake.processes
	list.Processes = slices.Clone(list.Processes)
	return list, nil
}

func (f *fakeSource) EndServerProcess(ctx context.Context, processID uint32, startKey string) (int, error) {
	if err := userOnly(ctx); err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.serversFake.ends = append(f.serversFake.ends, processEndCall{processID, startKey})
	if err := f.failure("EndServerProcess"); err != nil {
		return 0, err
	}
	list := f.serversFake.processes.Processes
	at := slices.IndexFunc(list, func(process agents.ServerProcess) bool {
		return process.ProcessID == processID && process.StartKey == startKey
	})
	if at < 0 {
		return 0, refusal("agentLibrary.processGone")
	}
	ended := 1 + list[at].Descendants
	f.serversFake.processes.Processes = slices.Delete(slices.Clone(list), at, at+1)
	return ended, nil
}

// withDisabledTools has the library's server of name leave tools out and reads the library again.
func withDisabledTools(m *Model, name string, tools ...string) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	servers := slices.Clone(source.library.Library.MCPServers)
	for i := range servers {
		if servers[i].Name == name {
			servers[i].DisabledTools = tools
		}
	}
	source.library.Library.MCPServers = servers
	source.mu.Unlock()
	m.loadLibrary()
}

// withCheck makes the check of check.Server find check.
func withCheck(m *Model, check agents.ServerCheck) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	defer source.mu.Unlock()
	source.serversFake.found[check.Server] = check
}

// withServersToCheck gives the library two more servers Core starts on this computer, reads it
// again and has each check end differently: docs-search answers, issue-tracker and the web-fetch of
// three agents' library are not on this computer, notes exits before it answers and files lists one
// tool.
func withServersToCheck(m *Model) {
	source := m.opts.Source.(*fakeSource)
	exited := exitedCheck()
	exited.Server = "notes"
	source.mu.Lock()
	source.library.Library.MCPServers = append(slices.Clone(source.library.Library.MCPServers),
		agents.LibraryServer{Name: "notes", Transport: "stdio", Command: "npx", Args: []string{"-y", "notes-server"}},
		agents.LibraryServer{Name: "files", Transport: "stdio", Command: "files-server"})
	source.serversFake.found["web-fetch"] = agents.ServerCheck{
		Server: "web-fetch", Transport: "http", Result: agents.ServerCheckUnsupported, Reason: "remoteAddress", Tools: []agents.ServerTool{},
	}
	source.serversFake.found["notes"] = exited
	source.serversFake.found["files"] = agents.ServerCheck{
		Server: "files", Transport: "stdio", Result: agents.ServerCheckOK, ToolCount: 1, Tools: []agents.ServerTool{{Name: "read"}},
	}
	source.mu.Unlock()
	m.loadLibrary()
}
