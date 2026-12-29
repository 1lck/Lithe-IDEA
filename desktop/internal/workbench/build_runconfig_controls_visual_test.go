//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

// TestVisualBuildAndRunConfigControls captures paired dark (zh-Hans) and light (en-US) headless
// screenshots of the Build tree and Run Configurations controls migrated to Viva native
// DisclosureBase and ButtonBase (#1821), plus the Before Launch disclosure and busy state.
func TestVisualBuildAndRunConfigControls(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("build-tree-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"app/server", "tools/server"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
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
				config.Width, config.Height = 1280, 960
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(root)
			p := h.app.project
			instances := runBrowserInstances()
			instances[0].System.Tasks = []pluginservice.BuildTaskDeclaration{
				{ID: "vet", DisplayName: "Vet verification", Scopes: []string{"project"}, Source: "provider"},
			}
			for i := range instances {
				instances[i].Manifest = buildTestManifest(&instances[i])
			}
			since := p.runConfigs.generation
			h.app.post(func(a *App) {
				setDetected(p, instances)
				p.build.selected = 0
				p.setAllBuildGroups(true)
				a.refreshRunConfigurations(p)
				if !a.chrome.isOpen(catalogIndex[itemBuild]) {
					a.reduceChrome(core.SetChromeOpen(itemBuild, true))
				}
			})
			awaitRunConfigsAfter(t, h, p, since)
			laidOutBuildRows(t, h, p)
			h.settleChain()

			lang := h.app.language()
			collapse := i18n.Shared(lang, "native.collapseSection")
			groupHit := firstNonLabelHit(t, h, collapse+" Engine")
			focusHitByID(t, h, groupHit.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "runconfig-group-arrow-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			var buildHit gfx.Hit
			for _, hit := range h.driver.Snapshot().Hits {
				if !hit.IsLabel && (hit.Label == collapse+" server" || (hit.Label == collapse+" Engine" && hit.Bounds.Y > groupHit.Bounds.Bottom())) {
					buildHit = hit
					break
				}
			}
			if buildHit.ID.IsZero() {
				t.Fatalf("missing Build tree disclosure hit")
			}
			focusHitByID(t, h, buildHit.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "build-group-arrow-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			markHit := firstNonLabelHit(t, h, h.app.text.Build.RunTarget("Vet verification"))
			focusHitByID(t, h, markHit.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "build-run-mark-focused-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("before-launch-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeBeforeLaunchDocument(t, root, "local.yaml",
				beforeLaunchEcho("user:generate", "gen"),
				beforeLaunchEcho("user:app", "app-ran", "user:generate"),
			)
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
				config.Width, config.Height = 1280, 960
				var err error
				session, err = headless.Open(config, nil, headless.Options{Scale: 1})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			h.open(root)
			p := h.app.project
			h.app.post(func(a *App) { a.refreshRunConfigurations(p) })
			awaitStateWithin(t, h, 10*time.Second, "run configurations loaded", func() bool {
				return p.runConfigs.generation > 0 && !p.runConfigs.loading
			})
			d := &p.runConfigs.dialog
			h.app.post(func(a *App) { a.openRunConfigDialog(p, "user:app") })
			var f *runConfigForm
			awaitStateWithin(t, h, 10*time.Second, "app form ready", func() bool {
				if draft := d.drafts["user:app"]; draft != nil {
					f = draft.form
				}
				return f != nil && f.ready() && f.beforeLaunch != nil
			})
			h.settleChain()

			lang := h.app.language()
			title := i18n.Shared(lang, "desktop.runConfig.fieldBeforeLaunch")
			collapseLabel := i18n.Shared(lang, "native.collapseSection") + " " + title
			expandLabel := i18n.Shared(lang, "native.expandSection") + " " + title
			foldHit := scrollRunConfigPaneToHit(t, h, collapseLabel, func() (gfx.Hit, bool) { return h.findPageHit(collapseLabel) }, 220, false)
			focusHitByID(t, h, foldHit.ID)
			h.settleChain()
			active := d.drafts[d.selected].form
			if active == nil || active.beforeLaunch == nil {
				t.Fatalf("active draft %q missing Before Launch form", d.selected)
			}
			if err := session.Screenshot(filepath.Join(out, "before-launch-disclosure-expanded-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.key(gfx.KeySpace)
			h.settleChain()
			if !active.beforeLaunch.collapsed {
				t.Fatalf("Space did not collapse Before Launch section (selected=%q)", d.selected)
			}
			expandHit := h.pageHit(expandLabel)
			focusHitByID(t, h, expandHit.ID)
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "before-launch-disclosure-collapsed-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}

			h.key(gfx.KeySpace)
			h.settleChain()
			h.app.post(func(a *App) { d.saving = true })
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "before-launch-busy-disabled-"+look.theme+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
