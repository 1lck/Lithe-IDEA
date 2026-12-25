//go:build dev && alma_herdr

package workbench

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	herdr "alma-herdr/ui"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

type folderDemo struct {
	*herdr.DemoStore
	answers chan int
	picture string // the path of one that the last reply mentions
}

func (d *folderDemo) ChatPage(id string, limit int) core.ChatPage {
	page := d.DemoStore.ChatPage(id, limit)
	if d.picture != "" {
		page.Items = append(slices.Clone(page.Items), core.ChatItem{ID: "with-picture", Kind: core.ItemAssistant, Text: "See " + d.picture})
	}
	return page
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
	view := herdr.New(herdr.Options{Backend: demo, Host: c, PromptGuard: -1, Window: c.window})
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

	// The tip of a row is one line close under it, not the large one that the
	// workbench gives text that is cut.
	row := h.pageHit("Hero images").Bounds
	if err := h.driver.Move(row.X+40, row.Y+row.Height/2); err != nil {
		t.Fatal(err)
	}
	for range 4 {
		if err := h.driver.Advance(300 * time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	tips := 0
	for _, text := range h.driver.Snapshot().Texts {
		if strings.HasSuffix(text.Value, "~/code/website") && text.Bounds.X < row.X+20 {
			tips++
			if gap := text.Bounds.Y - row.Y - row.Height; gap < 0 || gap > 6 {
				t.Fatalf("the tip %v is not close under its row %v", text.Bounds, row)
			}
		}
	}
	if tips != 1 {
		t.Fatalf("%d tips under the row", tips)
	}

	// A picture of the chat opens over the window, but not over its title bar, and
	// has the keys and the wheel wherever the pointer is.
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 64, 48))); err != nil {
		t.Fatal(err)
	}
	picture := filepath.Join(t.TempDir(), "window.png")
	if err := os.WriteFile(picture, data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	demo.picture = picture
	a.invalidator.Invalidate()
	shown := func(label string) bool {
		return slices.ContainsFunc(h.driver.Snapshot().Hits, func(hit gfx.Hit) bool { return hit.Label == label })
	}
	h.settleUntil("the picture of the reply", func() bool { return shown("Open window.png") })
	h.clickNamed("Open window.png")
	h.settleUntil("the picture over the window", func() bool { return shown("Close (Esc)") })
	if top := h.pageHit("Close (Esc)").Bounds.Y; !c.covers() || top < a.chromeMetrics().titleHeight {
		t.Fatalf("covers = %v, close button at %g", c.covers(), top)
	}
	before := h.pageHit("window.png").Bounds
	if err := h.driver.Scroll(gfx.ScrollEvent{X: 20, Y: before.Y, DeltaY: -30}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if after := h.pageHit("window.png").Bounds; after.Width <= before.Width {
		t.Fatalf("the wheel did not reach the picture: %v, then %v", before, after)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if c.covers() || shown("Close (Esc)") {
		t.Fatal("Escape did not close the picture")
	}
}
