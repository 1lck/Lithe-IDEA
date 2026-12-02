//go:build vivahead && lithevisual

package workbench

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/idearecentimport"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualIdeaRecentImport captures the welcome page's import button, the import
// dialog listing two IDEA installations with a skipped note, and the settings gear menu
// offering the import, in both themes and languages.
func TestVisualIdeaRecentImport(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scene := range []struct{ theme, language string }{{"light", "zh-Hans"}, {"dark", "en-US"}} {
		t.Run(scene.theme+"-"+scene.language, func(t *testing.T) {
			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, map[string]string{"theme": scene.theme}); err != nil {
				t.Fatal(err)
			}
			var session *headless.Session
			h := newHarnessWithDriver(t, Options{Kernel: &testKernel{Client: core.NewClient()}, Store: prefs, Languages: []string{scene.language}}, func(config app.Config) (*app.Driver, func(), error) {
				config.Width, config.Height = 1000, 640
				var err error
				session, err = headless.Open(config, nil, headless.Options{})
				if err != nil {
					return nil, nil, err
				}
				return session.Driver(), session.Close, nil
			})
			base := t.TempDir()
			atlas := welcomeRecentDir(t, base, "Atlas")
			notebook := welcomeRecentDir(t, base, "Notebook")
			beacon := welcomeRecentDir(t, base, "Beacon")
			h.seedRecent([]core.RecentProject{{Path: atlas, LastOpenedAt: 2}})
			h.await("the seeded recent list", func() bool { return len(h.app.recent) == 1 })
			h.app.ideaRecentImport.read = func(context.Context) (idearecentimport.Found, error) {
				return idearecentimport.Found{Sources: []idearecentimport.Source{
					{Name: "IntelliJ IDEA 2026.2", Dir: "/config/IntelliJIdea2026.2", Recent: []idearecentimport.Recent{
						{Path: notebook, OpenedAt: 3000},
						{Path: beacon, OpenedAt: 2000},
					}, Skipped: 1},
					{Name: "IntelliJ IDEA Community 2025.1", Dir: "/config/IdeaIC2025.1", Recent: []idearecentimport.Recent{
						{Path: atlas, OpenedAt: 1000},
					}},
				}}, nil
			}
			h.settle()
			save := func(name string) {
				t.Helper()
				if err := session.Screenshot(filepath.Join(out, "idea-recent-import-"+name+"-"+scene.theme+"-"+scene.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			save("welcome")
			h.clickNamed(i18n.Shared(h.app.language(), "desktop.ideaRecentImport.welcome"))
			h.await("the import dialog", func() bool { return h.app.ideaRecentImport.open })
			h.settle()
			save("dialog")
			h.clickNamed(i18n.Shared(h.app.language(), "desktop.git.cancel"))
			h.settle()
			h.open(t.TempDir())
			h.openGearMenu()
			save("gear-menu")
		})
	}
}
