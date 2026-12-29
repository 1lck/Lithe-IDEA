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

// TestVisualGitReflog captures the Reflog dialog: every entry with the commits lost to a reset
// and an amend marked and one chosen, and the same list filtered to the lost commits.
func TestVisualGitReflog(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []string{"all", "lost"} {
			t.Run(scene+"-"+look.theme, func(t *testing.T) {
				dir := newTestRepository(t)
				gitRun(t, dir, "checkout", "--", "changed.txt")
				commitFile(t, dir, "parser.txt", "Parse nested generics")
				commitFile(t, dir, "cache.txt", "Cache the index between builds")
				gitRun(t, dir, "reset", "-q", "--hard", "HEAD~1")
				commitFile(t, dir, "docs.txt", "Document the build cache")
				gitRun(t, dir, "commit", "-q", "--amend", "-m", "Document the build cache and its limits")
				gitRun(t, dir, "checkout", "-q", "-b", "feature/search")
				commitFile(t, dir, "search.txt", "Search symbols across modules")
				gitRun(t, dir, "checkout", "-q", "main")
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
				s := &p.reflog
				h.app.openGitReflog(p, surfacePalette)
				h.await("the reflog read", func() bool { return !s.loading })
				for i, entry := range s.reflog.Entries {
					if !entry.Referenced {
						s.selected = i
						break
					}
				}
				s.lostOnly = scene == "lost"
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "git-reflog-"+scene+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
