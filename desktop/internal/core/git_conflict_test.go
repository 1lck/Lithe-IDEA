package core

import (
	"path/filepath"
	"slices"
	"testing"
)

func TestGitConflictMarkersInspectIndex(t *testing.T) {
	repo := committedRepository(t)
	writeFile(t, filepath.Join(repo, "z.txt"), "<<<<<<< ours\nours\n=======\ntheirs\n>>>>>>> theirs\n")
	writeFile(t, filepath.Join(repo, "a.txt"), "||||||| base\nbase\n")
	writeFile(t, filepath.Join(repo, "markdown.md"), "Heading\n=======\n")
	writeFile(t, filepath.Join(repo, "binary.dat"), "\x00<<<<<<< ours\n")
	writeFile(t, filepath.Join(repo, "unstaged.txt"), "<<<<<<< ours\n")
	runGit(t, repo, "add", "z.txt", "a.txt", "markdown.md", "binary.dat")
	// A clean worktree copy must not hide the markers still held by the index.
	writeFile(t, filepath.Join(repo, "z.txt"), "resolved\n")
	paths, err := NewClient().GitConflictMarkers(testContext(t), repo)
	if err != nil || !slices.Equal(paths, []string{"a.txt", "z.txt"}) {
		t.Fatalf("GitConflictMarkers = %q, %v", paths, err)
	}
	runGit(t, repo, "add", "z.txt")
	writeFile(t, filepath.Join(repo, "a.txt"), "resolved\n")
	runGit(t, repo, "add", "a.txt")
	paths, err = NewClient().GitConflictMarkers(testContext(t), repo)
	if err != nil || len(paths) != 0 {
		t.Fatalf("resolved index = %q, %v", paths, err)
	}
}
