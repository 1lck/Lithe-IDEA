package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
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

	// A minute after the last sync, the activation syncs.
	if err := h.driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	h.app.resumeAgentRecordSync()
	h.settle()
	if got := fake.count("agentSessions.sync"); got != 2 {
		t.Fatalf("an activation a minute later sent %d syncs in all, want 2", got)
	}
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
