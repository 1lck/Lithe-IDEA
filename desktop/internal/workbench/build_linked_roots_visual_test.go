//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

// TestVisualBuildLinkedRoots captures the Project tree single & batch context menus, the Build
// window toolbar '+' button & group context menu, the Editor unlinked-file banner, and the Build
// Options Linked Projects section in dark/light themes and Simplified Chinese/English.
func TestVisualBuildLinkedRoots(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"dark", "light"} {
		for _, language := range []string{"zh-Hans", "en-US"} {
			name := theme + "-" + language
			t.Run(name, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, map[string]string{"theme": theme}); err != nil {
					t.Fatal(err)
				}
				pluginRoot := t.TempDir()
				installed := filepath.Join(pluginRoot, "dev.lithe.test.linked-roots", "1.0.0")
				if err := os.MkdirAll(installed, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(installed, "plugin.json"), []byte(linkedRootsManifest), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := pluginstate.New(prefs).SetEnabled("dev.lithe.test.linked-roots", true); err != nil {
					t.Fatal(err)
				}
				root := t.TempDir()
				writeTreeFiles(t, root,
					"fixture.build",
					"nested/sub/fixture.build",
					"nested/sub2/fixture.build",
					"nested/stale/fixture.build",
					"nested/team-only/fixture.build",
				)
				if err := os.MkdirAll(filepath.Join(root, ".lithe", "build"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(root, ".lithe", "build", "options.json"), []byte(`{"version":1,"systems":{},"linkedRoots":{"fixture-linked":["nested/team-only"]}}`), 0o600); err != nil {
					t.Fatal(err)
				}

				var session *headless.Session
				h := newHarnessWithDriver(t, Options{
					Kernel:       &testKernel{Client: core.NewClient()},
					PluginKernel: &testKernel{Client: core.NewClient()},
					PluginRoot:   pluginRoot,
					Store:        prefs,
					Languages:    []string{language},
				}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1280, 800
					var err error
					session, err = headless.Open(config, nil, headless.Options{Scale: 1})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.open(root)
				p := h.app.project
				if p == nil {
					t.Fatal("the project did not open")
				}
				awaitDocumentState(t, h, func() bool { return p.tree.root != nil && p.tree.root.listed })
				h.awaitBuildDetection(p)
				expandProjectTreeFolders(t, h, p, "nested", "nested/sub", "nested/sub2")

				// 1. Editor top banner on unlinked marker file.
				h.app.post(func(a *App) {
					a.openFile(p, filepath.Join(root, "nested", "sub", "fixture.build"))
				})
				awaitDocumentState(t, h, func() bool { return len(p.docs.list) == 1 })
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "linked-roots-editor-banner-"+name+".png")); err != nil {
					t.Fatal(err)
				}

				// 2. Project tree batch context menu ("Add 2 <System> Projects").
				h.app.post(func(a *App) {
					a.treeModifiedClick(p, p.tree.find("nested/sub/fixture.build"), ui.Primary)
					a.treeModifiedClick(p, p.tree.find("nested/sub2/fixture.build"), ui.Primary)
				})
				awaitDocumentState(t, h, func() bool { return len(p.tree.batchTargets()) == 2 })
				h.settle()
				addBatchLabel := i18n.SharedFormat(h.app.language(), "desktop.build.addProjectsBatch", map[string]string{"count": "2", "name": "Fixture Build"})
				rightClickProjectTreePath(t, h, p, "nested/sub/fixture.build")
				if !h.hasPopupItem(addBatchLabel) {
					t.Fatalf("project tree batch menu missing %q", addBatchLabel)
				}
				if err := session.Screenshot(filepath.Join(out, "linked-roots-tree-batch-menu-"+name+".png")); err != nil {
					t.Fatal(err)
				}

				// Apply batch add and add a stale root for the Build Options dialog check.
				h.click(center(h.popupHit(addBatchLabel)))
				awaitStateWithin(t, h, 10*time.Second, "batch linked roots to appear in Build window", func() bool {
					return !p.build.loading && !p.build.optionSaving && len(p.build.instances) >= 3
				})
				h.settle()

				// 3. Build window toolbar '+' + linked group context menu ("Unlink <System> Project").
				unlinkLabel := i18n.SharedFormat(h.app.language(), "desktop.build.unlinkProject", map[string]string{"name": "Fixture Build"})
				detailBounds := h.labelBounds("nested/sub")
				if detailBounds.Width == 0 || detailBounds.Height == 0 {
					t.Fatal("linked instance detail label nested/sub not visible in Build window")
				}
				h.rightClickAt(detailBounds)
				if !h.hasPopupItem(unlinkLabel) {
					t.Fatalf("build group context menu missing %q", unlinkLabel)
				}
				if err := session.Screenshot(filepath.Join(out, "linked-roots-build-menu-"+name+".png")); err != nil {
					t.Fatal(err)
				}

				// 4. Build Options dialog showing Linked Projects section (local active, local missing, team).
				h.key(gfx.KeyEscape) // close popup before linking stale root
				h.settle()
				h.app.post(func(a *App) {
					a.editBuildLinkedRoot(p, "fixture-linked", "Fixture Build", "nested/stale", core.BuildLinkedRootsActionLink)
				})
				awaitStateWithin(t, h, 10*time.Second, "stale root linked", func() bool {
					return !p.build.loading && !p.build.optionSaving && len(p.build.instances) == 5
				})
				if err := os.RemoveAll(filepath.Join(root, "nested", "stale")); err != nil {
					t.Fatal(err)
				}
				h.app.post(func(a *App) { a.reloadBuildSystems(p) })
				h.awaitBuildDetection(p)
				h.settle()
				h.clickNamed(h.shared("desktop.build.ignoredPaths"))
				awaitStateWithin(t, h, 5*time.Second, "build options dialog loaded", func() bool {
					return p.build.options.open && p.build.options.ignored.loaded
				})
				h.settle()
				if err := session.Screenshot(filepath.Join(out, "linked-roots-options-dialog-"+name+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
