package aiwindow

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// The synthetic catalog: two agents of a fictional plugin, so no test depends on a real one.
const (
	testPlugin = "dev.lithe.test.agent"
	alphaKey   = testPlugin + "/alpha"
	betaKey    = testPlugin + "/beta"
	// testHome is the home directory of the synthetic data, which the window shows as ~.
	testHome = "/home/tester"
)

// testNow is the fixed time of the synthetic data: 2026-11-29 15:00 at UTC+8.
var testNow = time.Date(2026, 11, 29, 15, 0, 0, 0, time.FixedZone("UTC+8", 8*3600))

func testAgents() []Agent {
	return []Agent{
		{Key: alphaKey, PluginID: testPlugin, AgentID: "alpha", Name: "Alpha Agent", MayResume: true, Tool: "alpha",
			Forms: []string{"conversation", "terminal"}, MayRun: true, MayReadSessions: true, Updatable: true,
			UpdateArguments: []string{"self-update"}, ChecksLatestVersion: true,
			Usage: agents.UsageFeatures{RateLimits: true, RateLimitAlerts: true, CustomPrices: true}},
		{Key: betaKey, PluginID: testPlugin, AgentID: "beta", Name: "Beta Agent", Forms: []string{"terminal"}, MayReadSessions: true},
	}
}

// gammaKey is an agent that declares configuration and no providers: Core lists it in the
// library read and not in the providers read.
const gammaKey = testPlugin + "/gamma"

// withLibraryOnlyAgent adds Gamma to the catalog and to the library the fake reads, with the MCP
// servers and hooks its file can take and an instruction file, and reads again. The providers the
// fake reads stay as they are, so they do not list it.
func withLibraryOnlyAgent(m *Model) {
	m.opts.Agents = func() []Agent {
		return append(testAgents(), Agent{Key: gammaKey, PluginID: testPlugin, AgentID: "gamma", Name: "Gamma Agent",
			Tool: "gamma", Forms: []string{"terminal"}, MayRun: true, MayReadSessions: true})
	}
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	view := &source.library
	for _, states := range view.States.MCPServers {
		states[gammaKey] = agents.ItemOff
	}
	for _, states := range view.States.Hooks {
		states[gammaKey] = agents.ItemOff
	}
	view.Agents = append(slices.Clone(view.Agents), agents.LibraryAgent{
		Agent: gammaKey, PluginID: testPlugin, AgentID: "gamma", DisplayName: "Gamma Agent", MayConfigure: true, Editable: true,
		Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.gamma/GAMMA.md", State: agents.InstructionsAbsent},
		HookEvents:   []string{"PostToolUse"},
		Targets:      &agents.AgentConfigurationFiles{MCPServers: true, Hooks: true},
	})
	source.mu.Unlock()
	m.refresh()
}

// folderCategoryOf is the category Core gives the folder of cwd, by the rules of its contract, for
// the paths the tests use: the root, a temporary folder, and a hidden folder under the home.
func folderCategoryOf(cwd string) string {
	switch {
	case cwd == "/":
		return agents.FolderRoot
	case cwd == "/tmp" || strings.HasPrefix(cwd, "/tmp/") || strings.HasPrefix(cwd, "/private/var/folders/"):
		return agents.FolderTemporary
	case strings.HasPrefix(cwd, testHome+"/."):
		return agents.FolderHidden
	}
	return ""
}

// otherFolderSessions are sessions that ran in a worktree under a hidden folder, in two temporary
// folders and at the root, the latest of them newer than every project's.
func otherFolderSessions() []agents.RecordedSession {
	var sessions []agents.RecordedSession
	for i, one := range []struct{ id, cwd, title string }{
		{"a-5", testHome + "/.alpha/worktrees/atlas-fix", "Try the fix in a worktree"},
		{"a-6", "/tmp/scratch-41", "Check what the build leaves behind"},
		{"b-3", "/private/var/folders/x1/T/eval-7", "Run the evaluation set"},
		{"a-7", "/", "List the disks"},
	} {
		agent := alphaKey
		if strings.HasPrefix(one.id, "b-") {
			agent = betaKey
		}
		agentID := agent[len(testPlugin)+1:]
		sessions = append(sessions, agents.RecordedSession{
			Agent: agent, SessionID: one.id, Path: testHome + "/.records/" + agentID + "/" + one.id + ".jsonl",
			Cwd: one.cwd, StartedAtMs: ago(time.Duration(10+i*30) * time.Minute), UpdatedAtMs: ago(time.Duration(5+i*30) * time.Minute),
			PluginID: testPlugin, AgentID: agentID, Title: one.title, Model: "test-model-small", MessageCount: 4, AgentVersion: "1.4.0",
		})
	}
	return sessions
}

// withOtherFolders adds the otherFolderSessions and reads the list again.
func withOtherFolders(m *Model) {
	source := m.opts.Source.(*fakeSource)
	source.mu.Lock()
	source.sessions = append(source.sessions, otherFolderSessions()...)
	source.mu.Unlock()
	m.refresh()
	m.wait()
}

// ago is testNow less d, in milliseconds.
func ago(d time.Duration) int64 { return testNow.Add(-d).UnixMilli() }

func tokens(n uint64) *uint64 { return &n }

// testSessions are the recorded sessions of the synthetic data, in no particular order.
func testSessions() []agents.RecordedSession {
	session := func(agent, id, cwd, title, model string, started, updated time.Duration, messages, subagents uint64) agents.RecordedSession {
		agentID := agent[len(testPlugin)+1:]
		return agents.RecordedSession{
			Agent: agent, SessionID: id, Path: testHome + "/.records/" + agentID + "/" + id + ".jsonl",
			Cwd: cwd, StartedAtMs: ago(started), UpdatedAtMs: ago(updated), PluginID: testPlugin, AgentID: agentID,
			Title: title, Model: model, MessageCount: messages, SubagentCount: subagents, AgentVersion: "1.4.0",
			ReadBytes: 6_000 + messages*4_300,
		}
	}
	return []agents.RecordedSession{
		session(alphaKey, "a-1", testHome+"/work/atlas", "Speed up the search index", "test-model-large", 2*time.Hour, 20*time.Minute, 42, 2),
		session(alphaKey, "a-2", testHome+"/work/atlas", "Fix the flaky watcher test", "test-model-large", 26*time.Hour, 25*time.Hour, 18, 0),
		session(betaKey, "b-1", testHome+"/work/beacon", "Draft the release notes", "test-model-small", 4*time.Hour, 3*time.Hour, 12, 0),
		session(alphaKey, "a-3", "/srv/shared/tools", "Review the build scripts", "test-model-small", 97*time.Hour, 96*time.Hour, 9, 1),
		session(betaKey, "b-2", testHome+"/work/beacon", "Explain the parser", "test-model-small", 145*time.Hour, 144*time.Hour, 27, 0),
		session(alphaKey, "a-4", "", "Quick question", "test-model-small", 217*time.Hour, 216*time.Hour, 2, 0),
	}
}

// testCalls are the recorded requests of the synthetic sessions, newest first.
func testCalls() []agents.CallRow {
	var rows []agents.CallRow
	for i, session := range testSessions() {
		for n := 0; n < 3+i%3; n++ {
			at := session.UpdatedAtMs - int64(n)*int64(7*time.Minute/time.Millisecond)
			input, output, cached := uint64(1800+i*350+n*90), uint64(420+i*60+n*25), uint64(12000+i*2100)
			first, duration := uint64(600+n*40), uint64(5200+i*300+n*150)
			hit := float64(cached) / float64(cached+input)
			// One session goes through another provider, so a split or a filter by provider has two.
			provider := "test-provider"
			if session.SessionID == "a-3" {
				provider = "second-provider"
			}
			row := agents.CallRow{
				Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID, Path: session.Path, Cwd: session.Cwd,
				Call: agents.CallRecord{
					Key: session.SessionID + "-" + string(rune('a'+n)), SessionID: session.SessionID, StartedAtMs: at,
					Model: session.Model, Effort: "medium", Provider: provider,
					Tokens:       agents.CallTokens{Input: tokens(input), Output: tokens(output), CacheRead: tokens(cached), CacheWrite5m: tokens(uint64(300 + n*40))},
					FirstTokenMs: &first, DurationMs: &duration, RequestID: "req-" + session.SessionID + "-" + string(rune('a'+n)),
				},
				Cost:         &agents.CallCost{USD: float64(input)*0.000003 + float64(output)*0.000015 + float64(cached)*0.0000003},
				CacheHitRate: &hit,
				Speed:        &agents.CallSpeed{Kind: "measured", TokensPerSecond: float64(output) / (float64(duration-first) / 1000)},
			}
			// Each request names its lines in the session file as Core's cache read it, and the prompt
			// that began its turn, which every request of the session but the last shares; the
			// session without a folder has no prompt its plugin reports.
			row.ReadBytes, row.Generation = 64_000, int64(9100+i)
			row.Call.Range = agents.ByteRange{Start: uint64(20_000 - n*4_000), End: uint64(23_000 - n*4_000)}
			if session.Cwd != "" {
				prompt := agents.ByteRange{Start: 4_000, End: 4_600}
				row.Call.PromptRange, row.PromptPreview = &prompt, session.Title
			}
			// Core tells how full each request's context was: the prompt it sent and, for the model
			// whose window the plugin listed, the share of that window.
			prompt := input + cached + uint64(300+n*40)
			row.Context = &agents.CallContext{Tokens: prompt}
			if session.Model == "test-model-large" {
				window, share := uint64(200_000), float64(prompt)/200_000
				row.Context.Window, row.Context.Share = &window, &share
			}
			// The responses ask for a few tool calls, and one request was stopped before it finished.
			uses := uint64(n%3 + i%2)
			row.Call.ToolUses = &uses
			if i == 1 && n == 0 {
				row.Call.Cancelled = true
			}
			// The plugins say what each request was for: the main conversation, or a subagent the
			// first session started; the agent of the session without a folder names none.
			switch {
			case session.SessionID == "a-4":
			case i == 0 && n == 2:
				row.Call.Purpose = "subagent"
			default:
				row.Call.Purpose = "main"
			}
			if i == 2 && n == 1 {
				row.Call.ErrorCategory = "rateLimited"
				row.Call.Tokens.Output = nil
				row.Speed = nil
			}
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Call.StartedAtMs > rows[j].Call.StartedAtMs })
	return rows
}

// testResetLimits are an allowance the agent reported three days ago, whose windows have both
// reset since: Claude Code's transcripts carry no quota, so Lithe has nothing newer.
func testResetLimits() []agents.RateSnapshot {
	return []agents.RateSnapshot{{
		AtMs: ago(65 * time.Hour), Plan: "Team", PluginID: testPlugin, AgentID: "alpha",
		Windows: []agents.RateWindow{
			{ID: "primary", UsedPercent: 45, WindowMinutes: 300, ResetsAtMs: testNow.Add(-62 * time.Hour).UnixMilli()},
			{ID: "secondary", UsedPercent: 18, WindowMinutes: 10080, ResetsAtMs: testNow.Add(4 * 24 * time.Hour).UnixMilli()},
		},
	}}
}

// testLimits are the agents' latest allowance.
func testLimits() []agents.RateSnapshot {
	return []agents.RateSnapshot{{
		AtMs: ago(20 * time.Minute), Plan: "Team", PluginID: testPlugin, AgentID: "alpha",
		Windows: []agents.RateWindow{
			{ID: "primary", UsedPercent: 42, WindowMinutes: 300, ResetsAtMs: testNow.Add(3 * time.Hour).UnixMilli()},
			{ID: "secondary", UsedPercent: 18, WindowMinutes: 10080, ResetsAtMs: testNow.Add(4 * 24 * time.Hour).UnixMilli()},
		},
	}}
}

// testLibrary is the library of the synthetic data: what each agent has and which items are on.
func testLibrary() agents.LibraryView {
	alphaServers := []agents.AgentServer{
		{Name: "docs-search", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-search-server"}, Origin: agents.OriginUser, InLibrary: true},
		{Name: "browser", Transport: "stdio", Command: "browser-mcp", Origin: agents.OriginAgent, Provider: "Alpha Agent"},
		// The agent's own file holds a server of the name a CLI plugin's server has too.
		{Name: "browser", Transport: "http", URL: "https://mcp.example.test/browser", Origin: agents.OriginUser},
	}
	betaServers := []agents.AgentServer{
		{Name: "issue-tracker", Transport: "http", URL: "https://mcp.example.test/other", HeaderNames: []string{"Authorization"}, Origin: agents.OriginUser},
		{Name: "notes", Transport: "stdio", Command: "notes-mcp", Args: []string{"--read-only"}, Origin: agents.OriginUser},
	}
	view := agents.LibraryView{
		Directory:          testHome + "/.lithe/agent-library",
		Revision:           "rev-1",
		PortableHookEvents: testPortableHookEvents(),
		Library: agents.Library{
			MCPServers: []agents.LibraryServer{
				{Name: "docs-search", Transport: "stdio", Command: "npx", Args: []string{"-y", "docs-search-server"}},
				{Name: "issue-tracker", Transport: "http", URL: "https://mcp.example.test/issues"},
			},
			Hooks: []agents.LibraryHook{
				{ID: "hook-1", Event: "PostToolUse", Matcher: "Edit|Write", Command: "make fmt", TimeoutSeconds: 30},
			},
			Instructions: agents.LibraryInstructions{
				Sets: []agents.InstructionSet{
					// Team rules is on for every agent; Reviews is off and would go to Alpha alone.
					{ID: "set-1", Name: "Team rules", Text: "Write the test before the fix.\nKeep each commit to one change.\nRun the checks before you push.", On: true},
					{ID: "set-2", Name: "Reviews", Text: "Name the file and line of every finding.", Agents: []string{alphaKey}},
				},
				Agents: map[string]agents.AgentInstructions{alphaKey: {Enabled: true}},
			},
		},
		Skills: []agents.LibrarySkill{
			{Name: "release-notes", Description: "Drafts release notes from the merged changes", Agents: map[string]string{alphaKey: agents.ItemOn, betaKey: agents.ItemOff}},
			{Name: "triage", Description: "Sorts new issues by area", Agents: map[string]string{alphaKey: agents.ItemOff, betaKey: agents.ItemOff}},
		},
		States: agents.LibraryStates{
			MCPServers: map[string]map[string]string{
				"docs-search":   {alphaKey: agents.ItemOn, betaKey: agents.ItemOff},
				"issue-tracker": {alphaKey: agents.ItemOff, betaKey: agents.ItemConflict},
			},
			Hooks: map[string]map[string]string{
				"hook-1": {alphaKey: agents.ItemOn, betaKey: agents.ItemUnsupported},
			},
		},
		Agents: []agents.LibraryAgent{
			{
				Agent: alphaKey, PluginID: testPlugin, AgentID: "alpha", DisplayName: "Alpha Agent", MayConfigure: true, Editable: true,
				Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.alpha/AGENTS.md", State: agents.InstructionsCurrent},
				Skills: &agents.AgentSkills{Path: testHome + "/.alpha/skills", Items: []agents.AgentSkill{
					{Name: "release-notes", Kind: "library", Description: "Drafts release notes from the merged changes"},
					{Name: "team-style", Kind: "link", Description: "The team's style guide"},
					{Name: "local-notes", Kind: "own", Description: "Notes kept by hand"},
				}},
				MCPServers: alphaServers,
				// Alpha keeps every field of a server; Beta keeps variables alone, so it cannot keep a
				// server switched off.
				ServerSupport: &agents.ServerSupport{Transports: []string{"stdio", "http", "sse"},
					Fields: []string{"environment", "headers", "enabled", "disabledTools", "startupTimeout", "callTimeout"}},
				Hooks: []agents.AgentHook{
					{Event: "PostToolUse", Matcher: "Edit|Write", Command: "make fmt", TimeoutSeconds: 30, Origin: agents.OriginUser, InLibrary: true},
				},
				HookEvents: []string{"PreToolUse", "PostToolUse", "Stop"},
				// Two installs of one CLI plugin report the same skill twice.
				ProvidedSkills: []agents.ProvidedSkill{
					{Name: "review", Description: "Reviews the current change", Provider: "Alpha Agent"},
					{Name: "review", Description: "Reviews the current change", Provider: "Alpha Agent"},
				},
				Targets: &agents.AgentConfigurationFiles{MCPServers: true, Hooks: true},
			},
			{
				Agent: betaKey, PluginID: testPlugin, AgentID: "beta", DisplayName: "Beta Agent", MayConfigure: true, Editable: true,
				Instructions:  &agents.AgentInstructionsFile{Path: testHome + "/.beta/BETA.md", State: agents.InstructionsEdited, OwnLines: 3},
				Skills:        &agents.AgentSkills{Path: testHome + "/.beta/skills"},
				MCPServers:    betaServers,
				ServerSupport: &agents.ServerSupport{Transports: []string{"stdio", "http"}, Fields: []string{"environment", "headers"}},
				Hooks: []agents.AgentHook{
					{Event: "Stop", Command: "notify-send done", Origin: agents.OriginUser},
				},
				Targets: &agents.AgentConfigurationFiles{MCPServers: true},
			},
		},
	}
	addTestDocuments(&view)
	addTestEnvironment(&view)
	return view
}

// testPortableHookEvents are the portable hook events as Core lists them, with their matchers.
func testPortableHookEvents() []agents.PortableHookEvent {
	return []agents.PortableHookEvent{
		{Event: "turn-end", Matchers: []string{}},
		{Event: "after-tool", Matchers: []string{"shell", "edit"}},
		{Event: "before-tool", Matchers: []string{"shell", "edit"}},
		{Event: "prompt-submit", Matchers: []string{}},
		{Event: "session-start", Matchers: []string{"startup", "resume", "clear", "compact", "fork"}},
	}
}

// foundServersOf groups the servers view's agents hold outside the library as Core's found does:
// by name, the copies that differ in transport, command, arguments, URL or the names of their
// variables as distinct versions. A group whose name the library holds is not importable; any
// other imports from the agent of its first copy that is the user's own, or else its first.
func foundServersOf(view agents.LibraryView) []agents.FoundServer {
	var groups []agents.FoundServer
	at := map[string]int{}
	versions := map[string][]string{}
	inLibrary, fromUser := map[string]bool{}, map[string]bool{}
	for _, server := range view.Library.MCPServers {
		inLibrary[server.Name] = true
	}
	for _, agent := range view.Agents {
		for index, server := range agent.MCPServers {
			if server.InLibrary {
				continue
			}
			i, ok := at[server.Name]
			if !ok {
				i = len(groups)
				at[server.Name] = i
				group := agents.FoundServer{Name: server.Name, InLibrary: inLibrary[server.Name]}
				switch {
				case group.InLibrary:
					group.Reason = "agentLibrary.serverExists"
				case len(view.Library.MCPServers) >= maxLibraryItems:
					group.Reason = "agentLibrary.libraryFull"
				default:
					group.Importable = true
				}
				groups = append(groups, group)
			}
			group := &groups[i]
			version := strings.Join([]string{server.Transport, server.Command, strings.Join(server.Args, "\x00"), server.URL,
				strings.Join(server.EnvironmentNames, "\x00"), strings.Join(server.HeaderNames, "\x00")}, "\x01")
			variant := slices.Index(versions[server.Name], version)
			if variant < 0 {
				variant = len(versions[server.Name])
				versions[server.Name] = append(versions[server.Name], version)
			}
			group.Variants = len(versions[server.Name])
			group.Copies = append(group.Copies, agents.FoundServerCopy{Agent: agent.Agent, Index: index, Variant: variant, DiffersFromLibrary: group.InLibrary})
			if user := server.Origin == agents.OriginUser; group.Importable && (group.ImportFrom == "" || user && !fromUser[server.Name]) {
				group.ImportFrom, fromUser[server.Name] = agent.Agent, user
			}
		}
	}
	return groups
}

// foundHooksOf groups the hooks view's agents run outside the library as Core's found does: by
// event, matcher, command and timeout in the library's terms, a copy that is a portable event
// under it, each group importable while the library has room.
func foundHooksOf(view agents.LibraryView) []agents.FoundHook {
	var groups []agents.FoundHook
	at := map[string]int{}
	for _, agent := range view.Agents {
		for index, hook := range agent.Hooks {
			if hook.InLibrary {
				continue
			}
			group := agents.FoundHook{Event: hook.Event, Matcher: hook.Matcher, Command: hook.Command, TimeoutSeconds: hook.TimeoutSeconds}
			if hook.Portable != nil {
				group.Event, group.Matcher = hook.Portable.Event, hook.Portable.Matcher
			}
			key := hookGroupKey(group)
			i, ok := at[key]
			if !ok {
				i = len(groups)
				at[key] = i
				group.Importable = len(view.Library.Hooks) < maxLibraryItems
				if !group.Importable {
					group.Reason = "agentLibrary.libraryFull"
				}
				groups = append(groups, group)
			}
			groups[i].Copies = append(groups[i].Copies, agents.FoundCopy{Agent: agent.Agent, Index: index})
		}
	}
	return groups
}

// testProviders are the agents' model providers of the synthetic data. Alpha's CLI configuration
// keeps its list: they come from its own file, with a built-in provider, a disabled one with a key
// Lithe keeps, one without any key, profiles and an account, and it takes every change. Lithe keeps
// Beta's list: its configuration holds the provider in effect, with a key, and Lithe keeps another
// saved and not in effect; Beta's model comes from an environment variable, which no change of a
// file overrides, and its plugin reports no enabled state, profiles or account.
func testProviders() agents.ProvidersView {
	alphaFile := testHome + "/.alpha/config.toml"
	user := &agents.ValueSource{Layer: agents.LayerUser, File: "config", Path: alphaFile}
	yes, no := true, false
	configuration := agents.OriginConfiguration
	return agents.ProvidersView{Agents: []agents.ProvidersAgent{
		{
			Agent: alphaKey, PluginID: testPlugin, AgentID: "alpha", DisplayName: "Alpha Agent", MayConfigure: true,
			Operations: []string{agents.ProviderOpAdd, agents.ProviderOpUpdate, agents.ProviderOpRemove, agents.ProviderOpSetEnabled,
				agents.ProviderOpSetModel, agents.ProviderOpSetCurrent, agents.ProviderOpSetProfile},
			ListKeptBy: agents.ListKeptByCLI,
			Files:      []agents.ProviderFile{{ID: "config", Path: alphaFile, Exists: true}},
			CLIVersion: "1.4.0",
			Model:      &agents.CurrentModel{ID: "test-model-large", Source: user},
			Provider:   &agents.CurrentProvider{ID: "test-provider", Name: "Test Provider", Source: user},
			Providers: []agents.ModelProvider{
				{ID: "default-provider", Name: "Default Provider", BaseURL: "https://api.example.test/v1", Protocol: "responses",
					KeyVariable: "DEFAULT_PROVIDER_KEY", BuiltIn: true, Origin: configuration, Source: &agents.ValueSource{Layer: agents.LayerDefault}},
				{ID: "test-provider", Name: "Test Provider", BaseURL: "https://gateway.example.test/v1", Protocol: "responses",
					KeyVariable: "TEST_PROVIDER_KEY", HeaderNames: []string{"X-Team"}, Enabled: &yes, Origin: configuration, Source: user},
				{ID: "relay", Name: "Relay", BaseURL: "https://relay.example.test", Protocol: "chat", KeySet: true, Enabled: &no,
					Saved: true, Origin: configuration, Source: user},
				{ID: "spare", Name: "Spare", BaseURL: "https://spare.example.test/v1", Protocol: "chat", Enabled: &yes, Origin: configuration, Source: user},
			},
			Profiles: []agents.ProviderProfile{
				{Name: "fast", Model: "test-model-small", Provider: "test-provider", Source: user},
				{Name: "review", Model: "test-model-large", Source: user},
			},
			Profile: &agents.CurrentProfile{Name: "fast", Source: user},
			Account: &agents.ProviderAccount{Label: "Team plan"},
			Targets: &agents.ProviderTargets{Providers: "config", Model: "config", Provider: "config", Profile: "config"},
		},
		{
			Agent: betaKey, PluginID: testPlugin, AgentID: "beta", DisplayName: "Beta Agent", MayConfigure: true,
			Operations: []string{agents.ProviderOpAdd, agents.ProviderOpUpdate, agents.ProviderOpRemove, agents.ProviderOpSetModel, agents.ProviderOpSetCurrent},
			ListKeptBy: agents.ListKeptByLithe,
			Files:      []agents.ProviderFile{{ID: "settings", Path: testHome + "/.beta/settings.json", Exists: true}},
			Model:      &agents.CurrentModel{ID: "test-model-small", Source: &agents.ValueSource{Layer: agents.LayerEnvironment, Variable: "BETA_MODEL"}},
			Provider:   &agents.CurrentProvider{ID: "test-provider", Source: &agents.ValueSource{Layer: agents.LayerDefault}},
			Providers: []agents.ModelProvider{
				{ID: "test-provider", Name: "Test Provider", BaseURL: "https://gateway.example.test/v1", KeySet: true, Saved: true,
					Origin: configuration, Model: "test-model-small",
					Source: &agents.ValueSource{Layer: agents.LayerUser, File: "settings", Path: testHome + "/.beta/settings.json"}},
				{ID: "backup-gateway", Name: "Backup Gateway", BaseURL: "https://backup.example.test/v1", Saved: true,
					Origin: agents.OriginLithe, Model: "test-model-mini"},
			},
			EnvironmentNames: []string{"BETA_MODEL"},
			Targets:          &agents.ProviderTargets{Providers: "settings", Model: "settings", Provider: "settings"},
		},
	}}
}

// savedLibrary is one agentLibrary.save the window made.
type savedLibrary struct {
	revision string
	library  agents.Library
}

// appliedChange is one agentLibrary.apply the window made.
type appliedChange struct {
	agent  string
	change agents.LibraryChange
}

// fakeSource answers like Core over the synthetic data and records every call. fail makes a
// method fail, by its name.
type fakeSource struct {
	mu sync.Mutex
	// resumeQueries and exportQueries are what the session tools asked for; exported, when set,
	// is what the next export answers.
	resumeQueries []resumeQuery
	exportQueries []agents.ExportQuery
	exported      *agents.Exported
	// subagentQueries are the sessions whose subagents were read, as agent NUL session ID;
	// withSubagents makes a-1 report its two subagents, which no other test lays out.
	subagentQueries []string
	withSubagents   bool
	sessions        []agents.RecordedSession
	calls           []agents.CallRow
	limits          []agents.RateSnapshot
	found           []agents.FoundSession
	library         agents.LibraryView
	imported        agents.SkillImported
	unlinked        uint64
	fail            map[string]error
	// hold blocks a method's calls until the test closes its channel.
	hold map[string]chan struct{}
	// searchHook, when set, runs at the start of every search and fails it with the error it
	// returns, or holds it until the test says so.
	searchHook func(ctx context.Context, query agents.SearchQuery) error

	statsQueries []agents.StatsQuery
	// heatQueries are the reads of the activity calendar, and rankQueries those of the sums by folder
	// that rank the projects: both follow the overview's read as well.
	heatQueries   []agents.StatsQuery
	rankQueries   []agents.StatsQuery
	callsQueries  []agents.CallsQuery
	listQueries   []agents.ListQuery
	searchQueries []agents.SearchQuery
	reads         int
	saves         []savedLibrary
	// modelReplaced is what a change of the model answers Core replaced along with it; nil is nothing.
	modelReplaced *agents.ProvidersReplaced
	changes       []appliedChange
	imports       []agents.SkillImport
	itemImports   int
	removedSkills []string
	// parsed is what a read of pasted text answers, and pastes the texts read, in order.
	parsed agents.ParsedServers
	pastes []string
	// libraryQueries are the filters of the library's reads, in order.
	libraryQueries []agents.LibraryQuery

	// syncs is what the next save answers of each agent's instruction block; nil answers as Core
	// does, by the state of the file. importSyncs is the same for an import.
	syncs, importSyncs []agents.InstructionSync
	instructionImports []appliedImport

	providers agents.ProvidersView
	// backups are what Core keeps of each agent's files by agent key: both views give an agent the
	// same backup, whichever of the library and the providers changed its files.
	backups         map[string]*agents.ConfigBackup
	providerReads   int
	providerChanges []appliedProviderChange
	restores        []restoredConfiguration
	restoreReply    *agents.ConfigRestored
	// modelShows are the agentProviders.showModels the window made, in order.
	modelShows []modelSwitch

	// versionSpecs are the newest versions the plugins report, by agent key; versionReads are the
	// agents.cliVersions the window made, in order.
	versionSpecs map[string]versionSpec
	versionReads []versionRead

	// plansFake is what Core keeps and answers of the plans.
	plansFake plansFake
	// skillsFake is what Core keeps and answers of the library skills' files and folders.
	skillsFake skillsFake
	// serversFake is what Core finds checking the library's servers and the processes that run them.
	serversFake serversFake
	// environmentFake is what Core keeps of the environment variables' values.
	environmentFake environmentFake

	// allowanceFake is what the plugins answer of the allowance now and the history Core kept of it.
	allowanceFake allowanceFake
	// pricingFake is what Core keeps of the currency, the exchange rates and the prices.
	pricingFake pricingFake
}

// appliedImport is one import of an agent's own instructions the window made.
type appliedImport struct {
	agent  string
	source agents.InstructionsImport
}

// restoredConfiguration is one agentProviders.restore the window made.
type restoredConfiguration struct {
	agent               string
	discardLaterChanges bool
}

// modelSwitch is one agentProviders.showModels the window made.
type modelSwitch struct {
	agent      string
	show, hide []string
}

// appliedProviderChange is one agentProviders.apply the window made.
type appliedProviderChange struct {
	agent  string
	change agents.ProviderChange
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		sessions: testSessions(), calls: testCalls(), limits: testLimits(), library: testLibrary(), providers: testProviders(),
		fail: map[string]error{}, hold: map[string]chan struct{}{}, backups: map[string]*agents.ConfigBackup{},
		versionSpecs: map[string]versionSpec{}, plansFake: testPlans(), skillsFake: testSkills(), serversFake: newServersFake(),
		environmentFake: testEnvironment(),

		allowanceFake: newAllowanceFake(),
	}
}

func (f *fakeSource) failure(method string) error { return f.fail[method] }

// held blocks a call of method until the test releases it, when the test holds the method.
func (f *fakeSource) held(ctx context.Context, method string) error {
	f.mu.Lock()
	gate := f.hold[method]
	f.mu.Unlock()
	if gate == nil {
		return nil
	}
	select {
	case <-gate:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// kept are the requests a query keeps: from sinceMs, before untilMs when that is not 0.
func (f *fakeSource) kept(sinceMs, untilMs int64, keys []string, session string) []agents.CallRow {
	var rows []agents.CallRow
	for _, row := range f.calls {
		if row.Call.StartedAtMs < sinceMs || (untilMs != 0 && row.Call.StartedAtMs >= untilMs) || (len(keys) > 0 && !contains(keys, row.Agent)) || (session != "" && row.Call.SessionID != session) {
			continue
		}
		rows = append(rows, row)
	}
	return rows
}

func contains(values []string, value string) bool {
	for _, one := range values {
		if one == value {
			return true
		}
	}
	return false
}

func (f *fakeSource) ListPage(_ context.Context, query agents.ListQuery) (agents.SessionList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listQueries = append(f.listQueries, query)
	if err := f.failure("ListPage"); err != nil {
		return agents.SessionList{}, err
	}
	var kept []agents.RecordedSession
	for _, session := range f.sessions {
		if (len(query.Agents) > 0 && !contains(query.Agents, session.Agent)) || (query.Cwd != "" && session.Cwd != query.Cwd) ||
			session.UpdatedAtMs < query.ActiveSinceMs {
			continue
		}
		if !query.Titles {
			session.Title = ""
		}
		kept = append(kept, session)
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].UpdatedAtMs > kept[j].UpdatedAtMs })
	list := agents.SessionList{Total: uint64(len(kept)), Sessions: []agents.RecordedSession{}}
	at := map[string]int{}
	for _, session := range kept {
		i, ok := at[session.Cwd]
		if !ok {
			i = len(list.Groups)
			at[session.Cwd] = i
			list.Groups = append(list.Groups, agents.SessionGroup{Cwd: session.Cwd, UpdatedAtMs: session.UpdatedAtMs, Category: folderCategoryOf(session.Cwd)})
		}
		list.Groups[i].Count++
	}
	limit := query.Limit
	if limit == 0 {
		limit = 100
	}
	if query.Offset < len(kept) {
		list.Sessions = kept[query.Offset:min(len(kept), query.Offset+limit)]
	}
	return list, nil
}

func (f *fakeSource) SearchSessions(ctx context.Context, query agents.SearchQuery) ([]agents.FoundSession, error) {
	f.mu.Lock()
	hook := f.searchHook
	f.mu.Unlock()
	if hook != nil {
		if err := hook(ctx, query); err != nil {
			f.mu.Lock()
			f.searchQueries = append(f.searchQueries, query)
			f.mu.Unlock()
			return nil, err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchQueries = append(f.searchQueries, query)
	if err := f.failure("SearchSessions"); err != nil {
		return nil, err
	}
	var found []agents.FoundSession
	for _, one := range f.found {
		if len(query.Agents) > 0 && !contains(query.Agents, one.Session.Agent) {
			continue
		}
		// Core reads a snippet only for a search that asks for them.
		if !query.Snippets {
			one.Hit.Snippet, one.Hit.SnippetMatches = "", nil
		}
		found = append(found, one)
	}
	if query.Limit > 0 && len(found) > query.Limit {
		found = found[:query.Limit]
	}
	return found, nil
}

func (f *fakeSource) ReadLibrary(_ context.Context, query agents.LibraryQuery) (agents.LibraryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	f.libraryQueries = append(f.libraryQueries, query)
	if err := f.failure("ReadLibrary"); err != nil {
		return agents.LibraryView{}, err
	}
	view := f.library
	view.Agents = slices.Clone(view.Agents)
	for i := range view.Agents {
		view.Agents[i].Backup = f.backups[view.Agents[i].Agent]
		// The model keeps what it reads and compares it with what it reads next, as it does with an
		// answer decoded afresh: the instruction file and the instructions are copies, not the
		// fake's own, which a later write or restore changes in place.
		if file := view.Agents[i].Instructions; file != nil {
			copied := *file
			view.Agents[i].Instructions = &copied
		}
		view.Agents[i].Environment = slices.Clone(view.Agents[i].Environment)
		if targets := view.Agents[i].Targets; targets != nil {
			copied := *targets
			view.Agents[i].Targets = &copied
		}
		for _, documents := range []**agents.AgentDocuments{&view.Agents[i].Subagents, &view.Agents[i].Commands, &view.Agents[i].Rules} {
			if *documents != nil {
				copied := **documents
				copied.Items = slices.Clone(copied.Items)
				*documents = &copied
			}
		}
	}
	view.States.Subagents = cloneDocumentStates(f.library.States.Subagents)
	view.States.Commands = cloneDocumentStates(f.library.States.Commands)
	view.States.Rules = cloneDocumentStates(f.library.States.Rules)
	view.States.Environment = cloneDocumentStates(f.library.States.Environment)
	view.Library.Environment = slices.Clone(f.library.Library.Environment)
	view.Library.Instructions.Agents = maps.Clone(f.library.Library.Instructions.Agents)
	view.Library.Instructions.Sets = slices.Clone(f.library.Library.Instructions.Sets)
	for i := range view.Library.Instructions.Sets {
		view.Library.Instructions.Sets[i].Agents = slices.Clone(view.Library.Instructions.Sets[i].Agents)
	}
	if len(f.library.States.MCPServers) > 0 {
		servers := make(map[string]map[string]string, len(f.library.States.MCPServers))
		for name, states := range f.library.States.MCPServers {
			servers[name] = maps.Clone(states)
		}
		view.States.MCPServers = servers
	}
	view.Found.MCPServers = foundServersOf(view)
	view.Found.Hooks = foundHooksOf(view)
	view.Found.Subagents = foundDocumentsOf(view, agents.CategorySubagents)
	view.Found.Commands = foundDocumentsOf(view, agents.CategoryCommands)
	view.Found.Rules = foundDocumentsOf(view, agents.CategoryRules)
	view.Found.Environment = f.foundVariablesOf(view)
	if query.Filtered() {
		view.Matches = libraryMatches(view, query)
	}
	return view, nil
}

// libraryMatches keeps and orders the items of view as Core does for query: the text in a name
// (a skill's description, a hook's event, matcher and command too) ignoring case, the agent's
// presence, and the order by name or by how many agents have the item on.
func libraryMatches(view agents.LibraryView, query agents.LibraryQuery) *agents.LibraryMatches {
	text := strings.ToLower(query.Query)
	keep := func(states map[string]string, fields ...string) bool {
		if text != "" && !slices.ContainsFunc(fields, func(field string) bool { return strings.Contains(strings.ToLower(field), text) }) {
			return false
		}
		if query.Agent != "" {
			state, ok := states[query.Agent]
			if !ok || (query.Presence == agents.PresencePresent) != (state == agents.ItemOn) {
				return false
			}
		}
		return true
	}
	on := func(states map[string]string) int {
		n := 0
		for _, state := range states {
			if state == agents.ItemOn {
				n++
			}
		}
		return n
	}
	order := func(keys []string, states func(string) map[string]string) []string {
		switch query.Sort {
		case agents.SortByName:
			slices.Sort(keys)
		case agents.SortByAgents:
			sort.SliceStable(keys, func(i, j int) bool { return on(states(keys[i])) > on(states(keys[j])) })
		}
		return keys
	}
	matches := &agents.LibraryMatches{MCPServers: []string{}, Hooks: []string{}, Skills: []string{}, Subagents: []string{}, Commands: []string{}, Rules: []string{}, Environment: []string{}}
	for _, server := range view.Library.MCPServers {
		if keep(view.States.MCPServers[server.Name], server.Name) {
			matches.MCPServers = append(matches.MCPServers, server.Name)
		}
	}
	for _, hook := range view.Library.Hooks {
		if keep(view.States.Hooks[hook.ID], hook.ID, hook.Event, hook.Matcher, hook.Command) {
			matches.Hooks = append(matches.Hooks, hook.ID)
		}
	}
	skills := map[string]map[string]string{}
	for _, skill := range view.Skills {
		skills[skill.Name] = skill.Agents
		if keep(skill.Agents, skill.Name, skill.Description) {
			matches.Skills = append(matches.Skills, skill.Name)
		}
	}
	order(matches.MCPServers, func(key string) map[string]string { return view.States.MCPServers[key] })
	order(matches.Hooks, func(key string) map[string]string { return view.States.Hooks[key] })
	order(matches.Skills, func(key string) map[string]string { return skills[key] })
	for _, category := range agents.DocumentCategories {
		states := view.States.Documents(category)
		var keys []string
		for _, document := range view.Library.Documents(category) {
			if keep(states[document.Name], document.Name, document.Description) {
				keys = append(keys, document.Name)
			}
		}
		keys = order(append([]string{}, keys...), func(key string) map[string]string { return states[key] })
		switch category {
		case agents.CategorySubagents:
			matches.Subagents = keys
		case agents.CategoryCommands:
			matches.Commands = keys
		case agents.CategoryRules:
			matches.Rules = keys
		}
	}
	for _, variable := range view.Library.Environment {
		if keep(view.States.Environment[variable.Name], variable.Name, variable.Note) {
			matches.Environment = append(matches.Environment, variable.Name)
		}
	}
	order(matches.Environment, func(key string) map[string]string { return view.States.Environment[key] })
	return matches
}

func (f *fakeSource) ReadProviders(_ context.Context) (agents.ProvidersView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providerReads++
	if err := f.failure("ReadProviders"); err != nil {
		return agents.ProvidersView{}, err
	}
	view := f.providers
	view.Agents = slices.Clone(view.Agents)
	for i := range view.Agents {
		view.Agents[i].Backup = f.backups[view.Agents[i].Agent]
	}
	return view, nil
}

// ApplyProviders records the change and, as Core does, backs up the agent's configuration the
// first time it changes. A change of the model answers modelReplaced, the values Core would change
// along with it.
func (f *fakeSource) ApplyProviders(ctx context.Context, agent string, change agents.ProviderChange) (agents.ProvidersApplied, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ProvidersApplied{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providerChanges = append(f.providerChanges, appliedProviderChange{agent, change})
	if err := f.failure("ApplyProviders"); err != nil {
		return agents.ProvidersApplied{}, err
	}
	f.setBackup(agent, func(backup **agents.ConfigBackup) {
		if *backup == nil {
			*backup = &agents.ConfigBackup{SavedAtMs: testNow.UnixMilli()}
		}
	})
	applied := agents.ProvidersApplied{Changed: true}
	if change.Op == agents.ProviderOpSetModel {
		applied.Replaced = f.modelReplaced
	}
	return applied, nil
}

// RestoreConfiguration records the restore and, as Core does, refuses one over later changes unless
// they may go, then drops the backup. Like Core it takes an agent the library lists, with or
// without providers.
func (f *fakeSource) RestoreConfiguration(ctx context.Context, agent string, options agents.RestoreOptions) (agents.ConfigRestored, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ConfigRestored{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	discardLaterChanges := options.DiscardLaterChanges
	f.restores = append(f.restores, restoredConfiguration{agent, discardLaterChanges})
	if err := f.failure("RestoreConfiguration"); err != nil {
		return agents.ConfigRestored{}, err
	}
	var refused error
	f.setBackup(agent, func(backup **agents.ConfigBackup) {
		switch {
		case *backup == nil:
			refused = refusal("agentProviders.noBackup")
		case (*backup).ModifiedSince && !discardLaterChanges:
			refused = refusal("agentProviders.changedSinceApply")
		default:
			*backup = nil
		}
	})
	if refused != nil {
		return agents.ConfigRestored{}, refused
	}
	// A restore that puts an agent's instruction file back stops the agent following the library,
	// as Core does, so the next read shows its switch off.
	if options.SkipUnresolved && f.restoreReply != nil {
		return *f.restoreReply, nil
	}
	restored := agents.ConfigRestored{Restored: true}
	if settings, ok := f.library.Library.Instructions.Agents[agent]; ok && settings.Enabled && libraryAgentOf(&f.library, agent) != nil {
		settings.Enabled = false
		f.library.Library.Instructions.Agents[agent] = settings
		restored.Unfollowed = true
	}
	return restored, nil
}

// ShowModels records the call and, as Core does, keeps the switches: the next read gives each listed
// model its Shown. A model the agent does not list is refused as agentProviders.unknownModel, an ID in
// both lists or a call with neither as agentProviders.invalidChange.
func (f *fakeSource) ShowModels(ctx context.Context, agent string, show, hide []string) (bool, error) {
	return f.ChangeModelVisibility(ctx, agent, agents.ShowModelsChange{Show: show, Hide: hide})
}

func (f *fakeSource) ChangeModelVisibility(ctx context.Context, agent string, change agents.ShowModelsChange) (bool, error) {
	if err := userOnly(ctx); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(change.Show) > 0 || len(change.Hide) > 0 {
		f.modelShows = append(f.modelShows, modelSwitch{agent, slices.Clone(change.Show), slices.Clone(change.Hide)})
	}
	if err := f.failure("ShowModels"); err != nil {
		return false, err
	}
	hasBuiltin := len(change.Show)+len(change.Hide) > 0
	hasGlobal := len(change.ShowGlobal)+len(change.HideGlobal) > 0 || change.HideBuiltin != nil
	if !hasBuiltin && !hasGlobal {
		return false, refusal("agentProviders.invalidChange")
	}
	for i := range f.providers.Agents {
		if f.providers.Agents[i].Agent != agent {
			continue
		}
		changed := false
		if hasBuiltin {
			listed := slices.Clone(f.providers.Agents[i].Models)
			set := func(ids []string, shown bool) error {
				for _, id := range ids {
					at := slices.IndexFunc(listed, func(m agents.ListedModel) bool { return m.ID == id })
					if at < 0 {
						return refusal("agentProviders.unknownModel")
					}
					if slices.Contains(change.Show, id) && slices.Contains(change.Hide, id) {
						return refusal("agentProviders.invalidChange")
					}
					changed = changed || listed[at].Shown != shown
					listed[at].Shown = shown
				}
				return nil
			}
			if err := set(change.Show, true); err != nil {
				return false, err
			}
			if err := set(change.Hide, false); err != nil {
				return false, err
			}
			f.providers.Agents[i].Models = listed
		}
		if hasGlobal {
			hidden := slices.Clone(f.providers.Agents[i].HiddenGlobalModels)
			for _, id := range change.ShowGlobal {
				if slices.Contains(change.HideGlobal, id) {
					return false, refusal("agentProviders.invalidChange")
				}
				if idx := slices.Index(hidden, id); idx >= 0 {
					hidden = slices.Delete(hidden, idx, idx+1)
					changed = true
				}
			}
			for _, id := range change.HideGlobal {
				if !slices.Contains(hidden, id) {
					hidden = append(hidden, id)
					changed = true
				}
			}
			f.providers.Agents[i].HiddenGlobalModels = hidden
			if change.HideBuiltin != nil && f.providers.Agents[i].HideBuiltinModels != *change.HideBuiltin {
				f.providers.Agents[i].HideBuiltinModels = *change.HideBuiltin
				changed = true
			}
		}
		return changed, nil
	}
	return false, refusal("agentLibrary.unknownAgent")
}

// userOnly refuses, as Core does, a change whose request is not of the user's own action: Core
// changes the library, an agent's files and its providers only for origin.source=user.
func userOnly(ctx context.Context) error {
	if core.OriginOf(ctx).Operation == "" {
		return &core.Error{Code: core.CodePermissionDenied, Details: "agentLibrary.userActionRequired", Message: "private detail"}
	}
	return nil
}

// refusal is Core's refusal of a command with code in its details.
func refusal(code string) error {
	return &core.Error{Code: core.CodeInvalidRequest, Details: code, Message: "private detail"}
}

// setBackup changes the backup of the agent of key that both of the fake's views report. A change
// that leaves nil drops it.
func (f *fakeSource) setBackup(key string, change func(**agents.ConfigBackup)) {
	backup := f.backups[key]
	change(&backup)
	if backup == nil {
		delete(f.backups, key)
		return
	}
	f.backups[key] = backup
}

func (f *fakeSource) SaveLibrary(ctx context.Context, revision string, library agents.Library) (agents.LibrarySaved, error) {
	if err := userOnly(ctx); err != nil {
		return agents.LibrarySaved{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, savedLibrary{revision, library})
	if err := f.failure("SaveLibrary"); err != nil {
		return agents.LibrarySaved{}, err
	}
	f.saveEnvironment(&library)
	f.library.Library = library
	f.library.Revision = "rev-" + string(rune('1'+len(f.saves)))
	return agents.LibrarySaved{Revision: f.library.Revision, Instructions: f.followingSyncs(f.syncs)}, nil
}

// libraryAgentOf is the entry of the agent of key in the view, or nil.
func libraryAgentOf(view *agents.LibraryView, key string) *agents.LibraryAgent {
	for i := range view.Agents {
		if view.Agents[i].Agent == key {
			return &view.Agents[i]
		}
	}
	return nil
}

// followingSyncs is what Core answers of the instruction block of each agent that follows the
// library: given, when the test sets it, otherwise a write of every file Core may write (an edited
// block is skipped) which brings it up to date. The caller holds the lock.
func (f *fakeSource) followingSyncs(given []agents.InstructionSync) []agents.InstructionSync {
	if given != nil {
		return slices.Clone(given)
	}
	var out []agents.InstructionSync
	for i := range f.library.Agents {
		agent := &f.library.Agents[i]
		if !agent.MayConfigure || agent.Instructions == nil || !f.library.Library.Instructions.Agents[agent.Agent].Enabled {
			continue
		}
		switch agent.Instructions.State {
		case agents.InstructionsEdited:
			out = append(out, agents.InstructionSync{Agent: agent.Agent, Result: agents.SyncSkipped, Reason: "agentLibrary.otherInstructions"})
		case agents.InstructionsCurrent:
			out = append(out, agents.InstructionSync{Agent: agent.Agent, Result: agents.SyncUnchanged})
		default:
			agent.Instructions.State = agents.InstructionsCurrent
			out = append(out, agents.InstructionSync{Agent: agent.Agent, Result: agents.SyncWritten})
		}
	}
	return out
}

func (f *fakeSource) ApplyLibrary(ctx context.Context, agent string, change agents.LibraryChange) (bool, error) {
	if err := userOnly(ctx); err != nil {
		return false, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, appliedChange{agent, change})
	if err := f.failure("ApplyLibrary"); err != nil {
		return false, err
	}
	// Writing an agent's instruction block brings the file up to date, and Core leaves a block
	// edited outside Lithe as it is unless the write replaces it.
	if change.Category == "instructions" && change.Op == "write" {
		if file := libraryAgentOf(&f.library, agent); file != nil && file.Instructions != nil {
			if file.Instructions.State == agents.InstructionsEdited && !change.Replace {
				return false, refusal("agentLibrary.otherInstructions")
			}
			file.Instructions.State = agents.InstructionsCurrent
		}
	}
	// Core refuses to put a server into an agent that does not connect with its transport, one
	// switched off into an agent that cannot keep it so, and one with a variable without a value
	// into any agent.
	if change.Category == "mcpServers" && change.Op == "put" {
		at := slices.IndexFunc(f.library.Library.MCPServers, func(server agents.LibraryServer) bool { return server.Name == change.Name })
		held := libraryAgentOf(&f.library, agent)
		switch {
		case at < 0:
		case held != nil && held.ServerSupport != nil && len(held.ServerSupport.Transports) > 0 &&
			!slices.Contains(held.ServerSupport.Transports, f.library.Library.MCPServers[at].Transport):
			return false, refusal("agentLibrary.transportUnsupported")
		case f.library.Library.MCPServers[at].ValuesMissing():
			return false, refusal("agentLibrary.valueMissing")
		case f.library.Library.MCPServers[at].Off() && (held == nil || !held.ServerSupport.Keeps("enabled")):
			return false, refusal("agentLibrary.serverOff")
		}
	}
	// A variable is written into the agent's file, or taken out of it.
	if change.Category == agents.CategoryEnvironment {
		if err := f.applyVariable(agent, change); err != nil {
			return false, err
		}
	}
	// A document is written into the agent's directory, or its files are deleted.
	if slices.Contains(agents.DocumentCategories[:], change.Category) {
		if err := f.applyDocument(agent, change); err != nil {
			return false, err
		}
	}
	// A server put in or taken out of the agent's file is on or off there when the library is read
	// again.
	if states, ok := f.library.States.MCPServers[change.Name]; ok && change.Category == "mcpServers" {
		switch change.Op {
		case "put":
			states[agent] = agents.ItemOn
		case "remove":
			states[agent] = agents.ItemOff
		}
	}
	// Core backs up the files an MCP server, a hook or the instructions change before the first
	// change; a skill link replaces nothing of the agent's own, so it keeps nothing.
	if change.Category != "skills" {
		f.setBackup(agent, func(backup **agents.ConfigBackup) {
			if *backup == nil {
				*backup = &agents.ConfigBackup{SavedAtMs: testNow.UnixMilli()}
			}
		})
	}
	return true, nil
}

// ParseServers answers the servers the test set, as Core reads a pasted text; a text above 256 KiB
// is refused as Core refuses it.
func (f *fakeSource) ParseServers(ctx context.Context, text string) (agents.ParsedServers, error) {
	f.mu.Lock()
	f.pastes = append(f.pastes, text)
	f.mu.Unlock()
	if err := f.held(ctx, "ParseServers"); err != nil {
		return agents.ParsedServers{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.failure("ParseServers"); err != nil {
		return agents.ParsedServers{}, err
	}
	if len(text) > 256*1024 {
		return agents.ParsedServers{}, refusal("agentLibrary.textTooLarge")
	}
	return f.parsed, nil
}

// ImportItem copies the agent's server name into the library as Core does: it refuses a stale
// revision, a name the library holds and a server the agent does not hold, and answers the
// library's next revision. The agent's copy is the library's server then, which the next read shows.
func (f *fakeSource) ImportItem(ctx context.Context, agent, category, name, revision string) (agents.ItemImported, error) {
	if err := userOnly(ctx); err != nil {
		return agents.ItemImported{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, appliedChange{agent, agents.LibraryChange{Category: category, Op: "import", Name: name, Revision: revision}})
	if err := f.failure("ImportItem"); err != nil {
		return agents.ItemImported{}, err
	}
	if slices.Contains(agents.DocumentCategories[:], category) {
		return f.importDocument(agent, category, name, revision)
	}
	if category == agents.CategoryEnvironment {
		return f.importVariable(agent, name, revision)
	}
	if revision != f.library.Revision {
		return agents.ItemImported{}, refusal("agentLibrary.revisionChanged")
	}
	for _, server := range f.library.Library.MCPServers {
		if server.Name == name {
			return agents.ItemImported{}, refusal("agentLibrary.serverExists")
		}
	}
	if len(f.library.Library.MCPServers) >= maxLibraryItems {
		return agents.ItemImported{}, refusal("agentLibrary.libraryFull")
	}
	held := libraryAgentOf(&f.library, agent)
	if held == nil {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	at := slices.IndexFunc(held.MCPServers, func(server agents.AgentServer) bool { return server.Name == name })
	if at < 0 {
		return agents.ItemImported{}, refusal("agentLibrary.notInAgent")
	}
	copied := held.MCPServers[at]
	f.library.Library.MCPServers = append(slices.Clone(f.library.Library.MCPServers), agents.LibraryServer{
		Name: copied.Name, Transport: copied.Transport, Command: copied.Command, Args: copied.Args, URL: copied.URL,
	})
	held.MCPServers = slices.Clone(held.MCPServers)
	held.MCPServers[at].InLibrary = true
	states := map[string]string{}
	for _, other := range f.library.Agents {
		states[other.Agent] = agents.ItemOff
	}
	states[agent] = agents.ItemOn
	if f.library.States.MCPServers == nil {
		f.library.States.MCPServers = map[string]map[string]string{}
	}
	f.library.States.MCPServers[name] = states
	f.itemImports++
	f.library.Revision = fmt.Sprintf("rev-import-%d", f.itemImports)
	return agents.ItemImported{Changed: true, Revision: f.library.Revision}, nil
}

// ImportInstructions moves the user's own text out of the agent's file as Core does: it refuses a
// stale revision, an ID that is not what the import needs, and an edited block unless the import
// replaces it; then it puts the text into the library, switches the set on for the agent, and has
// the file hold only the block.
func (f *fakeSource) ImportInstructions(ctx context.Context, agent string, source agents.InstructionsImport) (agents.InstructionsImported, error) {
	if err := userOnly(ctx); err != nil {
		return agents.InstructionsImported{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.instructionImports = append(f.instructionImports, appliedImport{agent, source})
	if err := f.failure("ImportInstructions"); err != nil {
		return agents.InstructionsImported{}, err
	}
	file := libraryAgentOf(&f.library, agent)
	if file == nil || file.Instructions == nil {
		return agents.InstructionsImported{}, refusal("agentLibrary.noInstructions")
	}
	if source.Revision != f.library.Revision {
		return agents.InstructionsImported{}, refusal("agentLibrary.revisionChanged")
	}
	instructions := &f.library.Library.Instructions
	index := slices.IndexFunc(instructions.Sets, func(set agents.InstructionSet) bool { return set.ID == source.ID })
	switch {
	case source.Name != "" && index >= 0:
		return agents.InstructionsImported{}, refusal("agentLibrary.setExists")
	case source.Name == "" && index < 0:
		return agents.InstructionsImported{}, refusal("agentLibrary.unknownItem")
	case file.Instructions.State == agents.InstructionsEdited && !source.Replace:
		return agents.InstructionsImported{}, refusal("agentLibrary.otherInstructions")
	case file.Instructions.OwnLines == 0:
		return agents.InstructionsImported{Revision: f.library.Revision}, nil
	}
	text := "Your own lines from " + agent
	if index < 0 {
		instructions.Sets = append(slices.Clone(instructions.Sets), agents.InstructionSet{ID: source.ID, Name: source.Name, Text: text, On: true, Agents: []string{agent}})
	} else {
		sets := slices.Clone(instructions.Sets)
		sets[index].Text += "\n\n" + text
		sets[index].On = true
		if len(sets[index].Agents) > 0 && !slices.Contains(sets[index].Agents, agent) {
			sets[index].Agents = append(slices.Clone(sets[index].Agents), agent)
		}
		instructions.Sets = sets
	}
	following := maps.Clone(instructions.Agents)
	following[agent] = agents.AgentInstructions{Enabled: true, Extra: following[agent].Extra}
	instructions.Agents = following
	file.Instructions.OwnLines = 0
	file.Instructions.State = agents.InstructionsCurrent
	f.library.Revision = "rev-" + string(rune('1'+len(f.saves)+len(f.instructionImports)))
	syncs := f.importSyncs
	if syncs == nil {
		syncs = []agents.InstructionSync{{Agent: agent, Result: agents.SyncWritten}}
	}
	return agents.InstructionsImported{Changed: true, Revision: f.library.Revision, Instructions: slices.Clone(syncs)}, nil
}

func (f *fakeSource) ImportSkill(ctx context.Context, source agents.SkillImport) (agents.SkillImported, error) {
	if err := userOnly(ctx); err != nil {
		return agents.SkillImported{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imports = append(f.imports, source)
	if err := f.failure("ImportSkill"); err != nil {
		return agents.SkillImported{}, err
	}
	return f.imported, nil
}

func (f *fakeSource) RemoveSkill(ctx context.Context, name string) (uint64, error) {
	if err := userOnly(ctx); err != nil {
		return 0, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removedSkills = append(f.removedSkills, name)
	if err := f.failure("RemoveSkill"); err != nil {
		return 0, err
	}
	return f.unlinked, nil
}

// hostLog is what the window reported to the host: failed calls by operation and code, the
// changes it recorded, and the sessions it asked to resume.
type hostLog struct {
	mu       sync.Mutex
	failures [][2]string
	actions  []string
	resumes  []Resume
	copied   []string
	views    []View
	revealed []string
	settings int
}

// testOptions are window options over source with the synthetic catalog and a fixed clock,
// reporting to log.
func testOptions(source Source, log *hostLog) WindowOptions {
	return WindowOptions{
		Source: source,
		Agents: testAgents,
		Home:   testHome,
		Now:    func() time.Time { return testNow },
		Failed: func(operation, code string) {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.failures = append(log.failures, [2]string{operation, code})
		},
		Record: func(action string) {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.actions = append(log.actions, action)
		},
		Resume: func(resume Resume) {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.resumes = append(log.resumes, resume)
		},
		View: func(view View) {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.views = append(log.views, view)
		},
		OpenSessionSettings: func() {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.settings++
		},
		Clipboard: func(text string) error {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.copied = append(log.copied, text)
			return nil
		},
		Reveal: func(path string) error {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.revealed = append(log.revealed, path)
			return nil
		},
		ChooseDirectory: func(string) (string, error) { return "", nil },
	}
}

// settle waits, up to a deadline, until the model's background work has returned and its
// results are applied.
func settle(t *testing.T, m *Model) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		m.wait()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the window's background work did not finish within 5s")
	}
}

// startedModel is a model over source opened on page and settled, closed when the test ends.
func startedModel(t *testing.T, source Source, page Page) (*Model, *hostLog) {
	t.Helper()
	log := &hostLog{}
	m := newModel(testOptions(source, log), page, nil)
	t.Cleanup(func() {
		m.close()
		m.running.Wait()
	})
	m.start()
	settle(t, m)
	return m, log
}
