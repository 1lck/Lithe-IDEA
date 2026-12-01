package aiwindow

import (
	"context"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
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
		{Key: alphaKey, PluginID: testPlugin, AgentID: "alpha", Name: "Alpha Agent", MayResume: true},
		{Key: betaKey, PluginID: testPlugin, AgentID: "beta", Name: "Beta Agent"},
	}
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
			row := agents.CallRow{
				Agent: session.Agent, PluginID: session.PluginID, AgentID: session.AgentID, Path: session.Path, Cwd: session.Cwd,
				Call: agents.CallRecord{
					Key: session.SessionID + "-" + string(rune('a'+n)), SessionID: session.SessionID, StartedAtMs: at,
					Model: session.Model, Effort: "medium", Provider: "test-provider",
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

	statsQueries  []agents.StatsQuery
	callsQueries  []agents.CallsQuery
	listQueries   []agents.ListQuery
	searchQueries []agents.SearchQuery
	reads         int
	saves         []savedLibrary
	changes       []appliedChange
	imports       []agents.SkillImport
	removedSkills []string
}

func newFakeSource() *fakeSource {
	return &fakeSource{
		sessions: testSessions(), calls: testCalls(), limits: testLimits(), library: testLibrary(),
		fail: map[string]error{}, hold: map[string]chan struct{}{},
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

func (f *fakeSource) Stats(ctx context.Context, query agents.StatsQuery) (agents.Stats, error) {
	if err := f.held(ctx, "Stats"); err != nil {
		return agents.Stats{}, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.statsQueries = append(f.statsQueries, query)
	if err := f.failure("Stats"); err != nil {
		return agents.Stats{}, err
	}
	zone := time.FixedZone("query", query.UTCOffsetSeconds)
	var order []agents.GroupKey
	groups := map[agents.GroupKey]*agents.Summary{}
	hits := map[agents.GroupKey][2]uint64{}
	for _, row := range f.kept(query.SinceMs, query.UntilMs, query.Agents, query.SessionID) {
		var key agents.GroupKey
		switch query.GroupBy {
		case "agent":
			key = agents.GroupKey{Kind: "agent", Agent: row.Agent}
		case "model":
			key = agents.GroupKey{Kind: "model", Model: row.Call.Model}
		case "day":
			key = agents.GroupKey{Kind: "day", Date: time.UnixMilli(row.Call.StartedAtMs).In(zone).Format("2006-01-02")}
		case "session":
			key = agents.GroupKey{Kind: "session", Agent: row.Agent, SessionID: row.Call.SessionID}
		}
		summary := groups[key]
		if summary == nil {
			summary = &agents.Summary{Key: key, Cost: &agents.CostTotal{Basis: "api"}, FirstStartedAt: row.Call.StartedAtMs}
			groups[key] = summary
			order = append(order, key)
		}
		summary.Calls++
		if row.Failed() {
			summary.FailedCalls++
		}
		tokens := row.Call.Tokens
		summary.Tokens.Input += value(tokens.Input)
		summary.Tokens.Output += value(tokens.Output)
		summary.Tokens.CacheRead += value(tokens.CacheRead)
		summary.Tokens.CacheWrite5m += value(tokens.CacheWrite5m)
		if row.Cost != nil {
			summary.Cost.USD += row.Cost.USD
			summary.Cost.PricedCalls++
		}
		summary.FirstStartedAt = min(summary.FirstStartedAt, row.Call.StartedAtMs)
		summary.LastStartedAt = max(summary.LastStartedAt, row.Call.StartedAtMs)
		hit := hits[key]
		hits[key] = [2]uint64{hit[0] + value(tokens.CacheRead), hit[1] + value(tokens.CacheRead) + value(tokens.Input)}
	}
	var stats agents.Stats
	for _, key := range order {
		summary := groups[key]
		if hit := hits[key]; hit[1] > 0 {
			rate := float64(hit[0]) / float64(hit[1])
			summary.CacheHitRate = &rate
		}
		stats.Summaries = append(stats.Summaries, *summary)
		if query.GroupBy == "model" {
			stats.Speeds = append(stats.Speeds, agents.SpeedRank{Model: key.Model, Calls: summary.Calls, MedianTokensPerSecond: 60 + float64(len(key.Model))})
		}
	}
	if query.GroupBy == "agent" {
		stats.RateLimits = f.limits
	}
	return stats, nil
}

func value(count *uint64) uint64 {
	if count == nil {
		return 0
	}
	return *count
}

func (f *fakeSource) Calls(_ context.Context, query agents.CallsQuery) (agents.CallList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.callsQueries = append(f.callsQueries, query)
	if err := f.failure("Calls"); err != nil {
		return agents.CallList{}, err
	}
	var rows []agents.CallRow
	for _, row := range f.kept(query.SinceMs, query.UntilMs, query.Agents, query.SessionID) {
		if query.Failed != nil && row.Failed() != *query.Failed {
			continue
		}
		rows = append(rows, row)
	}
	list := agents.CallList{Total: uint64(len(rows)), Calls: []agents.CallRow{}}
	if query.Offset < len(rows) {
		list.Calls = rows[query.Offset:min(len(rows), query.Offset+query.Limit)]
	}
	return list, nil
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

func (f *fakeSource) SearchSessions(_ context.Context, query agents.SearchQuery) ([]agents.FoundSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.searchQueries = append(f.searchQueries, query)
	if err := f.failure("SearchSessions"); err != nil {
		return nil, err
	}
	return f.found, nil
}

func (f *fakeSource) ReadLibrary(context.Context) (agents.LibraryView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if err := f.failure("ReadLibrary"); err != nil {
		return agents.LibraryView{}, err
	}
	return f.library, nil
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
		Clipboard: func(text string) error {
			log.mu.Lock()
			defer log.mu.Unlock()
			log.copied = append(log.copied, text)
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
