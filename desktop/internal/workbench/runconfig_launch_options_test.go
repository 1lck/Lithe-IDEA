package workbench

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// TestRunConfigLaunchOptionsFormRendersDisablesAndSaves verifies that the three
// Before launch behavior checkboxes render in order below Before launch, that
// focusToolWindow is disabled while activateToolWindow is false without clearing
// its stored value, and that saving round-trips all three flags through Core.
func TestRunConfigLaunchOptionsFormRendersDisablesAndSaves(t *testing.T) {
	root := filepath.Join(t.TempDir(), "LaunchOptionsDemo")
	writeBeforeLaunchDocument(t, root, "local.yaml", beforeLaunchEcho("user:demo", "hello-flags"))
	h, p := openBeforeLaunchProject(t, root)

	h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:demo") })
	d := &p.runConfigs.dialog
	awaitStateWithin(t, h, 10*time.Second, "the editor form", func() bool {
		draft := d.drafts["user:demo"]
		return draft != nil && draft.form != nil && draft.form.ready() && draft.form.beforeLaunch != nil
	})
	f := d.drafts["user:demo"].form
	h.settleChain()

	lang := h.app.language()
	showLabel := i18n.Shared(lang, "desktop.runConfig.fieldShowSettingsBeforeLaunch")
	activateLabel := i18n.Shared(lang, "desktop.runConfig.fieldActivateToolWindow")
	focusLabel := i18n.Shared(lang, "desktop.runConfig.fieldFocusToolWindow")

	beforeHit := h.pageHit(i18n.Shared(lang, "native.collapseSection") + " " + i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch"))
	if err := h.driver.Scroll(gfx.ScrollEvent{X: beforeHit.Bounds.X + 20, Y: beforeHit.Bounds.Y, DeltaY: 2000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	beforeHit = h.pageHit(i18n.Shared(lang, "native.collapseSection") + " " + i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch"))
	showHit := h.pageHit(showLabel)
	activateHit := h.pageHit(activateLabel)
	focusHit := h.pageHit(focusLabel)
	if showHit.Bounds.Y <= beforeHit.Bounds.Y {
		t.Fatalf("launch options row y=%v should sit below Before launch y=%v", showHit.Bounds.Y, beforeHit.Bounds.Y)
	}
	if !(showHit.Bounds.X < activateHit.Bounds.X && activateHit.Bounds.X < focusHit.Bounds.X) {
		t.Fatalf("checkboxes out of horizontal order: show=%v activate=%v focus=%v", showHit.Bounds, activateHit.Bounds, focusHit.Bounds)
	}
	if focusHit.Disabled {
		t.Fatal("focusToolWindow should be enabled when activateToolWindow defaults to true")
	}

	h.app.post(func(a *App) {
		*f.flags["showSettingsBeforeLaunch"] = true
		*f.flags["focusToolWindow"] = true
		*f.flags["activateToolWindow"] = false
		a.runConfigFormEdited(p, f)
	})
	h.settleChain()

	if focusDisabled := h.pageHit(focusLabel).Disabled; !focusDisabled {
		t.Fatal("focusToolWindow should be disabled when activateToolWindow is false")
	}
	if !*f.flags["focusToolWindow"] {
		t.Fatal("disabling focusToolWindow must preserve its stored value")
	}

	applyDialog(t, h, p, runConfigDialogOK)
	saved := p.runConfigs.configuration("user:demo")
	if saved == nil || !saved.ShowSettingsBeforeLaunch || saved.ActivatesToolWindow() || !saved.FocusToolWindow || saved.FocusesToolWindow() {
		t.Fatalf("saved configuration = %+v", saved)
	}

	// Re-open the editor, re-enable activateToolWindow, and confirm focusToolWindow keeps true.
	h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:demo") })
	awaitStateWithin(t, h, 10*time.Second, "the reopened editor form", func() bool {
		draft := d.drafts["user:demo"]
		return draft != nil && draft.form != nil && draft.form.ready()
	})
	f = d.drafts["user:demo"].form
	h.settleChain()
	beforeHit = h.pageHit(i18n.Shared(lang, "native.collapseSection") + " " + i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch"))
	if err := h.driver.Scroll(gfx.ScrollEvent{X: beforeHit.Bounds.X + 20, Y: beforeHit.Bounds.Y, DeltaY: 2000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	if !h.pageHit(focusLabel).Disabled || !*f.flags["focusToolWindow"] {
		t.Fatalf("reopened focusToolWindow disabled=%v value=%v, want true/true", h.pageHit(focusLabel).Disabled, *f.flags["focusToolWindow"])
	}
	h.app.post(func(a *App) {
		*f.flags["activateToolWindow"] = true
		a.runConfigFormEdited(p, f)
	})
	h.settleChain()
	if h.pageHit(focusLabel).Disabled || !*f.flags["focusToolWindow"] {
		t.Fatalf("re-enabled focusToolWindow disabled=%v value=%v, want false/true", h.pageHit(focusLabel).Disabled, *f.flags["focusToolWindow"])
	}
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
}

// TestRunConfigShowSettingsBeforeLaunchConfirmAndCancel verifies that launching
// a configuration with showSettingsBeforeLaunch opens the editor dialog first,
// cancelling does not launch, and confirming launches once without re-prompting.
func TestRunConfigShowSettingsBeforeLaunchConfirmAndCancel(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ShowSettingsDemo")
	entry := beforeLaunchEcho("user:prompted", "prompted-ok")
	entry["showSettingsBeforeLaunch"] = true
	writeBeforeLaunchDocument(t, root, "local.yaml", entry)
	h, p := openBeforeLaunchProject(t, root)

	h.app.post(func(a *App) { a.runConfiguration(p, "user:prompted") })
	h.settleChain()
	if !p.runConfigs.dialog.open || p.runConfigs.dialog.selected != "user:prompted" || p.runConfigs.dialog.launchAction != titleActionRun {
		t.Fatalf("dialog = open:%v selected:%q action:%v", p.runConfigs.dialog.open, p.runConfigs.dialog.selected, p.runConfigs.dialog.launchAction)
	}
	if len(p.build.runs) != 0 {
		t.Fatalf("expected no run before confirm, got %d", len(p.build.runs))
	}

	// Cancel must not launch.
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
	h.settleChain()
	if len(p.build.runs) != 0 || p.runConfigs.dialog.launchAction != titleActionNone {
		t.Fatalf("after cancel: runs=%d launchAction=%v", len(p.build.runs), p.runConfigs.dialog.launchAction)
	}

	// Trigger again via titleRun, wait for editor to load, then confirm with Run.
	h.app.post(func(a *App) {
		p.runConfigs.selected = "user:prompted"
		a.titleRun(p)
	})
	d := &p.runConfigs.dialog
	awaitStateWithin(t, h, 10*time.Second, "the pre-launch dialog", func() bool {
		draft := d.drafts["user:prompted"]
		return d.open && draft != nil && draft.form != nil && draft.form.ready()
	})
	if len(p.build.runs) != 0 {
		t.Fatalf("titleRun started configuration before confirm: %d", len(p.build.runs))
	}
	if h.app.chrome.isOpen(h.app.chrome.index[itemRun]) {
		t.Fatal("titleRun opened Run tool window while showSettingsBeforeLaunch dialog was pending")
	}

	applyDialog(t, h, p, runConfigDialogRun)
	awaitProcessRun(t, h, p, "prompted", nil)
	if p.runConfigs.dialog.open {
		t.Fatal("confirming pre-launch Run re-opened the dialog instead of launching once")
	}
	if p.runConfigs.skipSettingsPrompt != "" {
		t.Fatalf("skipSettingsPrompt leaked: %q", p.runConfigs.skipSettingsPrompt)
	}
	if len(p.build.runs) != 1 {
		t.Fatalf("runs = %d, want 1", len(p.build.runs))
	}
	// A subsequent launch must prompt again.
	h.app.post(func(a *App) { a.runConfiguration(p, "user:prompted") })
	h.settleChain()
	if !p.runConfigs.dialog.open {
		t.Fatal("second launch should prompt again after one-shot bypass was consumed")
	}
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
}

// TestRunConfigActivateAndFocusToolWindowOnLaunch verifies that
// activateToolWindow=false keeps the Run tool window closed (even when
// focusToolWindow is true) and that activateToolWindow=true && focusToolWindow=true
// opens the Run tool window and moves keyboard focus to the Run console.
func TestRunConfigActivateAndFocusToolWindowOnLaunch(t *testing.T) {
	t.Run("activateFalseKeepsWindowClosed", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "NoActivateDemo")
		entry := beforeLaunchEcho("user:quiet", "quiet-output")
		entry["activateToolWindow"] = false
		entry["focusToolWindow"] = true
		writeBeforeLaunchDocument(t, root, "local.yaml", entry)
		h, p := openBeforeLaunchProject(t, root)
		runIdx := h.app.chrome.index[itemRun]
		if h.app.chrome.isOpen(runIdx) {
			h.app.post(func(a *App) { a.togglePanel(itemRun) })
			h.settleChain()
		}

		h.app.post(func(a *App) {
			p.runConfigs.selected = "user:quiet"
			a.titleRun(p)
		})
		awaitProcessRun(t, h, p, "quiet", nil)
		h.settleChain()
		if h.app.chrome.isOpen(runIdx) {
			t.Fatal("Run tool window opened even though activateToolWindow is false")
		}
		if p.build.focusConsole {
			t.Fatal("focusConsole was set even though activateToolWindow is false")
		}
	})

	t.Run("activateAndFocusMovesKeyboardFocus", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "FocusDemo")
		entry := beforeLaunchEcho("user:focused", "focused-output")
		entry["activateToolWindow"] = true
		entry["focusToolWindow"] = true
		writeBeforeLaunchDocument(t, root, "local.yaml", entry)
		h, p := openBeforeLaunchProject(t, root)
		runIdx := h.app.chrome.index[itemRun]
		if h.app.chrome.isOpen(runIdx) {
			h.app.post(func(a *App) { a.togglePanel(itemRun) })
			h.settleChain()
		}

		h.app.post(func(a *App) {
			p.runConfigs.selected = "user:focused"
			a.titleRun(p)
		})
		awaitProcessRun(t, h, p, "focused", nil)
		h.settleChain()
		if !h.app.chrome.isOpen(runIdx) {
			t.Fatal("Run tool window did not open when activateToolWindow is true")
		}
		if p.build.focusConsole {
			t.Fatal("focusConsole was not consumed by the Run console view")
		}
		if h.driver.Snapshot().Focused.IsZero() {
			t.Fatal("Run tool window did not receive keyboard focus when activateToolWindow and focusToolWindow are true")
		}
	})
}

// TestRunConfigFocusEmptyConsoleDoesNotStealLater verifies that a focus request
// on an empty running console is consumed immediately instead of staying armed
// to steal focus when output arrives or after a subsequent focusToolWindow=false launch.
func TestRunConfigFocusEmptyConsoleDoesNotStealLater(t *testing.T) {
	root := filepath.Join(t.TempDir(), "FocusEmptyDemo")
	focusTrue := true
	focusCfg := beforeLaunchEcho("user:focus", "focus-output")
	focusCfg["activateToolWindow"] = true
	focusCfg["focusToolWindow"] = true
	noFocusCfg := beforeLaunchEcho("user:nofocus", "nofocus-output")
	noFocusCfg["activateToolWindow"] = true
	noFocusCfg["focusToolWindow"] = false
	writeBeforeLaunchDocument(t, root, "local.yaml", focusCfg, noFocusCfg)
	h, p := openBeforeLaunchProject(t, root)

	// Attach a live empty run entry so the console renders in its empty-running state.
	entry := &runEntry{
		id: "empty-live", label: "focus", running: true, started: h.app.now(),
		output: newOutputBuffer(runOutputMaxLines, runOutputBytes),
	}
	h.app.post(func(a *App) {
		p.build.runs = append(p.build.runs, entry)
		p.build.view = entry.id
		a.activateLaunchToolWindow(p, p.runConfigs.configuration("user:focus"), titleActionRun)
		p.build.focusConsole = focusTrue
	})
	h.settleChain()
	if p.build.focusConsole {
		t.Fatal("focusConsole remained armed while the running console was empty")
	}

	// Simulate a subsequent launch with focusToolWindow=false clearing any stale flag.
	h.app.post(func(a *App) {
		p.build.focusConsole = true
		a.activateLaunchToolWindow(p, p.runConfigs.configuration("user:nofocus"), titleActionRun)
	})
	if p.build.focusConsole {
		t.Fatal("activateLaunchToolWindow with focusToolWindow=false left stale focusConsole set")
	}

	// Move focus to a different focusable control, emit delayed output into the
	// previously empty run, and confirm focus is not stolen back by the Run console.
	consoleFocused := h.driver.Snapshot().Focused
	moved := false
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Focusable && !hit.Disabled && hit.Bounds.Width > 0 && hit.Bounds.Height > 0 && hit.ID != consoleFocused {
			h.click(center(hit.Bounds))
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("no alternate focusable control found to move focus away")
	}
	h.settleChain()
	focusedBefore := h.driver.Snapshot().Focused
	if focusedBefore == consoleFocused || focusedBefore.IsZero() {
		t.Fatalf("failed to move focus away from console: console=%v after=%v", consoleFocused, focusedBefore)
	}
	h.app.post(func(a *App) {
		entry.output.apply(outputChunk{lines: []styledLine{{text: "delayed output"}}})
	})
	h.settleChain()
	if got := h.driver.Snapshot().Focused; got != focusedBefore {
		t.Fatalf("delayed output stole focus: got %v, want %v", got, focusedBefore)
	}
}

// TestRunConfigUncheckingShowSettingsBeforeLaunchDoesNotLeakSkip verifies that
// skipSettingsPrompt is consumed unconditionally even when the user unchecks
// showSettingsBeforeLaunch in the pre-launch dialog before confirming.
func TestRunConfigUncheckingShowSettingsBeforeLaunchDoesNotLeakSkip(t *testing.T) {
	root := filepath.Join(t.TempDir(), "SkipLeakDemo")
	entry := beforeLaunchEcho("user:toggle", "toggle-ok")
	entry["showSettingsBeforeLaunch"] = true
	writeBeforeLaunchDocument(t, root, "local.yaml", entry)
	h, p := openBeforeLaunchProject(t, root)

	h.app.post(func(a *App) { a.runConfiguration(p, "user:toggle") })
	d := &p.runConfigs.dialog
	awaitStateWithin(t, h, 10*time.Second, "the pre-launch dialog", func() bool {
		draft := d.drafts["user:toggle"]
		return d.open && draft != nil && draft.form != nil && draft.form.ready()
	})
	f := d.drafts["user:toggle"].form
	h.app.post(func(a *App) {
		*f.flags["showSettingsBeforeLaunch"] = false
		a.runConfigFormEdited(p, f)
	})
	applyDialog(t, h, p, runConfigDialogRun)
	awaitProcessRun(t, h, p, "toggle", nil)
	if p.runConfigs.skipSettingsPrompt != "" {
		t.Fatalf("skipSettingsPrompt leaked after unchecking showSettingsBeforeLaunch: %q", p.runConfigs.skipSettingsPrompt)
	}

	// Re-enable showSettingsBeforeLaunch and save without launching; the next launch must prompt.
	h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:toggle") })
	awaitStateWithin(t, h, 10*time.Second, "the reopened dialog", func() bool {
		draft := d.drafts["user:toggle"]
		return d.open && draft != nil && draft.form != nil && draft.form.ready()
	})
	f = d.drafts["user:toggle"].form
	h.app.post(func(a *App) {
		*f.flags["showSettingsBeforeLaunch"] = true
		a.runConfigFormEdited(p, f)
	})
	applyDialog(t, h, p, runConfigDialogOK)
	h.app.post(func(a *App) { a.runConfiguration(p, "user:toggle") })
	h.settleChain()
	if !d.open {
		t.Fatal("next launch did not prompt after re-enabling showSettingsBeforeLaunch")
	}
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
}

// TestRunConfigPreLaunchDialogResetsLaunchActionOnSwitch verifies that switching
// to another configuration inside a pre-launch Debug dialog clears launchAction
// so the footer reverts to Run.
func TestRunConfigPreLaunchDialogResetsLaunchActionOnSwitch(t *testing.T) {
	root := filepath.Join(t.TempDir(), "SwitchActionDemo")
	writeBeforeLaunchDocument(t, root, "local.yaml",
		beforeLaunchEcho("user:first", "first"),
		beforeLaunchEcho("user:second", "second"),
	)
	h, p := openBeforeLaunchProject(t, root)
	d := &p.runConfigs.dialog

	h.app.post(func(a *App) { a.openRunConfigDialogForLaunch(p, "user:first", titleActionDebug) })
	h.settleChain()
	if d.effectiveLaunchAction() != titleActionDebug {
		t.Fatalf("effectiveLaunchAction = %v, want debug", d.effectiveLaunchAction())
	}
	if _, ok := h.findPageHit(h.app.text.Title.Debug); !ok {
		t.Fatal("expected pre-launch dialog footer to show Debug label for triggering config")
	}

	h.app.post(func(a *App) { a.selectRunConfigDraft(p, "user:second") })
	h.settleChain()
	if d.launchAction != titleActionNone || d.launchActionConfigID != "" || d.effectiveLaunchAction() != titleActionNone {
		t.Fatalf("switching configs did not reset launchAction: action=%v configID=%q", d.launchAction, d.launchActionConfigID)
	}
	if _, ok := h.findPageHit(i18n.Shared(h.app.language(), "desktop.runConfig.run")); !ok {
		t.Fatal("expected footer to revert to Run label after switching configs")
	}
	h.app.post(func(a *App) { a.closeRunConfigDialog(p) })
}
