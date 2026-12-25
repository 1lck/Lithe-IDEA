package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// Lithe opens the window like that of any plugin. What the window shows comes from an agent
// plugin over a channel: its session's title is read by the plugin's own process.
func TestTheWindowShowsWhatAnAgentPluginReads(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "sessions", "one.jsonl"), []byte(`"`+sessionTitle+"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(agentHome, home)
	window := startLithe(t, true).open(openFunction, pluginservice.ProcessViewSurface{WindowID: managementWindow}, "", 1180, 760)
	window.until("the session's title", func() bool { return window.shows(sessionTitle) })
	for _, label := range window.driver.Snapshot().Labels {
		if label.Bounds.Y < titleBar {
			t.Errorf("%q is at %v, under Lithe's title bar", label.Value, label.Bounds)
		}
	}
}
