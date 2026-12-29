package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/adapter"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
)

func TestManagedCLIContract(t *testing.T) {
	manifest := managedManifest()
	data := manifest["pluginExtensions"].(map[string]any)["extensions"].([]any)[0].(map[string]any)["data"].(map[string]any)
	for _, version := range []int{0, 1, 2} {
		data["cli"] = map[string]any{"version": version}
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		plugin, _, err := readAdapter(lithe.ChannelPeer{PluginID: agentPluginID, Version: 1, Data: raw})
		if (err == nil) != (version == 1) || (plugin != nil) != (version == 1) {
			t.Fatalf("v%d: %v", version, err)
		}
	}
	for _, invalid := range []cliStatus{{2, "ready", "1", ""}, {1, "missing", "1", ""}, {1, "outdated", "1", "1"}, {1, "outdated", "1", "2\nrun"}, {1, "run", "1", "2"}} {
		if invalid.valid() {
			t.Fatalf("accepted %+v", invalid)
		}
	}
}

func TestManagedCLIUpdateRequiresConfirmation(t *testing.T) {
	r, root, _ := startAgentChat(t, managedManifest())
	v := r.conversations(root)
	expect := func(want string) {
		t.Helper()
		select {
		case got := <-r.window.messages:
			if !strings.Contains(got, want) {
				t.Fatalf("got %q, want %q", got, want)
			}
		case <-r.ctx.Done():
			t.Fatalf("no prompt for %s", want)
		}
	}
	// Opening the launcher in a trusted workspace auto-checks CLI status and surfaces the update badge.
	v.until("update badge", func() bool {
		_, ok := v.control("Update Sample Agent")
		return ok
	})
	for _, answer := range []int{1, 0} {
		r.window.choices <- answer
		v.click("Update Sample Agent")
		expect("CLI 1.0 is out of date")
	}
	expect("CLI 2.0 is ready")
	v.until("updated status", func() bool {
		_, hasUpdate := v.control("Update Sample Agent")
		return !hasUpdate && v.shows("v2.0")
	})
	v.click("Check updates")
	expect("CLI 2.0 is ready")
}

func TestManagedCLIUntrusted(t *testing.T) {
	r, root := startWithAgent(t, managedManifest()), t.TempDir()
	r.service.Contexts.OpenWithTrust(root, false)
	v := r.conversations(root)
	v.until("agent catalog", func() bool { return v.shows("Sample Agent") })
	if _, ok := v.control("Update Sample Agent"); ok {
		t.Fatal("CLI update badge offered without trust")
	}
	if _, ok := v.control("Check updates"); ok {
		t.Fatal("CLI check action offered without trust")
	}
}

func TestManagedCLIRejectsOverlappingAndStaleRequests(t *testing.T) {
	a := agents.CatalogAgent{PluginID: "example", AgentID: "sample", MayRun: true}
	set := &pluginSet{managed: map[string]*adapter.ManagedCLI{a.PluginID: {Version: 1, Update: true}}, catalog: []agents.CatalogAgent{a}}
	p := &place{trusted: true}
	w := &workspace{m: &module{}}
	w.m.plugins.Store(set)
	w.place.Store(p)
	status := agentchat.AgentCLIStatus{State: "outdated", Current: "1.0", Latest: "2.0"}
	w.cliStates = map[string]agentchat.AgentCLIStatus{a.Key(): status}
	confirmed := cliStatus{Version: 1, State: "outdated", Current: "1.0", Latest: "2.0"}
	if !w.canRequestCLI(set, p, a, &confirmed) || !w.canRequestCLI(set, p, a, nil) {
		t.Fatal("a current request was refused")
	}
	for _, busy := range []agentchat.AgentCLIStatus{{Checking: true}, {Updating: true}} {
		w.cliStates[a.Key()] = busy
		if w.canRequestCLI(set, p, a, nil) || w.canRequestCLI(set, p, a, &confirmed) {
			t.Fatal("a second request could replace an in-flight result")
		}
	}
	status.Latest = "3.0"
	w.cliStates[a.Key()] = status
	if w.canRequestCLI(set, p, a, &confirmed) {
		t.Fatal("a stale confirmation matched a new version")
	}
	w.resetCLIStates()
	if w.canRequestCLI(set, p, a, &confirmed) {
		t.Fatal("a confirmation survived a reset")
	}
	w.place.Store(&place{})
	if w.canRequestCLI(set, p, a, nil) {
		t.Fatal("a check survived loss of trust")
	}
	w.place.Store(p)
	revoked := &pluginSet{managed: set.managed, catalog: []agents.CatalogAgent{a}}
	revoked.catalog[0].MayRun = false
	w.m.plugins.Store(revoked)
	if w.canRequestCLI(revoked, p, a, nil) {
		t.Fatal("a stale card could check a CLI after permission was revoked")
	}
	if w.canRequestCLI(set, p, a, nil) {
		t.Fatal("a check survived a catalog replacement")
	}
}

func TestManagedCLIGenerationAndErrorClearState(t *testing.T) {
	a := agents.CatalogAgent{PluginID: "example", AgentID: "sample", DisplayName: "Sample Agent", MayRun: true}
	set := &pluginSet{managed: map[string]*adapter.ManagedCLI{a.PluginID: {Version: 1, Update: true}}, catalog: []agents.CatalogAgent{a}}
	p := &place{trusted: true}
	w := &workspace{m: &module{}, project: &agentchat.Project{Context: context.Background()}}
	w.m.plugins.Store(set)
	w.place.Store(p)
	confirmed := cliStatus{Version: 1, State: "outdated", Current: "1.0", Latest: "2.0"}
	staleGen := w.cliGeneration

	// Resetting invalidates an earlier prompt even after the same outdated version is loaded again.
	w.resetCLIStates()
	w.cliStates = map[string]agentchat.AgentCLIStatus{
		a.Key(): {State: "outdated", Current: "1.0", Latest: "2.0"},
	}
	w.confirmCLIUpdate(staleGen, set, p, a, confirmed)
	if got := w.cliStates[a.Key()]; got.Updating || got.Checking {
		t.Fatalf("stale confirmation started work after reset: %+v", got)
	}

	// A late response from an older generation must not overwrite the current state.
	w.applyCLILauncherResult(staleGen, set, p, a, nil, true, cliStatus{Version: 1, State: "ready", Current: "2.0"}, nil)
	if got := w.cliStates[a.Key()]; got.State != "outdated" || got.Latest != "2.0" {
		t.Fatalf("stale response overwrote current state: %+v", got)
	}

	// An error on the current generation clears in-flight flags and any stale target version.
	w.cliStates[a.Key()] = agentchat.AgentCLIStatus{State: "outdated", Current: "1.0", Latest: "2.0", Checking: true}
	w.applyCLILauncherResult(w.cliGeneration, set, p, a, nil, true, cliStatus{}, errCLI)
	if got := w.cliStates[a.Key()]; got.State != "error" || got.Latest != "" || got.Checking || got.Updating {
		t.Fatalf("error did not clear stale CLI state: %+v", got)
	}
}
