package aiwindow

import (
	"context"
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
			Forms: []string{"conversation", "terminal"}, MayRun: true, MayReadSessions: true, Updatable: true},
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
		Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.gamma/GAMMA.md", State: "absent"},
		HookEvents:   []string{"PostToolUse"},
		Targets:      &agents.AgentConfigurationFiles{MCPServers: true, Hooks: true},
	})
	source.mu.Unlock()
	m.refresh()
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
	return agents.LibraryView{
		Revision: "rev-1",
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
					{ID: "set-1", Name: "Team rules", Text: "Write the test before the fix.\nKeep each commit to one change.\nRun the checks before you push."},
					{ID: "set-2", Name: "Reviews", Text: "Name the file and line of every finding."},
				},
				Active: "set-1",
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
				Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.alpha/AGENTS.md", State: "current"},
				Skills: &agents.AgentSkills{Path: testHome + "/.alpha/skills", Items: []agents.AgentSkill{
					{Name: "release-notes", Kind: "library", Description: "Drafts release notes from the merged changes"},
					{Name: "team-style", Kind: "link", Description: "The team's style guide"},
					{Name: "local-notes", Kind: "own", Description: "Notes kept by hand"},
				}},
				MCPServers: alphaServers,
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
				Instructions: &agents.AgentInstructionsFile{Path: testHome + "/.beta/BETA.md", State: "other"},
				Skills:       &agents.AgentSkills{Path: testHome + "/.beta/skills"},
				MCPServers:   betaServers,
				Hooks: []agents.AgentHook{
					{Event: "Stop", Command: "notify-send done", Origin: agents.OriginUser},
				},
				Targets: &agents.AgentConfigurationFiles{MCPServers: true},
			},
		},
	}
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
	mu       sync.Mutex
	sessions []agents.RecordedSession
	calls    []agents.CallRow
	limits   []agents.RateSnapshot
	found    []agents.FoundSession
	library  agents.LibraryView
	imported agents.SkillImported
	unlinked uint64
	fail     map[string]error
	// hold blocks a method's calls until the test closes its channel.
	hold map[string]chan struct{}
	// searchHook, when set, runs at the start of every search and fails it with the error it
	// returns, or holds it until the test says so.
	searchHook func(ctx context.Context, query agents.SearchQuery) error

	statsQueries []agents.StatsQuery
	// speedQueries are the reads of the models' speeds, which follow the overview's read.
	speedQueries  []agents.StatsQuery
	callsQueries  []agents.CallsQuery
	listQueries   []agents.ListQuery
	searchQueries []agents.SearchQuery
	reads         int
	saves         []savedLibrary
	changes       []appliedChange
	imports       []agents.SkillImport
	removedSkills []string
	// libraryQueries are the filters of the library's reads, in order.
	libraryQueries []agents.LibraryQuery

	providers agents.ProvidersView
	// backups are what Core keeps of each agent's files by agent key: both views give an agent the
	// same backup, whichever of the library and the providers changed its files.
	backups         map[string]*agents.ConfigBackup
	providerReads   int
	providerChanges []appliedProviderChange
	restores        []restoredConfiguration
}

// restoredConfiguration is one agentProviders.restore the window made.
type restoredConfiguration struct {
	agent               string
	discardLaterChanges bool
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
			list.Groups = append(list.Groups, agents.SessionGroup{Cwd: session.Cwd, UpdatedAtMs: session.UpdatedAtMs})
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
	}
	if len(f.library.States.MCPServers) > 0 {
		servers := make(map[string]map[string]string, len(f.library.States.MCPServers))
		for name, states := range f.library.States.MCPServers {
			servers[name] = maps.Clone(states)
		}
		view.States.MCPServers = servers
	}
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
	matches := &agents.LibraryMatches{MCPServers: []string{}, Hooks: []string{}, Skills: []string{}}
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
// first time it changes.
func (f *fakeSource) ApplyProviders(_ context.Context, agent string, change agents.ProviderChange) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.providerChanges = append(f.providerChanges, appliedProviderChange{agent, change})
	if err := f.failure("ApplyProviders"); err != nil {
		return false, err
	}
	f.setBackup(agent, func(backup **agents.ConfigBackup) {
		if *backup == nil {
			*backup = &agents.ConfigBackup{SavedAtMs: testNow.UnixMilli()}
		}
	})
	return true, nil
}

// RestoreConfiguration records the restore and, as Core does, refuses one over later changes unless
// they may go, then drops the backup. Like Core it takes an agent the library lists, with or
// without providers.
func (f *fakeSource) RestoreConfiguration(_ context.Context, agent string, discardLaterChanges bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.restores = append(f.restores, restoredConfiguration{agent, discardLaterChanges})
	if err := f.failure("RestoreConfiguration"); err != nil {
		return err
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
	return refused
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

func (f *fakeSource) SaveLibrary(_ context.Context, revision string, library agents.Library) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saves = append(f.saves, savedLibrary{revision, library})
	if err := f.failure("SaveLibrary"); err != nil {
		return "", err
	}
	f.library.Library = library
	f.library.Revision = "rev-" + string(rune('1'+len(f.saves)))
	return f.library.Revision, nil
}

func (f *fakeSource) ApplyLibrary(_ context.Context, agent string, change agents.LibraryChange) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.changes = append(f.changes, appliedChange{agent, change})
	if err := f.failure("ApplyLibrary"); err != nil {
		return false, err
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

func (f *fakeSource) ImportSkill(_ context.Context, source agents.SkillImport) (agents.SkillImported, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.imports = append(f.imports, source)
	if err := f.failure("ImportSkill"); err != nil {
		return agents.SkillImported{}, err
	}
	return f.imported, nil
}

func (f *fakeSource) RemoveSkill(_ context.Context, name string) (uint64, error) {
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
