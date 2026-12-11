//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitAutoUpdateRejectedPushSwitch captures the Git page's workspace card with the switch
// that updates a rejected push without asking, turned on, and its ⓘ help showing.
func TestVisualGitAutoUpdateRejectedPushSwitch(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"dark", i18n.English}, {"light", i18n.Chinese}, {"light", i18n.English}}
	for _, look := range looks {
		t.Run(look.theme+"-"+string(look.language.Code()), func(t *testing.T) {
			language := look.language
			w := newWindow(NewController(Options{Language: func() i18n.Language { return language }}),
				Values{Language: language.Code(), Theme: look.theme, AutoUpdateRejectedPush: true})
			w.sess.page = pageGit
			w.sess.open[pageAppearance] = false
			w.sess.open[pageVersionControl] = true
			config := w.config()
			config.Width, config.Height = 1120, 760
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			trigger := d.hintHit(i18n.Shared(language, "desktop.git.settings.autoUpdateRejectedPushHelp"))
			if err := d.driver.Move(trigger.Bounds.X+trigger.Bounds.Width/2, trigger.Bounds.Y+trigger.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "git-settings-auto-update-"+look.theme+"-"+string(language.Code())+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
