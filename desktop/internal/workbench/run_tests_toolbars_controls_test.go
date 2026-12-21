package workbench

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func focusByTab(t *testing.T, h *harness, label string) {
	t.Helper()
	for range 60 {
		if h.focusedName() == label {
			return
		}
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("tab toward %q: %v", label, err)
		}
		h.settle()
	}
	t.Fatalf("Tab did not reach %q (focused=%q)", label, h.focusedName())
}

func hasFocusRingAround(snapshot app.Snapshot, bounds gfx.Rect, ring gfx.Color) bool {
	// RoundedOutline emits triangle strip segments whose individual Bounds are thin edge strips
	// around the outer ring box (bounds expanded by ringWidth=2), not a single bounding rect.
	// Verify every matching segment stays unclipped on all four sides (prim.Clip excludes the
	// clipped pixels even though Points/Bounds stay unclipped in app.Primitive).
	outer := gfx.Rect{X: bounds.X - 2, Y: bounds.Y - 2, Width: bounds.Width + 4, Height: bounds.Height + 4}
	hasTop, hasBottom, hasLeft, hasRight := false, false, false, false
	for _, prim := range snapshot.Primitives {
		if prim.Color != ring {
			continue
		}
		ref := prim.Bounds
		if prim.Kind == app.TrianglePrimitive {
			minX, maxX := prim.Points[0].X, prim.Points[0].X
			minY, maxY := prim.Points[0].Y, prim.Points[0].Y
			for _, pt := range prim.Points[1:] {
				minX, maxX = min(minX, pt.X), max(maxX, pt.X)
				minY, maxY = min(minY, pt.Y), max(maxY, pt.Y)
			}
			ref = gfx.Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}
		}
		if ref.X < outer.X-2 || ref.Y < outer.Y-2 || ref.Right() > outer.Right()+2 || ref.Bottom() > outer.Bottom()+2 {
			continue
		}
		if prim.Clipped {
			if prim.Clip.X > outer.X+0.5 || prim.Clip.Y > outer.Y+0.5 ||
				prim.Clip.Right() < outer.Right()-0.5 || prim.Clip.Bottom() < outer.Bottom()-0.5 {
				return false
			}
		}
		if ref.Y <= bounds.Y-0.5 {
			hasTop = true
		}
		if ref.Bottom() >= bounds.Bottom()+0.5 {
			hasBottom = true
		}
		if ref.X <= bounds.X-0.5 {
			hasLeft = true
		}
		if ref.Right() >= bounds.Right()+0.5 {
			hasRight = true
		}
	}
	return hasTop && hasBottom && hasLeft && hasRight
}

func hoverShowsTooltip(t *testing.T, h *harness, bounds gfx.Rect, want string) bool {
	t.Helper()
	pt := center(bounds)
	if err := h.driver.Move(pt.X, pt.Y); err != nil {
		t.Fatalf("move pointer for tooltip %q: %v", want, err)
	}
	h.settle()
	for _, tip := range h.tooltips() {
		if tip.Value == want {
			return true
		}
	}
	return false
}

func TestRunAndTestsToolbarSwitchesUseNativeSwitchBase(t *testing.T) {
	t.Run("run-console-find-and-wrap", func(t *testing.T) {
		h := debugPluginHarness(t, "dev.lithe.test.output-links", outputLinkManifest, false)
		root := t.TempDir()
		h.open(root)
		h.app.reduceChrome(core.ToggleChrome(itemRun))
		h.startRunConsole(root, "alpha "+strings.Repeat("word ", 60)+"omega\n")
		for range 6 {
			h.settle()
		}
		lang := h.app.language()
		findLabel := i18n.Shared(lang, "desktop.editorFind.find")
		wrapLabel := i18n.Shared(lang, "git.console.wrap")
		switchHit := func(label string) gfx.Hit {
			t.Helper()
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleSwitch && hit.Label == label {
					return hit
				}
			}
			t.Fatalf("switch %q not found", label)
			return gfx.Hit{}
		}

		findHit := switchHit(findLabel)
		wrapHit := switchHit(wrapLabel)
		for _, tc := range []struct {
			label string
			hit   gfx.Hit
		}{
			{findLabel, findHit},
			{wrapLabel, wrapHit},
		} {
			if tc.hit.Bounds.Width != shellHideSize || tc.hit.Bounds.Height != shellHideSize {
				t.Fatalf("switch %q bounds = %.1fx%.1f, want exact %.0fx%.0f",
					tc.label, tc.hit.Bounds.Width, tc.hit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
			}
			if tc.hit.Checked {
				t.Fatalf("switch %q started checked", tc.label)
			}
		}
		if findHit.Bounds.Bottom() > wrapHit.Bounds.Y {
			t.Fatalf("find switch bottom %v overlaps wrap switch y=%v", findHit.Bounds.Bottom(), wrapHit.Bounds.Y)
		}
		if !hoverShowsTooltip(t, h, wrapHit.Bounds, wrapLabel) {
			t.Fatalf("wrap switch tooltip %q did not appear on hover", wrapLabel)
		}

		// Click toggles wrap on and moves focus onto the switch; Tab away and back makes
		// keyboard FocusVisible so Viva renders the focus ring.
		h.sendClick(center(wrapHit.Bounds))
		h.settle()
		wrapHit = switchHit(wrapLabel)
		if !h.app.runWrap || !wrapHit.Checked {
			t.Fatalf("after click: runWrap=%v checked=%v, want true/true", h.app.runWrap, wrapHit.Checked)
		}
		if got := h.driver.Snapshot().Focused; got != wrapHit.ID {
			t.Fatalf("wrap switch focus = %v, want %v", got, wrapHit.ID)
		}
		if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
			t.Fatalf("shift-tab off wrap switch: %v", err)
		}
		h.settle()
		focusByTab(t, h, wrapLabel)
		if !hasFocusRingAround(h.driver.Snapshot(), wrapHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("keyboard-focused wrap switch rendered no focus ring (ring=%+v bounds=%+v)", h.app.theme.Ring, wrapHit.Bounds)
		}

		// Space toggles wrap back off.
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on wrap switch: %v", err)
		}
		h.settle()
		if h.app.runWrap || switchHit(wrapLabel).Checked {
			t.Fatalf("after Space: runWrap=%v checked=%v, want false/false", h.app.runWrap, switchHit(wrapLabel).Checked)
		}

		// Click opens the find bar; tabbing back and pressing Space closes it via SwitchBase.
		findHit = switchHit(findLabel)
		h.sendClick(center(findHit.Bounds))
		h.settle()
		run := h.app.project.activeRun()
		if run == nil || !run.find.open || !switchHit(findLabel).Checked {
			t.Fatalf("after click on find switch: open=%v checked=%v", run != nil && run.find.open, switchHit(findLabel).Checked)
		}
		focusByTab(t, h, findLabel)
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on find switch: %v", err)
		}
		h.settle()
		if run.find.open || switchHit(findLabel).Checked {
			t.Fatalf("Space on find switch did not close find bar: open=%v checked=%v", run.find.open, switchHit(findLabel).Checked)
		}
	})

	t.Run("tests-filter-switches", func(t *testing.T) {
		h := testsHarness(t)
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		installTestRunner(t, root)
		p := openTestsPanel(t, h, root)
		if err := h.driver.Resize(1600, 900); err != nil {
			t.Fatal(err)
		}
		clickRun(t, h)
		awaitTestRun(t, h, p)
		text := h.app.text.Tests
		switchHit := func(label string) gfx.Hit {
			t.Helper()
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleSwitch && hit.Label == label {
					return hit
				}
			}
			t.Fatalf("tests switch %q not found", label)
			return gfx.Hit{}
		}

		passedHit := switchHit(text.ShowPassed)
		skippedHit := switchHit(text.ShowSkipped)
		for _, tc := range []struct {
			label string
			hit   gfx.Hit
		}{
			{text.ShowPassed, passedHit},
			{text.ShowSkipped, skippedHit},
		} {
			if tc.hit.Bounds.Width != shellHideSize || tc.hit.Bounds.Height != shellHideSize {
				t.Fatalf("tests switch %q bounds = %.1fx%.1f, want exact %.0fx%.0f",
					tc.label, tc.hit.Bounds.Width, tc.hit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
			}
			if !tc.hit.Checked {
				t.Fatalf("tests switch %q started unchecked", tc.label)
			}
		}
		if passedHit.Bounds.Right()+4 > skippedHit.Bounds.X {
			t.Fatalf("passed switch right %v is too close to skipped switch x=%v (want >=4px gap for 2px focus rings)", passedHit.Bounds.Right(), skippedHit.Bounds.X)
		}
		if !hoverShowsTooltip(t, h, passedHit.Bounds, text.ShowPassed) {
			t.Fatalf("passed switch tooltip %q did not appear on hover", text.ShowPassed)
		}

		h.sendClick(center(passedHit.Bounds))
		h.settle()
		passedHit = switchHit(text.ShowPassed)
		if !p.tests.hidePassed || passedHit.Checked || h.shows("passes") {
			t.Fatalf("after click: hidePassed=%v checked=%v showsPasses=%v", p.tests.hidePassed, passedHit.Checked, h.shows("passes"))
		}
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("tab off passed switch: %v", err)
		}
		h.settle()
		if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
			t.Fatalf("shift-tab back to passed switch: %v", err)
		}
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), passedHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("keyboard-focused passed switch rendered no focus ring (ring=%+v bounds=%+v)", h.app.theme.Ring, passedHit.Bounds)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on passed switch: %v", err)
		}
		h.settle()
		if p.tests.hidePassed || !switchHit(text.ShowPassed).Checked || !h.shows("passes") {
			t.Fatalf("after Space on passed switch: hidePassed=%v checked=%v showsPasses=%v",
				p.tests.hidePassed, switchHit(text.ShowPassed).Checked, h.shows("passes"))
		}

		skippedHit = switchHit(text.ShowSkipped)
		h.sendClick(center(skippedHit.Bounds))
		h.settle()
		skippedHit = switchHit(text.ShowSkipped)
		if !p.tests.hideSkipped || skippedHit.Checked {
			t.Fatalf("after click on skipped switch: hideSkipped=%v checked=%v", p.tests.hideSkipped, skippedHit.Checked)
		}
		if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
			t.Fatalf("shift-tab off skipped switch: %v", err)
		}
		h.settle()
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("tab back to skipped switch: %v", err)
		}
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), skippedHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("keyboard-focused skipped switch rendered no focus ring (ring=%+v bounds=%+v)", h.app.theme.Ring, skippedHit.Bounds)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on skipped switch: %v", err)
		}
		h.settle()
		if p.tests.hideSkipped || !switchHit(text.ShowSkipped).Checked {
			t.Fatalf("after Space on skipped switch: hideSkipped=%v checked=%v", p.tests.hideSkipped, switchHit(text.ShowSkipped).Checked)
		}
	})
}

func TestRunPerformanceToggleUsesNativeDisclosureBase(t *testing.T) {
	h := debugPluginHarness(t, "dev.lithe.test.output-links", outputLinkManifest, false)
	root := t.TempDir()
	h.open(root)
	h.app.reduceChrome(core.ToggleChrome(itemRun))
	h.startRunConsole(root, "sampled line\n")
	run := h.app.project.activeRun()
	if run == nil {
		t.Fatal("expected active run")
	}
	run.addSample(runSample{cpuPercent: cpuPercent(15), memoryBytes: 48 << 20})
	run.addSample(runSample{cpuPercent: cpuPercent(30), memoryBytes: 80 << 20})
	h.app.invalidator.Invalidate()
	for range 6 {
		h.settle()
	}

	lang := h.app.language()
	collapse := i18n.Shared(lang, "native.collapseSection")
	expand := i18n.Shared(lang, "native.expandSection")
	expandedHit := h.pageHit(collapse)
	if expandedHit.Role != gfx.RoleButton || !expandedHit.Expandable || !expandedHit.Expanded {
		t.Fatalf("performance toggle = %+v, want expandable expanded button", expandedHit)
	}
	if expandedHit.Bounds.Width != shellHideSize || expandedHit.Bounds.Height != shellHideSize {
		t.Fatalf("performance toggle bounds = %.1fx%.1f, want exact %.0fx%.0f",
			expandedHit.Bounds.Width, expandedHit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
	}
	if !hoverShowsTooltip(t, h, expandedHit.Bounds, collapse) {
		t.Fatalf("performance toggle tooltip %q did not appear on hover", collapse)
	}

	h.sendClick(center(expandedHit.Bounds))
	h.settle()
	collapsedHit := h.pageHit(expand)
	if !h.app.settings.RunPerformanceCollapsed || collapsedHit.Expanded || !collapsedHit.Expandable {
		t.Fatalf("after click: collapsed=%v hit=%+v", h.app.settings.RunPerformanceCollapsed, collapsedHit)
	}
	if collapsedHit.ID != expandedHit.ID {
		t.Fatalf("performance toggle ID changed: %v -> %v", expandedHit.ID, collapsedHit.ID)
	}
	if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatalf("tab off performance toggle: %v", err)
	}
	h.settle()
	if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
		t.Fatalf("shift-tab back to performance toggle: %v", err)
	}
	h.settle()
	if !hasFocusRingAround(h.driver.Snapshot(), collapsedHit.Bounds, h.app.theme.Ring) {
		t.Fatalf("keyboard-focused performance toggle rendered no focus ring (ring=%+v bounds=%+v)", h.app.theme.Ring, collapsedHit.Bounds)
	}

	if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
		t.Fatalf("space on performance toggle: %v", err)
	}
	h.settle()
	if h.app.settings.RunPerformanceCollapsed || !h.pageHit(collapse).Expanded {
		t.Fatalf("after Space: collapsed=%v expanded=%v", h.app.settings.RunPerformanceCollapsed, h.pageHit(collapse).Expanded)
	}
}

func TestRunAndTestsToolbarButtonsAndTransitionGuards(t *testing.T) {
	t.Run("run-buttons-focus-ring-and-disabled-state", func(t *testing.T) {
		h := debugPluginHarness(t, "dev.lithe.test.output-links", outputLinkManifest, false)
		root := t.TempDir()
		h.open(root)
		h.app.reduceChrome(core.ToggleChrome(itemRun))
		h.startRunConsole(root, "line\n")
		for range 6 {
			h.settle()
		}
		clearLabel := i18n.Shared(h.app.language(), "git.console.clear")
		clearHit := h.pageHit(clearLabel)
		if clearHit.Role != gfx.RoleButton || clearHit.Disabled {
			t.Fatalf("clear button = %+v, want enabled RoleButton", clearHit)
		}
		if clearHit.Bounds.Width != shellHideSize || clearHit.Bounds.Height != shellHideSize {
			t.Fatalf("clear button bounds = %.1fx%.1f, want exact %.0fx%.0f",
				clearHit.Bounds.Width, clearHit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
		}
		// Focus the clear button by Tabbing to verify ButtonBase renders the focus ring.
		focusByTab(t, h, clearLabel)
		clearHit = h.pageHit(clearLabel)
		if !hasFocusRingAround(h.driver.Snapshot(), clearHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused clear button rendered no focus ring (ring=%+v bounds=%+v)", h.app.theme.Ring, clearHit.Bounds)
		}
		// Clicking clear empties the console and disables clear and scrollToEnd.
		h.sendClick(center(clearHit.Bounds))
		h.settle()
		if !h.pageHit(clearLabel).Disabled {
			t.Fatal("clear button stayed enabled after console became empty")
		}
		endLabel := i18n.Shared(h.app.language(), "git.console.scrollToEnd")
		if !h.pageHit(endLabel).Disabled {
			t.Fatal("scrollToEnd button stayed enabled after console became empty")
		}
	})

	t.Run("rerunRun-rechecks-runRerunnable", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		h.open(t.TempDir())
		p := h.app.project
		restarts := 0
		activeOp := &buildOperation{}
		taskOp := &buildOperation{}
		p.build.operation = activeOp
		t.Cleanup(func() {
			p.build.operation = nil
		})
		entry := &runEntry{
			id:        "task-1",
			operation: taskOp,
			restart: func(*App, *project) {
				restarts++
			},
		}
		if p.runRerunnable(entry) {
			t.Fatal("expected task entry to be non-rerunnable while another build operation runs")
		}
		h.app.rerunRun(p, entry)
		if restarts != 0 {
			t.Fatalf("rerunRun invoked restart %d times while !runRerunnable", restarts)
		}
	})

	t.Run("stopTests-guards-duplicate-stop", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		h.open(t.TempDir())
		p := h.app.project
		stops := 0
		p.tests.running = true
		p.tests.stopping = true
		p.tests.cancel = func() { stops++ }
		p.tests.operation = &testOperation{}
		h.app.stopTests(p)
		if stops != 0 || p.tests.operation.stopped.Load() {
			t.Fatalf("stopTests invoked cancel %d times (operation.stopped=%v) while already stopping", stops, p.tests.operation.stopped.Load())
		}
	})

	t.Run("inactive-project-and-nil-guards-for-run-and-tests-handlers", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		root := t.TempDir()
		h.open(root)
		p := h.app.project
		other := &project{root: filepath.Join(root, "other")}
		restarts := 0
		run := &runEntry{
			id:      "run-guard",
			label:   "Guard Run",
			output:  newOutputBuffer(runOutputMaxLines, runOutputBytes),
			restart: func(*App, *project) { restarts++ },
		}

		// Invoke rerunRun and stopTests while a.project points at another project to verify
		// stale-project calls are safely ignored and nil inputs do not panic.
		h.app.project = other
		h.app.rerunRun(p, run)
		if restarts != 0 {
			t.Fatalf("rerunRun invoked restart %d times for non-active project", restarts)
		}
		p.tests.running = true
		p.tests.stopping = false
		stops := 0
		p.tests.cancel = func() { stops++ }
		h.app.stopTests(p)
		if stops != 0 {
			t.Fatalf("stopTests invoked cancel %d times for non-active project", stops)
		}
		p.tests.running = false
		p.tests.cancel = nil
		// Restore active project and verify nil/stale handling does not panic.
		h.app.project = p
		h.app.rerunRun(nil, nil)
		h.app.rerunRun(other, nil)
		h.app.stopRun(nil, nil)
		h.app.stopTests(nil)
	})
}

func TestRunAndTestsSecondaryControlsUseNativeBase(t *testing.T) {
	t.Run("run-tab-and-tree-close-and-disclosure", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		root := t.TempDir()
		h.open(root)
		p := h.app.project
		text := h.app.text.Run

		instance := &buildInstance{
			BuildInstance: core.BuildInstance{ID: "fixture-root", BuildSystemID: "fixture", DisplayName: "Fixture"},
			PluginID:      "dev.lithe.test.build",
			System:        pluginservice.BuildSystemDeclaration{DisplayName: "Fixture"},
		}
		h.app.post(func(a *App) {
			standalone := a.beginBuildOperation(p, "build", "standalone", "", nil)
			a.finishBuildTask(p, standalone, json.RawMessage(`{"exitCode":0}`))

			syncFeed := a.beginBuildSync(p, instance)
			syncFeed.decoder.deliver("sync ok\n", func(chunk outputChunk, _ error) {
				syncFeed.session.output.apply(chunk)
			})
			a.endBuildSync(syncFeed.session, nil)

			clean := a.beginBuildOperation(p, "build", "Fixture: clean", "", nil)
			setRunGroupFromInstance(p, clean.session, instance)
			feedBuildOutput(a, p, clean, "clean ok\n")
			a.finishBuildTask(p, clean, json.RawMessage(`{"exitCode":0}`))

			a.reduceChrome(core.SetChromeOpen(itemRun, true))
		})
		w := pluginWorkbench{app: h.app}
		for _, update := range []pluginservice.OutputUpdate{
			{ID: "out", Name: "Results", Action: "create"},
			{ID: "out", Action: "append", Lines: []string{"channel line"}, MaxLines: 4000, MaxBytes: 512 * 1024},
		} {
			if err := callOnWindowErr(h, "output", func(ctx context.Context) error { return w.UpdateOutput(ctx, root, update) }); err != nil {
				t.Fatal(err)
			}
		}
		h.settleChain()

		// Verify tab close button on the finished standalone tab has unclipped focus ring.
		standaloneTab := h.pageHit("standalone")
		tabClose := closeButtonIn(h, standaloneTab.Bounds, text.CloseSession)
		if tabClose.Role != gfx.RoleButton {
			t.Fatalf("tab close role = %v, want RoleButton", tabClose.Role)
		}
		focusHitByID(t, h, tabClose.ID)
		tabClose = closeButtonIn(h, h.pageHit("standalone").Bounds, text.CloseSession)
		if !hasFocusRingAround(h.driver.Snapshot(), tabClose.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused run tab close button (%+v) rendered no unclipped focus ring", tabClose)
		}

		// Verify grouped tree node disclosure uses DisclosureBase (Expandable/Expanded, stable ID,
		// unclipped focus ring, Space toggles expansion).
		cleanNode := h.pageHit("Fixture: clean, " + text.Succeeded + ", " + text.Duration(0))
		expandBtn := closeButtonIn(h, cleanNode.Bounds, text.ExpandDetails)
		if expandBtn.Role != gfx.RoleButton || !expandBtn.Expandable || expandBtn.Expanded {
			t.Fatalf("run tree disclosure = %+v, want expandable collapsed RoleButton", expandBtn)
		}
		focusByTab(t, h, text.ExpandDetails)
		expandBtn = closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.ExpandDetails)
		if !hasFocusRingAround(h.driver.Snapshot(), expandBtn.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused run tree disclosure (%+v) rendered no unclipped focus ring", expandBtn)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on run tree disclosure: %v", err)
		}
		h.settle()
		collapseBtn := closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.CollapseDetails)
		if !collapseBtn.Expandable || !collapseBtn.Expanded || collapseBtn.ID != expandBtn.ID {
			t.Fatalf("after Space expand: got %+v, want expanded=true expandable=true id=%v", collapseBtn, expandBtn.ID)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space to collapse run tree disclosure: %v", err)
		}
		h.settle()
		expandAgain := closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.ExpandDetails)
		if !expandAgain.Expandable || expandAgain.Expanded || expandAgain.ID != expandBtn.ID {
			t.Fatalf("after Space collapse: got %+v, want expanded=false expandable=true id=%v", expandAgain, expandBtn.ID)
		}

		// Verify tree node close button has unclipped focus ring.
		treeClose := closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.CloseSession)
		focusHitByID(t, h, treeClose.ID)
		treeClose = closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.CloseSession)
		if !hasFocusRingAround(h.driver.Snapshot(), treeClose.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused run tree close button (%+v) rendered no unclipped focus ring", treeClose)
		}

		// Verify Output tab close button has unclipped focus ring and Space closes it.
		outputTab := h.pageHit(h.app.text.Tools.Output)
		outputClose := closeButtonIn(h, outputTab.Bounds, h.app.text.Editor.CloseTab)
		if outputClose.Role != gfx.RoleButton {
			t.Fatalf("output tab close role = %v, want RoleButton", outputClose.Role)
		}
		focusHitByID(t, h, outputClose.ID)
		outputClose = closeButtonIn(h, h.pageHit(h.app.text.Tools.Output).Bounds, h.app.text.Editor.CloseTab)
		if !hasFocusRingAround(h.driver.Snapshot(), outputClose.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused output tab close button (%+v) rendered no unclipped focus ring", outputClose)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on output tab close button: %v", err)
		}
		h.settle()
		if !p.workflow.hidden {
			t.Fatal("Space on output tab close button did not hide Output tab")
		}
	})

	t.Run("tests-suite-disclosure-focus-and-keyboard", func(t *testing.T) {
		h := testsHarness(t)
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		installTestRunner(t, root)
		p := openTestsPanel(t, h, root)
		if err := h.driver.Resize(1600, 900); err != nil {
			t.Fatal(err)
		}
		clickRun(t, h)
		awaitTestRun(t, h, p)
		h.settleChain()

		if len(p.tests.groups) == 0 {
			t.Fatal("expected at least one test suite group")
		}
		group := p.tests.groups[0]
		suiteTitle := testGroupTitle(group.project, group.suite)
		foldHit := func() gfx.Hit {
			t.Helper()
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleButton && hit.Label == suiteTitle {
					return hit
				}
			}
			t.Fatalf("suite disclosure button %q not found", suiteTitle)
			return gfx.Hit{}
		}

		initial := foldHit()
		if !initial.Expandable || !initial.Expanded {
			t.Fatalf("suite disclosure = %+v, want expandable expanded RoleButton", initial)
		}
		focusHitByID(t, h, initial.ID)
		initial = foldHit()
		if !hasFocusRingAround(h.driver.Snapshot(), initial.Bounds, h.app.theme.Ring) {
			t.Fatalf("focused suite disclosure (%+v) rendered no unclipped focus ring", initial)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space to collapse suite: %v", err)
		}
		h.settle()
		collapsed := foldHit()
		if !collapsed.Expandable || collapsed.Expanded || collapsed.ID != initial.ID {
			t.Fatalf("after Space collapse: got %+v, want expanded=false expandable=true id=%v", collapsed, initial.ID)
		}
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space to expand suite: %v", err)
		}
		h.settle()
		expanded := foldHit()
		if !expanded.Expandable || !expanded.Expanded || expanded.ID != initial.ID {
			t.Fatalf("after Space expand: got %+v, want expanded=true expandable=true id=%v", expanded, initial.ID)
		}
	})

	t.Run("rerunTestRow-guards-inactive-project-and-nil", func(t *testing.T) {
		options, kernel := editorActionFixture(t, nil, func(raw json.RawMessage) json.RawMessage {
			var request struct{ Outcome string }
			if err := json.Unmarshal(raw, &request); err != nil {
				t.Error(err)
				return nil
			}
			if request.Outcome != "" {
				return json.RawMessage(`{}`)
			}
			return json.RawMessage(`{"exitCode":0,"testResults":{"format":"litheTestResults","version":0,"tests":[{"project":"web","suite":"Checkout","case":"adds item","status":"passed"}]}}`)
		})
		h := newHarnessWithOptions(t, options)
		if err := h.app.plugins.Manager.SetEnabled(navFixturePluginID, true); err != nil {
			t.Fatal(err)
		}
		root := t.TempDir()
		h.open(root)
		p := h.app.project
		other := &project{root: filepath.Join(root, "other")}
		if err := startNativeFixtureTests(h, kernel, map[string]any{"runner": "nav.invoke", "filters": []string{"suite", "case"}}); err != nil {
			t.Fatal(err)
		}
		h.await("initial test results", func() bool { return p.tests.hasResults && !p.tests.feedback && !p.tests.running })
		genBefore := p.tests.generation

		h.app.project = other
		t.Cleanup(func() { h.app.project = p })
		h.app.rerunTestRow(p, "web", "Checkout", "")
		if p.tests.running || p.tests.generation != genBefore {
			t.Fatalf("rerunTestRow ran for inactive project: running=%v gen=%d (want %d)", p.tests.running, p.tests.generation, genBefore)
		}
		h.app.project = p
		h.app.rerunTestRow(nil, "web", "Checkout", "")
	})
}

func focusHitByID(t *testing.T, h *harness, id gfx.ID) {
	t.Helper()
	for range 80 {
		if h.driver.Snapshot().Focused == id {
			return
		}
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("tab toward %v: %v", id, err)
		}
		h.settle()
	}
	t.Fatalf("Tab did not reach hit %v (focused=%v %q)", id, h.driver.Snapshot().Focused, h.focusedName())
}
