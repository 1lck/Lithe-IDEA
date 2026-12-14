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

// TestVisualGitRemotes captures the Manage Remotes dialog: the list of remotes, the edit form
// with two fetch URLs, a push URL and a failed connection test, a refused add with Git's
// reason, and the removal confirmation.
func TestVisualGitRemotes(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []string{"list", "edit", "refused", "remove"} {
			t.Run(scene+"-"+look.theme, func(t *testing.T) {
				dir := newTestRepository(t)
				gitRun(t, dir, "remote", "add", "origin", "git@github.com:example/lithe-demo.git")
				gitRun(t, dir, "remote", "add", "upstream", "https://github.com/example-org/lithe-demo.git")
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
				s := &p.remotes
				settled := func() {
					h.await("the dialog settles", func() bool { return !s.loading && !s.running })
					h.settleChain()
				}
				h.app.openGitRemotes(p, surfacePalette)
				settled()
				switch scene {
				case "edit":
					h.app.openGitRemoteForm(p, gitRemoteEditForm)
					s.addGitRemoteURL(false)
					s.urls[1].field.SetText("https://gitee.com/example/lithe-demo.git")
					s.addGitRemoteURL(true)
					s.pushURLs[0].field.SetText(filepath.Join(t.TempDir(), "missing.git"))
					h.app.testGitRemoteURL(p, s.pushURLs[0])
					h.await("the connection test", func() bool { return !s.pushURLs[0].testing })
				case "refused":
					h.app.openGitRemoteForm(p, gitRemoteAddForm)
					s.name.SetText("upstream")
					s.urls[0].field.SetText("https://example.com/mirror.git")
					h.app.submitGitRemoteForm(p)
					settled()
				case "remove":
					s.selected = 1
					h.app.openGitRemoteForm(p, gitRemoteRemoveForm)
				}
				// The forms were opened outside a frame; paint them.
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "git-remotes-"+scene+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
