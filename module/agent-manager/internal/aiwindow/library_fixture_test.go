package aiwindow

import (
	"slices"

	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
)

// threeAgentAgents is the catalog with Gamma (gammaKey) added, for the Library tests that need a
// third agent (a stack of three switches, a server three agents hold), each agent with an icon of
// its own.
func threeAgentAgents() []Agent {
	list := testAgents()
	list = append(list, Agent{Key: gammaKey, PluginID: testPlugin, AgentID: "gamma", Name: "Gamma Agent", MayReadSessions: true})
	for i, icon := range []struct{ light, dark gfx.Icon }{{icons.Sparkles, icons.Sparkles}, {icons.Terminal, icons.Terminal}, {icons.Cpu, icons.Cpu}} {
		list[i].Icon, list[i].DarkIcon = icon.light, icon.dark
	}
	return list
}

// threeAgentLibrary is the library of the synthetic data with a third agent and more items: a
// server the three agents hold in the same way (one found three times), one Beta and Gamma hold,
// one only Alpha does, a second library hook and a third library server.
func threeAgentLibrary() agents.LibraryView {
	view := testLibrary()
	view.Library.MCPServers = append(view.Library.MCPServers, agents.LibraryServer{Name: "web-fetch", Transport: "http", URL: "https://mcp.example.test/fetch"})
	view.Library.Hooks = append(view.Library.Hooks, agents.LibraryHook{ID: "hook-2", Event: "PreToolUse", Matcher: "Bash", Command: "scripts/guard.sh", TimeoutSeconds: 10})
	view.States.MCPServers["docs-search"][gammaKey] = agents.ItemOn
	view.States.MCPServers["issue-tracker"][gammaKey] = agents.ItemOff
	view.States.MCPServers["web-fetch"] = map[string]string{alphaKey: agents.ItemOn, betaKey: agents.ItemOn, gammaKey: agents.ItemOff}
	view.States.Hooks["hook-1"][gammaKey] = agents.ItemOff
	view.States.Hooks["hook-2"] = map[string]string{alphaKey: agents.ItemOff, betaKey: agents.ItemUnsupported, gammaKey: agents.ItemOn}
	for i := range view.Skills {
		view.Skills[i].Agents[gammaKey] = agents.ItemOff
	}
	view.Skills[0].Agents[gammaKey] = agents.ItemOn

	// Beta and Gamma both hold the plain "browser" server Alpha's CLI plugin provides, and "notes";
	// Alpha alone holds "files".
	browser := agents.AgentServer{Name: "browser", Transport: "stdio", Command: "browser-mcp", Origin: agents.OriginUser}
	beta := &view.Agents[1]
	beta.MCPServers = append(append([]agents.AgentServer{}, beta.MCPServers...), browser)
	alpha := &view.Agents[0]
	alpha.MCPServers = append(append([]agents.AgentServer{}, alpha.MCPServers...), agents.AgentServer{Name: "files", Transport: "stdio", Command: "files-mcp", Args: []string{"--root", testHome + "/work"}, Origin: agents.OriginUser})
	view.Agents = append(view.Agents, agents.LibraryAgent{
		Agent: gammaKey, PluginID: testPlugin, AgentID: "gamma", DisplayName: "Gamma Agent", MayConfigure: true, Editable: true,
		Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.gamma/GAMMA.md", State: "absent"},
		Skills:       &agents.AgentSkills{Path: testHome + "/.gamma/skills", Items: []agents.AgentSkill{{Name: "local-notes", Kind: "own", Description: "Notes kept by hand"}}},
		MCPServers: []agents.AgentServer{
			{Name: "docs-search", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-search-server"}, Origin: agents.OriginUser, InLibrary: true},
			browser,
			{Name: "notes", Transport: "stdio", Command: "notes-mcp", Args: []string{"--read-only"}, Origin: agents.OriginUser},
		},
		Hooks: []agents.AgentHook{
			{Event: "PreToolUse", Matcher: "Bash", Command: "scripts/guard.sh", TimeoutSeconds: 10, Origin: agents.OriginUser, InLibrary: true},
			{Event: "Stop", Command: "notify-send done", Origin: agents.OriginUser},
		},
		HookEvents: []string{"PreToolUse", "PostToolUse", "Stop"},
		Targets:    &agents.AgentConfigurationFiles{MCPServers: true, Hooks: true},
	})
	return view
}

// withThreeAgents gives the model's source the library of three agents and the catalog its three
// agents, before the model starts.
func withThreeAgents(m *Model) {
	m.opts.Source.(*fakeSource).library = threeAgentLibrary()
	m.opts.Agents = threeAgentAgents
}

// addPortableHook gives the library of three agents a named hook of a portable event, which Alpha and
// Gamma run under their CLIs' names of it and Beta cannot run, its plugin declaring no hooks. Gamma's
// own copy of it is the library's now, and Beta's switch of the guard says it has no file for hooks.
func addPortableHook(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	view := &source.library
	view.Library.Hooks = append(slices.Clone(view.Library.Hooks), agents.LibraryHook{
		ID: "hook-3", Name: "Notify when done", Description: "Sends a desktop notice at the end of each turn",
		Event: "turn-end", Command: "notify-send done",
	})
	view.States.Hooks["hook-3"] = map[string]string{alphaKey: agents.ItemOff, betaKey: agents.ItemUnsupported, gammaKey: agents.ItemOn}
	view.StateDetails.Hooks = map[string]map[string]agents.ItemDetail{
		"hook-2": {betaKey: {Reason: "agentLibrary.noTarget"}},
		"hook-3": {betaKey: {Reason: "agentLibrary.hooksNotDeclared"}},
	}
	support := &agents.HookSupport{Events: map[string]agents.HookEventName{
		"turn-end":    {Event: "Stop"},
		"after-tool":  {Event: "PostToolUse", Matchers: map[string]string{"shell": "Bash", "edit": "Edit|Write"}},
		"before-tool": {Event: "PreToolUse", Matchers: map[string]string{"shell": "Bash", "edit": "Edit|Write"}},
	}}
	view.Agents = slices.Clone(view.Agents)
	for i := range view.Agents {
		agent := &view.Agents[i]
		if agent.Agent == betaKey {
			continue
		}
		agent.HookSupport = support
		if agent.Agent == gammaKey {
			agent.Hooks = slices.Clone(agent.Hooks)
			agent.Hooks[1].InLibrary = true
			agent.Hooks[1].Portable = &agents.PortableHook{Event: "turn-end"}
		}
	}
}

// addServerFields gives the servers of the library of three agents the fields beyond their command
// and URL: docs-search a variable whose value the library holds, a note, a disabled tool and a
// startup timeout, which Beta does not keep; issue-tracker a header without a value, so no agent
// takes it; web-fetch switched off, which Alpha keeps and Beta, taken out and paused, and Gamma
// cannot.
func addServerFields(source *fakeSource) {
	source.mu.Lock()
	defer source.mu.Unlock()
	view := &source.library
	off := false
	servers := slices.Clone(view.Library.MCPServers)
	servers[0].Environment = []agents.ServerVariable{{Name: "DOCS_TOKEN", ValueSet: true}}
	servers[0].Note = "Searches the team docs and the API reference"
	servers[0].DisabledTools = []string{"write_page"}
	servers[0].StartupTimeoutSeconds = 20
	servers[1].Headers = []agents.ServerVariable{{Name: "Authorization"}}
	servers[2].Enabled, servers[2].PausedAgents = &off, []string{betaKey}
	view.Library.MCPServers = servers
	view.States.MCPServers["issue-tracker"] = map[string]string{alphaKey: agents.ItemUnsupported, betaKey: agents.ItemConflict, gammaKey: agents.ItemUnsupported}
	view.States.MCPServers["web-fetch"] = map[string]string{alphaKey: agents.ItemOn, betaKey: agents.ItemUnsupported, gammaKey: agents.ItemUnsupported}
	view.StateDetails.MCPServers = map[string]map[string]agents.ItemDetail{
		"docs-search": {betaKey: {UnsupportedFields: []string{"disabledTools", "startupTimeout"}}},
		"issue-tracker": {
			alphaKey: {Reason: "agentLibrary.valueMissing"}, betaKey: {Reason: "agentLibrary.valueMissing"}, gammaKey: {Reason: "agentLibrary.valueMissing"},
		},
		"web-fetch": {betaKey: {Reason: "agentLibrary.serverOff"}, gammaKey: {Reason: "agentLibrary.serverOff"}},
	}
}
