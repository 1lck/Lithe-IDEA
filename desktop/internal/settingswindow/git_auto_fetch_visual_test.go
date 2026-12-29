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

// TestVisualGitAutoFetch captures the Git page's Background Fetch card with the switch on, the
// interval at Core's default.
func TestVisualGitAutoFetch(t *testing.T) {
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
				Values{Language: language.Code(), Theme: look.theme, GitAutoFetch: true,
					GitAutoFetchDefault: 300, GitAutoFetchChoices: []int{60, 180, 300, 600, 900, 1800, 3600}})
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
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "git-settings-auto-fetch-"+look.theme+"-"+string(language.Code())+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestVisualGitAutoFetchPerRepo captures the Background Fetch card with per-repository switches:
// one enabled, one disabled with a disambiguating path, and one paused on authentication.
func TestVisualGitAutoFetchPerRepo(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	repos := []GitAutoFetchRepo{
		{Key: "/work/alpha", Name: "alpha"},
		{Key: "/work/services/beta", Name: "beta", Path: "services/beta"},
		{Key: "/work/private-core", Name: "private-core", Path: "libs/private-core", AuthPaused: true},
	}
	looks := []struct {
		theme    string
		language i18n.Language
	}{{"dark", i18n.Chinese}, {"dark", i18n.English}, {"light", i18n.Chinese}, {"light", i18n.English}}
	for _, look := range looks {
		t.Run(look.theme+"-"+string(look.language.Code()), func(t *testing.T) {
			language := look.language
			w := newWindow(NewController(Options{
				Language:          func() i18n.Language { return language },
				GitAutoFetchRepos: func() []GitAutoFetchRepo { return repos },
			}), Values{
				Language:                  language.Code(),
				Theme:                     look.theme,
				GitAutoFetch:              true,
				GitAutoFetchDefault:       300,
				GitAutoFetchChoices:       []int{60, 180, 300, 600, 900, 1800, 3600},
				GitAutoFetchDisabledRepos: []string{"/work/services/beta"},
			})
			w.sess.page = pageGit
			w.sess.open[pageAppearance] = false
			w.sess.open[pageVersionControl] = true
			config := w.config()
			config.Width, config.Height = 1120, 960
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			d.pump()
			if err := session.Advance(time.Second); err != nil {
				t.Fatal(err)
			}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "git-settings-auto-fetch-per-repo-"+look.theme+"-"+string(language.Code())+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
