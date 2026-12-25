package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/webpreview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func TestWorkbenchSwitchesUseNativeSwitchBase(t *testing.T) {
	t.Run("editor-soft-wrap", func(t *testing.T) {
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		root := t.TempDir()
		path := filepath.Join(root, "long.txt")
		if err := os.WriteFile(path, []byte(strings.Repeat("word ", 400)+"\nend\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		h.open(root)
		h.app.openFile(h.app.project, path)
		h.settle()

		d := h.app.project.docs.byPath(path)
		if d == nil {
			t.Fatal("the file did not open")
		}
		switchHit := func() gfx.Hit {
			t.Helper()
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleSwitch && hit.Label == h.app.text.Editor.SoftWrap {
					return hit
				}
			}
			t.Fatal("the soft wrap switch is not shown")
			return gfx.Hit{}
		}
		hit := switchHit()
		if hit.Bounds.Width != shellHideSize || hit.Bounds.Height != shellHideSize {
			t.Fatalf("soft wrap switch bounds = %.1fx%.1f, want exact %.0fx%.0f (no HitOutset spillover)",
				hit.Bounds.Width, hit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
		}
		if hit.Checked || h.app.softWrap || d.view.Wrap() {
			t.Fatalf("initial soft wrap state = hit.Checked:%v app:%v view:%v, want all false",
				hit.Checked, h.app.softWrap, d.view.Wrap())
		}

		// Icon-only switch exposes its label as a hover tooltip.
		if tip, _ := h.restForTip(hit.Bounds); tip != h.app.text.Editor.SoftWrap {
			t.Fatalf("soft wrap switch tooltip = %q, want %q", tip, h.app.text.Editor.SoftWrap)
		}

		// Click turns soft wrap on in the same paint.
		h.sendClick(center(hit.Bounds))
		if !h.app.softWrap || !d.view.Wrap() || !switchHit().Checked {
			t.Fatalf("after click soft wrap state = hit.Checked:%v app:%v view:%v, want all true",
				switchHit().Checked, h.app.softWrap, d.view.Wrap())
		}

		// Native SwitchBase handles keyboard focus and Space toggling.
		// Focus follows the pointer click that just toggled the switch.
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on soft wrap switch: %v", err)
		}
		h.settle()
		if h.app.softWrap || d.view.Wrap() || switchHit().Checked {
			t.Fatalf("after Space soft wrap state = hit.Checked:%v app:%v view:%v, want all false",
				switchHit().Checked, h.app.softWrap, d.view.Wrap())
		}
	})

	t.Run("svg-interactive-switch", func(t *testing.T) {
		heldSVGWaits(t)
		h := newHarness(t, &testKernel{Client: core.NewClient()})
		pages := fakePreviews(h)
		d := openSVG(t, h, testSVG)
		lang := h.app.language()
		toggleLabel := i18n.Shared(lang, "desktop.svg.interactive")
		unavailableLabel := i18n.Shared(lang, "desktop.svg.interactiveUnavailable")

		switchHit := func(wantLabel string) gfx.Hit {
			t.Helper()
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleSwitch && hit.Label == wantLabel {
					return hit
				}
			}
			t.Fatalf("SVG interactive switch %q not found", wantLabel)
			return gfx.Hit{}
		}

		hit := switchHit(toggleLabel)
		if hit.Bounds.Width != shellHideSize || hit.Bounds.Height != shellHideSize {
			t.Fatalf("SVG interactive switch bounds = %.1fx%.1f, want exact %.0fx%.0f (no HitOutset spillover)",
				hit.Bounds.Width, hit.Bounds.Height, float64(shellHideSize), float64(shellHideSize))
		}
		if hit.Checked || hit.Disabled {
			t.Fatalf("initial SVG switch = checked:%v disabled:%v, want false/false", hit.Checked, hit.Disabled)
		}
		if browserHit, ok := h.findPageHit(i18n.Shared(lang, "desktop.editorMenu.openInBrowser")); ok {
			if hit.Bounds.X+hit.Bounds.Width > browserHit.Bounds.X {
				t.Fatalf("SVG switch hit [%v,%v] overlaps browser button x=%v",
					hit.Bounds.X, hit.Bounds.X+hit.Bounds.Width, browserHit.Bounds.X)
			}
		}

		// Click turns interactive mode on and opens SitePage.
		h.sendClick(center(hit.Bounds))
		h.settle()
		if !d.svg.interactive || len(*pages) != 2 || (*pages)[1].config.Page != webpreview.SitePage {
			t.Fatalf("after click: interactive=%v pages=%d", d.svg.interactive, len(*pages))
		}
		if !switchHit(toggleLabel).Checked {
			t.Fatal("SVG interactive switch did not report Checked=true")
		}

		// Keyboard Space toggles back to ImagePage.
		// Focus follows the pointer click that just toggled the switch.
		if err := h.driver.Key(gfx.KeySpace, 0); err != nil {
			t.Fatalf("space on SVG interactive switch: %v", err)
		}
		h.settle()
		if d.svg.interactive || switchHit(toggleLabel).Checked {
			t.Fatalf("after Space: interactive=%v checked=%v, want false/false", d.svg.interactive, switchHit(toggleLabel).Checked)
		}

		idleAlpha, idleFound := maxPrimitiveAlphaIn(h.driver.Snapshot(), hit.Bounds)
		if !idleFound {
			t.Fatalf("no painted primitives found inside idle SVG switch bounds %+v", hit.Bounds)
		}

		// When SitePage has failed, the switch is disabled, visibly dimmed, and rejects clicks.
		h.app.post(func(a *App) {
			a.previews.siteFailed = true
		})
		h.settle()
		disabledHit := switchHit(unavailableLabel)
		if !disabledHit.Disabled || disabledHit.Checked {
			t.Fatalf("unavailable SVG switch = disabled:%v checked:%v, want true/false", disabledHit.Disabled, disabledHit.Checked)
		}
		disabledAlpha, disabledFound := maxPrimitiveAlphaIn(h.driver.Snapshot(), disabledHit.Bounds)
		if !disabledFound {
			t.Fatalf("no painted primitives found inside unavailable SVG switch bounds %+v", disabledHit.Bounds)
		}
		if disabledAlpha >= idleAlpha {
			t.Fatalf("unavailable SVG switch alpha = %.3f, want dimmed below idle %.3f", disabledAlpha, idleAlpha)
		}
		h.sendClick(center(disabledHit.Bounds))
		h.settle()
		if d.svg.interactive {
			t.Fatal("disabled SVG switch re-enabled interactive mode")
		}
	})
}

func TestInlineEditRunningClosesOpenProviderSelectAndGuardsTransition(t *testing.T) {
	client := core.NewClient()
	aiKernel := &blockingAIKernel{Client: ai.NewClient(client)}
	h := newHarnessWithOptions(t, Options{
		Kernel:    &testKernel{Client: client},
		AIKernel:  aiKernel,
		Store:     newTestDarkStore(t),
		Languages: []string{"en-US"},
	})
	h.open(t.TempDir())
	gate := newBlockingGate(t)
	aiKernel.gate.Store(gate)
	p, d := openSyncDocumentText(t, h, h.app.project.root, "main.go", "package main\nfunc demo() {}\n")
	d.view.GoToNavigation(0, 1, false)
	h.app.requestInlineEdit(p, d.view)
	h.app.invalidator.Invalidate()
	h.settle()

	it := h.app.text.AI.InlineEdit
	// Open the provider dropdown while idle and verify the option popup is visible.
	h.sendClick(center(h.pageHit(it.Provider).Bounds))
	h.settle()
	if _, ok := h.findPageHit(it.ProviderCodex); !ok {
		t.Fatalf("expected provider popup option %q to be visible while idle", it.ProviderCodex)
	}

	// Start running inline edit while the dropdown is open.
	h.app.post(func(a *App) { a.runInlineEdit(p) })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "AI ConfigurationSources")
	pumpBusyFrame(t, h)
	if !h.app.inline.running {
		t.Fatal("inline edit did not enter running state")
	}

	if _, ok := h.findPageHit(it.ProviderCodex); ok {
		t.Fatalf("open provider popup option %q remained visible while inline edit is running", it.ProviderCodex)
	}
	if !h.pageHit(it.Provider).Disabled {
		t.Fatalf("provider select %q disabled = false while running, want true", it.Provider)
	}
	if h.app.inline.source != "" {
		t.Fatalf("inline edit source = %q while running, want unchanged empty string", h.app.inline.source)
	}

	gate.Release()
	h.await("inline edit finished", func() bool { return !h.app.inline.running })
	h.settle()

	// Enabled select commits synchronously on both pointer selection and keyboard Enter.
	h.sendClick(center(h.pageHit(it.Provider).Bounds))
	h.settle()
	h.sendClick(center(h.pageHit(it.ProviderCodex).Bounds))
	h.settle()
	if h.app.inline.source != "codex" {
		t.Fatalf("inline edit source after click = %q, want %q", h.app.inline.source, "codex")
	}

	providerID := h.pageHit(it.Provider).ID
	focused := false
	for range 12 {
		if h.driver.Snapshot().Focused == providerID {
			focused = true
			break
		}
		if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
			t.Fatalf("Tab to provider dropdown: %v", err)
		}
	}
	if !focused {
		t.Fatal("could not focus provider dropdown via Tab")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("open provider select via Enter: %v", err)
	}
	h.settle()
	if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatalf("arrow down in provider select: %v", err)
	}
	h.settle()
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatalf("enter in provider select: %v", err)
	}
	h.settle()
	if h.app.inline.source != "claude" {
		t.Fatalf("inline edit source after keyboard select = %q, want %q", h.app.inline.source, "claude")
	}
}

func TestWorktreeCreateBusyClosesOpenSelectsAndGuardsCheckbox(t *testing.T) {
	dir := newTestRepository(t)
	kernel := &blockingWorktreeWriteKernel{
		gitKernel: &gitKernel{Client: core.NewClient()},
		err:       os.ErrInvalid,
	}
	h := newHarnessWithLanguages(t, kernel, []string{"en-US"})
	gate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.gate = gate
	kernel.mu.Unlock()

	w := h.openWorktrees(t, dir)
	p := h.app.project
	text := &h.app.text.Worktrees

	h.clickNamed(text.New)
	h.await("create worktree references loaded", func() bool { return w.create.refsLoaded })
	h.sendClick(center(h.pageHit(text.BranchName).Bounds))
	if err := h.driver.Type("wt-popup"); err != nil {
		t.Fatalf("type worktree branch: %v", err)
	}
	h.settle()

	// Open the Mode dropdown while idle and confirm Detached option is shown.
	h.sendClick(center(h.pageHit(text.Mode).Bounds))
	h.settle()
	if _, ok := h.findPageHit(text.DetachedMode); !ok {
		t.Fatalf("expected mode popup option %q to be visible while idle", text.DetachedMode)
	}

	// Start worktree creation while Mode popup is open.
	h.app.post(func(a *App) { a.submitCreateWorktree(p) })
	pumpBusyFrame(t, h)
	gate.AwaitStarted(t, "GitCreateWorktree(mode-open)")
	pumpBusyFrame(t, h)
	if !w.busy {
		t.Fatal("worktree create did not enter busy state")
	}

	if _, ok := h.findPageHit(text.DetachedMode); ok {
		t.Fatalf("open mode popup option %q remained visible while busy", text.DetachedMode)
	}
	if w.create.mode != core.GitWorktreeNewBranch {
		t.Fatalf("worktree mode = %q while busy, want %q", w.create.mode, core.GitWorktreeNewBranch)
	}
	comboCount := 0
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Role == gfx.RoleCombobox && !hit.IsLabel && (hit.Label == text.Mode || hit.Label == text.Reference || hit.Label == text.AfterCreate) {
			comboCount++
			if !hit.Disabled {
				t.Fatalf("select %q disabled = false while busy, want true", hit.Label)
			}
		}
	}
	if comboCount != 4 {
		t.Fatalf("create dialog combobox count = %d, want 4", comboCount)
	}
	noCheckoutHit := h.pageHit(text.NoCheckout)
	if !noCheckoutHit.Disabled {
		t.Fatalf("%q checkbox disabled = false while busy, want true", text.NoCheckout)
	}
	h.sendClick(center(noCheckoutHit.Bounds))
	pumpBusyFrame(t, h)
	if w.create.noCheckout {
		t.Fatal("noCheckout toggled while worktree create was busy")
	}

	gate.Release()
	h.await("worktree create finished", func() bool { return !w.busy })
	h.settle()

	// runWorktreeWrite closes the dialog on error, so reopen it to test the AfterCreate select popup.
	h.clickNamed(text.New)
	h.await("create worktree references reloaded", func() bool { return w.create.refsLoaded })
	h.sendClick(center(h.pageHit(text.BranchName).Bounds))
	if err := h.driver.Type("wt-after"); err != nil {
		t.Fatalf("type second worktree branch: %v", err)
	}
	h.settle()

	// Also verify the AfterCreate select popup closes immediately on busy transition.
	h.sendClick(center(h.pageHit(text.AfterCreate).Bounds))
	h.settle()
	if _, ok := h.findPageHit(text.OpenAfter); !ok {
		t.Fatalf("expected after-create popup option %q to be visible while idle", text.OpenAfter)
	}
	afterGate := newBlockingGate(t)
	kernel.mu.Lock()
	kernel.gate = afterGate
	kernel.mu.Unlock()
	h.app.post(func(a *App) { a.submitCreateWorktree(p) })
	pumpBusyFrame(t, h)
	afterGate.AwaitStarted(t, "GitCreateWorktree(after-open)")
	pumpBusyFrame(t, h)
	if _, ok := h.findPageHit(text.OpenAfter); ok {
		t.Fatalf("open after-create popup option %q remained visible while busy", text.OpenAfter)
	}
	afterGate.Release()
	h.await("second worktree create finished", func() bool { return !w.busy })
}

func TestCommitCheckOptionsBusyClosesOpenRunConfigSelectAndGuardsSettings(t *testing.T) {
	t.Run("git-commit-options", func(t *testing.T) {
		dir := newTestRepository(t)
		h := newHarnessWithLanguages(t, gitKernel{core.NewClient()}, []string{"en-US"})
		p := h.openCommit(dir)
		h.app.post(func(a *App) {
			a.settings.CommitRunTests = true
			a.settings.CommitRunConfigID = ""
			a.settings.SkipCommitMessageChecks = false
			a.settings.CommitBlockMessage = false
			a.settings.CommitBlockRunTests = false
			p.runConfigs.list = []core.RunConfiguration{{ID: "cfg-test", Name: "Unit Tests"}}
		})
		h.settle()

		h.clickNamed(h.app.text.Commit.Options)
		h.settle()
		selectLabel := h.shared("desktop.commitChecks.runConfigSelect")
		h.sendClick(center(h.pageHit(selectLabel).Bounds))
		h.settle()
		if _, ok := h.findPageHit("Unit Tests"); !ok {
			t.Fatal("expected run config option \"Unit Tests\" to be visible while idle")
		}

		h.app.post(func(a *App) { p.commit.busy = true })
		pumpBusyFrame(t, h)
		if _, ok := h.findPageHit("Unit Tests"); ok {
			t.Fatal("open run config popup remained visible while commit was busy")
		}
		if !h.pageHit(selectLabel).Disabled {
			t.Fatal("run config select remained enabled while commit was busy")
		}
		msgLabel := h.shared("desktop.commitChecks.checkMessage")
		if !h.pageHit(msgLabel).Disabled {
			t.Fatal("checkMessage checkbox remained enabled while commit was busy")
		}
		warnLabel := h.shared("desktop.commitChecks.modeWarn")
		if !h.pageHit(warnLabel).Disabled {
			t.Fatal("mode warn/block button remained enabled while commit was busy")
		}
		h.sendClick(center(h.pageHit(msgLabel).Bounds))
		h.sendClick(center(h.pageHit(warnLabel).Bounds))
		h.settle()
		if h.app.settings.SkipCommitMessageChecks || h.app.settings.CommitBlockMessage || h.app.settings.CommitBlockRunTests || h.app.settings.CommitRunConfigID != "" {
			t.Fatalf("settings mutated while busy: skip=%v blockMsg=%v blockRun=%v runCfg=%q",
				h.app.settings.SkipCommitMessageChecks, h.app.settings.CommitBlockMessage, h.app.settings.CommitBlockRunTests, h.app.settings.CommitRunConfigID)
		}

		h.app.post(func(a *App) { p.commit.busy = false })
		h.settle()
		h.sendClick(center(h.pageHit(selectLabel).Bounds))
		h.settle()
		h.sendClick(center(h.pageHit("Unit Tests").Bounds))
		h.settle()
		if h.app.settings.CommitRunConfigID != "cfg-test" {
			t.Fatalf("CommitRunConfigID after selecting Unit Tests = %q, want %q", h.app.settings.CommitRunConfigID, "cfg-test")
		}
		h.sendClick(center(h.pageHit(warnLabel).Bounds))
		h.settle()
		if !h.app.settings.CommitBlockRunTests {
			t.Fatal("mode toggle did not set CommitBlockRunTests=true after commit finished")
		}
	})

	t.Run("vcs-provider-commit-options", func(t *testing.T) {
		h, _, p := setupVcsGutterWorkspace(t, true)
		view := p.vcs.views[vcsFixtureID]
		if view == nil {
			t.Fatal("expected VCS provider view")
		}
		h.app.post(func(a *App) {
			a.settings.CommitRunTests = true
			a.settings.CommitRunConfigID = ""
			p.runConfigs.list = []core.RunConfiguration{{ID: "cfg-vcs", Name: "VCS Checks"}}
			view.optionsOpen = true
		})
		h.settle()

		selectLabel := h.shared("desktop.commitChecks.runConfigSelect")
		h.sendClick(center(h.pageHit(selectLabel).Bounds))
		h.settle()
		if _, ok := h.findPageHit("VCS Checks"); !ok {
			t.Fatal("expected VCS run config option \"VCS Checks\" to be visible while idle")
		}

		h.app.post(func(a *App) { view.busy = "commit" })
		pumpBusyFrame(t, h)
		if _, ok := h.findPageHit("VCS Checks"); ok {
			t.Fatal("open VCS run config popup remained visible while provider was busy")
		}
		if !h.pageHit(selectLabel).Disabled {
			t.Fatal("VCS run config select remained enabled while provider was busy")
		}
		h.app.post(func(a *App) { view.busy = "" })
		h.settle()
	})
}

func maxPrimitiveAlphaIn(snap app.Snapshot, bounds gfx.Rect) (float32, bool) {
	var maxAlpha float32
	found := false
	inside := func(x, y float32) bool {
		return x >= bounds.X && x <= bounds.Right() && y >= bounds.Y && y <= bounds.Bottom()
	}
	for _, primitive := range snap.Primitives {
		if primitive.Kind == app.TrianglePrimitive {
			if !inside(primitive.Points[0].X, primitive.Points[0].Y) ||
				!inside(primitive.Points[1].X, primitive.Points[1].Y) ||
				!inside(primitive.Points[2].X, primitive.Points[2].Y) {
				continue
			}
		} else {
			b := primitive.Bounds
			if b.Width <= 0 || b.Height <= 0 || !inside(b.X, b.Y) || !inside(b.Right(), b.Bottom()) {
				continue
			}
		}
		if !found || primitive.Color.Alpha > maxAlpha {
			maxAlpha = primitive.Color.Alpha
			found = true
		}
	}
	return maxAlpha, found
}

func TestWorktreeConfirmGuardsOwnerAcrossSameFrameSwitch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		mutate    func(a *App, owner *project)
		cancel    bool
		wantCalls int
	}{
		{
			name:      "projectSwitched",
			mutate:    func(a *App, _ *project) { a.project = &project{} },
			wantCalls: 0,
		},
		{
			name:   "cancelAfterProjectSwitch",
			cancel: true,
			mutate: func(a *App, _ *project) {
				a.project = &project{}
				a.project.worktrees.dialog = worktreeDialogPrune
			},
		},
		{
			name:   "cancelCurrent",
			cancel: true,
		},
		{
			name:   "differentTarget",
			mutate: func(_ *App, owner *project) { owner.worktrees.target.Path = "other" },
		},
		{
			name:   "dialogReplaced",
			mutate: func(_ *App, owner *project) { owner.worktrees.dialog = worktreeDialogPrune },
		},
		{
			name:      "ownerBusy",
			mutate:    func(_ *App, owner *project) { owner.worktrees.busy = true },
			wantCalls: 0,
		},
		{
			name:      "currentIdleOwner",
			mutate:    nil,
			wantCalls: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			theme, colors := lightLook()
			owner := &project{}
			owner.worktrees.dialog = worktreeDialogRemove
			a := &App{
				theme:          theme,
				colors:         colors,
				project:        owner,
				sessions:       &windowSessions{},
				systemLanguage: i18n.English,
				text:           i18n.For(i18n.English),
			}
			arm := false
			ran := 0
			confirmLabel := "Remove"
			page := ui.NewPage(ui.PageConfig{Theme: &a.theme, View: func() {
				if _, ok := ui.Canvas().ClickTarget(); ok && arm && tc.mutate != nil {
					ui.After(func() {
						arm = false
						tc.mutate(a, owner)
					})
				}
				a.worktreeConfirm("Confirm", "Proceed?", "", "", confirmLabel, func() {
					ran++
				})
			}})
			var invalidator app.Invalidator
			driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 640, Height: 480, Invalidator: &invalidator}), nil)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(driver.Close)
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}

			buttonLabel := confirmLabel
			if tc.cancel {
				buttonLabel = a.text.Worktrees.Cancel
			}
			var buttonHit *gfx.Hit
			hits := driver.Snapshot().Hits
			for i := range hits {
				if hits[i].Role == gfx.RoleButton && hits[i].Label == buttonLabel && !hits[i].IsLabel {
					buttonHit = &hits[i]
				}
			}
			if buttonHit == nil {
				t.Fatalf("button %q not found", buttonLabel)
			}
			arm = true
			at := center(buttonHit.Bounds)
			if err := driver.Click(at.X, at.Y); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
			if tc.cancel {
				want := worktreeDialogNone
				if a.project != owner {
					want = worktreeDialogPrune
				}
				if got := a.project.worktrees.dialog; got != want {
					t.Fatalf("dialog after Cancel = %v, want %v", got, want)
				}
			}
			if ran != tc.wantCalls {
				t.Fatalf("confirm callback calls = %d, want %d", ran, tc.wantCalls)
			}
		})
	}
}
