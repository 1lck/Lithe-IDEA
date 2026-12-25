//go:build dev && alma_herdr

package workbench

import (
	"context"
	"slices"
	"strings"
	"testing"

	"alma-herdr/core"
	herdr "alma-herdr/ui"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type folderDemo struct {
	*herdr.DemoStore
	answers chan int
}

func (d *folderDemo) Session(id string) (core.Session, bool) {
	s, ok := d.DemoStore.Session(id)
	if ok && s.PendingPrompt != nil {
		s.Agent = core.AgentCodex
		s.PendingPrompt = &core.PendingPrompt{Agent: s.Agent, Options: []core.PromptOption{
			{Number: "1", Label: "Trust and continue", Selected: true},
			{Number: "2", Label: "Back to Agent Command Center"},
		}}
	}
	return s, ok
}

func (d *folderDemo) AnswerPrompt(_ context.Context, _ string, answer core.PromptAnswer) error {
	d.answers <- answer.OptionIndex
	return nil
}

func TestHerdrWorkbench(t *testing.T) {
	h, _ := installDeclarativeUIPlugin(t, newWorkbenchPluginViewKernel())
	a, p := h.app, h.app.project
	c := &herdrPage{a: a, p: p, cancel: func() {}}
	demo := &folderDemo{DemoStore: herdr.NewDemoStore(), answers: make(chan int, 8)}
	view := herdr.New(herdr.Options{Backend: demo, Host: c, PromptGuard: -1})
	if icon := catalog[catalogIndex[historySlot]].icon; icon == nil || icon.Bitmap == nil {
		t.Fatal("missing Alma resource")
	}
	for language, want := range map[i18n.Language]string{i18n.English: "Alma · History", i18n.Chinese: "Alma · 对话", a.language(): herdr.HistoryTitle()} {
		if got := catalog[catalogIndex[historySlot]].label(i18n.For(language)); got != want {
			t.Errorf("before the page opens, the history is called %q, want %q", got, want)
		}
	}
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
		for _, stripe := range a.chrome.items {
			if slices.Contains(stripe, catalogIndex[conversationSlot]) {
				t.Fatal("second launcher on stripe")
			}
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
	wide := c.width
	h.clickNamed("Move chat to the sidebar")
	field := h.pageHit("Message Codex").Bounds
	if c.width <= 0 || c.width >= wide || field.Width > c.width || field.Width < 80 {
		t.Fatalf("composer before any manual refresh: %v, pane %g, editor %g", field, c.width, wide)
	}
	check(herdr.PlaceSidebar, 0)
	h.clickNamed("Message Codex")
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("Enter to answer the folder dialog", func() bool { return len(demo.answers) > 0 })
	if answer := <-demo.answers; answer != 0 {
		t.Fatalf("folder Enter answered %d", answer)
	}
	a.colors.Text = gfx.RGB(42, 105, 188)
	h.clickNamed("Move chat to the editor")
	check(herdr.PlaceEditor, 1)
	if view.Palette().Foreground != a.colors.Text || view.Palette().Terminal.Foreground != a.colors.Text {
		t.Fatal("project palette did not reach both chat and terminal")
	}
}
