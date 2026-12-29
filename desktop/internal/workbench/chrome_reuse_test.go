package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func TestChromeButtonLabelReuse(t *testing.T) {
	a := &App{chrome: newChromeState(), text: i18n.For(i18n.English)}
	a.theme, a.colors = lightLook()
	title, stripe := catalogIndex[itemTitleSettings], catalogIndex[itemProject]
	tool := pluginservice.ToolWindow{PluginID: "dev.lithe.test.chrome", ID: "dev.lithe.test.chrome.panel", Title: "First panel", Placement: "right"}
	plugin := len(catalog)
	items := pluginItems([]pluginservice.ToolWindow{tool}, nil)
	// Count resolutions on this window's copy, not the package catalog.
	calls := make(map[int]int)
	for _, i := range []int{title, stripe, plugin} {
		label := items[i].label
		items[i].label = func(text *i18n.Messages) string {
			calls[i]++
			return label(text)
		}
	}
	a.chrome.setItems(items)
	selected := false
	page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
		a.chrome.beginFrame()
		ui.Row().Children(func() {
			a.chromeTitleButton(title)
			a.chromeGlyph(stripe, a.chromeMetrics().stripeGlyph(true), a.colors.Subtle, a.colors.Text, selected)
			a.chromeGlyph(plugin, a.chromeMetrics().stripeGlyph(false), a.colors.Subtle, a.colors.Text, false)
		})
	}})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 360, Height: 100}), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	h := &harness{t: t, app: a, driver: driver}
	paint := func() {
		t.Helper()
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		h.pageHit(a.text.Title.Settings)
		h.pageHit(tool.Title)
		if got := h.pageHit(a.text.Tools.Project).Selected; got != selected {
			t.Fatalf("Project selected = %v, want %v", got, selected)
		}
	}
	paint()
	selected = true
	paint()
	for _, i := range []int{title, stripe, plugin} {
		if calls[i] != 1 {
			t.Errorf("%s label resolved %d times across paints, want once", items[i].id, calls[i])
		}
	}

	a.text = i18n.For(i18n.Chinese)
	paint()
	// A reload can replace a title without changing the item's ID or index.
	tool.Title = "Renamed panel"
	a.chrome.setItems(pluginItems([]pluginservice.ToolWindow{tool}, nil))
	paint()
}
