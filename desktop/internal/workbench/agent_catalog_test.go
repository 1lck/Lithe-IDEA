package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestConfigureAgentsSkipsAConfigurationANewerOneOvertook(t *testing.T) {
	core := &agentstest.Core{Answers: map[string]string{
		"agents.configure": `{"agents":[{"pluginID":"dev.lithe.test.agent","agentID":"sample","displayName":"Sample","tool":"sample-cli","modes":["native"],"forms":["conversation"],"readsSessions":false,"mayRun":true,"mayReadSessions":false}],"rejected":[]}`,
	}}
	a := &App{agentKernel: agents.NewClient(core)}
	older := a.agentConfigureTicket()
	newer := a.agentConfigureTicket()

	if result := a.configureAgents(context.Background(), pluginservice.InstalledSnapshot{}, newer); result.stale || result.err != nil {
		t.Fatalf("newer configuration = stale %v err %v, want it applied", result.stale, result.err)
	}
	if result := a.configureAgents(context.Background(), pluginservice.InstalledSnapshot{}, older); !result.stale {
		t.Fatal("an older configuration that finished after a newer one must be stale")
	}
	if got := core.Count("agents.configure"); got != 1 {
		t.Fatalf("agents.configure sent %d times, want once", got)
	}
}

func TestConfigureAgentsRunsAnOlderConfigurationWhenTheNewerNeverRan(t *testing.T) {
	core := &agentstest.Core{}
	a := &App{agentKernel: agents.NewClient(core)}
	older := a.agentConfigureTicket()
	_ = a.agentConfigureTicket() // A reload that went stale before it configured.

	if result := a.configureAgents(context.Background(), pluginservice.InstalledSnapshot{}, older); result.stale {
		t.Fatal("an older configuration must run while no newer one reached Core")
	}
}

func TestAgentToolWindowExistsOnlyInALocalWorkspace(t *testing.T) {
	c := newChromeState()
	agentsIndex, portsIndex := c.index[itemAgents], c.index[itemPorts]
	if !c.present(agentsIndex) || c.present(portsIndex) {
		t.Fatalf("local window: agents %v ports %v, want agents only", c.present(agentsIndex), c.present(portsIndex))
	}
	c.setRemote(true)
	if c.present(agentsIndex) || !c.present(portsIndex) {
		t.Fatalf("remote window: agents %v ports %v, want ports only", c.present(agentsIndex), c.present(portsIndex))
	}
}

func TestAgentArchiveLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	preferences, err := store.Open()
	if err != nil {
		t.Fatal(err)
	}
	config, err := (&App{store: preferences}).agentRecordsConfig(nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := agents.NewClient(core.NewClient())
	if _, err := client.ConfigureRecords(ctx, config); err != nil {
		t.Fatal(err)
	}
	ctx = core.WithOrigin(ctx, core.Origin{Operation: core.NewOperation(), Trigger: "agents.history.archive"})
	path := filepath.Join(config.DataDirectory, "archived-sessions.json")
	installedpackagetest.Outside(t, config.CacheDirectory)
	installedpackagetest.Outside(t, path)
	const agent = "dev.lithe.test.agent/sample"
	for _, archived := range []bool{true, false} {
		if err := client.Archive(ctx, agent, "test-session", archived); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var saved struct {
			Sessions map[string]map[string]int64 `json:"sessions"`
		}
		if err := json.Unmarshal(data, &saved); err != nil {
			t.Fatal(err)
		}
		if _, ok := saved.Sessions[agent]["test-session"]; ok != archived {
			t.Fatalf("persisted archive mark = %v, want %v", ok, archived)
		}
	}
}

// A plugin that only reads sessions is listed for them, not to resume them, with the icon its
// package holds on each palette.
func TestAIWindowListsAHistorySourceWithItsPackageIcons(t *testing.T) {
	h := newHarnessWithOptions(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: newTestDarkStore(t), AgentKernel: agents.NewClient(&agentstest.Core{})})
	const plugin = "dev.lithe.test.history"
	source := agents.CatalogAgent{PluginID: plugin, AgentID: "bridge", ReadsSessions: true, MayReadSessions: true}
	declaration := pluginicons.Declaration{Path: "light.svg", DarkPath: "dark.svg", Mode: pluginicons.ModeOriginal}
	dir := t.TempDir()
	for name, fill := range map[string]string{"light.svg": "#0000ff", "dark.svg": "#ff0000"} {
		icon := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M1 1H15V15H1Z" fill="` + fill + `"/></svg>`
		if err := os.WriteFile(filepath.Join(dir, name), []byte(icon), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	plugins := []pluginservice.AgentPlugin{{PluginID: plugin, Package: dir, Icons: map[string]pluginicons.Declaration{"bridge": declaration}}}
	h.app.readAgentIcons(t.Context(), plugins)
	h.app.applyAgentCatalog(agentCatalogResult{configured: agents.Configured{Agents: []agents.CatalogAgent{source}}, plugins: plugins})
	list := *h.app.aiAgents.Load()
	if len(list) != 1 {
		t.Fatalf("listed %+v, want the source", list)
	}
	entry := list[0]
	if entry.Key != source.Key() || entry.MayResume || !entry.MayReadSessions || len(entry.Icon.Layers) == 0 || len(entry.DarkIcon.Layers) == 0 ||
		entry.Icon.Layers[0].Fill.Blue < 0.9 || entry.DarkIcon.Layers[0].Fill.Red < 0.9 {
		t.Fatalf("history source %q lost its permissions or theme icons", entry.Key)
	}
}
