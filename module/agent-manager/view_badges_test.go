package main

import (
	"context"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func (w workbench) SetViewBadge(ctx context.Context, _ string, b *pluginservice.ViewBadge) error {
	select {
	case w.badges <- b:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (workbench) ReleaseViewBadge(string, *pluginservice.ViewBadge) {}

func TestConversationBadgesFollowVisibilityAndTabKey(t *testing.T) {
	r, root, _ := startChat(t)
	window := r.conversations(root)
	wait := func(target, key string, visible bool) {
		t.Helper()
		select {
		case b := <-r.window.badges:
			if b.ViewID != conversationsWindow || b.Target != target || b.Key != key || b.Visible != visible {
				t.Fatalf("got %s %s %q %v; want %s %q %v", b.ViewID, b.Target, b.Key, b.Visible, target, key, visible)
			}
		case <-r.ctx.Done():
			t.Fatalf("no %s %q badge with visible=%v", target, key, visible)
		}
	}
	window.click("New Sample Agent conversation")
	window.prompt("run the tests")
	window.until("permission requested", func() bool { _, ok := window.control("✓ Allow"); return ok })
	window.body.SetVisible(false)
	wait("toolWindow", "", true)
	window.body.SetVisible(true)
	wait("toolWindow", "", false)
	window.click("✓ Allow")
	window.until("completed turn", func() bool { return window.shows("The tests pass.") })
	window.click(text("desktop.agents.openInEditor"))
	var request pluginservice.PluginViewRequest
	select {
	case request = <-r.window.tabs:
	case <-r.ctx.Done():
		t.Fatal("the conversation was not moved into an editor tab")
	}
	tab := r.open(conversationsFunction, pluginservice.ProcessViewSurface{ToolWindowID: request.ViewID, EditorTab: &pluginservice.ProcessViewTab{Key: request.Key}}, root, 720, 760)
	tab.prompt("continue")
	tab.until("permission in editor", func() bool { _, ok := tab.control("✓ Allow"); return ok })
	wait("editorTab", request.Key, true)
	tab.click("✓ Allow")
	tab.until("completed second turn", func() bool { return tab.shows("You asked: continue. The tests pass.") })
	wait("editorTab", request.Key, false)
}
