//go:build dev && alma_herdr

package workbench

import (
	"strings"
	"testing"

	herdr "alma-herdr/ui"
	"github.com/vivaui/viva/gfx"
)

func TestHerdrWorkbench(t *testing.T) {
	h, _ := installDeclarativeUIPlugin(t, newWorkbenchPluginViewKernel())
	a, p := h.app, h.app.project
	c := &herdrPage{a: a, p: p, cancel: func() {}}
	view := herdr.New(herdr.Options{Backend: herdr.NewDemoStore(), Host: c})
	defer view.Close()
	view.Embed(a.root, a.invalidator.invalidator)
	c.view, p.conversation = view, c
	defer func() { p.conversation = nil }()
	for _, want := range []bool{true, false, true} {
		a.activate(catalogIndex[historySlot])
		h.settle()
		if a.chrome.isOpen(catalogIndex[historySlot]) != want {
			t.Fatal("history did not toggle")
		}
	}
	id := view.ActiveSessionID()
	c.move(herdr.PlaceEditor)
	c.move(herdr.PlaceEditor)
	check := func(place herdr.Place, tabs int) {
		t.Helper()
		h.settle()
		if len(p.pluginViewTabs.list) != tabs || c.view != view || view.Place() != place || view.ActiveSessionID() != id || a.chrome.isOpen(catalogIndex[conversationSlot]) != (tabs == 0) {
			t.Fatalf("place %d, tabs %d, id %s", view.Place(), len(p.pluginViewTabs.list), view.ActiveSessionID())
		}
		fields := 0
		for _, hit := range h.driver.Snapshot().Hits {
			if strings.HasPrefix(hit.Label, "Message ") && hit.Role == gfx.RoleTextField {
				fields++
				if !c.owns(hit.ID) {
					t.Fatal("composer not bound to native text input")
				}
			}
		}
		if fields != 1 {
			t.Fatalf("visible composers = %d", fields)
		}
	}
	check(herdr.PlaceEditor, 1)
	h.clickNamed("Move chat to the sidebar")
	check(herdr.PlaceSidebar, 0)
	a.colors.Text = gfx.RGB(42, 105, 188)
	h.clickNamed("Move chat to the editor")
	check(herdr.PlaceEditor, 1)
	if view.Palette().Foreground != a.colors.Text || view.Palette().Terminal.Foreground != a.colors.Text {
		t.Fatal("project palette did not reach both chat and terminal")
	}
}
