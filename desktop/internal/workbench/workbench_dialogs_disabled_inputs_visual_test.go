//go:build vivahead && lithevisual

package workbench

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

type visualDialogLook struct {
	theme    string
	language string
}

var visualDialogLooks = []visualDialogLook{
	{theme: "dark", language: "zh-Hans"},
	{theme: "light", language: "en"},
}

func newVisualDialogHarness(t *testing.T, kernel Kernel, look visualDialogLook) (*harness, *headless.Session) {
	t.Helper()
	prefs := store.At(t.TempDir())
	if err := prefs.Save(settingsFile, settings{
		Theme:           themeChoice(look.theme),
		Language:        look.language,
		DisableAutoSave: true,
	}); err != nil {
		t.Fatal(err)
	}
	var session *headless.Session
	h := newHarnessWithDriver(t, Options{
		Kernel:    kernel,
		Store:     prefs,
		Languages: []string{look.language},
	}, func(config app.Config) (*app.Driver, func(), error) {
		config.Width, config.Height = 1200, 760
		var err error
		session, err = headless.Open(config, nil, headless.Options{Scale: 1})
		if err != nil {
			return nil, nil, err
		}
		return session.Driver(), session.Close, nil
	})
	return h, session
}

func captureDialogPair(t *testing.T, out, prefix, theme string, session *headless.Session, enterBusy func(), waitSettled func()) {
	t.Helper()
	if err := session.Screenshot(filepath.Join(out, prefix+"-idle-"+theme+".png")); err != nil {
		t.Fatal(err)
	}
	enterBusy()
	if err := session.Screenshot(filepath.Join(out, prefix+"-busy-"+theme+".png")); err != nil {
		t.Fatal(err)
	}
	waitSettled()
}

// TestVisualWorkbenchDialogsDisabledInputs captures paired idle and busy states for the tag,
// git remote, local history, and GitHub repository toolbar inputs in dark zh-Hans and light en.
func TestVisualWorkbenchDialogsDisabledInputs(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}

	for _, look := range visualDialogLooks {
		t.Run("branch-tag-create-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			gate := newBlockingGate(t)
			kernel := &blockingBranchWriteKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				gate:      gate,
				err:       errors.New("create tag blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openBranches(dir)
			h.app.post(func(a *App) { a.beginCreateTag(p) })
			h.settle()

			lang := h.app.language()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.tags.name")).Bounds))
			if err := h.driver.Type("v1.0.0"); err != nil {
				t.Fatal(err)
			}
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.tags.annotated")).Bounds))
			h.settle()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.tags.message")).Bounds))
			if err := h.driver.Type("Release candidate"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "branch-tag-create", look.theme, session, func() {
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.tags.create")).Bounds))
				gate.AwaitStarted(t, "GitCreateTag")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("tag settled", func() bool { return !h.app.branch.busy })
			})
		})

		t.Run("git-remote-add-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			gate := newBlockingGate(t)
			kernel := &blockingGitRemoteKernel{
				testKernel: conflictTestKernel(dir),
				addGate:    gate,
				err:        errors.New("add remote blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openCommit(dir)
			h.app.post(func(a *App) { a.openGitRemotes(p, surfacePalette) })
			h.await("remotes loaded", func() bool { return !p.remotes.loading && p.remotes.open })
			h.app.post(func(a *App) {
				a.openGitRemoteForm(p, gitRemoteAddForm)
				p.remotes.name.SetText("")
			})
			h.settle()

			lang := h.app.language()
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.gitRemotes.name")).Bounds))
			if err := h.driver.Type("upstream"); err != nil {
				t.Fatal(err)
			}
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.gitRemotes.url")).Bounds))
			if err := h.driver.Type("https://example.com/repo.git"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "git-remote-add", look.theme, session, func() {
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "ui.save")).Bounds))
				gate.AwaitStarted(t, "GitAddRemote")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("remote settled", func() bool { return !p.remotes.running })
				h.app.post(func(a *App) { a.closeGitRemotes(p) })
			})
		})

		t.Run("local-history-rename-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "a.txt")
			if err := os.WriteFile(path, []byte("package main\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			gate := newBlockingGate(t)
			kernel := &blockingLocalHistoryRenameKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				gate:       gate,
				err:        errors.New("rename blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			h.open(root)
			p := h.app.project
			h.app.post(func(a *App) {
				a.recordLocalHistory(p, path, "manual", historyTexts{after: []byte("package main\n")}, historyByUser)
			})
			h.settleChain()
			h.app.post(func(a *App) { a.openLocalHistory(p, path) })
			h.await("history loaded", func() bool { return !p.history.loading && len(p.history.entries) == 1 && p.history.ready })
			h.settle()

			h.sendClick(center(localHistoryRenameFieldHit(t, h).Bounds))
			if err := h.driver.Type("Pre-busy"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "local-history-rename", look.theme, session, func() {
				h.sendClick(center(localHistoryRenameButton(h).Bounds))
				gate.AwaitStarted(t, "RenameHistory")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("history settled", func() bool { return !p.history.busy })
				h.app.post(func(a *App) { a.closeLocalHistory(p) })
			})
		})

		t.Run("github-repo-toolbar-"+look.theme, func(t *testing.T) {
			dir := t.TempDir()
			gate := newBlockingGate(t)
			kernel := &blockingGitHubParseKernel{
				testKernel: &testKernel{Client: core.NewClient()},
				gate:       gate,
				err:        errors.New("parse remote blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			h.open(dir)
			client := &pullRequestClientStub{}
			h.app.github.mu.Lock()
			h.app.github.client, h.app.github.token = client, "fixture-token"
			h.app.github.mu.Unlock()
			p := h.app.project
			h.app.post(func(a *App) {
				a.pullRequests = pullRequestState{
					open: true, owner: p, root: dir,
					repo: &core.GitHubRepo{Owner: "fixture", Name: "workspace"}, filter: "open",
					loaded: true,
				}
				a.layout.bottom = 600
				a.reduceChrome(core.SetChromeOpen(itemGitHub, true))
				a.invalidator.Invalidate()
			})
			h.settleChain()

			lang := h.app.language()
			h.clickNamed(i18n.Shared(lang, "desktop.github.repository.add"))
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "desktop.github.repository.input")).Bounds))
			if err := h.driver.Type("org/repo"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "github-repo-toolbar", look.theme, session, func() {
				if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
					t.Fatal(err)
				}
				gate.AwaitStarted(t, "GitHubParseRemote")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("repo parse settled", func() bool {
					return h.app.pullRequests.repositoryForm != nil && !h.app.pullRequests.repositoryForm.busy
				})
			})
		})

		t.Run("changelist-create-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			gate := newBlockingGate(t)
			kernel := &blockingChangeListKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				gate:      gate,
				err:       errors.New("create changelist blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			p := h.openCommit(dir)
			h.settleChain()
			lang := h.app.language()
			h.clickNamed(i18n.Shared(lang, "native.newChangeList"))
			h.sendClick(center(h.pageHit(i18n.Shared(lang, "native.name")).Bounds))
			if err := h.driver.Type("Feature"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "changelist-create", look.theme, session, func() {
				h.sendClick(center(h.pageHit(i18n.Shared(lang, "ui.save")).Bounds))
				gate.AwaitStarted(t, "ReduceChangeLists(create)")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("changelist settled", func() bool { return !p.lists.running })
				h.app.post(func(a *App) { a.closeChangeListDialog(p) })
			})
		})

		t.Run("worktree-create-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			gate := newBlockingGate(t)
			kernel := &blockingWorktreeWriteKernel{
				gitKernel: &gitKernel{Client: core.NewClient()},
				gate:      gate,
				err:       errors.New("create worktree blocked"),
			}
			h, session := newVisualDialogHarness(t, kernel, look)
			w := h.openWorktrees(t, dir)
			text := &h.app.text.Worktrees
			h.clickNamed(text.New)
			h.await("refs loaded", func() bool { return w.create.refsLoaded })
			h.sendClick(center(h.pageHit(text.BranchName).Bounds))
			if err := h.driver.Type("wt-busy"); err != nil {
				t.Fatal(err)
			}
			h.settle()

			captureDialogPair(t, out, "worktree-create", look.theme, session, func() {
				h.sendClick(center(h.pageHit(text.Create).Bounds))
				gate.AwaitStarted(t, "GitCreateWorktree")
				pumpBusyFrame(t, h)
			}, func() {
				gate.Release()
				h.await("worktree settled", func() bool { return !w.busy })
			})
		})

		t.Run("rollback-confirm-"+look.theme, func(t *testing.T) {
			dir := newTestRepository(t)
			h, session := newVisualDialogHarness(t, &gitKernel{Client: core.NewClient()}, look)
			p := h.openCommit(dir)
			h.settleChain()
			h.app.post(func(a *App) {
				a.openRollback(p, []core.GitChange{changeNamed(t, p, "changed.txt")})
			})
			pumpBusyFrame(t, h)

			captureDialogPair(t, out, "rollback-confirm", look.theme, session, func() {
				h.app.post(func(a *App) { p.review.rollback.busy = true })
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(a *App) {
					p.review.rollback.busy = false
					a.closeRollbackDialog(p)
				})
				pumpBusyFrame(t, h)
			})
		})

		t.Run("local-history-directory-"+look.theme, func(t *testing.T) {
			root := t.TempDir()
			writeTreeFiles(t, root, "src/a.txt", "src/b.txt", "keep.txt")
			h, session := newVisualDialogHarness(t, &testKernel{Client: core.NewClient()}, look)
			p := h.openTree(t, root)
			keepPath := filepath.Join(root, "keep.txt")
			h.app.post(func(a *App) {
				a.recordLocalHistory(p, keepPath, "save", historyTexts{before: []byte("old\n"), after: []byte("keep.txt\n")}, historyByUser)
			})
			h.settleChain()
			stubTreeTrash(t)
			h.app.post(func(a *App) { a.removeTreeItems(p, []string{"src"}, false) })
			h.settleChain()
			h.app.post(func(a *App) { a.openDirectoryLocalHistory(p, root) })
			h.await("directory history loaded", func() bool {
				return !p.history.loading && len(p.history.events) >= 2 && p.history.ready
			})
			h.settle()

			captureDialogPair(t, out, "local-history-directory", look.theme, session, func() {
				h.app.post(func(a *App) { p.history.busy = true })
				pumpBusyFrame(t, h)
			}, func() {
				h.app.post(func(a *App) {
					p.history.busy = false
					a.closeLocalHistory(p)
				})
				pumpBusyFrame(t, h)
			})
		})
	}
}
