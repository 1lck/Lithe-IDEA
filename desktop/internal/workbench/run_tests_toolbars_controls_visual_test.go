//go:build vivahead && lithevisual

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
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualRunAndTestsToolbarControls captures paired dark (zh-Hans) and light (en-US)
// headless screenshots of the Run console toolbar (switches off/on, focus ring, and
// performance disclosure expanded/collapsed) and the Tests panel toolbar and filter switches
// after migrating them to Viva native SwitchBase, ButtonBase, and DisclosureBase (#1821).
func TestVisualRunAndTestsToolbarControls(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("run-toolbar-"+look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(t.TempDir())
			p := h.app.project
			run := &runEntry{
				id:     "run-visual-1",
				label:  "Build Service",
				output: newOutputBuffer(runOutputMaxLines, runOutputBytes),
			}
			chunk, err := newOutputDecoder(h.app.kernel, h.app.outputEncodingPolicy()).decode(
				"starting server " + strings.Repeat("--flag=value ", 24) + "\nready on :8080\n",
			)
			if err != nil {
				t.Fatal(err)
			}
			run.output.apply(chunk)
			for _, sample := range []runSample{
				{cpuPercent: cpuPercent(12), memoryBytes: 64 << 20},
				{cpuPercent: cpuPercent(38), memoryBytes: 88 << 20},
				{cpuPercent: cpuPercent(24), memoryBytes: 96 << 20},
			} {
				run.addSample(sample)
			}
			p.build.runs = append(p.build.runs, run)
			p.build.view = run.id
			if !h.app.chrome.isOpen(catalogIndex[itemRun]) {
				h.app.reduceChrome(core.SetChromeOpen(itemRun, true))
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-toolbar-expanded-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// Toggle soft-wrap on via click, then cycle focus by keyboard so FocusVisible ring renders.
			wrapLabel := i18n.Shared(h.app.language(), "git.console.wrap")
			h.sendClick(center(h.pageHit(wrapLabel).Bounds))
			h.settleChain()
			if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-toolbar-wrap-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			// Collapse the performance chart via the DisclosureBase button and cycle focus so its ring shows.
			collapseLabel := i18n.Shared(h.app.language(), "native.collapseSection")
			h.sendClick(center(h.pageHit(collapseLabel).Bounds))
			h.settleChain()
			if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-toolbar-collapsed-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("tests-toolbar-"+look.theme, func(t *testing.T) {
			pluginRoot := t.TempDir()
			installTestsPanelPlugin(t, pluginRoot)
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			if err := pluginstate.New(prefs).SetEnabled("dev.lithe.test.tests-panel", true); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:       &testKernel{Client: core.NewClient()},
				PluginKernel: &testKernel{Client: core.NewClient()},
				PluginRoot:   pluginRoot,
				Store:        prefs,
				Languages:    []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "fixture.test"), []byte("fixture\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			installTestRunner(t, root)
			p := openTestsPanel(t, h, root)
			clickRun(t, h)
			awaitTestRun(t, h, p)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tests-toolbar-default-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			passedLabel := h.app.text.Tests.ShowPassed
			h.sendClick(center(h.pageHit(passedLabel).Bounds))
			h.settleChain()
			if err := h.driver.Key(gfx.KeyTab, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if err := h.driver.Key(gfx.KeyTab, gfx.ModifierShift); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tests-toolbar-passed-off-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			if len(p.tests.groups) == 0 {
				t.Fatal("expected at least one test suite group")
			}
			suiteTitle := testGroupTitle(p.tests.groups[0].project, p.tests.groups[0].suite)
			var foldID gfx.ID
			for _, hit := range h.driver.Snapshot().Hits {
				if hit.Role == gfx.RoleButton && hit.Label == suiteTitle {
					foldID = hit.ID
					break
				}
			}
			if foldID.IsZero() {
				t.Fatalf("suite disclosure %q not found", suiteTitle)
			}
			focusHitByID(t, h, foldID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "tests-suite-disclosure-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("run-secondary-"+look.theme, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:           themeChoice(look.theme),
				Language:        look.language,
				DisableAutoSave: true,
			}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{
				Kernel:    &testKernel{Client: core.NewClient()},
				Store:     prefs,
				Languages: []string{look.language},
			}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1200, 760
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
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

			tabClose := closeButtonIn(h, h.pageHit("standalone").Bounds, text.CloseSession)
			focusHitByID(t, h, tabClose.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-tab-close-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			outputClose := closeButtonIn(h, h.pageHit(h.app.text.Tools.Output).Bounds, h.app.text.Editor.CloseTab)
			focusHitByID(t, h, outputClose.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-output-tab-close-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			cleanNode := h.pageHit("Fixture: clean, " + text.Succeeded + ", " + text.Duration(0))
			expandBtn := closeButtonIn(h, cleanNode.Bounds, text.ExpandDetails)
			focusHitByID(t, h, expandBtn.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-tree-disclosure-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			treeClose := closeButtonIn(h, h.pageHit("Fixture: clean, "+text.Succeeded+", "+text.Duration(0)).Bounds, text.CloseSession)
			focusHitByID(t, h, treeClose.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "run-tree-close-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
