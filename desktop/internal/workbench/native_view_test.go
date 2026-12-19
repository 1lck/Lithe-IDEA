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
