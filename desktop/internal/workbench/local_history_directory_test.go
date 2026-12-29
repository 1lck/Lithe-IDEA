package workbench

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// TestDirectoryLocalHistoryListsBatchesFiltersDeletedAndRestoresDeletedFile deletes a folder
// from the project tree, inspects the project root's directory Local History, filters to
// deleted files, restores one deleted file (recreating its missing parent folder on disk), and
// verifies that the restored file opens and is no longer marked deleted (#2631).
func TestDirectoryLocalHistoryListsBatchesFiltersDeletedAndRestoresDeletedFile(t *testing.T) {
	root := t.TempDir()
	writeTreeFiles(t, root, "src/a.txt", "src/b.txt", "keep.txt")
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, root)
	// Record one regular save on keep.txt so All and Deleted filters differ.
	keepPath := filepath.Join(root, "keep.txt")
	h.app.recordLocalHistory(p, keepPath, "save", historyTexts{before: []byte("old\n"), after: []byte("keep.txt\n")}, historyByUser)
	h.settleChain()

	stubTreeTrash(t)
	h.app.removeTreeItems(p, []string{"src"}, false)
	h.settleChain()
	if _, err := os.Stat(filepath.Join(root, "src")); !os.IsNotExist(err) {
		t.Fatalf("the folder was not deleted: %v", err)
	}

	history := &p.history
	h.app.openDirectoryLocalHistory(p, root)
	h.await("directory local history", func() bool {
		return !history.loading && len(history.events) >= 2 && history.ready && history.diff != nil && history.diff.file != nil && !history.diff.loading
	})
	if history.failure != "" {
		t.Fatalf("directory local history failed: %s", history.failure)
	}
	if !slices.Contains(history.deletedPaths, "src/a.txt") || !slices.Contains(history.deletedPaths, "src/b.txt") {
		t.Fatalf("deletedPaths = %v, want src/a.txt and src/b.txt", history.deletedPaths)
	}
	if history.events[0].Reason != "beforeDelete" || !history.events[0].Batch || len(history.events[0].Entries) != 2 {
		t.Fatalf("newest event = %+v, want beforeDelete batch with 2 entries", history.events[0])
	}

	// Filter to deleted files only: the save on keep.txt must disappear.
	h.app.setLocalHistoryDeletedOnly(p, true)
	h.await("deleted-only directory history", func() bool {
		return !history.loading && history.deletedOnly && len(history.events) == 1 && history.ready
	})
	if history.events[0].Reason != "beforeDelete" {
		t.Fatalf("deleted-only events = %+v, want only beforeDelete", history.events)
	}
	entry, ok := history.selectedDirectoryEntry()
	if !ok || entry.RelativePath != "src/a.txt" || entry.Exists {
		t.Fatalf("selected entry = %+v (ok=%v), want deleted src/a.txt", entry, ok)
	}

	// Restore src/a.txt: its missing parent folder src/ must be recreated and the file opened.
	restoredPath := filepath.Join(root, "src", "a.txt")
	h.app.restoreLocalHistory(p)
	h.await("restored file on disk and refreshed history", func() bool {
		if history.busy || history.loading {
			return false
		}
		_, err := os.Stat(restoredPath)
		return err == nil && !slices.Contains(history.deletedPaths, "src/a.txt")
	})
	got, err := os.ReadFile(restoredPath)
	if err != nil {
		t.Fatalf("ReadFile(%s): %v", restoredPath, err)
	}
	if string(got) != "src/a.txt\n" {
		t.Fatalf("restored content = %q, want %q", string(got), "src/a.txt\n")
	}
	h.await("restored file opened in editor", func() bool { return p.docs.byPath(restoredPath) != nil })
	if !slices.Contains(history.deletedPaths, "src/b.txt") {
		t.Fatalf("deletedPaths after restoring a.txt = %v, want src/b.txt still deleted", history.deletedPaths)
	}

	// Opening Local History on a subdirectory scopes events to that folder.
	h.app.openDirectoryLocalHistory(p, filepath.Join(root, "src"))
	h.await("subdirectory local history", func() bool { return !history.loading && len(history.events) > 0 })
	for _, ev := range history.events {
		for _, e := range ev.Entries {
			if e.RelativePath == "keep.txt" {
				t.Fatalf("subdirectory history leaked outside file %q", e.RelativePath)
			}
		}
	}
	h.app.closeLocalHistory(p)
}

// TestDirectGitPullFetchesBeforeSnapshot verifies that pulling directly from a remote branch
// fetches new upstream commits first so the pre-update snapshot captures files changed or
// deleted since the last fetch (#2631).
func TestDirectGitPullFetchesBeforeSnapshot(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	runGit := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.com",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.com",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, out)
		}
	}

	base := t.TempDir()
	origin := filepath.Join(base, "origin.git")
	upstream := filepath.Join(base, "upstream")
	mine := filepath.Join(base, "mine")
	runGit(base, "init", "--bare", origin)
	runGit(base, "clone", "-c", "core.autocrlf=false", origin, upstream)
	runGit(upstream, "checkout", "-b", "main")
	if err := os.WriteFile(filepath.Join(upstream, "history-test.txt"), []byte("V1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(upstream, "deleted-by-vcs.txt"), []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit(upstream, "add", ".")
	runGit(upstream, "commit", "-m", "initial")
	runGit(upstream, "push", "-u", "origin", "main")

	runGit(base, "clone", "-c", "core.autocrlf=false", "-b", "main", origin, mine)

	// Push a new commit from upstream without fetching in mine.
	if err := os.WriteFile(filepath.Join(upstream, "history-test.txt"), []byte("V2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(upstream, "deleted-by-vcs.txt")); err != nil {
		t.Fatal(err)
	}
	runGit(upstream, "add", "-A")
	runGit(upstream, "commit", "-m", "update and delete")
	runGit(upstream, "push", "origin", "main")

	h := newHarness(t, &testKernel{Client: core.NewClient()})
	p := h.openTree(t, mine)

	h.app.runRefPull(p, historyIntegrateState{
		root:      mine,
		operation: refPullMerge,
		reference: core.GitReference{
			FullName:  "refs/remotes/origin/main",
			ShortName: "origin/main",
			Kind:      "remote",
		},
	})
	h.await("direct pull completes", func() bool { return !p.log.sync.active() })

	// Working tree must now reflect V2 and deletion of deleted-by-vcs.txt.
	got, err := os.ReadFile(filepath.Join(mine, "history-test.txt"))
	if err != nil || string(got) != "V2\n" {
		t.Fatalf("history-test.txt after pull = %q, err %v; want V2", string(got), err)
	}
	if _, err := os.Stat(filepath.Join(mine, "deleted-by-vcs.txt")); !os.IsNotExist(err) {
		t.Fatalf("deleted-by-vcs.txt still exists after pull: %v", err)
	}

	// Pre-update snapshot must have captured both V1 and the deleted file.
	if saved := awaitHistory(t, h, mine, "history-test.txt", "beforeVcsUpdate")["beforeVcsUpdate"]; saved != "V1\n" {
		t.Fatalf("history-test.txt beforeVcsUpdate = %q, want V1", saved)
	}
	if saved := awaitHistory(t, h, mine, "deleted-by-vcs.txt", "beforeVcsUpdate")["beforeVcsUpdate"]; saved != "keep me\n" {
		t.Fatalf("deleted-by-vcs.txt beforeVcsUpdate = %q, want keep me", saved)
	}

	// Directory Local History on the project root must expose the deleted file for recovery.
	h.app.openDirectoryLocalHistory(p, mine)
	h.await("directory history shows deleted-by-vcs.txt", func() bool {
		return !p.history.loading && slices.Contains(p.history.deletedPaths, "deleted-by-vcs.txt")
	})
	h.app.closeLocalHistory(p)
}
