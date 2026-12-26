package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

func TestNativeToolWindowConsentLifetime(t *testing.T) {
	p := &project{ctx: t.Context()}
	a := &App{project: p}
	defer a.closePluginViews(p)
	w := &pluginservice.ToolWindow{PluginID: "dev.lithe.test.panel", ID: "panel", NativeView: &core.PluginNativeView{Library: "lib/panel.so"}}
	first := a.pluginView(p, w)
	if first.native == nil || first.session != nil || first.images != nil || a.pluginView(p, w) != first {
		t.Fatal("native tool window did not retain its own showing")
	}
	w.NativeView.Library = "lib/next.so"
	next := a.pluginView(p, w)
	if next.native == nil || next.native == first.native {
		t.Fatal("library change reused consent")
	}
	a.endPluginViews()
	if len(p.pluginViews) != 0 || a.pluginView(p, w).native == next.native {
		t.Fatal("hidden tool window retained consent")
	}
}

func TestNativeEditorTabIdentity(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	a, p := h.app, h.app.project
	w := pluginservice.ToolWindow{PluginID: "dev.lithe.test.panel", ID: "panel", Title: "Notes", Placement: "right", NativeView: &core.PluginNativeView{Library: "lib/panel.so"}}
	a.setPluginTools([]pluginservice.ToolWindow{w}, nil)
	sidebar := a.pluginView(p, &w)
	open := func(title string) *pluginViewTab {
		t.Helper()
		if err := a.openPluginViewTab(p, pluginservice.PluginViewRequest{PluginID: w.PluginID, ViewID: w.ID, Title: title}); err != nil {
			t.Fatal(err)
		}
		tab := p.selectedPluginViewTab(p.docs.group)
		if tab == nil || tab.title != title {
			t.Fatalf("not focused: %q", title)
		}
		return tab
	}
	first := open("Document A")
	second := open("Document B")
	if first == second || open("Document A") != first || len(p.pluginViewTabs.list) != 2 || a.pluginView(p, &w) != sidebar {
		t.Fatal("native document identity or tool window state changed")
	}
	a.closePluginViewTab(p, first)
	if open("Document A") == first || open("Document B") != second {
		t.Fatal("closing one document affected another")
	}
	a.closePluginViewTabs(p)
}
