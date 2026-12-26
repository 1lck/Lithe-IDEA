//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editorview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

func TestVisualOpenFilesSearch(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, language := range []string{"zh-Hans", "en"} {
		for _, theme := range []string{"dark", "light"} {
			t.Run(language+"-"+theme, func(t *testing.T) {
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				root := t.TempDir()
				extDir := t.TempDir()
				projFile := filepath.Join(root, "src", "service.go")
				extFile := filepath.Join(extDir, "notes.md")
				if err := os.MkdirAll(filepath.Dir(projFile), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(projFile, []byte("package service\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(extFile, []byte("# Notes\nFollow up batchToken review\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1440, 900
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				h.app.searchView.delay = 0
				h.open(root)
				p := h.app.project

				h.app.openFile(p, projFile)
				h.await("project file opened", func() bool { return p.docs.byPath(projFile) != nil })
				if !p.docs.byPath(projFile).view.ApplyEdit(editorview.Edit{
					StartLine: 0, StartColumn: 0, EndLine: 1, EndColumn: 0,
					Text: "package service\n\n// batchToken unsaved buffer match\nfunc handle() {}\n",
				}, true) {
					t.Fatal("failed to edit project doc")
				}
				h.app.openFile(p, extFile)
				h.await("external file opened", func() bool { return p.docs.byPath(extFile) != nil })
				h.app.newScratch(p)
				for _, doc := range p.docs.list {
					if doc.scratch {
						if !doc.view.ApplyEdit(editorview.Edit{Text: "scratch draft batchToken note\n"}, true) {
							t.Fatal("failed to edit scratch doc")
						}
					}
				}

				h.app.openFindInFiles(p, false)
				h.app.searchView.scopeMode = "openFiles"
				h.app.searchView.query.SetText("batchToken")
				h.settleChain()
				h.await("visual openFiles search", func() bool {
					return !p.search.loading && len(p.search.matches) == 3 && len(p.search.presentation.Rows) == 6 && p.search.counts != nil
				})
				h.app.invalidator.Invalidate()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "search-open-files-"+language+"-"+theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func TestVisualSearchEmptyScope(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		mode string
		key  string
	}{
		{mode: "openFiles", key: "desktop.search.noOpenFiles"},
		{mode: "module", key: "desktop.search.noModules"},
	} {
		for _, language := range []string{"zh-Hans", "en"} {
			for _, theme := range []string{"dark", "light"} {
				t.Run(tc.mode+"-"+language+"-"+theme, func(t *testing.T) {
					prefs := store.At(t.TempDir())
					if err := prefs.Save(settingsFile, settings{Theme: themeChoice(theme), Language: language, DisableAutoSave: true}); err != nil {
						t.Fatal(err)
					}
					root := t.TempDir()
					var session *headless.Session
					h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{language}}, func(config app.Config) (*app.Driver, func(), error) {
						config.Width, config.Height = 1440, 900
						var err error
						session, err = headless.Open(config, nil, headless.Options{})
						if err != nil {
							return nil, nil, err
						}
						return session.Driver(), session.Close, nil
					})
					h.app.searchView.delay = 0
					h.open(root)
					p := h.app.project
					h.app.openFindInFiles(p, false)
					h.app.searchView.scopeMode = tc.mode
					h.app.searchView.query.SetText("needle")
					h.settleChain()
					want := i18n.Shared(h.app.language(), tc.key)
					h.await(tc.key+" shown", func() bool { return h.shows(want) })
					if projectHint := i18n.Shared(h.app.language(), "native.searchAcrossTheProject"); h.shows(projectHint) {
						t.Fatalf("empty scope %s must not show %q", tc.mode, projectHint)
					}
					h.app.invalidator.Invalidate()
					h.settleChain()
					if err := session.Screenshot(filepath.Join(out, "search-empty-"+tc.mode+"-"+language+"-"+theme+".png")); err != nil {
						t.Fatal(err)
					}
				})
			}
		}
	}
}
