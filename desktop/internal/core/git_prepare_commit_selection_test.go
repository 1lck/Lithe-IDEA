package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitPrepareCommitSelectionReplaysSharedFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("git/commit-selection-plan-v1.json"))
	if err != nil {
		t.Fatalf("read shared fixture: %v", err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			Name     string `json:"name"`
			Selected []struct {
				Path         string `json:"path"`
				OriginalPath string `json:"originalPath"`
				Status       string `json:"status"`
			} `json:"selected"`
			Changes []struct {
				Path         string `json:"path"`
				OriginalPath string `json:"originalPath"`
				Status       string `json:"status"`
			} `json:"changes"`
			Unstage []string `json:"unstage"`
			Stage   []string `json:"stage"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if len(fixture.Cases) != 4 {
		t.Fatalf("fixture cases = %d, want 4", len(fixture.Cases))
	}

	client := NewClient()
	ctx := testContext(t)

	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			repo := committedRepository(t)
			// Track base files for modified/rename/copy scenarios.
			switch tc.Name {
			case "preserve partially staged selection and exclude other index entry":
				writeFile(t, filepath.Join(repo, "selected.txt"), "line1\nline2\n")
				writeFile(t, filepath.Join(repo, "excluded.txt"), "base\n")
				runGit(t, repo, "add", ".")
				runGit(t, repo, "commit", "-qm", "base")
				writeFile(t, filepath.Join(repo, "selected.txt"), "staged\nline2\n")
				writeFile(t, filepath.Join(repo, "excluded.txt"), "excluded-staged\n")
				runGit(t, repo, "add", "selected.txt", "excluded.txt")
				writeFile(t, filepath.Join(repo, "selected.txt"), "staged\nworktree\n")
			case "stage a new selection":
				writeFile(t, filepath.Join(repo, "selected.txt"), "base\n")
				runGit(t, repo, "add", ".")
				runGit(t, repo, "commit", "-qm", "base")
				writeFile(t, filepath.Join(repo, "selected.txt"), "modified\n")
			case "excluded copy does not unstage selected source":
				writeFile(t, filepath.Join(repo, "source.txt"), "base\n")
				runGit(t, repo, "add", ".")
				runGit(t, repo, "commit", "-qm", "base")
				runGit(t, repo, "config", "status.renames", "copies")
				writeFile(t, filepath.Join(repo, "source.txt"), "source-staged\n")
				writeFile(t, filepath.Join(repo, "copy.txt"), "source-staged\n")
				runGit(t, repo, "add", "source.txt", "copy.txt")
			case "excluded rename includes both paths":
				writeFile(t, filepath.Join(repo, "selected.txt"), "base\n")
				writeFile(t, filepath.Join(repo, "old.txt"), "moved\n")
				runGit(t, repo, "add", ".")
				runGit(t, repo, "commit", "-qm", "base")
				runGit(t, repo, "mv", "old.txt", "new.txt")
				writeFile(t, filepath.Join(repo, "selected.txt"), "modified\n")
			default:
				t.Fatalf("unexpected fixture case %q", tc.Name)
			}

			selected := make([]GitCommitSelectionItem, len(tc.Selected))
			for i, item := range tc.Selected {
				selected[i] = GitCommitSelectionItem{
					Path:         item.Path,
					OriginalPath: item.OriginalPath,
					Status:       item.Status,
				}
			}
			if err := client.GitPrepareCommitSelection(ctx, []GitCommitSelectionRepository{
				{Root: repo, Selected: selected},
			}); err != nil {
				t.Fatalf("GitPrepareCommitSelection error: %v", err)
			}

			switch tc.Name {
			case "preserve partially staged selection and exclude other index entry":
				if got := runGit(t, repo, "diff", "--cached", "--name-only"); got != "selected.txt" {
					t.Fatalf("staged = %q, want selected.txt", got)
				}
				if got := runGit(t, repo, "show", ":selected.txt"); got != "staged\nline2" {
					t.Fatalf("index selected.txt = %q, want partial staged hunk", got)
				}
			case "stage a new selection":
				if got := runGit(t, repo, "diff", "--cached", "--name-only"); got != "selected.txt" {
					t.Fatalf("staged = %q, want selected.txt", got)
				}
			case "excluded copy does not unstage selected source":
				if got := runGit(t, repo, "diff", "--cached", "--name-only"); got != "source.txt" {
					t.Fatalf("staged = %q, want source.txt", got)
				}
				if got := runGit(t, repo, "show", ":source.txt"); got != "source-staged" {
					t.Fatalf("index source.txt = %q, want source-staged", got)
				}
			case "excluded rename includes both paths":
				if got := runGit(t, repo, "diff", "--cached", "--name-only"); got != "selected.txt" {
					t.Fatalf("staged = %q, want selected.txt", got)
				}
			}
		})
	}
}

func TestGitPrepareCommitSelectionMultiRepoAndNilSlice(t *testing.T) {
	repoA := committedRepository(t)
	repoB := committedRepository(t)
	writeFile(t, filepath.Join(repoA, "a.txt"), "base\n")
	writeFile(t, filepath.Join(repoA, "other.txt"), "base\n")
	runGit(t, repoA, "add", ".")
	runGit(t, repoA, "commit", "-qm", "base")
	writeFile(t, filepath.Join(repoA, "a.txt"), "staged-a\n")
	writeFile(t, filepath.Join(repoA, "other.txt"), "staged-other\n")
	runGit(t, repoA, "add", "a.txt", "other.txt")
	writeFile(t, filepath.Join(repoA, "a.txt"), "worktree-a\n")

	writeFile(t, filepath.Join(repoB, "b.txt"), "base\n")
	runGit(t, repoB, "add", ".")
	runGit(t, repoB, "commit", "-qm", "base")
	writeFile(t, filepath.Join(repoB, "b.txt"), "staged-b\n")
	runGit(t, repoB, "add", "b.txt")

	err := NewClient().GitPrepareCommitSelection(testContext(t), []GitCommitSelectionRepository{
		{
			Root:     repoA,
			Selected: []GitCommitSelectionItem{{Path: "a.txt", Status: "MM"}},
		},
		{
			Root:     repoB,
			Selected: nil, // must encode as [] rather than JSON null
		},
	})
	if err != nil {
		t.Fatalf("GitPrepareCommitSelection multi-repo error: %v", err)
	}
	if got := runGit(t, repoA, "diff", "--cached", "--name-only"); got != "a.txt" {
		t.Fatalf("repoA staged = %q, want a.txt", got)
	}
	if got := runGit(t, repoA, "show", ":a.txt"); got != "staged-a" {
		t.Fatalf("repoA index a.txt = %q, want staged-a", got)
	}
	if got := runGit(t, repoB, "diff", "--cached", "--name-only"); got != "" {
		t.Fatalf("repoB staged = %q, want empty", got)
	}
}

func TestGitPrepareCommitSelectionUntrackedDirectoryAndLiteralPath(t *testing.T) {
	repo := committedRepository(t)
	writeFile(t, filepath.Join(repo, "dir", "one.txt"), "one\n")
	writeFile(t, filepath.Join(repo, "dir", "two.txt"), "two\n")
	writeFile(t, filepath.Join(repo, "file[1].txt"), "literal\n")
	writeFile(t, filepath.Join(repo, "file1.txt"), "decoy\n")

	client := NewClient()
	ctx := testContext(t)
	if err := client.GitPrepareCommitSelection(ctx, []GitCommitSelectionRepository{
		{
			Root: repo,
			Selected: []GitCommitSelectionItem{
				{Path: "dir/", Status: "??"},
				{Path: "file[1].txt", Status: "??"},
			},
		},
	}); err != nil {
		t.Fatalf("GitPrepareCommitSelection error: %v", err)
	}
	got := runGit(t, repo, "diff", "--cached", "--name-only")
	want := "dir/one.txt\ndir/two.txt\nfile[1].txt"
	if got != want {
		t.Fatalf("staged = %q, want %q", got, want)
	}

	nested := filepath.Join(repo, "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	runGit(t, nested, "init", "-q")
	writeFile(t, filepath.Join(nested, "child.txt"), "child\n")
	err := client.GitPrepareCommitSelection(ctx, []GitCommitSelectionRepository{
		{
			Root:     repo,
			Selected: []GitCommitSelectionItem{{Path: "nested/", Status: "??"}},
		},
	})
	if !IsGitCommitSelectionStale(err) {
		t.Fatalf("embedded repo err = %v, want GIT_COMMIT_SELECTION_STALE", err)
	}
}

func TestGitPrepareCommitSelectionRejectsInvalidAndStaleInputs(t *testing.T) {
	repo := committedRepository(t)
	writeFile(t, filepath.Join(repo, "dir", "a.txt"), "a\n")
	writeFile(t, filepath.Join(repo, "changed.txt"), "base\n")
	runGit(t, repo, "add", "changed.txt")
	runGit(t, repo, "commit", "-qm", "base")
	writeFile(t, filepath.Join(repo, "changed.txt"), "modified\n")

	client := NewClient()
	ctx := testContext(t)
	cases := []struct {
		name  string
		repos []GitCommitSelectionRepository
	}{
		{name: "empty repositories", repos: nil},
		{
			name:  "all empty selections",
			repos: []GitCommitSelectionRepository{{Root: repo, Selected: nil}},
		},
		{
			name: "mismatched status",
			repos: []GitCommitSelectionRepository{{
				Root:     repo,
				Selected: []GitCommitSelectionItem{{Path: "changed.txt", Status: "M "}},
			}},
		},
		{
			name: "overlapping dir and descendant",
			repos: []GitCommitSelectionRepository{{
				Root: repo,
				Selected: []GitCommitSelectionItem{
					{Path: "dir/", Status: "??"},
					{Path: "dir/a.txt", Status: "??"},
				},
			}},
		},
		{
			name: "conflicted status",
			repos: []GitCommitSelectionRepository{{
				Root:     repo,
				Selected: []GitCommitSelectionItem{{Path: "changed.txt", Status: "UU"}},
			}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := client.GitPrepareCommitSelection(ctx, tc.repos)
			if !IsGitCommitSelectionStale(err) {
				t.Fatalf("err = %v, want GIT_COMMIT_SELECTION_STALE", err)
			}
		})
	}
	// Ensure no stale request leaked files into the index.
	if got := strings.TrimSpace(runGit(t, repo, "diff", "--cached", "--name-only")); got != "" {
		t.Fatalf("unexpected staged paths after rejected requests: %q", got)
	}
}
