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

// TestVisualGitSettingsPage captures the Version Control -> Git settings page in dark Chinese
// and light English across both SSH signing (with Auto-detected Git + Test result) and GPG
// signing (with custom Git executable + Auto-detect reset button).
func TestVisualGitSettingsPage(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name          string
		theme         string
		language      i18n.Language
		customGit     string
		runTestProbe  bool
		signingFormat string
		signingKey    string
	}{
		{
			name:          "ssh-dark-zh",
			theme:         "dark",
			language:      i18n.Chinese,
			runTestProbe:  true,
			signingFormat: "ssh",
			signingKey:    "/Users/dev/.ssh/id_ed25519.pub",
		},
		{
			name:          "ssh-light-en",
			theme:         "light",
			language:      i18n.English,
			runTestProbe:  true,
			signingFormat: "ssh",
			signingKey:    "/Users/dev/.ssh/id_ed25519.pub",
		},
		{
			name:          "gpg-dark-zh",
			theme:         "dark",
			language:      i18n.Chinese,
			customGit:     "/opt/homebrew/bin/git",
			signingFormat: "openpgp",
			signingKey:    "4F92A81E0C7B1234",
		},
		{
			name:          "gpg-light-en",
			theme:         "light",
			language:      i18n.English,
			customGit:     "/opt/homebrew/bin/git",
			signingFormat: "openpgp",
			signingKey:    "4F92A81E0C7B1234",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			language := tc.language
			src := &fakeGitIdentitySource{
				isRepo:          true,
				localName:       strPtr("Yao Jingxi"),
				globalName:      strPtr("Yao Jingxi"),
				globalEmail:     strPtr("yao@lithe.dev"),
				localGpgSign:    strPtr("true"),
				globalGpgFormat: strPtr(tc.signingFormat),
				localSigningKey: strPtr(tc.signingKey),
				availableSigningKeys: []core.GitSigningKeyCandidate{
					{Format: "openpgp", KeyID: "4F92A81E0C7B1234", Label: "4F92A81E0C7B1234 · Yao Jingxi <yao@lithe.dev>"},
					{Format: "ssh", KeyID: "/Users/dev/.ssh/id_ed25519.pub", Label: "id_ed25519.pub · yao@lithe.dev"},
				},
				localFile:  "/Users/dev/Lithe-IDEA/.git/config",
				globalFile: "/Users/dev/.gitconfig",
			}
			w := newWindow(NewController(Options{
				Text:           func() *i18n.Messages { return i18n.For(language) },
				Language:       func() i18n.Language { return language },
				SystemLanguage: language,
				SystemDark:     func() bool { return tc.theme == "dark" },
				ProbeGitExecutable: func(_ context.Context, candidate string) (core.GitExecutableInfo, error) {
					path := candidate
					if path == "" {
						path = "/opt/homebrew/bin/git"
					}
					return core.GitExecutableInfo{
						Executable: strPtr(path),
						Version:    strPtr("git version 2.49.0"),
					}, nil
				},
				SetGitExecutable: func(string) {},
				GitIdentity:      src,
				GitHub: &GitHubAccount{
					Snapshot: func() GitHubState {
						return GitHubState{Available: true, Connected: true, Login: "yaoyao"}
					},
				},
			}), Values{Language: language.Code(), Theme: tc.theme, GitExecutable: tc.customGit})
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
			if tc.runTestProbe {
				w.startGitExecutableProbe("/opt/homebrew/bin/git", true)
				waitGitIdentity(t, d, func() bool { return !w.gitExecutable.busy })
			}
			d.pump()
			if err := session.Screenshot(filepath.Join(out, "git-settings-"+tc.name+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
