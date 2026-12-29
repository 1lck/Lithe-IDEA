//go:build vivahead && lithevisual

package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// TestVisualPushRejectedUpdate captures a push the remote refused, with the real Core and Git:
// the question, its notes for local changes and merge-only commits, the conflicts its update
// stopped on with the banner that pushes after continuing and the conflict dialog's Mark as
// Resolved, and the Update and Push action of Push Commits.
func TestVisualPushRejectedUpdate(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			requireTestGit(t)
			root := t.TempDir()
			local := filepath.Join(root, "local")
			remote := pushedRepository(t, local, root, "project")
			publishFromClone(t, root, remote, "shared.txt", "theirs\n")
			commitFile(t, local, "shared.txt", "mine")
			h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, look.theme, look.language, "push-rejected")
			p := h.openCommit(local)

			h.pushReviewed(p)
			s := h.awaitPushRejectedQuestion(p)
			shot("question")
			// The notes for local changes and for commits another repository records, which the
			// real question shows in those cases.
			s.plan.AutoStash, s.plan.Strategies = true, []core.GitPullStrategy{core.GitPullMerge}
			h.app.invalidator.Invalidate()
			h.settleChain()
			shot("question-notes")
			s.plan.AutoStash, s.plan.Strategies = false, []core.GitPullStrategy{core.GitPullMerge, core.GitPullRebase}
			h.app.invalidator.Invalidate()
			h.settleChain()

			h.clickNamed(h.shared("desktop.pushUpdate.merge"))
			h.awaitWithin(reviewTimeout, "the conflicted update", func() bool {
				return !p.log.sync.active() && p.gitHistory.conflicts.open && len(p.gitHistory.operation.ConflictedPaths) == 1
			})
			h.settleChain()
			h.clickNamed("shared.txt")
			h.await("the conflicted file opens", func() bool {
				d := p.docs.byPath(filepath.Join(local, "shared.txt"))
				return d != nil && d.gitConflicts.computed && !d.gitConflicts.pending
			})
			h.settleChain()
			shot("conflicts")
			h.clickNamed(h.shared("desktop.gitReview.close"))
			h.settleChain()
			shot("banner")
			waiting := p.waitingPushAt(local)
			p.log.sync.runs = []*syncRun{{
				root: local, operation: "git_push_update", label: pushUpdateLabel(h.app.language(), waiting.push.branch), cancel: func() {},
			}}
			h.app.resumeWaitingPush(p, waiting)
			p.log.sync.runs = nil
			h.pumpFrame()
			shot("sync-busy")
		})
	}
}

// TestVisualPushRejectedUnresolved captures, with the real Core and Git, the notice of an update
// that finished but could not restore the stashed uncommitted changes cleanly, so nothing was
// pushed, over the Changes view it opens.
func TestVisualPushRejectedUnresolved(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			requireTestGit(t)
			root := t.TempDir()
			local := filepath.Join(root, "local")
			remote := pushedRepository(t, local, root, "project")
			publishFromClone(t, root, remote, "project.txt", "theirs\n")
			commitFile(t, local, "mine.txt", "mine")
			if err := os.WriteFile(filepath.Join(local, "project.txt"), []byte("uncommitted\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, look.theme, look.language, "push-rejected")
			p := h.openCommit(local)

			h.pushReviewed(p)
			h.awaitPushRejectedQuestion(p)
			h.clickNamed(h.shared("desktop.pushUpdate.merge"))
			want := i18n.SharedFormat(h.app.language(), "desktop.pushUpdate.unresolvedStash", map[string]string{"branch": "main", "stash": "stash@{0}"})
			h.awaitWithin(reviewTimeout, "the unresolved update", func() bool { return !p.log.sync.active() && h.notified(want) })
			h.settleChain()
			shot("unresolved")
		})
	}
}

// TestVisualPushCommitsUpdateAction captures the Update and Push action of a submodule Push
// Commits could not push because its remote had new commits.
func TestVisualPushCommitsUpdateAction(t *testing.T) {
	for _, look := range ellipsisLooks {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			requireTestGit(t)
			root := t.TempDir()
			parent := filepath.Join(root, "parent")
			pushedRepository(t, parent, root, "parent")
			child := filepath.Join(parent, "child")
			childRemote := pushedRepository(t, child, root, "child")
			publishFromClone(t, root, childRemote, "theirs.txt", "theirs\n")
			commitFile(t, child, "child.txt", "child work")
			gitRun(t, parent, "add", "child")
			gitRun(t, parent, "commit", "-q", "-m", "record child")
			h, _, shot := ellipsisVisual(t, &gitKernel{Client: core.NewClient()}, look.theme, look.language, "push-commits-rejected")
			p := h.openCommit(parent)
			bindings := []core.WorkspaceCommitRepository{{ID: commitRepositoryID, Root: parent}, {ID: "child", Root: child}}
			h.app.openWorkspacePush(p, bindings, map[string]string{commitRepositoryID: "parent"}, nil, surfaceButton)
			s := h.awaitWorkspacePush(p)
			h.clickNamed(h.shared("desktop.git.pushAll.push"))
			h.awaitWithin(reviewTimeout, "the rejected push", func() bool { return len(s.outcomes) == 2 && !s.busy })
			failed := slices.IndexFunc(h.app.notifications.list, func(n *notification) bool { return n.act != nil })
			if failed < 0 {
				t.Fatal("the failed push has no notification that reopens the dialog")
			}
			h.app.notifications.list[failed].act(h.app)
			h.awaitWorkspacePush(p)
			h.settleChain()
			if !h.shows(h.shared("desktop.pushUpdate.action")) {
				t.Fatal("the rejected submodule offers no Update and Push")
			}
			shot("dialog")
		})
	}
}
