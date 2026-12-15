package workbench

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// openWorkbenchOptionalPartDriver creates a standalone Viva driver sharing h.app's theme and text
// and declaring body(h.app, h.app.project) followed by an unnamed ui.Text("after") and a
// clickable ui.Button("Trailing"). In -tags dev, any unconsumed ui.Part/ui.Key leaked from body
// triggers Viva's unusedName panic on the trailing Text.
func openWorkbenchOptionalPartDriver(t *testing.T, h *harness, body func(*App, *project)) (*app.Driver, *int) {
	t.Helper()
	trailingClicks := 0
	var inv app.Invalidator
	bg := h.app.colors.Chrome
	page := ui.NewPage(ui.PageConfig{
		View: func() {
			ui.Column().Fill().Children(func() {
				body(h.app, h.app.project)
				ui.Text("after")
				ui.Row().Children(func() {
					ui.Part("trailing")
					if ui.Button("Trailing").Clicked() {
						ui.After(func() { trailingClicks++ })
					}
				})
			})
		},
		Theme:            &h.app.theme,
		Background:       &bg,
		Invalidator:      &inv,
		BarStyle:         uistyle.Bars,
		EllipsisTooltips: true,
	})
	config := desktop.Configure(page, app.Config{
		Title:       "optional-part-test",
		Width:       1000,
		Height:      700,
		Invalidator: &inv,
	})
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)
	return driver, &trailingClicks
}

func clickPageHitLabel(t *testing.T, driver *app.Driver, label string) {
	t.Helper()
	var target gfx.Hit
	found := false
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() && !hit.Offscreen {
			target = hit
			found = true
		}
	}
	if !found {
		t.Fatalf("no hit labeled %q", label)
	}
	if err := driver.Click(target.Bounds.X+target.Bounds.Width/2, target.Bounds.Y+target.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
}

func hasPageHitLabel(driver *app.Driver, label string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == label && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() {
			return true
		}
	}
	return false
}

func TestOptionalPartIdentityInDevMode(t *testing.T) {
	t.Run("tests_detail_jump_without_rerun", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		p := h.app.project
		canJump := true
		jumped := 0
		jumpLabel := i18n.Shared(i18n.English, "git.jumpToSource")
		rerunLabel := h.app.text.Tests.RerunCase

		driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, proj *project) {
			a.testDetailActions(proj, &proj.tests, "proj", "SuiteA", "Case1", canJump, func() { jumped++ })
		})
		if hasPageHitLabel(driver, rerunLabel) {
			t.Fatal("Rerun button should be hidden when no filter is supported")
		}
		clickPageHitLabel(t, driver, jumpLabel)
		clickPageHitLabel(t, driver, "Trailing")
		if jumped != 1 || *clicks != 1 {
			t.Fatalf("jumped=%d clicks=%d, want 1 and 1", jumped, *clicks)
		}

		// Enable rerun filter support -> both buttons show; then disable again -> no leak.
		p.build.instances = []buildInstance{{
			BuildInstance: core.BuildInstance{ID: "inst-1", PluginID: "dev.lithe.test.engine", BuildSystemID: "engine", Root: p.root},
			PluginID:      "dev.lithe.test.engine",
			System: pluginservice.BuildSystemDeclaration{
				Test: &pluginservice.BuildTestDeclaration{Scopes: []string{"workspace"}, Filters: []string{"suite", "case"}},
			},
		}}
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if !hasPageHitLabel(driver, rerunLabel) || !hasPageHitLabel(driver, jumpLabel) {
			t.Fatal("expected both Jump to Source and Rerun buttons when filter is declared")
		}

		p.build.instances = nil
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if hasPageHitLabel(driver, rerunLabel) {
			t.Fatal("Rerun button should hide when filter support is removed")
		}
		clickPageHitLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})

	t.Run("preview_reload_message_without_callback", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		var reloadFn func()
		reloaded := 0
		reloadLabel := i18n.Shared(i18n.English, "desktop.htmlPreview.reload")

		driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, _ *project) {
			ui.Column().Size(320, 120).Children(func() {
				a.previewReloadMessage("Load failed", reloadFn)
			})
		})
		if hasPageHitLabel(driver, reloadLabel) {
			t.Fatal("Reload button should be hidden when reload callback is nil")
		}
		clickPageHitLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		reloadFn = func() { reloaded++ }
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		clickPageHitLabel(t, driver, reloadLabel)
		if reloaded != 1 {
			t.Fatalf("reloaded = %d, want 1", reloaded)
		}

		reloadFn = nil
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		clickPageHitLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})

	t.Run("build_tree_overflowing_list_optional_buttons", func(t *testing.T) {
		t.Run("item_row_without_debug_in_overflowing_list", func(t *testing.T) {
			targets := make([]core.BuildTarget, 0, 46)
			targets = append(targets, core.BuildTarget{ID: "tgt-app", ProjectID: "root", Name: "AppTarget", Tags: []string{"app"}})
			for i := 0; i < 45; i++ {
				targets = append(targets, core.BuildTarget{
					ID:        fmt.Sprintf("tgt-lib-%02d", i),
					ProjectID: "root",
					Name:      fmt.Sprintf("LibTarget %02d", i),
					Tags:      []string{"library"},
				})
			}
			inst := buildInstance{
				BuildInstance: core.BuildInstance{ID: "dev.lithe.test.engine@.", PluginID: "dev.lithe.test.engine", BuildSystemID: "engine", Root: ".", ModelSource: "provider"},
				PluginID:      "dev.lithe.test.engine",
				System: pluginservice.BuildSystemDeclaration{
					DisplayName: "Engine",
					Runs: []pluginservice.BuildRunDeclaration{{
						ID: "app", Name: "Debug App", Tags: []string{"app"}, DebugAdapter: "dev.lithe.test.debugger",
					}},
				},
				Model: core.BuildModel{
					Projects: []core.BuildProject{{ID: "root", Path: ".", Name: "root"}},
					Targets:  targets,
				},
				modelLoaded: true,
			}
			inst.Manifest = buildTestManifest(&inst)
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
			h.open(t.TempDir())
			p := h.app.project
			h.app.post(func(a *App) {
				setDetected(p, []buildInstance{inst})
				p.build.selected = 0
				p.setAllBuildGroups(true)
				a.reduceChrome(core.SetChromeOpen(itemBuild, true))
			})
			if err := h.driver.Resize(1000, 480); err != nil {
				t.Fatal(err)
			}
			laidOutBuildRows(t, h, p)
			h.settle()

			// Select the debuggable target so its Debug icon button appears, then select a non-debuggable library target.
			appRect := h.labelBounds("AppTarget")
			if appRect == (gfx.Rect{}) {
				t.Fatal("AppTarget label bounds missing")
			}
			libRect := h.labelBounds("LibTarget 00")
			if libRect == (gfx.Rect{}) {
				t.Fatal("LibTarget 00 label bounds missing")
			}
			debugLabel := i18n.Shared(h.app.language(), "desktop.build.debugTarget")
			lastLibLabel := "LibTarget 00"
			lastLibRect := libRect
			for _, txt := range h.driver.Snapshot().Texts {
				if strings.HasPrefix(txt.Value, "LibTarget ") && txt.Bounds.Y > lastLibRect.Y {
					lastLibLabel = txt.Value
					lastLibRect = txt.Bounds
				}
			}
			findRowDebug := func() (gfx.Hit, bool) {
				for _, hit := range h.driver.Snapshot().Hits {
					cy := hit.Bounds.Y + hit.Bounds.Height/2
					if hit.Label == debugLabel && !hit.IsLabel && !hit.Backdrop && !hit.ID.IsZero() &&
						hit.Bounds.X >= appRect.X && cy >= appRect.Y && cy <= lastLibRect.Bottom() {
						return hit, true
					}
				}
				return gfx.Hit{}, false
			}
			if _, ok := findRowDebug(); ok {
				t.Fatal("Debug button should be hidden before selecting AppTarget")
			}
			h.click(center(appRect))
			h.settle()
			if _, ok := findRowDebug(); !ok {
				t.Fatalf("expected Debug button when debuggable target is selected (project=%q target=%q task=%q appRect=%+v)", p.build.projectID, p.build.targetID, p.build.taskID, appRect)
			}
			h.click(center(libRect))
			h.settle()
			if hit, ok := findRowDebug(); ok {
				t.Fatalf("Debug button should hide when non-debuggable target is selected (project=%q target=%q hit=%+v)", p.build.projectID, p.build.targetID, hit)
			}
			if lastLibLabel != "LibTarget 00" {
				h.click(center(lastLibRect))
				h.settle()
				if hit, ok := findRowDebug(); ok {
					t.Fatalf("Debug button should stay hidden when bottom visible target %q is selected (hit=%+v)", lastLibLabel, hit)
				}
			}
		})

		t.Run("group_row_without_options_in_overflowing_list", func(t *testing.T) {
			instances := make([]buildInstance, 0, 40)
			for i := 0; i < 40; i++ {
				inst := buildInstance{
					BuildInstance: core.BuildInstance{
						ID:            fmt.Sprintf("dev.lithe.test.engine@sub-%02d", i),
						PluginID:      "dev.lithe.test.engine",
						BuildSystemID: "engine",
						Root:          fmt.Sprintf("sub-%02d", i),
					},
					PluginID:    "dev.lithe.test.engine",
					System:      pluginservice.BuildSystemDeclaration{DisplayName: fmt.Sprintf("Engine %02d", i)},
					modelLoaded: true,
				}
				inst.Manifest = buildTestManifest(&inst)
				instances = append(instances, inst)
			}
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
			h.open(t.TempDir())
			p := h.app.project
			h.app.post(func(a *App) {
				setDetected(p, instances)
				p.build.selected = 0
			})
			h.settle()

			// Select every visible group index inside an overflowing ui.List so the bottom visible
			// group row precedes Viva's trailing Slot with !hasDeclaredOptions().
			var listState ui.ListState
			driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, proj *project) {
				ui.Column().Size(360, 260).Children(func() {
					ui.List(&listState, len(instances), func(row ui.ListRow) {
						a.buildGroupRow(row, proj, &instances[row.Index], buildRow{
							kind:     buildRowGroup,
							instance: row.Index,
							label:    instances[row.Index].System.DisplayName,
							selected: row.Index == proj.build.selected,
							fixed:    true,
						})
					}).Scrollbars().Fill()
				})
			})
			for idx := 0; idx < 15; idx++ {
				p.build.selected = idx
				if err := driver.Paint(); err != nil {
					t.Fatal(err)
				}
			}
			clickPageHitLabel(t, driver, "Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}
		})
	})

	t.Run("html_and_svg_preview_non_browser_previewable", func(t *testing.T) {
		t.Run("html_actions_virtual_doc", func(t *testing.T) {
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
			root := t.TempDir()
			h.open(root)
			d := &document{
				path:        "",
				virtual:     true,
				previewKind: "HTML",
				html:        &htmlPreviewState{given: 1},
			}
			if browserPreviewable(d) {
				t.Fatal("virtual document must not be browserPreviewable")
			}

			driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, proj *project) {
				ui.Row().Size(600, 34).Children(func() {
					a.htmlActions(proj, d, d.html, nil)
				})
			})
			browserLabel := i18n.Shared(i18n.English, "desktop.editorMenu.openInBrowser")
			if hasPageHitLabel(driver, browserLabel) {
				t.Fatal("Open in Browser button should be hidden when document is virtual")
			}
			clickPageHitLabel(t, driver, "Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}

			// Toggle to a non-virtual .html file -> Open in Browser shows; toggle back -> hides cleanly.
			d.path, d.virtual = filepath.Join(root, "index.html"), false
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if !hasPageHitLabel(driver, browserLabel) {
				t.Fatal("expected Open in Browser button for non-virtual HTML file")
			}
			d.path, d.virtual = "", true
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if hasPageHitLabel(driver, browserLabel) {
				t.Fatal("Open in Browser button should hide when document is virtual")
			}
			clickPageHitLabel(t, driver, "Trailing")
			if *clicks != 2 {
				t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
			}
		})

		t.Run("svg_actions_virtual_doc", func(t *testing.T) {
			h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
			root := t.TempDir()
			h.open(root)
			d := &document{path: filepath.Join(root, "icon.svg"), virtual: true}
			s := &svgPreviewState{given: -1}
			browserLabel := i18n.Shared(i18n.English, "desktop.editorMenu.openInBrowser")

			driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, proj *project) {
				ui.Row().Size(600, 34).Children(func() {
					a.svgActions(proj, d, s, nil)
				})
			})
			if hasPageHitLabel(driver, browserLabel) {
				t.Fatal("Open in Browser button should be hidden when SVG document is virtual")
			}
			clickPageHitLabel(t, driver, "Trailing")
			if *clicks != 1 {
				t.Fatalf("trailing clicks = %d, want 1", *clicks)
			}

			d.virtual = false
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			if !hasPageHitLabel(driver, browserLabel) {
				t.Fatal("expected Open in Browser button for non-virtual SVG file")
			}
			d.virtual = true
			if err := driver.Paint(); err != nil {
				t.Fatal(err)
			}
			clickPageHitLabel(t, driver, "Trailing")
			if *clicks != 2 {
				t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
			}
		})
	})

	t.Run("agent_prompt_footer_empty_text_with_timestamp", func(t *testing.T) {
		imgDir := t.TempDir()
		imgPath := filepath.Join(imgDir, "shot.png")
		if err := os.WriteFile(imgPath, attachmentPNG(t, 40, 30), 0o600); err != nil {
			t.Fatal(err)
		}
		conversation := sampleAgentConversation()
		conversation.transcript.Entries = []agents.Entry{{
			Serial:      1,
			Turn:        1,
			Kind:        agents.EntryUser,
			Attachments: []string{imgPath},
		}}
		started := time.Date(2026, 12, 14, 9, 30, 0, 0, time.Local)
		conversation.turnTimes = map[uint64]agentTurnTime{
			1: {started: started},
		}

		h := showAgentConversation(t, conversation)
		if !h.shows(agentClockTime(h.app.now(), started)) {
			t.Fatal("expected turn timestamp beside empty-text user prompt")
		}
		copyPromptLabel := i18n.Shared(h.app.language(), "desktop.agents.copyPrompt")
		if _, ok := h.findPageHit(copyPromptLabel); ok {
			t.Fatal("Copy Prompt button should be hidden when entry.Text is empty")
		}

		// Non-empty user prompt shows Copy Prompt button cleanly.
		h.app.post(func(*App) {
			conversation.transcript.Entries = append(conversation.transcript.Entries, agents.Entry{
				Serial: 2,
				Turn:   2,
				Kind:   agents.EntryUser,
				Text:   "Hello agent",
			})
			conversation.turnTimes[2] = agentTurnTime{started: started.Add(time.Minute)}
		})
		h.settle()
		if _, ok := h.findPageHit(copyPromptLabel); !ok {
			t.Fatal("Copy Prompt button should appear when entry.Text is non-empty")
		}
	})

	t.Run("agent_prompt_card_empty_plan_with_attachments", func(t *testing.T) {
		imgDir := t.TempDir()
		imgPath := filepath.Join(imgDir, "pic.png")
		if err := os.WriteFile(imgPath, attachmentPNG(t, 40, 30), 0o600); err != nil {
			t.Fatal(err)
		}

		for _, dormant := range []bool{false, true} {
			name := "active"
			if dormant {
				name = "dormant"
			}
			t.Run(name, func(t *testing.T) {
				conversation := sampleAgentConversation()
				conversation.agent.Modes = []string{"native"}
				conversation.attachments = []string{imgPath}
				if dormant {
					conversation.transcript.AgentSessionID = "recorded-1"
					conversation.transcript.Exit = &agents.Exit{Reason: "exited"}
				}
				h := showAgentConversation(t, conversation)
				h.app.post(func(a *App) {
					if a.agentsView.thumbs.byPath == nil {
						a.agentsView.thumbs.byPath = map[string]*agentThumb{}
					}
					a.agentsView.thumbs.byPath[imgPath] = &agentThumb{kind: agentThumbImage}
				})
				h.settle()

				lang := h.app.language()
				planTitle := i18n.Shared(lang, "desktop.agents.dock.planTitle")
				promptLabel := i18n.Shared(lang, "desktop.agents.promptLabel")
				if _, ok := h.findPageHit(promptLabel); !ok {
					t.Fatal("prompt input missing with empty plan and image attachment")
				}
				attachBefore := h.pageHit("@pic.png")

				// Toggle Plan on -> plan cap renders while attachments keep identity; toggle Plan off -> prompt & attach stay functional and keep identity.
				h.app.post(func(*App) {
					conversation.transcript.Plan = []agents.PlanEntry{{Content: "Step one", Status: "inProgress"}}
				})
				h.settle()
				if !h.shows(planTitle) {
					t.Fatal("expected plan cap when Plan is non-empty")
				}
				attachDuringPlan := h.pageHit("@pic.png")
				if attachDuringPlan.ID != attachBefore.ID {
					t.Fatalf("attachment identity shifted while Plan shown: before=%+v during=%+v (Part(\"plan\") leaked into attachments container)", attachBefore.ID, attachDuringPlan.ID)
				}
				h.app.post(func(*App) {
					conversation.transcript.Plan = nil
				})
				h.settle()
				if h.shows(planTitle) {
					t.Fatal("plan cap should hide when Plan is cleared")
				}
				attachCleared := h.pageHit("@pic.png")
				if attachCleared.ID != attachBefore.ID {
					t.Fatalf("attachment identity shifted after Plan cleared: before=%+v cleared=%+v", attachBefore.ID, attachCleared.ID)
				}
				h.clickNamed(promptLabel)
				h.settle()
			})
		}
	})

	t.Run("agents_history_empty_without_session_reading", func(t *testing.T) {
		h := newHarnessWithLanguages(t, &testKernel{Client: core.NewClient()}, []string{"en-US"})
		h.open(t.TempDir())
		h.app.agentsView.catalog = nil
		openSettingsLabel := i18n.Shared(i18n.English, "desktop.agents.history.openSettings")

		driver, clicks := openWorkbenchOptionalPartDriver(t, h, func(a *App, proj *project) {
			a.agentsHistoryPanel(proj)
		})
		if hasPageHitLabel(driver, openSettingsLabel) {
			t.Fatal("Open Settings button should be hidden when sessionReadingOffered is false")
		}
		clickPageHitLabel(t, driver, "Trailing")
		if *clicks != 1 {
			t.Fatalf("trailing clicks = %d, want 1", *clicks)
		}

		// Enable an agent offering session reading (without permission yet) -> button shows, then hides.
		h.app.agentsView.catalog = []agents.CatalogAgent{{
			PluginID:      "dev.lithe.test.agent",
			AgentID:       "sample",
			DisplayName:   "Sample",
			ReadsSessions: true,
		}}
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if !hasPageHitLabel(driver, openSettingsLabel) {
			t.Fatal("Open Settings button should appear when sessionReadingOffered is true")
		}

		h.app.agentsView.catalog = nil
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		if hasPageHitLabel(driver, openSettingsLabel) {
			t.Fatal("Open Settings button should hide again")
		}
		clickPageHitLabel(t, driver, "Trailing")
		if *clicks != 2 {
			t.Fatalf("trailing clicks after hide = %d, want 2", *clicks)
		}
	})
}
