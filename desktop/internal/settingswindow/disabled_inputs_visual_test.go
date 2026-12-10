//go:build vivahead && lithevisual

package settingswindow

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitIdentityBusyDisabledInputs captures paired idle and busy-saving frames of the
// Version Control -> Git settings page (#1821 Item 1) across dark Chinese and light English.
func TestVisualGitIdentityBusyDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		theme    string
		language i18n.Language
	}{
		{name: "dark", theme: "dark", language: i18n.Chinese},
		{name: "light", theme: "light", language: i18n.English},
	} {
		t.Run(tc.name, func(t *testing.T) {
			language := tc.language
			src := newBlockingGitIdentitySource(t, &fakeGitIdentitySource{
				isRepo:       true,
				globalName:   strPtr("Yao Jingxi"),
				globalEmail:  strPtr("yao@lithe.dev"),
				localFile:    "/Users/dev/Lithe-IDEA/.git/config",
				globalFile:   "/Users/dev/.gitconfig",
				localGpgSign: strPtr("false"),
			})
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return tc.theme == "dark" },
				ProbeGitExecutable: func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
					return core.GitExecutableInfo{
						Executable: strPtr("/opt/homebrew/bin/git"),
						Version:    strPtr("git version 2.49.0"),
					}, nil
				},
				SetGitExecutable: func(string) {},
				GitIdentity:      src,
			}), Values{Language: language.Code(), Theme: tc.theme})
			w.sess.page = pageGit
			w.sess.open[pageAppearance] = false
			w.sess.open[pageVersionControl] = true
			config := w.config()
			config.Width, config.Height = 1120, 980
			session, err := headless.Open(config, nil, headless.Options{})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(session.Close)
			d := &windowDriver{t: t, w: w, driver: session.Driver()}
			waitGitIdentity(t, d, func() bool {
				return w.gitIdentity.ready && !w.gitIdentity.busy && w.gitExecutable.ready && !w.gitExecutable.busy
			})
			nameHit := d.hit(i18n.Shared(language, "desktop.git.settings.identityName"))
			d.clickHit(nameHit)
			d.typeText(" Local")
			w.inv.Invalidate()
			d.pump()
			if got := d.driver.Snapshot().Focused; got != nameHit.ID {
				t.Fatalf("git identity idle focused ID = %v, want %v", got, nameHit.ID)
			}
			if err := session.Screenshot(filepath.Join(out, "git-identity-idle-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}

			// Trigger the write while the name field holds focus so the busy screenshot shows
			// both dimmed inputs and the focus ring + caret disappearing together.
			src.blockWrites.Store(true)
			w.startGitIdentityWrite(core.GitIdentityName, strPtr(w.gitIdentity.name.Text()), w.gitIdentity.state.ConfiguredName)
			w.inv.Invalidate()
			d.pump()
			src.AwaitWriteStarted(t)
			w.inv.Invalidate()
			d.pump()
			if !w.gitIdentity.busy {
				t.Fatal("git identity state did not enter busy state while saving")
			}
			if err := session.Screenshot(filepath.Join(out, "git-identity-busy-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
			src.Release()
			waitGitIdentity(t, d, func() bool { return !w.gitIdentity.busy })
		})
	}
}
