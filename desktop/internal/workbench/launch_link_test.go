package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

// A lithe:// link opens the plugin's marketplace listing in the settings window, whether the
// system opens it (macOS), a later start hands it over (Windows, Linux) or this process started
// with it. Core reads every link again: a link it refuses, and a system link that is not a lithe
// link, open nothing and say so.
func TestLitheLinksOpenThePluginListing(t *testing.T) {
	dir := t.TempDir()
	// An explicit theme keeps New from asking the system for its appearance (newHarnessWithLanguages).
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	logger := &actionFieldLog{}
	h := newHarnessWithOptions(t, Options{
		Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(dir), Logs: logger, Languages: []string{"en-US"},
	})
	inbox := NewLaunchInbox()
	h.app.launches = inbox
	h.app.attachLaunches()
	t.Cleanup(h.app.closeLaunches)
	count := func(action string) int {
		logger.mu.Lock()
		defer logger.mu.Unlock()
		n := 0
		for _, performed := range logger.actions {
			if performed == action {
				n++
			}
		}
		return n
	}
	const href = "lithe://plugins/dev.lithe.test.sample"

	h.app.receiveSystemLink(href)
	h.await("the system's link", func() bool { return count("settings.open") == 1 })
	inbox.Receive([]string{href})
	h.await("a handed link", func() bool { return count("settings.open") == 2 })
	h.app.startupLink = &core.CLILink{Kind: "plugin", PluginID: "dev.lithe.test.sample", Href: href}
	h.app.openStartupLink()
	h.app.openStartupLink()
	if count("settings.open") != 3 || h.app.startupLink != nil {
		t.Fatalf("the start's link opened %d times in all", count("settings.open"))
	}
	if count("app.launch.link") != 2 || count("app.launch.handOff") != 1 {
		t.Fatalf("links logged %d link and %d hand-off actions", count("app.launch.link"), count("app.launch.handOff"))
	}

	notices := len(h.app.notifications.list)
	h.app.receiveSystemLink("https://example.com/")
	notLithe := h.app.text.Errors.OpenFailed(errNotLitheLink.Error())
	h.await("the refused web link", func() bool {
		return slices.ContainsFunc(h.app.notifications.list, func(n *notification) bool { return n.text == notLithe })
	})
	h.app.receiveSystemLink("lithe://settings/dev.lithe.test.sample")
	h.await("the refused lithe link", func() bool { return len(h.app.notifications.list) == notices+2 })
	h.settle()
	if count("settings.open") != 3 {
		t.Fatal("a refused link opened the settings window")
	}
}
