package workbench

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
)

// A plugin backend opens one of its own declared views in an editor tab (lithe/host/editor/
// openView): the tab draws the same view the plugin's tool window draws, in a showing of its
// own; opening that view again selects the tab that is already open instead of adding another;
// closing the tab ends the showing with its closing call; and the tab goes when the plugin no
// longer declares the window.
func TestPluginOpenViewTabDrawsTheDeclaredViewAndReusesItsTab(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	var mu sync.Mutex
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		mu.Lock()
		defer mu.Unlock()
		answer := map[string]any{}
		if call.params["event"] == "open" {
			answer["view"] = json.RawMessage(declarativeTestView("Ready", "", false))
		}
		raw, _ := json.Marshal(answer)
		kernel.complete(events, call.operation, raw)
	}
	h, _ := installDeclarativeUIPlugin(t, kernel)
	root := h.app.project.root
	w := pluginWorkbench{app: h.app}
	open := func(pluginID, viewID, title string) error {
		t.Helper()
		_, err := callOnWindow(h, "openView", func(ctx context.Context) (struct{}, error) {
			return struct{}{}, w.OpenPluginView(ctx, root, pluginservice.PluginViewRequest{PluginID: pluginID, ViewID: viewID, Title: title})
		})
		return err
	}

	// A view the enabled plugins do not declare is refused before any tab opens.
	if err := open(declarativeUIPluginID, declarativeUIPluginID+".missing", ""); hostErrorCode(err) != pluginservice.CodeNotFound {
		t.Fatalf("undeclared view = %v", err)
	}
	if err := open("dev.lithe.test.other", declarativeUIWindowID, ""); hostErrorCode(err) != pluginservice.CodeNotFound {
		t.Fatalf("another plugin's view = %v", err)
	}
	if len(h.app.project.pluginViewTabs.list) != 0 {
		t.Fatalf("refused requests opened tabs: %+v", h.app.project.pluginViewTabs.list)
	}

	if err := open(declarativeUIPluginID, declarativeUIWindowID, "Notes"); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(5*time.Second, "the plugin view tab", func() bool { return h.shows("Notes") && h.shows("Ready") })
	tabs := h.app.project.pluginViewTabs.list
	if len(tabs) != 1 || tabs[0].title != "Notes" || tabs[0].view == nil || tabs[0].view.session == nil {
		t.Fatalf("tabs = %+v", tabs)
	}
	instance := tabs[0].view.session.Instance()
	opens := kernel.eventsOf("open")
	if len(opens) != 1 || opens[0].params["instance"] != instance {
		t.Fatalf("open calls = %+v", opens)
	}
	// The tab shows the plugin's declared window view: the plugin sees the window's own surface.
	surface, _ := opens[0].params["surface"].(map[string]any)
	if surface["toolWindowID"] != declarativeUIWindowID {
		t.Fatalf("open surface = %v", surface)
	}

	// Opening the same view again selects the tab that is open and keeps its showing.
	if err := open(declarativeUIPluginID, declarativeUIWindowID, "Notes again"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if tabs = h.app.project.pluginViewTabs.list; len(tabs) != 1 || tabs[0].title != "Notes again" {
		t.Fatalf("tabs after reopening = %+v", tabs)
	}
	if tabs[0].view == nil || tabs[0].view.session.Instance() != instance {
		t.Fatal("reopening the view replaced its showing")
	}
	if opens = kernel.eventsOf("open"); len(opens) != 1 {
		t.Fatalf("reopening the view opened it again: %+v", opens)
	}

	// Closing the tab ends the showing and tells the plugin the instance closed.
	if _, err := callOnWindow(h, "closeViewTab", func(context.Context) (struct{}, error) {
		a := h.app
		a.closeTab(shownTab{pluginView: a.project.pluginViewTabs.list[0]})
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.app.project.pluginViewTabs.list) != 0 {
		t.Fatalf("tabs after closing = %+v", h.app.project.pluginViewTabs.list)
	}
	if closes := kernel.eventsOf("close"); len(closes) != 1 || closes[0].params["instance"] != instance {
		t.Fatalf("close calls = %+v", closes)
	}
}

// The tab belongs to the plugin's declaration of the window: when the installed manifest of the
// plugin changes under it, the tab closes and its showing ends, as the plugin's pages do.
func TestPluginOpenViewTabClosesWithItsPluginWindow(t *testing.T) {
	kernel := newWorkbenchPluginViewKernel()
	var mu sync.Mutex
	kernel.handler = func(call recordedViewCall, events chan core.BackendEvent) {
		mu.Lock()
		defer mu.Unlock()
		answer := map[string]any{}
		if call.params["event"] == "open" {
			answer["view"] = json.RawMessage(declarativeTestView("Ready", "", false))
		}
		raw, _ := json.Marshal(answer)
		kernel.complete(events, call.operation, raw)
	}
	h, _ := installDeclarativeUIPlugin(t, kernel)
	root := h.app.project.root
	w := pluginWorkbench{app: h.app}
	if _, err := callOnWindow(h, "openView", func(ctx context.Context) (struct{}, error) {
		return struct{}{}, w.OpenPluginView(ctx, root, pluginservice.PluginViewRequest{PluginID: declarativeUIPluginID, ViewID: declarativeUIWindowID})
	}); err != nil {
		t.Fatal(err)
	}
	h.awaitWithin(5*time.Second, "the plugin view tab", func() bool { return h.shows("Ready") })
	// The tab's title is the window's own when the plugin asks for none.
	if tabs := h.app.project.pluginViewTabs.list; len(tabs) != 1 || tabs[0].title != "Explorer" {
		t.Fatalf("tabs = %+v", tabs)
	}
	if _, err := callOnWindow(h, "pluginUpdated", func(context.Context) (struct{}, error) {
		a := h.app
		index, known := a.chrome.index[pluginItemPrefix+declarativeUIWindowID]
		if !known || a.chrome.catalog[index].tool == nil {
			t.Fatal("the plugin's tool window is not in the catalog")
		}
		updated := *a.chrome.catalog[index].tool
		updated.Manifest = append(slices.Clone(updated.Manifest), ' ')
		a.chrome.catalog[index].tool = &updated
		a.closeStalePluginViewTabs()
		return struct{}{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(h.app.project.pluginViewTabs.list) != 0 {
		t.Fatalf("tabs after the plugin changed = %+v", h.app.project.pluginViewTabs.list)
	}
	if closes := kernel.eventsOf("close"); len(closes) != 1 {
		t.Fatalf("close calls = %+v", closes)
	}
}
