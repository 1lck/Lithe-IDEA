//go:build vivahead && lithevisual

package settingswindow

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/headless"
)

// TestVisualGitBranchProtection captures the Git page's Branch Protection card with global rules
// and a per-repository override in dark/light themes and zh-Hans/en-US locales.
func TestVisualGitBranchProtection(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	repos := []GitBranchProtectionRepo{
		{Key: "/work/alpha", Name: "alpha"},
		{Key: "/work/services/beta", Name: "beta", Path: "services/beta"},
	}
	looks := []struct {
		theme    string
		language i18n.Language
	}{
		{"dark", i18n.Chinese},
		{"dark", i18n.English},
		{"light", i18n.Chinese},
		{"light", i18n.English},
	}
	for _, look := range looks {
		t.Run(look.theme+"-"+string(look.language.Code()), func(t *testing.T) {
			language := look.language
			w := newWindow(NewController(Options{
				Language:              func() i18n.Language { return language },
				BranchProtectionRepos: func() []GitBranchProtectionRepo { return repos },
			}), Values{
				Language:                   language.Code(),
				Theme:                      look.theme,
				BranchProtectionConfigured: true,
				BranchProtectionRules: []core.BranchProtectionRule{
					{Pattern: "main", BlockForcePush: true, BlockDelete: true, Source: core.BranchProtectionSourceLocal},
					{Pattern: "release/*", BlockForcePush: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
				},
				BranchProtectionRepoOverrides: map[string][]core.BranchProtectionRule{
					"/work/services/beta": {
						{Pattern: "prod/**", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
					},
				},
			})
			w.sess.page = pageGit
			w.sess.open[pageAppearance] = false
			w.sess.open[pageVersionControl] = true
			config := w.config()
			config.Width, config.Height = 1120, 1180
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
			if err := session.Screenshot(filepath.Join(out, "git-settings-branch-protection-"+look.theme+"-"+string(language.Code())+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
