package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/gfx"
)

// Hiding the tool window bars removes both stripes and gives their width to the main
// column; showing them again puts the buttons back where they were.
func TestHideToolStripesHidesBothBarsAndReclaimsTheirWidth(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())

	snapshot := h.driver.Snapshot()
	shownWidth := float32(snapshot.Width) - 2*stripeWidth
	if got := h.app.layout.frame.width; got != shownWidth {
		t.Fatalf("main column width with stripes = %v, want %v", got, shownWidth)
	}
	_ = h.button(itemProject)
	_ = h.button(itemBuild)

	h.app.setHideToolStripes(true)
	h.redraw()

	if got := h.app.layout.frame.width; got != float32(snapshot.Width) {
		t.Fatalf("main column width without stripes = %v, want %v", got, snapshot.Width)
	}
	for _, id := range []string{itemProject, itemBuild} {
		rect := h.app.chrome.rects[h.app.chrome.index[id]]
		if rect != (gfx.Rect{}) {
			t.Fatalf("button %s is still laid out at %v while the tool stripes are hidden", id, rect)
		}
	}

	h.app.setHideToolStripes(false)
	h.redraw()

	if got := h.app.layout.frame.width; got != shownWidth {
		t.Fatalf("main column width after showing stripes = %v, want %v", got, shownWidth)
	}
	_ = h.button(itemProject)
	_ = h.button(itemBuild)
}

// While the tool window bars are hidden, title bar buttons that could otherwise dock on the
// stripes cannot be dragged into the hidden stripe areas or moved there via context menu.
func TestHiddenToolStripesRejectTitleButtonDragAndContextMenu(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())

	h.app.setHideToolStripes(true)
	h.redraw()

	from := center(h.button(itemTitleSearch))
	edge := gfx.Point{X: stripeWidth / 2, Y: titleBarHeight + 120}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("drag: %v", err)
		}
	}
	must(h.driver.Press(from.X, from.Y, gfx.PointerButtonPrimary))
	must(h.driver.Move(from.X, from.Y+2*dragThreshold))
	must(h.driver.Move(edge.X, edge.Y))
	if h.app.drag.hasTarget {
		t.Fatalf("dragging %s to left edge with hidden stripes hasTarget = true (zone=%v), want false",
			itemTitleSearch, h.app.drag.target.zone)
	}
	rightEdge := gfx.Point{X: h.app.viewport().Width - stripeWidth/2, Y: titleBarHeight + 120}
	must(h.driver.Move(rightEdge.X, rightEdge.Y))
	if h.app.drag.hasTarget {
		t.Fatalf("dragging %s to right edge with hidden stripes hasTarget = true (zone=%v), want false",
			itemTitleSearch, h.app.drag.target.zone)
	}
	must(h.driver.Release(rightEdge.X, rightEdge.Y, gfx.PointerButtonPrimary))
	h.settle()
	if got := h.app.chrome.zoneOf(catalogIndex[itemTitleSearch]); got != zoneTitle {
		t.Fatalf("%s moved to zone %v while tool stripes are hidden, want %v", itemTitleSearch, got, zoneTitle)
	}

	// Direct dragLocate against a stripe source also rejects drops while stripes are hidden.
	if _, ok := h.app.dragLocate(catalogIndex[itemProject], zoneLeftTop, edge, h.app.viewport(), dragSnapped, stripeLeft); ok {
		t.Fatal("dragLocate accepted a stripe target while tool stripes are hidden")
	}

	// Right-clicking the title bar button does not offer Move to hidden stripes either.
	h.rightClickAt(h.button(itemTitleSearch))
	if h.hasPopupItem(h.shared("desktop.tools.moveTo")) {
		t.Fatalf("context menu of %s still offers Move to while tool stripes are hidden", itemTitleSearch)
	}
}

// Toggling tool stripe visibility updates every open project tab in the window, new tabs
// inherit the active tab's choice, and settings.json preserves the preference across reloads.
func TestHideToolStripesSyncsAcrossTabsAndPersists(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	gamma := filepath.Join(filepath.Dir(alpha), "gamma")
	if err := os.Mkdir(gamma, 0o755); err != nil {
		t.Fatal(err)
	}

	h.open(alpha)
	h.app.openProject(beta)
	h.settleTabs()
	tabs := h.app.sessions.everyOne()
	if len(tabs) != 2 {
		t.Fatalf("open tabs = %d, want 2", len(tabs))
	}
	tabA, tabB := tabs[0], tabs[1]

	tabA.setHideToolStripes(true)
	if !tabB.settings.HideToolStripes || tabB.toolStripesShown() {
		t.Fatalf("tab B HideToolStripes = %v, want true after hiding on tab A", tabB.settings.HideToolStripes)
	}

	h.app.openProject(gamma)
	h.settleTabs()
	tabs = h.app.sessions.everyOne()
	if len(tabs) != 3 {
		t.Fatalf("open tabs = %d, want 3", len(tabs))
	}
	tabC := tabs[2]
	if !tabC.settings.HideToolStripes || tabC.toolStripesShown() {
		t.Fatalf("new tab C HideToolStripes = %v, want true inherited from window", tabC.settings.HideToolStripes)
	}

	// Verify settings.json round-trip for hideToolStripes: true -> reload -> false -> reload.
	var saved settings
	found, err := h.store.Load(settingsFile, &saved)
	if err != nil || !found || !saved.HideToolStripes {
		t.Fatalf("saved settings = %+v (found=%v, err=%v), want HideToolStripes=true", saved, found, err)
	}
	reloaded := New(Options{Kernel: &testKernel{Client: core.NewClient()}, Store: h.store})
	if !reloaded.settings.HideToolStripes || reloaded.toolStripesShown() {
		t.Fatalf("reloaded app HideToolStripes = %v, want true", reloaded.settings.HideToolStripes)
	}

	tabA.setHideToolStripes(false)
	h.settleTabs()
	for i, tab := range h.app.sessions.everyOne() {
		if tab.settings.HideToolStripes || !tab.toolStripesShown() {
			t.Fatalf("tab %d HideToolStripes = %v, want false after showing", i, tab.settings.HideToolStripes)
		}
	}
	var cleared settings
	found, err = h.store.Load(settingsFile, &cleared)
	if err != nil || !found || cleared.HideToolStripes {
		t.Fatalf("cleared settings = %+v (found=%v, err=%v), want HideToolStripes=false", cleared, found, err)
	}
	reloadedCleared := New(Options{Kernel: &testKernel{Client: core.NewClient()}, Store: h.store})
	if reloadedCleared.settings.HideToolStripes || !reloadedCleared.toolStripesShown() {
		t.Fatalf("reloaded app after showing HideToolStripes = %v, want false", reloadedCleared.settings.HideToolStripes)
	}
	// Ensure a fresh store without hideToolStripes defaults to shown.
	fresh := New(Options{Kernel: &testKernel{Client: core.NewClient()}, Store: store.At(t.TempDir())})
	if fresh.settings.HideToolStripes || !fresh.toolStripesShown() {
		t.Fatalf("fresh app HideToolStripes = %v, want false", fresh.settings.HideToolStripes)
	}
}
