//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
)

// TestVisualWorkspaceRepositories captures the views of a folder that is no repository itself and
// holds three: the branch popup listing them with one's panel open beside its row, the Git log
// with the color strip of the repository it walks and each repository's own sections in the
// reference pane, the Paths filter's Roots, the repository list behind the name after the filter
// chips, the log of two repositories merged by date, the same log with its root column widened to
// name each run of a repository's commits, the Commit window's groups, the Push Commits
// dialog Commit and Push opens on the three repositories, the branches all three have under the
// repositories of the popup, and the rollback IDEA offers when a checkout of one of them fails in a
// repository after it switched another.
func TestVisualWorkspaceRepositories(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "zh-Hans"}, {"light", "en"}} {
		for _, scene := range []string{"branch-popup", "git-log", "log-roots", "log-choose", "log-merged", "log-root-names", "log-more", "commit-groups", "push-commits", "branch-common", "branch-rollback"} {
			t.Run(scene+"-"+look.theme, func(t *testing.T) {
				// Fixed dates, so the merged log interleaves the two repositories the same way
				// on every run.
				at := func(date string) {
					t.Setenv("GIT_AUTHOR_DATE", date)
					t.Setenv("GIT_COMMITTER_DATE", date)
				}
				at("2026-11-09T09:00:00")
				parent := newWorkspaceFolder(t, "backend", "frontend", "shared")
				frontend, backend := filepath.Join(parent, "frontend"), filepath.Join(parent, "backend")
				commit := func(dir, message, date string) {
					at(date)
					gitRun(t, dir, "commit", "--allow-empty", "-m", message)
				}
				commit(backend, "Add the sign-in form", "2026-11-10T09:30:00")
				commit(backend, "Validate the email field", "2026-11-11T10:15:00")
				commit(backend, "Show the session banner", "2026-11-12T16:40:00")
				gitRun(t, backend, "branch", "feature/login")
				gitRun(t, backend, "branch", "release/1.0")
				gitRun(t, frontend, "branch", "feature/theme")
				gitRun(t, frontend, "switch", "-c", "develop")
				commit(frontend, "Lay out the dashboard", "2026-11-10T14:00:00")
				commit(frontend, "Tune the dark palette", "2026-11-12T11:20:00")
				if scene == "log-root-names" {
					// Runs of more than one commit: backend's three newest, then frontend's two.
					commit(backend, "Expire idle sessions", "2026-11-12T17:30:00")
					commit(backend, "Log failed sign-ins", "2026-11-12T18:05:00")
					commit(frontend, "Polish the chart tooltips", "2026-11-12T12:00:00")
				}
				var kernel Kernel = gitKernel{core.NewClient()}
				if scene == "branch-common" || scene == "branch-rollback" {
					// develop and feature/login are in all three repositories; frontend is on
					// develop, the others on main.
					shared := filepath.Join(parent, "shared")
					gitRun(t, backend, "branch", "develop")
					gitRun(t, shared, "branch", "develop")
					gitRun(t, frontend, "branch", "feature/login")
					gitRun(t, shared, "branch", "feature/login")
				}
				if scene == "branch-rollback" {
					// shared refuses the checkout, as a repository Git cannot switch does, after
					// backend switched.
					kernel = &refusingKernel{gitKernel: &gitKernel{core.NewClient()}, refused: "shared"}
				}
				prefs := store.At(t.TempDir())
				if err := prefs.Save(settingsFile, settings{Theme: themeChoice(look.theme), Language: look.language, DisableAutoSave: true}); err != nil {
					t.Fatal(err)
				}
				var session *headless.Session
				h := newHarnessWithDriver(t, Options{Kernel: kernel, Store: prefs, Languages: []string{look.language}}, func(config app.Config) (*app.Driver, func(), error) {
					config.Width, config.Height = 1200, 760
					var err error
					session, err = headless.Open(config, nil, headless.Options{})
					if err != nil {
						return nil, nil, err
					}
					return session.Driver(), session.Close, nil
				})
				p := h.openWorkspaceFolder(parent)
				switch scene {
				case "branch-popup":
					h.click(center(h.hitLabeled(h.app.text.Title.BranchMenu)))
					label := i18n.SharedFormat(h.app.language(), "desktop.branch.repositoryPanel", map[string]string{"repository": "frontend", "branch": "develop"})
					h.click(center(h.popupHit(label)))
				case "branch-common", "branch-rollback":
					h.openCommonBranches()
					if scene == "branch-rollback" {
						h.click(center(h.branchRow("develop")))
						h.clickNamed(h.app.text.Branch.Checkout)
						h.settleUntil("the rollback dialog", func() bool { return h.app.branch.dialog == branchDialogRollback })
					}
				case "git-log", "log-roots", "log-choose", "log-merged", "log-root-names", "log-more":
					h.app.layout.gitTab = gitTabLog
					if !h.app.chrome.isOpen(catalogIndex[itemGit]) {
						h.click(center(h.button(itemGit)))
					}
					backendID, backendRows, mergedRows := repositoryID(t, p, "backend"), 4, 7
					if scene == "log-root-names" {
						backendRows, mergedRows = 6, 10
					}
					h.settleUntil("backend's history", func() bool {
						return p.logRepoID() == backendID && !p.log.loading && len(p.log.graph.Rows) == backendRows
					})
					h.relayLogBar()
					switch scene {
					case "log-roots":
						h.click(center(h.hitLabeled(h.app.text.Git.FilterPaths)))
					case "log-choose":
						h.click(center(h.hitLabeled(h.app.text.Git.Repositories.Choose)))
					case "log-merged", "log-root-names":
						choose := h.app.text.Git.Repositories.Choose
						h.click(center(h.hitLabeled(choose)))
						label := i18n.SharedFormat(h.app.language(), "desktop.nested.rootToggle", map[string]string{"name": "frontend"})
						h.click(center(h.hitLabeled(label)))
						h.settleUntil("backend's and frontend's histories in one list", func() bool {
							return p.walksSeveral() && !p.log.loading && len(p.log.graph.Rows) == mergedRows
						})
						h.click(center(h.hitLabeled(choose)))
						if p.log.popover != logPopoverNone {
							t.Fatalf("popover %v after clicking the repository name again", p.log.popover)
						}
						h.relayLogBar()
						if scene == "log-root-names" {
							h.click(center(h.hitLabeled(i18n.SharedFormat(h.app.language(), "desktop.git.graph.showRootNames", map[string]string{"name": "backend"}))))
							if !p.log.rootNames {
								t.Fatal("a click on backend's strip does not widen the root column")
							}
						}
					case "log-more":
						h.click(center(h.hitLabeled(i18n.Shared(h.app.language(), "git.log.toolbar.moreActions"))))
					}
				case "commit-groups":
					h.click(center(h.button(itemCommit)))
				case "push-commits":
					// backend's remote lacks its last commits, frontend publishes a new branch,
					// and shared has no remote.
					remotes := t.TempDir()
					for _, name := range []string{"backend", "frontend"} {
						gitRun(t, remotes, "init", "--bare", filepath.Join(remotes, name+".git"))
						gitRun(t, filepath.Join(parent, name), "remote", "add", "origin", filepath.Join(remotes, name+".git"))
					}
					at("2026-11-13T09:10:00")
					if err := os.MkdirAll(filepath.Join(backend, "api"), 0o755); err != nil {
						t.Fatal(err)
					}
					for _, name := range []string{"session.go", "session_test.go", "routes.go"} {
						if err := os.WriteFile(filepath.Join(backend, "api", name), []byte("package api\n"), 0o600); err != nil {
							t.Fatal(err)
						}
					}
					gitRun(t, backend, "add", "api")
					gitRun(t, backend, "commit", "-m", "Wire the session API")
					gitRun(t, backend, "push", "-q", "origin", "HEAD~3:refs/heads/main")
					gitRun(t, backend, "fetch", "-q", "origin")
					gitRun(t, backend, "branch", "-q", "--set-upstream-to", "origin/main", "main")
					gitRun(t, frontend, "push", "-q", "origin", "main")
					bindings := []core.WorkspaceCommitRepository{
						{ID: "backend", Root: backend}, {ID: "frontend", Root: frontend}, {ID: "shared", Root: filepath.Join(parent, "shared")},
					}
					h.app.openWorkspacePush(p, bindings, nil, nil, surfaceButton)
					s := &p.review.workspacePush
					h.settleUntil("the push review and the selected commit's files", func() bool {
						return s.reviewed && !s.loading && s.fileState == logFilesReady
					})
				}
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "workspace-"+scene+"-"+look.theme+".png")); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
