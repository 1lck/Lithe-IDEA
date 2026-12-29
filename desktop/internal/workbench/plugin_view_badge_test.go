package workbench

import (
	"context"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
)

func TestPluginToolWindowHeaderKeepsHostControls(t *testing.T) {
	for _, header := range []string{"host", "plugin"} {
		t.Run(header, func(t *testing.T) {
			kernel := newWorkbenchPluginViewKernel()
			kernel.functions = []string{"explorer.open"}
			drawnByAProcess(t, kernel, 12)
			const title = "Test palette"
			h, _ := installUIPlugin(t, kernel, []string{"onView:" + declarativeUIWindowID}, map[string]any{
				"toolWindows": []map[string]any{{
					"id": declarativeUIWindowID, "title": title, "placement": "right", "header": header,
					"processView": map[string]any{"function": "explorer.open", "protocol": remote.Protocol},
				}},
			})
			showProcessView(h, true)
			h.awaitWithin(20*time.Second, "the plugin's first row", func() bool { return h.shows("Amber 100") })
			var controls gfx.Rect
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Label == h.shared("desktop.panel.header") && hit.Value == title {
					controls = hit.Bounds
				}
			}
			if controls.Width == 0 || h.shows(title) != (header == "host") {
				t.Fatalf("header=%s, host controls=%v, title shown=%v", header, controls, h.shows(title))
			}
			// The plugin draws Filter in its first row. Only the host-drawn header puts it below the controls.
			if first := h.pageHit("Filter").Bounds; (first.Y < controls.Y+controls.Height) != (header == "plugin") {
				t.Fatalf("header=%s, controls=%v, first row=%v", header, controls, first)
			}
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Label == h.app.text.Panel.Hide && !hit.IsLabel && inside(hit.Bounds, controls) {
					h.click(center(hit.Bounds))
					h.settle()
					if h.app.chrome.isOpen(h.app.chrome.index[declarativeUIItemID]) {
						t.Fatal("host hide button did not receive the click")
					}
					return
				}
			}
			t.Fatal("missing host hide button")
		})
	}
}

func TestPluginViewBadgesAreScopedToTheButtonAndExistingTab(t *testing.T) {
	h, _, _ := processViewFixture(t)
	a, p := h.app, h.app.project
	w := pluginWorkbench{app: a}
	badge := func(target, key string, visible bool) *pluginservice.ViewBadge {
		return &pluginservice.ViewBadge{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Target: target, Key: key, Visible: visible}
	}
	set := func(b *pluginservice.ViewBadge) {
		t.Helper()
		if err := callOnWindowErr(h, "setViewBadge", func(ctx context.Context) error { return w.SetViewBadge(ctx, p.root, b) }); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	assertDot := func(rect gfx.Rect, want bool) {
		t.Helper()
		for _, prim := range h.driver.Snapshot().Primitives {
			b := prim.Bounds
			if prim.Kind == app.RectanglePrimitive && prim.Color == a.colors.Accent && b.Width == 6 && b.Height == 6 && inside(b, rect) && b.Y >= rect.Y && b.Y+b.Height <= rect.Y+rect.Height {
				if !want {
					t.Fatalf("stale dot in %v", rect)
				}
				return
			}
		}
		if want {
			t.Fatalf("missing dot in %v", rect)
		}
	}
	stripe := badge("toolWindow", "", true)
	set(stripe)
	assertDot(h.pageHit("Explorer").Bounds, true)
	if a.chrome.isOpen(a.chrome.index[declarativeUIItemID]) {
		t.Fatal("marking the button opened its panel")
	}
	if err := a.applyViewBadge(p, badge("editorTab", "gone", true), false); hostErrorCode(err) != pluginservice.CodeNotFound || len(p.pluginViewTabs.list) != 0 {
		t.Fatalf("missing tab: %v, tabs=%d", err, len(p.pluginViewTabs.list))
	}
	for _, key := range []string{"first", "second"} {
		if err := openView(h, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID, Key: key, Title: key}); err != nil {
			t.Fatal(err)
		}
	}
	first := p.pluginViewTabs.list[0]
	old := badge("editorTab", "first", true)
	set(old)
	set(badge("editorTab", "first", true))
	w.ReleaseViewBadge(p.root, old)
	w.ReleaseViewBadge(p.root, stripe)
	h.settle()
	assertDot(h.pageHit("Explorer").Bounds, false)
	assertDot(h.tabHit("first"), true)
	assertDot(h.tabHit("second"), false)
	if p.selectedPluginViewTab(p.docs.group) != p.pluginViewTabs.list[1] {
		t.Fatal("marking a background tab selected it")
	}
	set(badge("editorTab", "first", false))
	assertDot(h.tabHit("first"), false)
	set(badge("editorTab", "first", true))
	a.closePluginViewTab(p, first)
	if first.badge != nil || len(p.pluginViewTabs.list) != 1 {
		t.Fatal("closing the surface did not dispose its badge")
	}
}
