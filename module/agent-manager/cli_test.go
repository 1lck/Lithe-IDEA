package main

import (
	"encoding/json"
	"strings"
	"testing"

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
		plugin, err := readAdapter(lithe.ChannelPeer{PluginID: agentPluginID, Version: 1, Data: raw})
		if (err == nil) != (version == 1) || (plugin.configured.Manifest != nil) != (version == 1) {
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
		expect("outdated 1.0")
	}
	expect("ready 2.0")
	v.until("updated status", func() bool {
		_, hasUpdate := v.control("Update Sample Agent")
		return !hasUpdate && v.shows("v2.0")
	})
	v.click("Check updates")
	expect("ready 2.0")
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
