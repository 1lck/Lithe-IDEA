package core

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestGitReconcileDeletedSelectionUnstagesOnlyMissingSelectedAdditions(t *testing.T) {
	repo := committedRepository(t)
	writeFile(t, filepath.Join(repo, "tracked.txt"), "base\n")
	runGit(t, repo, "add", "tracked.txt")
	runGit(t, repo, "commit", "-qm", "tracked")
	for _, name := range []string{"file[1].txt", "file1.txt", "retained.txt", "unselected.txt"} {
		writeFile(t, filepath.Join(repo, name), name)
	}
	runGit(t, repo, "add", "--all")
	for _, name := range []string{"file[1].txt", "unselected.txt", "tracked.txt"} {
		if err := os.Remove(filepath.Join(repo, name)); err != nil {
			t.Fatal(err)
		}
	}

	unstaged, err := NewClient().GitReconcileDeletedSelection(testContext(t), repo, []GitChange{
		{Path: "file[1].txt", Status: "A "},
		{Path: "retained.txt", Status: "A "},
		{Path: "tracked.txt", Status: " M"},
		{Path: "absent.txt", Status: "??"},
	})
	if err != nil {
		t.Fatalf("GitReconcileDeletedSelection error: %v", err)
	}
	if want := []string{"file[1].txt"}; !slices.Equal(unstaged, want) {
		t.Fatalf("unstaged = %v, want %v", unstaged, want)
	}
	if got, want := runGit(t, repo, "diff", "--cached", "--name-only"), "file1.txt\nretained.txt\nunselected.txt"; got != want {
		t.Fatalf("cached files = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(repo, "tracked.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("tracked.txt stat err = %v, want not exist", err)
	}
}

func TestGitReconcileDeletedSelectionPreservesCopySource(t *testing.T) {
	repo := committedRepository(t)
	writeFile(t, filepath.Join(repo, "source.txt"), "base\n")
	runGit(t, repo, "add", ".")
	runGit(t, repo, "commit", "-qm", "source")
	runGit(t, repo, "config", "status.renames", "copies")
	writeFile(t, filepath.Join(repo, "copy.txt"), "base\n")
	writeFile(t, filepath.Join(repo, "source.txt"), "staged\n")
	runGit(t, repo, "add", ".")
	if err := os.Remove(filepath.Join(repo, "copy.txt")); err != nil {
		t.Fatal(err)
	}

	unstaged, err := NewClient().GitReconcileDeletedSelection(testContext(t), repo, []GitChange{
		{Path: "copy.txt", OriginalPath: "source.txt", Status: "C "},
	})
	if err != nil {
		t.Fatalf("GitReconcileDeletedSelection error: %v", err)
	}
	if want := []string{"copy.txt"}; !slices.Equal(unstaged, want) {
		t.Fatalf("unstaged = %v, want %v", unstaged, want)
	}
	if got := runGit(t, repo, "show", ":source.txt"); got != "staged" {
		t.Fatalf("staged source.txt = %q, want %q", got, "staged")
	}
}

func TestGitReconcileDeletedSelectionWorksBeforeFirstCommit(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	writeFile(t, filepath.Join(repo, "new.txt"), "new")
	writeFile(t, filepath.Join(repo, "keep.txt"), "keep")
	runGit(t, repo, "add", ".")
	if err := os.Remove(filepath.Join(repo, "new.txt")); err != nil {
		t.Fatal(err)
	}

	unstaged, err := NewClient().GitReconcileDeletedSelection(testContext(t), repo, []GitChange{
		{Path: "new.txt", Status: "A "},
	})
	if err != nil {
		t.Fatalf("GitReconcileDeletedSelection error: %v", err)
	}
	if want := []string{"new.txt"}; !slices.Equal(unstaged, want) {
		t.Fatalf("unstaged = %v, want %v", unstaged, want)
	}
	if got := runGit(t, repo, "ls-files"); got != "keep.txt" {
		t.Fatalf("ls-files = %q, want %q", got, "keep.txt")
	}
}

func TestGitReconcileDeletedSelectionRejectsInvalidInputs(t *testing.T) {
	repo := committedRepository(t)
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range []struct {
		name   string
		change GitChange
	}{
		{name: "single char status", change: GitChange{Path: "a.txt", Status: "M"}},
		{name: "non-ascii status", change: GitChange{Path: "a.txt", Status: "é"}},
		{name: "empty path", change: GitChange{Path: "", Status: "A "}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := client.GitReconcileDeletedSelection(ctx, repo, []GitChange{tc.change})
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("err = %v, want core %s", err, CodeInvalidRequest)
			}
		})
	}
}
