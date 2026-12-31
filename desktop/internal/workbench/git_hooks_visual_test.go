//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitHooks captures the Git Hooks management modal in both default (editable)
// and custom core.hooksPath (read-only) states across dark/zh-Hans and light/en themes.
func TestVisualGitHooks(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []string{"default", "readonly"} {
			t.Run(scene+"-"+look.theme, func(t *testing.T) {
				dir := newTestRepository(t)
				if scene == "default" {
					hooksDir := filepath.Join(dir, ".git", "hooks")
					if err := os.MkdirAll(hooksDir, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(hooksDir, "pre-commit"), []byte("#!/bin/sh\necho lint\n"), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(hooksDir, "commit-msg.lithe-disabled"), []byte("#!/bin/sh\necho msg\n"), 0o644); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(hooksDir, "pre-push.sample"), []byte("#!/bin/sh\nexit 0\n"), 0o644); err != nil {
						t.Fatal(err)
					}
				} else {
					huskyDir := filepath.Join(dir, ".husky")
					if err := os.MkdirAll(huskyDir, 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(huskyDir, "pre-commit"), []byte("#!/bin/sh\nnpm test\n"), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(huskyDir, "pre-push"), []byte("#!/bin/sh\nnpm run build\n"), 0o755); err != nil {
						t.Fatal(err)
					}
					gitRun(t, dir, "config", "core.hooksPath", ".husky")
				}
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: gitKernel{core.NewClient()}, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 760
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				p := h.openCommit(dir)
				s := &p.hooks
				h.app.openGitHooks(p, surfacePalette)
				h.await("hooks loaded", func() bool { return s.hasSnap && !s.loading })
				if len(s.snapshot.Hooks) > 0 {
					s.selected = 0
				}
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "git-hooks-"+scene+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
