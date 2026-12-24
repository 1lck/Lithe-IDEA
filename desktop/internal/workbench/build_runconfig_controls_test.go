package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/localshell"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func hasOptionHit(h *harness, label string) bool {
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleOption && hit.Label == label {
			return true
		}
	}
	return false
}

func firstNonLabelHit(t *testing.T, h *harness, label string) gfx.Hit {
	t.Helper()
	for _, hit := range h.driver.Snapshot().Hits {
		if !hit.IsLabel && hit.Label == label {
			return hit
		}
	}
	t.Fatalf("no control named %q", label)
	return gfx.Hit{}
}

func TestBuildAndRunConfigDisclosuresUseNativeDisclosureBaseAndKeyboard(t *testing.T) {
	t.Run("build-tree-and-runconfig-list-arrows", func(t *testing.T) {
		root := t.TempDir()
		for _, dir := range []string{"app/server", "tools/server"} {
			if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		kernel := &testKernel{Client: core.NewClient()}
		h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
		h.open(root)
		p := h.app.project
		lang := h.app.language()
		if err := h.driver.Resize(1280, 1200); err != nil {
			t.Fatal(err)
		}
		since := p.runConfigs.generation
		h.app.post(func(a *App) {
			setDetected(p, runBrowserInstances())
			p.setAllBuildGroups(true)
			a.refreshRunConfigurations(p)
			if !a.chrome.isOpen(catalogIndex[itemBuild]) {
				a.reduceChrome(core.SetChromeOpen(itemBuild, true))
			}
		})
		awaitRunConfigsAfter(t, h, p, since)
		laidOutBuildRows(t, h, p)
		h.settle()
		h.settle()

		collapse := i18n.Shared(lang, "native.collapseSection")
		expand := i18n.Shared(lang, "native.expandSection")

		// Run Configurations group disclosure arrow (first "Collapse section Engine" hit).
		groupCollapseLabel := collapse + " Engine"
		groupHit := firstNonLabelHit(t, h, groupCollapseLabel)
		if groupHit.Role != gfx.RoleButton || !groupHit.Expandable || !groupHit.Expanded {
			t.Fatalf("run config group arrow hit = %+v, want expanded expandable RoleButton", groupHit)
		}
		focusHitByID(t, h, groupHit.ID)
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), groupHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("run config group arrow %q missing unclipped 2px focus ring around %+v", groupCollapseLabel, groupHit.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if !p.runConfigs.browser.closed[runConfigGroupKey(&p.runConfigs.list[1])] {
			// Verify Engine group collapsed by checking visible group row hits.
			for _, row := range p.runConfigs.browser.rows {
				if row.configuration >= 0 && p.runConfigs.browser.groups[row.group].title == "Engine" {
					t.Fatal("Space did not collapse Run Configurations Engine group")
				}
			}
		}
		groupExpandHit := firstNonLabelHit(t, h, expand+" Engine")
		if groupExpandHit.Role != gfx.RoleButton || !groupExpandHit.Expandable || groupExpandHit.Expanded {
			t.Fatalf("collapsed run config group arrow hit = %+v, want collapsed expandable RoleButton", groupExpandHit)
		}
		h.click(center(groupExpandHit.Bounds))
		h.settle()
		if got := firstNonLabelHit(t, h, groupCollapseLabel); !got.Expanded {
			t.Fatalf("click did not re-expand Run Configurations Engine group: %+v", got)
		}

		// Build tree group disclosure arrow: with a synthetic manifest, Core lays out the single
		// root project ("server") as the group row below the Run Configurations list.
		buildCollapseLabel := collapse + " server"
		var buildHit gfx.Hit
		for _, hit := range h.driver.Snapshot().Hits {
			if !hit.IsLabel && hit.Label == buildCollapseLabel && hit.Bounds.Y > groupHit.Bounds.Bottom() {
				buildHit = hit
				break
			}
		}
		if buildHit.ID.IsZero() {
			t.Fatalf("no Build tree control named %q below y=%v", buildCollapseLabel, groupHit.Bounds.Bottom())
		}
		if buildHit.Role != gfx.RoleButton || !buildHit.Expandable || !buildHit.Expanded {
			t.Fatalf("build tree arrow hit = %+v, want expanded expandable RoleButton", buildHit)
		}
		focusHitByID(t, h, buildHit.ID)
		h.settle()
		if !hasFocusRingAround(h.driver.Snapshot(), buildHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("build tree arrow %q missing unclipped 2px focus ring around %+v", buildCollapseLabel, buildHit.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if p.buildGroupOpen(0) {
			t.Fatal("Space did not collapse Build tree first group")
		}
		buildExpandHit := firstNonLabelHit(t, h, expand+" server")
		h.key(gfx.KeyEnter)
		h.settle()
		if !p.buildGroupOpen(0) {
			t.Fatalf("Enter did not re-expand Build tree first group (arrow=%+v)", buildExpandHit)
		}
	})

	t.Run("before-launch-section-title", func(t *testing.T) {
		root := t.TempDir()
		writeBeforeLaunchDocument(t, root, "local.yaml",
			beforeLaunchEcho("user:app", "app-ran"),
		)
		h, p := openBeforeLaunchProject(t, root)
		d := &p.runConfigs.dialog
		h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:app") })
		var f *runConfigForm
		awaitStateWithin(t, h, 10*time.Second, "the editor of app", func() bool {
			if draft := d.drafts["user:app"]; draft != nil {
				f = draft.form
			}
			return f != nil && f.ready() && f.beforeLaunch != nil
		})
		h.settle()

		lang := h.app.language()
		title := i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch")
		collapseLabel := i18n.Shared(lang, "native.collapseSection") + " " + title
		expandLabel := i18n.Shared(lang, "native.expandSection") + " " + title

		foldHit := scrollRunConfigPaneToHit(t, h, collapseLabel, func() (gfx.Hit, bool) { return h.findPageHit(collapseLabel) }, 220, false)
		if foldHit.Role != gfx.RoleButton || !foldHit.Expandable || !foldHit.Expanded {
			t.Fatalf("before launch disclosure hit = %+v, want expanded expandable RoleButton", foldHit)
		}
		focusHitByID(t, h, foldHit.ID)
		h.settle()
		foldHit = h.pageHit(collapseLabel)
		if !hasFocusRingAround(h.driver.Snapshot(), foldHit.Bounds, h.app.theme.Ring) {
			t.Fatalf("before launch disclosure %q missing unclipped 2px focus ring around %+v", collapseLabel, foldHit.Bounds)
		}
		h.key(gfx.KeySpace)
		h.settle()
		if !f.beforeLaunch.collapsed {
			t.Fatal("Space did not collapse Before Launch section")
		}
		expandHit := h.pageHit(expandLabel)
		if expandHit.Role != gfx.RoleButton || !expandHit.Expandable || expandHit.Expanded {
			t.Fatalf("collapsed before launch disclosure hit = %+v, want collapsed expandable RoleButton", expandHit)
		}
		h.key(gfx.KeyEnter)
		h.settle()
		if f.beforeLaunch.collapsed {
			t.Fatal("Enter did not re-expand Before Launch section")
		}
	})
}

func TestBuildTreeRunMarkUsesNativeButtonBaseAndPreservesDisabledPassthrough(t *testing.T) {
	instance := runConfigInstance("app")
	instance.System.Tasks = []pluginservice.BuildTaskDeclaration{{ID: "vet", DisplayName: "Vet verification", Scopes: []string{"project"}, Source: "provider"}}
	instance.Manifest = nil
	kernel := &captureBuildTask{Kernel: &testKernel{Client: core.NewClient()}, requests: make(chan core.BuildPlanRequest, 2)}
	h, p := openBuildTree(t, kernel, []buildInstance{instance})
	openBuildWindow(t, h, p)

	label := h.app.text.Build.RunTarget("Vet verification")
	markHit := firstNonLabelHit(t, h, label)
	if markHit.Role != gfx.RoleButton {
		t.Fatalf("build run mark hit = %+v, want RoleButton", markHit)
	}
	if !hoverShowsTooltip(t, h, markHit.Bounds, label) {
		t.Fatalf("hovering build run mark did not show tooltip %q", label)
	}
	focusHitByID(t, h, markHit.ID)
	h.settle()
	markHit = firstNonLabelHit(t, h, label)
	if !hasFocusRingAround(h.driver.Snapshot(), markHit.Bounds, h.app.theme.Ring) {
		t.Fatalf("build run mark %q missing unclipped 2px focus ring around %+v", label, markHit.Bounds)
	}

	h.key(gfx.KeySpace)
	awaitStateWithin(t, h, 10*time.Second, "task plan request from Space", func() bool { return len(kernel.requests) == 1 })
	if req := <-kernel.requests; req.Task != "vet" {
		t.Fatalf("Space on build run mark requested task %q, want vet", req.Task)
	}
	awaitStateWithin(t, h, 10*time.Second, "refused plan settled", func() bool { return p.build.operation == nil })

	// While busy, task triangle stays non-interactive so clicks fall through to the row.
	var op *buildOperation
	h.app.post(func(a *App) {
		p.build.taskID = ""
		op = a.beginBuildOperation(p, "build", "vet", "", nil)
	})
	h.settle()
	for _, hit := range h.driver.Snapshot().Hits {
		if !hit.IsLabel && hit.Label == label {
			t.Fatalf("busy task triangle exposed interactive hit %+v", hit)
		}
	}
	h.sendClick(center(markHit.Bounds))
	h.settle()
	if p.build.taskID != "vet" {
		t.Fatalf("click on busy task triangle did not fall through to select row: taskID=%q, want vet", p.build.taskID)
	}
	if len(kernel.requests) != 0 {
		t.Fatalf("click on busy task triangle dispatched %d build plan requests, want 0", len(kernel.requests))
	}
	h.app.post(func(a *App) { a.finishBuildTask(p, op, json.RawMessage(`{"exitCode":0}`)) })
	h.settle()
}

func TestRunConfigBusySelectsAndBeforeLaunchMenusCloseImmediately(t *testing.T) {
	openEditor := func(t *testing.T) (*harness, *project, *runConfigEditor, *runConfigDialog) {
		t.Helper()
		kernel := &blockingRunConfigFormAndEditorKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, p, configID := openRunConfigEditorTestHarness(t, kernel, "dark", "en-US", nil)
		if err := h.driver.Resize(1280, 960); err != nil {
			t.Fatal(err)
		}
		d := &p.runConfigs.dialog
		h.app.post(func(a *App) { a.openRunConfigDialog(p, configID) })
		var e *runConfigEditor
		awaitStateWithin(t, h, 10*time.Second, "provider editor settled", func() bool {
			if draft := d.drafts[configID]; draft != nil && draft.editor != nil {
				e = draft.editor
			}
			return e != nil && e.ready() && e.beforeLaunch != nil
		})
		h.app.post(func(a *App) {
			// Advance generation so the background toolchain probe cannot overwrite synthetic installs.
			e.generation++
			e.installs = []runConfigInstall{{toolName: "Fixture Tool", path: "/opt/tool-a", version: "1.0"}}
			e.optionFields = append(e.optionFields, runOptionField{
				id:      "mode",
				title:   "Mode",
				kind:    "singleSelect",
				text:    "fast",
				choices: []runOptionChoice{{value: "fast", title: "Fast"}, {value: "strict", title: "Strict"}},
			})
		})
		h.settle()
		return h, p, e, d
	}

	t.Run("scope", func(t *testing.T) {
		h, _, e, d := openEditor(t)
		lang := h.app.language()
		scopeLabel := i18n.Shared(lang, "desktop.runConfig.scope")
		localScopeText := i18n.Shared(lang, "desktop.runConfig.scopeLocal")
		projectScopeText := i18n.Shared(lang, "desktop.runConfig.scopeProject")
		scopeHit := scrollRunConfigPaneToHit(t, h, scopeLabel, func() (gfx.Hit, bool) { return h.findPageHit(scopeLabel) }, 220, false)
		h.sendClick(center(scopeHit.Bounds))
		h.settle()
		if !hasOptionHit(h, projectScopeText) {
			t.Fatalf("scope select popup did not open (missing option %q)", projectScopeText)
		}
		origScope := e.scope
		h.app.post(func(a *App) { d.saving = true })
		h.settle()
		if hasOptionHit(h, projectScopeText) || hasOptionHit(h, localScopeText) {
			t.Fatal("open scope select popup stayed open when dialog became busy")
		}
		if got := h.pageHit(scopeLabel); !got.Disabled {
			t.Fatalf("scope select disabled = false while saving, hit=%+v", got)
		}
		if e.scope != origScope {
			t.Fatalf("scope changed from %q to %q while saving", origScope, e.scope)
		}
	})

	t.Run("tool-pick", func(t *testing.T) {
		h, _, e, d := openEditor(t)
		lang := h.app.language()
		toolPickLabel := i18n.Shared(lang, "desktop.runConfig.toolPick")
		toolPickNone := i18n.Shared(lang, "desktop.runConfig.toolPickNone")
		toolOptionText := "Fixture Tool: /opt/tool-a 1.0"
		toolHit := scrollRunConfigPaneToHit(t, h, toolPickLabel, func() (gfx.Hit, bool) { return h.findPageHit(toolPickLabel) }, 220, false)
		h.sendClick(center(toolHit.Bounds))
		h.settle()
		if !hasOptionHit(h, toolOptionText) {
			t.Fatalf("tool-pick select popup did not open (missing option %q)", toolOptionText)
		}
		h.app.post(func(a *App) { d.saving = true })
		h.settle()
		if hasOptionHit(h, toolOptionText) || hasOptionHit(h, toolPickNone) {
			t.Fatal("open tool-pick select popup stayed open when dialog became busy")
		}
		if got := h.pageHit(toolPickLabel); !got.Disabled {
			t.Fatalf("tool-pick select disabled = false while saving, hit=%+v", got)
		}
		if e.pick != 0 {
			t.Fatalf("tool-pick changed to %d while saving", e.pick)
		}
	})

	t.Run("single-select", func(t *testing.T) {
		h, _, e, d := openEditor(t)
		singleLabel := "Mode"
		singleHit := scrollRunConfigPaneToHit(t, h, singleLabel, func() (gfx.Hit, bool) { return h.findPageHit(singleLabel) }, 220, false)
		h.sendClick(center(singleHit.Bounds))
		h.settle()
		if !hasOptionHit(h, "Strict") {
			t.Fatalf("singleSelect popup did not open (missing option %q)", "Strict")
		}
		h.app.post(func(a *App) { d.saving = true })
		h.settle()
		if hasOptionHit(h, "Strict") || hasOptionHit(h, "Fast") {
			t.Fatal("open singleSelect popup stayed open when dialog became busy")
		}
		if got := h.pageHit(singleLabel); !got.Disabled {
			t.Fatalf("singleSelect disabled = false while saving, hit=%+v", got)
		}
		if got := e.optionFields[len(e.optionFields)-1].text; got != "fast" {
			t.Fatalf("singleSelect changed to %q while saving", got)
		}
	})

	t.Run("before-launch-menu-and-chooser", func(t *testing.T) {
		h, _, e, d := openEditor(t)
		lang := h.app.language()
		addLabel := i18n.Shared(lang, "desktop.runConfig.beforeLaunchAdd")
		runAnotherLabel := i18n.Shared(lang, "desktop.runConfig.beforeLaunchRunAnother")
		addHit := scrollRunConfigPaneToHit(t, h, addLabel, func() (gfx.Hit, bool) { return h.findPageHit(addLabel) }, 220, false)
		h.sendClick(center(addHit.Bounds))
		h.settle()
		if !e.beforeLaunch.menu || !h.shows(runAnotherLabel) {
			t.Fatalf("Before Launch menu did not open: menu=%v", e.beforeLaunch.menu)
		}
		h.app.post(func(a *App) { d.saving = true })
		h.settle()
		if e.beforeLaunch.menu || e.beforeLaunch.choose || e.beforeLaunch.replace != -1 {
			t.Fatalf("Before Launch menu stayed open while saving: menu=%v choose=%v replace=%d", e.beforeLaunch.menu, e.beforeLaunch.choose, e.beforeLaunch.replace)
		}
		if h.shows(runAnotherLabel) {
			t.Fatal("Before Launch menu popup stayed visible while saving")
		}
		h.app.post(func(a *App) {
			d.saving = false
			e.beforeLaunch.choose = true
			e.beforeLaunch.replace = 0
		})
		h.settle()
		chooseTitle := i18n.Shared(lang, "desktop.runConfig.beforeLaunchChooseTitle")
		if !h.shows(chooseTitle) {
			t.Fatal("Before Launch chooser did not open")
		}
		h.app.post(func(a *App) { d.saving = true })
		h.settle()
		if e.beforeLaunch.menu || e.beforeLaunch.choose || e.beforeLaunch.replace != -1 || h.shows(chooseTitle) {
			t.Fatalf("Before Launch chooser stayed open while saving: menu=%v choose=%v replace=%d", e.beforeLaunch.menu, e.beforeLaunch.choose, e.beforeLaunch.replace)
		}
	})

	t.Run("stale-replace-rejected", func(t *testing.T) {
		h, _, e, _ := openEditor(t)
		addLabel := i18n.Shared(h.app.language(), "desktop.runConfig.beforeLaunchAdd")
		scrollRunConfigPaneToHit(t, h, addLabel, func() (gfx.Hit, bool) { return h.findPageHit(addLabel) }, 220, false)
		h.app.post(func(a *App) {
			e.beforeLaunchCandidates = []core.RunConfigurationName{{ID: "user:other", Name: "Other Config"}}
			e.beforeLaunch.items = nil
			e.beforeLaunch.choose = true
			e.beforeLaunch.replace = 5
		})
		h.settle()
		h.sendClick(center(h.pageHit("Other Config").Bounds))
		h.settle()
		if len(e.beforeLaunch.items) != 0 {
			t.Fatalf("out-of-bounds replace appended item instead of rejecting: %+v", e.beforeLaunch.items)
		}
		if e.beforeLaunch.choose || e.beforeLaunch.replace != -1 {
			t.Fatalf("rejected out-of-bounds replace left chooser state open: choose=%v replace=%d", e.beforeLaunch.choose, e.beforeLaunch.replace)
		}

		taskStep := &core.RunTaskStep{Name: "Task Step"}
		h.app.post(func(a *App) {
			e.beforeLaunch.items = []core.RunBeforeLaunchEntry{{Task: taskStep}}
			e.beforeLaunch.choose = true
			e.beforeLaunch.replace = 0
		})
		h.settle()
		h.sendClick(center(h.pageHit("Other Config").Bounds))
		h.settle()
		if len(e.beforeLaunch.items) != 1 || e.beforeLaunch.items[0].Task == nil {
			t.Fatalf("stale replace targeting task step overwrote it: %+v", e.beforeLaunch.items)
		}
	})
}

func TestBuildAndRunConfigCallbacksGuardProjectSwitchAndLiveBusyState(t *testing.T) {
	instance := runConfigInstance("app")
	instance.System.Tasks = []pluginservice.BuildTaskDeclaration{{ID: "vet", DisplayName: "Vet verification", Scopes: []string{"project"}, Source: "provider"}}
	instance.Manifest = nil
	kernel := &captureBuildTask{Kernel: &testKernel{Client: core.NewClient()}, requests: make(chan core.BuildPlanRequest, 2)}
	h, p := openBuildTree(t, kernel, []buildInstance{instance})
	openBuildWindow(t, h, p)

	label := h.app.text.Build.RunTarget("Vet verification")
	markHit := firstNonLabelHit(t, h, label)
	if markHit.Role != gfx.RoleButton {
		t.Fatalf("unexpected run mark role: %+v", markHit)
	}

	cancelLabel := i18n.Shared(h.app.language(), "desktop.git.cancel")
	stale := &runConfigDeletion{id: "user:stale", name: "stale"}
	other := &project{root: filepath.Join(t.TempDir(), "other"), ctx: t.Context()}
	t.Cleanup(func() {
		h.app.post(func(a *App) {
			if a.project == other {
				a.project = p
			}
		})
	})
	h.app.post(func(a *App) {
		p.runConfigs.deleting = stale
		a.project = other
	})
	h.settle()
	if p.runConfigs.deleting != stale {
		t.Fatalf("switching away from project cleared stale delete confirmation: %+v", p.runConfigs.deleting)
	}
	if _, visible := h.findPageHit(cancelLabel); visible {
		t.Fatal("stale delete confirmation stayed visible after switching to another project")
	}

	h.app.post(func(a *App) {
		a.project = p
	})
	h.settle()
	cancelHit := h.pageHit(cancelLabel)
	h.sendClick(center(cancelHit.Bounds))
	h.settle()
	if p.runConfigs.deleting != nil {
		t.Fatal("cancel did not clear delete confirmation")
	}

	// Verify Before Launch task modal auto-closes when its dialog closes on the owning project.
	task := &runConfigTaskEdit{
		steps: &runConfigSteps{},
		index: -1,
		kind:  core.RunTaskKind{DisplayName: "Fixture Task"},
		form:  &runConfigForm{open: true, texts: map[string]*string{}, flags: map[string]*bool{}},
	}
	h.app.post(func(a *App) {
		p.runConfigs.dialog.open = true
		p.runConfigs.task = task
	})
	h.settle()
	if p.runConfigs.task != task {
		t.Fatal("task modal closed unexpectedly while dialog was open")
	}
	h.app.post(func(a *App) {
		p.runConfigs.dialog.open = false
	})
	h.settle()
	if p.runConfigs.task != nil {
		t.Fatal("task modal did not auto-close after dialog closed")
	}

	// Verify run mark remains an accessible native RoleButton with no spurious dispatch.
	if len(kernel.requests) != 0 {
		t.Fatalf("unexpected build plan requests during guard test: %d", len(kernel.requests))
	}
	if got := firstNonLabelHit(t, h, label); got.Role != gfx.RoleButton {
		t.Fatalf("unexpected run mark role after guard checks: %+v", got)
	}
}

func TestRunConfigBusyInterpreterSelectClosesImmediately(t *testing.T) {
	h, p, _ := emptyProcessRunHarness(t)
	shells := testTerminalShells()
	h.app.listShells = func() []localshell.Choice { return slices.Clone(shells) }
	f := newRunConfigDraft(t, h, p, runProviderShell)
	awaitStateWithin(t, h, 10*time.Second, "the terminal shells", func() bool {
		return len(h.app.term.shells.list) == len(shells)
	})
	h.settle()

	language := h.app.language()
	interpreterLabel, _ := runConfigFieldLabel(language, "interpreter")
	customLabel := i18n.Shared(language, "desktop.runConfig.interpreterCustom")
	bashLabel := i18n.SharedFormat(language, "desktop.runConfig.interpreterShell", map[string]string{"name": "bash", "path": "/bin/bash"})

	interpreterHit := scrollRunConfigPaneToHit(t, h, interpreterLabel, func() (gfx.Hit, bool) { return h.findPageHit(interpreterLabel) }, 220, false)
	h.sendClick(center(interpreterHit.Bounds))
	h.settle()
	if !hasOptionHit(h, customLabel) || !hasOptionHit(h, bashLabel) {
		t.Fatalf("interpreter select popup did not open (missing options %q / %q)", customLabel, bashLabel)
	}

	origInterpreter := *f.texts["interpreter"]
	d := &p.runConfigs.dialog
	h.app.post(func(a *App) { d.saving = true })
	h.settle()
	if hasOptionHit(h, customLabel) || hasOptionHit(h, bashLabel) {
		t.Fatal("open interpreter select popup stayed open when dialog became busy")
	}
	if got := h.pageHit(interpreterLabel); !got.Disabled {
		t.Fatalf("interpreter select disabled = false while saving, hit=%+v", got)
	}
	if *f.texts["interpreter"] != origInterpreter || f.shellPick("interpreter").custom {
		t.Fatalf("interpreter changed while saving: text=%q custom=%v", *f.texts["interpreter"], f.shellPick("interpreter").custom)
	}

	// Re-enabling returns the active select identity closed, and allows opening it again.
	h.app.post(func(a *App) { d.saving = false })
	h.settle()
	if hasOptionHit(h, customLabel) || hasOptionHit(h, bashLabel) {
		t.Fatal("interpreter select popup reopened automatically when saving finished")
	}
	interpreterHit = h.pageHit(interpreterLabel)
	if interpreterHit.Disabled {
		t.Fatalf("interpreter select stayed disabled after saving finished: %+v", interpreterHit)
	}
	h.sendClick(center(interpreterHit.Bounds))
	h.settle()
	if !hasOptionHit(h, bashLabel) {
		t.Fatalf("interpreter select popup did not reopen after saving finished (missing %q)", bashLabel)
	}
}

func TestRunConfigBeforeLaunchAddResetsReplaceIndex(t *testing.T) {
	root := t.TempDir()
	writeBeforeLaunchDocument(t, root, "local.yaml",
		beforeLaunchEcho("user:generate", "step-generate"),
		beforeLaunchEcho("user:app", "app-ran", "user:generate"),
	)
	h, p := openBeforeLaunchProject(t, root)
	d := &p.runConfigs.dialog
	h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:app") })
	var f *runConfigForm
	awaitStateWithin(t, h, 10*time.Second, "the editor of app", func() bool {
		if draft := d.drafts["user:app"]; draft != nil {
			f = draft.form
		}
		return f != nil && f.ready() && f.beforeLaunch != nil
	})
	h.settle()

	language := h.app.language()
	runStep := i18n.SharedFormat(language, "desktop.runConfig.beforeLaunchRunStep", map[string]string{"name": "generate"})
	editLabel := i18n.Shared(language, "desktop.runConfig.beforeLaunchEdit")
	addLabel := i18n.Shared(language, "desktop.runConfig.beforeLaunchAdd")

	scrollRunConfigPaneToHit(t, h, runStep, func() (gfx.Hit, bool) { return h.findPageHit(runStep) }, 220, false)
	h.clickNamed(runStep)
	h.settle()
	h.clickNamed(editLabel)
	h.settle()
	if !f.beforeLaunch.choose || f.beforeLaunch.replace != 0 {
		t.Fatalf("pencil did not open chooser in replace mode: choose=%v menu=%v replace=%d", f.beforeLaunch.choose, f.beforeLaunch.menu, f.beforeLaunch.replace)
	}

	h.clickNamed(addLabel)
	h.settle()
	if f.beforeLaunch.choose || f.beforeLaunch.menu || f.beforeLaunch.replace != -1 {
		t.Fatalf("clicking + while replacing left stale state: choose=%v menu=%v replace=%d, want false/false/-1",
			f.beforeLaunch.choose, f.beforeLaunch.menu, f.beforeLaunch.replace)
	}
}
