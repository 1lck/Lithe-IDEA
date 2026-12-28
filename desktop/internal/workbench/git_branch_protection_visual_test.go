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

// TestVisualGitBranchProtection captures the single-repo Push dialog blocked by branch protection
// and the Branch Delete dialog showing protected branches across dark/light themes and zh-Hans/en-US.
func TestVisualGitBranchProtection(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	looks := []struct{ theme, language string }{
		{"dark", "zh-Hans"},
		{"dark", "en"},
		{"light", "zh-Hans"},
		{"light", "en"},
	}
	for _, look := range looks {
		t.Run("push-blocked-"+look.theme+"-"+look.language, func(t *testing.T) {
			dir := newTestRepository(t)
			bare := filepath.Join(t.TempDir(), "origin.git")
			gitRun(t, dir, "clone", "--bare", dir, bare)
			gitRun(t, dir, "remote", "add", "origin", bare)
			gitRun(t, dir, "push", "-u", "origin", "main")
			gitRun(t, dir, "commit", "-am", "feat: protected commit")

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:                      themeChoice(look.theme),
				Language:                   look.language,
				DisableAutoSave:            true,
				BranchProtectionConfigured: true,
				BranchProtectionRules: []core.BranchProtectionRule{
					{Pattern: "main", BlockForcePush: true, BlockDelete: true, BlockDirectPush: true, Source: core.BranchProtectionSourceLocal},
				},
			}); err != nil {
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
			h.app.openPush(p, surfaceButton)
			h.awaitWithin(reviewTimeout, "push preview", func() bool { return p.review.push.hasPrev && !p.review.push.loading })
			h.settleChain()

			if err := session.Screenshot(filepath.Join(out, "branch-protection-push-blocked-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})

		t.Run("delete-blocked-"+look.theme+"-"+look.language, func(t *testing.T) {
			dir := newTestRepository(t)
			gitRun(t, dir, "branch", "release-1.0")
			gitRun(t, dir, "branch", "scratch")

			prefs := store.At(t.TempDir())
			if err := prefs.Save(settingsFile, settings{
				Theme:                      themeChoice(look.theme),
				Language:                   look.language,
				DisableAutoSave:            true,
				BranchProtectionConfigured: true,
				BranchProtectionRules: []core.BranchProtectionRule{
					{Pattern: "release-*", BlockForcePush: true, BlockDelete: true, Source: core.BranchProtectionSourceLocal},
				},
			}); err != nil {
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
			h.openLog(t, dir)
			h.markLogRefs("release-1.0", "scratch")
			h.clickNamed(h.app.text.Git.DeleteBranch)
			h.settleChain()

			if err := session.Screenshot(filepath.Join(out, "branch-protection-delete-blocked-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
