package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// recordSyncHarness is a window whose agent catalog has one agent whose sessions the user let
// Lithe read and one whose sessions it may not read, over a Core that answers every command.
func recordSyncHarness(t *testing.T) (*harness, *agentCore) {
	t.Helper()
	fake := &agentCore{}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:      &testKernel{},
		Store:       store.At(dir),
		Languages:   []string{"en-US"},
		AgentKernel: agents.NewClient(fake),
	})
	h.app.agentsView.catalog = []agents.CatalogAgent{
		{PluginID: "dev.lithe.test.agent", AgentID: "read", ReadsSessions: true, MayReadSessions: true},
		{PluginID: "dev.lithe.test.agent", AgentID: "unread", ReadsSessions: true},
	}
	return h, fake
}

func TestAgentRecordsSyncWhenConfiguredAndOnActivationAtMostOnceAMinute(t *testing.T) {
	h, fake := recordSyncHarness(t)

	// Without any History or AI management surface open, activating the window does not sync.
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 0 {
		t.Fatalf("an activation without any consumer synced %d times, want 0", got)
	}

	// Open the Agent sidebar on the History tab so activation has an active consumer.
	agentsIdx := catalogIndex[itemAgents]
	h.app.chrome.open[h.app.chrome.zones[agentsIdx]] = agentsIdx
	h.app.agentsView.tab = agentsTabHistory

	// A configuration syncs the readable agent only.
	h.app.syncAgentRecords(true)
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("a configuration sent agentSessions.sync %d times, want once for the readable agent", got)
	}

	// The window activated within a minute of that sync does not sync again.
	if err := h.driver.Advance(agentRecordSyncInterval - time.Second); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("an activation within a minute synced again: %d syncs", got)
	}

	// A minute after the last sync, the activation syncs because History is open.
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("an activation a minute later sent %d syncs in all, want 2", got)
	}

	// Switching away from History stops further activation syncs even after the interval elapses.
	h.app.agentsView.tab = agentsTabChat
	if err := h.driver.Advance(agentRecordSyncInterval); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("an activation after leaving History sent %d syncs in all, want 2", got)
	}
}

type fakeBackendEnsurer struct {
	mu      sync.Mutex
	started []string
}

func (f *fakeBackendEnsurer) EnsureAgentBackend(_ context.Context, pluginID, agentID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, pluginID+"/"+agentID)
	return nil
}

type lazySyncCore struct {
	mu         sync.Mutex
	needsStart map[string]bool
	started    map[string]bool
	syncCalls  []string
}

func (c *lazySyncCore) Execute(_ context.Context, command string, args, result any) error {
	if command != "agentSessions.sync" {
		return nil
	}
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	var req struct {
		PluginID string `json:"pluginID"`
		AgentID  string `json:"agentID"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return err
	}
	key := req.PluginID + "/" + req.AgentID
	c.mu.Lock()
	c.syncCalls = append(c.syncCalls, key)
	need := c.needsStart[key] && !c.started[key]
	c.mu.Unlock()
	if need {
		return &core.Error{
			Command: command,
			Code:    core.CodeInvalidRequest,
			Message: "The agent plugin's backend is not running.",
			Details: "agentSessions.backendUnavailable",
		}
	}
	if result != nil {
		filesRead := 0
		if c.needsStart[key] {
			filesRead = 1
		}
		return json.Unmarshal([]byte(`{"filesRead":`+string(rune('0'+filesRead))+`}`), result)
	}
	return nil
}

func TestAgentRecordsSyncStartsBackendOnlyWhenCoreNeedsIt(t *testing.T) {
	coreMock := &lazySyncCore{
		needsStart: map[string]bool{"dev.lithe.test.agent/changed": true},
		started:    map[string]bool{},
	}
	ensurer := &fakeBackendEnsurer{}
	ensurerWrap := &funcBackendEnsurer{fn: func(ctx context.Context, pluginID, agentID string) error {
		coreMock.mu.Lock()
		coreMock.started[pluginID+"/"+agentID] = true
		coreMock.mu.Unlock()
		return ensurer.EnsureAgentBackend(ctx, pluginID, agentID)
	}}
	catalog := []agents.CatalogAgent{
		{PluginID: "dev.lithe.test.agent", AgentID: "unchanged", ReadsSessions: true, MayReadSessions: true},
		{PluginID: "dev.lithe.test.agent", AgentID: "changed", ReadsSessions: true, MayReadSessions: true},
	}

	changed, failures := syncSessionSourcesWithEnsurer(t.Context(), agents.NewClient(coreMock), ensurerWrap, catalog)
	if !changed {
		t.Fatal("expected changed=true for the agent with new files")
	}
	for i, err := range failures {
		if err != nil {
			t.Fatalf("failures[%d] = %v, want nil", i, err)
		}
	}
	if want := []string{"dev.lithe.test.agent/changed"}; !slices.Equal(ensurer.started, want) {
		t.Fatalf("started backends = %v, want %v", ensurer.started, want)
	}
	wantSyncs := []string{
		"dev.lithe.test.agent/unchanged",
		"dev.lithe.test.agent/changed",
		"dev.lithe.test.agent/changed",
	}
	if !slices.Equal(coreMock.syncCalls, wantSyncs) {
		t.Fatalf("sync calls = %v, want %v", coreMock.syncCalls, wantSyncs)
	}
}

type funcBackendEnsurer struct {
	fn func(ctx context.Context, pluginID, agentID string) error
}

func (f *funcBackendEnsurer) EnsureAgentBackend(ctx context.Context, pluginID, agentID string) error {
	return f.fn(ctx, pluginID, agentID)
}

func TestAgentRecordsSyncAgainWhenConfiguredWhileOneRuns(t *testing.T) {
	h, fake := recordSyncHarness(t)

	// Both run on the window thread before the first sync's answer is applied: the second
	// configuration waits for the first sync and then syncs once more, and an activation
	// meanwhile adds nothing.
	h.app.syncAgentRecords(true)
	h.app.syncAgentRecords(true)
	h.app.resumeAgentRecordSync()
	h.settle()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("two configurations sent %d syncs, want 2", got)
	}
	if s := h.app.agentsView.recordSync; s.running || s.again {
		t.Fatalf("after the syncs the state is running %v again %v, want neither", s.running, s.again)
	}
}

func TestAgentRecordsSyncIncludesConsentedGatewayWithItsPackageIcons(t *testing.T) {
	h, fake := recordSyncHarness(t)
	const plugin = "dev.lithe.test.history"
	gateway := agents.CatalogAgent{PluginID: plugin, AgentID: "bridge", ReadsSessions: true, MayReadSessions: true}
	v := &h.app.agentsView
	v.catalog = append(v.catalog, gateway)
	declaration := pluginicons.Declaration{Path: "light.svg", DarkPath: "dark.svg", Mode: pluginicons.ModeOriginal}
	dir := t.TempDir()
	for name, fill := range map[string]string{"light.svg": "#0000ff", "dark.svg": "#ff0000"} {
		icon := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M1 1H15V15H1Z" fill="` + fill + `"/></svg>`
		if err := os.WriteFile(filepath.Join(dir, name), []byte(icon), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v.plugins = []pluginservice.AgentPlugin{{PluginID: plugin, Package: dir, Icons: map[string]pluginicons.Declaration{"bridge": declaration}}}
	h.app.readAgentIcons(t.Context(), v.plugins)
	h.app.publishAIWindowAgents()
	list := *h.app.aiAgents.Load()
	entry := list[len(list)-1]
	if entry.Key != gateway.Key() || entry.MayResume || !entry.MayReadSessions || len(entry.Icon.Layers) == 0 || len(entry.DarkIcon.Layers) == 0 ||
		entry.Icon.Layers[0].Fill.Blue < 0.9 || entry.DarkIcon.Layers[0].Fill.Red < 0.9 {
		t.Fatalf("history source %q lost its permissions or theme icons", entry.Key)
	}
	v.recordSync.requested = true
	h.app.syncAgentRecords(true)
	h.settle()
	sent := fake.sent("agentSessions.sync")
	if len(sent) != 2 || v.recordSync.requested {
		t.Fatalf("expected two consented sources and completed refresh, got %s, pending %v", sent, v.recordSync.requested)
	}
	var got struct{ PluginID, AgentID string }
	if err := json.Unmarshal(sent[1], &got); err != nil || got.PluginID != plugin || got.AgentID != "bridge" {
		t.Fatalf("gateway sync lost source identity: %s (%v)", sent[1], err)
	}
}

func TestAgentRecordsDoNotSyncWithoutAReadableAgent(t *testing.T) {
	h, fake := recordSyncHarness(t)
	h.app.agentsView.catalog = h.app.agentsView.catalog[1:]

	h.app.syncAgentRecords(true)
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 0 {
		t.Fatalf("an agent without consent was synced %d times", got)
	}
}

// Reopening editor History after returning focus from an external CLI must trigger a throttled
// asynchronous sync and reload the editor History panel so newly recorded sessions appear, while
// first open still scans only once and immediate reopens stay throttled.
func TestReopeningEditorHistoryAfterBackgroundReturnSyncsNewSessions(t *testing.T) {
	h, fake := recordSyncHarness(t)
	dir := t.TempDir()
	h.open(dir)
	p := h.app.project

	// Create an editor conversation tab with its History drawer.
	conv := &agentConversation{
		tab:          1,
		transcript:   &agents.Transcript{},
		historyPanel: &agentHistory{},
	}
	h.app.agentsView.conversations = append(h.app.agentsView.conversations, conv)

	// First open runs refreshAgentHistory once (no duplicate scan).
	conv.historyOpen = true
	h.app.wantAgentHistory(p)
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("first editor History open sent %d syncs, want 1", got)
	}
	if h.app.agentsView.history.refreshedAt.IsZero() {
		t.Fatal("first editor History open did not mark refreshedAt")
	}

	// Close editor History, let the sync interval pass, and return focus with no consumer open.
	conv.historyOpen = false
	if err := h.driver.Advance(agentRecordSyncInterval + time.Second); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("returning focus with History closed sent %d syncs, want 1", got)
	}

	// External CLI writes a new session; fake Core reports filesRead=1 on the next sync and
	// serves the new session in agentSessions.list.
	dirJSON, err := json.Marshal(dir)
	if err != nil {
		t.Fatal(err)
	}
	fake.mu.Lock()
	fake.answers = map[string]string{
		"agentSessions.sync": `{"filesRead":1}`,
		"agentSessions.list": `{"sessions":[{"agent":"dev.lithe.test.agent/read","pluginID":"dev.lithe.test.agent","agentID":"read","sessionID":"ext-1","cwd":` + string(dirJSON) + `,"path":"/tmp/ext-1.jsonl","title":"External CLI session","startedAtMs":1000,"endedAtMs":2000}],"total":1}`,
	}
	fake.mu.Unlock()

	// Reopening editor History triggers the throttled automatic sync and reloads the panel.
	conv.historyOpen = true
	conv.historyPanel = &agentHistory{}
	h.app.wantAgentHistory(p)
	h.settle()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("reopening editor History after interval sent %d syncs, want 2", got)
	}
	if len(conv.historyPanel.sessions) != 1 || conv.historyPanel.sessions[0].SessionID != "ext-1" {
		t.Fatalf("reopened editor History sessions = %+v, want ext-1", conv.historyPanel.sessions)
	}

	// Closing and reopening immediately stays within agentRecordSyncInterval and does not rescan.
	conv.historyOpen = false
	conv.historyOpen = true
	h.app.wantAgentHistory(p)
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("immediate reopen sent %d syncs, want throttled 2", got)
	}
}

// Reopening the sidebar Agent tool window while it is already on History also triggers a
// throttled sync after the interval elapses.
func TestReopeningSidebarHistoryTriggersThrottledSync(t *testing.T) {
	h, fake := recordSyncHarness(t)
	h.open(t.TempDir())
	p := h.app.project

	h.app.reduceChrome(core.SetChromeOpen(itemAgents, true))
	h.app.chooseAgentsTab(p, agentsTabHistory)
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("first sidebar History open sent %d syncs, want 1", got)
	}

	// Close the sidebar, advance past the interval, and return focus with no consumer open.
	h.app.reduceChrome(core.SetChromeOpen(itemAgents, false))
	if err := h.driver.Advance(agentRecordSyncInterval + time.Second); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 1 {
		t.Fatalf("activation while sidebar History closed sent %d syncs, want 1", got)
	}

	// Reopening the sidebar while still on agentsTabHistory syncs automatically.
	h.app.reduceChrome(core.SetChromeOpen(itemAgents, true))
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("reopening sidebar on History tab sent %d syncs, want 2", got)
	}
}
