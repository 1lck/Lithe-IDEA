package workbench

import (
	"encoding/json"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/vivaui/viva/gfx"
	"testing"
	"time"
)

func TestProjectViewAppearsOnceLoadsOnExpansionAndNeverBecomesAFile(t *testing.T) {
	k := newWorkbenchPluginViewKernel()
	k.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		raw := json.RawMessage(`{}`)
		switch call.params["event"] {
		case "open":
			raw = json.RawMessage(`{"view":[{"type":"tree","id":"libraries","items":[{"id":"sdk","label":"Runtime library","hasChildren":true,"icon":"library"}]}]}`)
		case "expand":
			if call.params["value"] == true {
				raw = json.RawMessage(`{"view":[{"type":"tree","id":"libraries","items":[{"id":"sdk","label":"Runtime library","hasChildren":true,"icon":"library","children":[{"id":"example","label":"Example","detail":"1.0","icon":"class"}]}]}]}`)
			}
		}
		k.complete(events, call.operation, raw)
	}
	h, _ := installUIPlugin(t, k, []string{"onView:" + declarativeUIWindowID}, map[string]any{
		"toolWindows": []map[string]any{{
			"id": declarativeUIWindowID, "title": "External Libraries", "placement": "project",
			"view": map[string]string{"function": "explorer.draw"}, "icon": map[string]string{"host": "library"},
		}},
	})
	a, p := h.app, h.app.project
	h.chromeAction(core.SetChromeOpen(itemProject, true))
	h.awaitWithin(8*time.Second, "library root", func() bool { return h.shows("External Libraries") })
	if _, ok := a.chrome.index[declarativeUIItemID]; ok || len(k.eventsOf("open")) > 0 {
		t.Fatal("unexpected stripe button or eager load")
	}
	h.clickNamed("External Libraries")
	h.awaitWithin(8*time.Second, "library outline", func() bool { return h.shows("Runtime library") })
	if len(k.eventsOf("open")) != 1 || h.shows("Example") {
		t.Fatal("unexpected initial contents")
	}
	h.clickNamed("Runtime library")
	h.awaitWithin(8*time.Second, "library item", func() bool { return h.shows("Example") })
	h.clickNamed("Example")
	if got := p.tree.batchTargets(); len(got) != 0 || p.tree.find("Example") != nil {
		t.Fatalf("virtual row selected files %+v", got)
	}
	if got := k.eventsOf("activate"); len(got) != 0 {
		t.Fatal("a single click should only select")
	}
	h.key(gfx.KeyEnter)
	h.awaitWithin(8*time.Second, "keyboard activation", func() bool {
		got := k.eventsOf("activate")
		return len(got) == 1 && got[0].params["item"] == "example"
	})
	h.doubleClickNamed("Example")
	h.awaitWithin(8*time.Second, "double-click activation", func() bool { return len(k.eventsOf("activate")) == 2 })
	if len(k.eventsOf("expand")) != 1 {
		t.Fatal("wrong disclosure count")
	}
	h.clickNamed("External Libraries")
	h.awaitWithin(8*time.Second, "library view ended", func() bool { return !h.shows("Example") && len(k.eventsOf("close")) == 1 })
	h.app.post(func(a *App) {
		if !a.openPluginToolWindow(declarativeUIItemID) {
			t.Error("show view failed")
		}
	})
	h.awaitWithin(8*time.Second, "library reopened", func() bool { return len(k.eventsOf("open")) == 2 && h.shows("Runtime library") })
	h.app.post(func(a *App) { a.setPluginTools(nil, nil) })
	h.awaitWithin(8*time.Second, "library removed", func() bool { return !h.shows("External Libraries") && len(k.eventsOf("close")) == 2 })
}
