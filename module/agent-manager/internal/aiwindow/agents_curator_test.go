package aiwindow

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func curatorPresets() []agents.ProviderPreset {
	return []agents.ProviderPreset{
		{ID: "lithe-relay", Name: "Relay", Kind: agents.PresetRelay},
		{ID: "multi-key-relay", Name: "Gateway", Kind: agents.PresetRelay},
		{ID: "moonshot-relay", Name: "Moonshot", Kind: agents.PresetVendor},
	}
}

func TestCuratorVendorActivationAndFilters(t *testing.T) {
	w, source, globals, _ := newAgentsStage3Window(t, i18n.English, false)
	source.mu.Lock()
	a := &source.providers.Agents[0]
	a.Presets = append(a.Presets, curatorPresets()...)
	source.mu.Unlock()
	m := w.model
	m.readProviders()
	settle(t, m)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowMinWidth, windowMinHeight); err != nil {
		t.Fatal(err)
	}
	m.openModels(alphaKey)
	paint(t, driver)
	pressed(t, driver, "By vendor")
	if !paints(driver, "Routing group") || !paints(driver, "2/6") || !hasHit(driver, "Unspecified vendor") {
		t.Fatal("vendor section counts or fallback missing")
	}
	toggle := func(name string) string {
		return i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.toggle", map[string]string{"name": name})
	}
	fold := "Expand or collapse Routing group"
	pressed(t, driver, fold)
	if hasHit(driver, toggle("GPT-5")) {
		t.Fatal("collapsed section retained its model controls")
	}
	pressed(t, driver, fold)
	pressed(t, driver, "Routing group")
	pressed(t, driver, "Sort")
	if hitNamed(t, driver, toggle("DeepSeek R1")).Bounds.Y >= hitNamed(t, driver, toggle("GPT-5")).Bounds.Y {
		t.Fatal("sort did not change the rendered order")
	}
	pressed(t, driver, "Only show my selected models")
	if !hasHit(driver, toggle("GPT-5")) || hasHit(driver, toggle("GPT-4.1")) {
		t.Fatal("activation filter did not show only this agent's selections")
	}
	pressed(t, driver, "Include models selected by providers")
	if !hasHit(driver, toggle("GPT-4.1")) || hasHit(driver, toggle("o3-mini")) || len(globals.activations()) != 0 {
		t.Fatal("preview should add only provider selections without writing")
	}
	pressed(t, driver, "All")
	pressed(t, driver, "Search models")
	if err := driver.Type("o3-mini"); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if hasHit(driver, toggle("GPT-5")) {
		t.Fatal("search left nonmatching rows")
	}
	pressed(t, driver, toggle("o3-mini"))
	settle(t, m)
	paint(t, driver)
	calls := globals.activations()
	if len(calls) != 1 || calls[0].providerID != "lithe-relay" || !slices.Equal(calls[0].activated, []string{"o3-mini"}) || !hitNamed(t, driver, toggle("o3-mini")).Checked {
		t.Fatal("regrouping changed the activation target or lost the read-back")
	}
	pressed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.sessions.clearSearch"))
	pressed(t, driver, "Show all models of Routing group")
	settle(t, m)
	paint(t, driver)
	calls = globals.activations()
	if len(calls) != 3 || calls[1].providerID != "lithe-relay" || calls[2].providerID != "multi-key-relay" || !paints(driver, "6/6") {
		t.Fatal("partial group did not activate the remainder by provider")
	}
	pressed(t, driver, "Hide all")
	settle(t, m)
	paint(t, driver)
	if !paints(driver, "0/6") || !slices.Equal(mustAgent(t, m, alphaKey).ActiveGlobalModels, []string{"moonshot-relay/kimi-k2"}) {
		t.Fatal("hide all escaped the selected group")
	}
	if err := driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	paint(t, driver)
	if m.agentsUI.models.open {
		t.Fatal("Escape left the model list open")
	}
}

func TestCuratorScrollKeepsChecksAtMinimumSize(t *testing.T) {
	source := catalogSource(t, func(a *agents.ProvidersAgent) {
		a.Models = nil
		for i := range 120 {
			a.Models = append(a.Models, agents.ListedModel{ID: "listed-" + strconv.Itoa(i), Provider: "builtin", Shown: i == 0})
		}
	})
	w, driver, _ := modelsDriver(t, source, i18n.English, true)
	if err := driver.Resize(windowMinWidth, windowMinHeight); err != nil {
		t.Fatal(err)
	}
	w.model.openModels(alphaKey)
	paint(t, driver)
	first := "Activate listed-0 for this agent"
	last := "Activate listed-119 for this agent"
	at := hitNamed(t, driver, first).Bounds
	if hasHit(driver, last) {
		t.Fatal("offscreen models were not virtualized")
	}
	scroll := func(delta float32) {
		t.Helper()
		if err := driver.Scroll(gfx.ScrollEvent{X: at.X + at.Width/2, Y: at.Y + at.Height/2, DeltaY: delta, Precise: true}); err != nil {
			t.Fatal(err)
		}
		paint(t, driver)
	}
	scroll(6000)
	if hasHit(driver, first) || !hasHit(driver, last) {
		t.Fatal("wheel did not reach the last model")
	}
	pressed(t, driver, last)
	settle(t, w.model)
	paint(t, driver)
	scroll(-6000)
	if !hitNamed(t, driver, first).Checked || !paints(driver, "2/120") {
		t.Fatal("scrolling lost the original tick or the last change")
	}
	scroll(6000)
	if !hitNamed(t, driver, last).Checked {
		t.Fatal("returning to the last row lost its check")
	}
}

func TestCuratorCheckboxHitsStayInsideRowBounds(t *testing.T) {
	w, source, _, _ := newAgentsStage3Window(t, i18n.English, false)
	source.mu.Lock()
	a := &source.providers.Agents[0]
	a.Presets = append(a.Presets, curatorPresets()...)
	source.mu.Unlock()
	m := w.model
	m.readProviders()
	settle(t, m)
	driver, err := app.NewDriver(w.config(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	if err := driver.Resize(windowMinWidth, windowMinHeight); err != nil {
		t.Fatal(err)
	}
	m.openModels(alphaKey)
	paint(t, driver)
	pressed(t, driver, "By vendor")

	allSelect := hitNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.allVendors"))
	allBox := hitNamed(t, driver, i18n.Shared(i18n.English, "desktop.aiWindow.models.toggleAllProviders"))
	groupBox := hitNamed(t, driver, i18n.SharedFormat(i18n.English, "desktop.aiWindow.models.toggleProvider", map[string]string{"provider": "Routing group"}))
	if allBox.Bounds.Width > 22.5 || allBox.Bounds.Height > 26.5 {
		t.Fatalf("curator nav checkbox bounds exceeded 22x26: %+v", allBox.Bounds)
	}
	if allBox.Bounds.X < allSelect.Bounds.X+allSelect.Bounds.Width {
		t.Fatalf("curator nav checkbox %+v overlapped select button %+v", allBox.Bounds, allSelect.Bounds)
	}
	if allBox.Bounds.Y+allBox.Bounds.Height > groupBox.Bounds.Y {
		t.Fatalf("adjacent curator nav checkboxes overlapped: %+v vs %+v", allBox.Bounds, groupBox.Bounds)
	}

	var modelHits []gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if h.Role == gfx.RoleCheckbox && strings.HasPrefix(h.Label, "Activate ") && strings.HasSuffix(h.Label, " for this agent") {
			modelHits = append(modelHits, h)
		}
	}
	if len(modelHits) < 2 {
		t.Fatalf("expected at least 2 model checkbox hits, got %d", len(modelHits))
	}
	slices.SortFunc(modelHits, func(a, b gfx.Hit) int {
		switch {
		case a.Bounds.Y < b.Bounds.Y:
			return -1
		case a.Bounds.Y > b.Bounds.Y:
			return 1
		default:
			return 0
		}
	})
	if modelHits[0].Bounds.Height > 38.5 {
		t.Fatalf("curator model checkbox %q height exceeded 38: %+v", modelHits[0].Label, modelHits[0].Bounds)
	}
	for i := range len(modelHits) - 1 {
		cur, next := modelHits[i], modelHits[i+1]
		if cur.Bounds.Y+cur.Bounds.Height > next.Bounds.Y {
			t.Fatalf("adjacent curator model checkboxes overlapped: %q %+v vs %q %+v", cur.Label, cur.Bounds, next.Label, next.Bounds)
		}
	}
}
