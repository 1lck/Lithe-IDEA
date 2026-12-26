package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitRollbackPlanFollowsSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/rollback-plan-v1.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fixture struct {
		Version int `json:"version"`
		Cases   []struct {
			Name             string            `json:"name"`
			Changes          []GitChange       `json:"changes"`
			DeleteAddedFiles bool              `json:"deleteAddedFiles"`
			Steps            []GitRollbackStep `json:"steps"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("fixture has no cases")
	}
	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.GitRollbackPlan(ctx, tc.Changes, tc.DeleteAddedFiles)
			if err != nil {
				t.Fatalf("GitRollbackPlan error: %v", err)
			}
			want := nonNil(tc.Steps)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("GitRollbackPlan() = %+v, want %+v", got, want)
			}
		})
	}
}

func TestGitRollbackPlanEmptyAndInvalidRequests(t *testing.T) {
	client := NewClient()
	ctx := testContext(t)

	got, err := client.GitRollbackPlan(ctx, nil, false)
	if err != nil {
		t.Fatalf("GitRollbackPlan(nil) error: %v", err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("GitRollbackPlan(nil) = %#v, want non-nil empty slice", got)
	}

	cases := []struct {
		name    string
		changes []GitChange
	}{
		{name: "path traversal", changes: []GitChange{{Path: "../escape", Status: "A "}}},
		{name: "nul byte", changes: []GitChange{{Path: "a\x00b", Status: "A "}}},
		{name: "rename missing originalPath", changes: []GitChange{{Path: "new.txt", Status: "R "}}},
		{name: "self rename", changes: []GitChange{{Path: "same.txt", OriginalPath: "same.txt", Status: "R "}}},
		{name: "mixed rename and copy status", changes: []GitChange{{Path: "new.txt", OriginalPath: "old.txt", Status: "RC"}}},
		{name: "blank status", changes: []GitChange{{Path: "a.txt", Status: "  "}}},
		{name: "originalPath on modified file", changes: []GitChange{{Path: "a.txt", OriginalPath: "b.txt", Status: " M"}}},
		{
			name: "overlapping rename source and sibling change",
			changes: []GitChange{
				{Path: "new.txt", OriginalPath: "old.txt", Status: "R "},
				{Path: "old.txt", Status: " M"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if steps, err := client.GitRollbackPlan(ctx, tc.changes, false); err == nil {
				t.Fatalf("GitRollbackPlan succeeded with steps=%+v, want error", steps)
			}
		})
	}
}

func TestGitRollbackPlanWorksWithUnattachedRemoteWorkspace(t *testing.T) {
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	ctx := WithRemoteWorkspace(testContext(t), binding)
	got, err := NewClient().GitRollbackPlan(ctx, []GitChange{{Path: "new.txt", OriginalPath: "old.txt", Status: "R "}}, false)
	if err != nil {
		t.Fatalf("GitRollbackPlan with unattached remote workspace error: %v", err)
	}
	want := []GitRollbackStep{{
		Operation:     "discardAll",
		Paths:         []string{"old.txt", "new.txt"},
		RenameSources: []string{"old.txt"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("GitRollbackPlan() = %+v, want %+v", got, want)
	}
}

func TestGitRunRollbackStepPreservesRenameSourcesGuard(t *testing.T) {
	t.Run("ignored file occupying rename source after prepare", func(t *testing.T) {
		repo := committedRepository(t)
		writeFile(t, filepath.Join(repo, "old.txt"), "original\n")
		runGit(t, repo, "add", "old.txt")
		runGit(t, repo, "commit", "-qm", "add old")
		writeFile(t, filepath.Join(repo, ".git", "info", "exclude"), "old.txt\n")
		runGit(t, repo, "mv", "old.txt", "new.txt")

		client := NewClient()
		ctx := testContext(t)
		steps, err := client.GitRollbackPrepare(ctx, repo, []GitChange{
			{Path: "new.txt", OriginalPath: "old.txt", Status: "R "},
		}, false)
		if err != nil {
			t.Fatalf("GitRollbackPrepare error: %v", err)
		}
		if len(steps) != 1 || steps[0].Operation != "discardAll" || !slices.Equal(steps[0].RenameSources, []string{"old.txt"}) {
			t.Fatalf("steps = %+v, want single discardAll step with renameSources=[old.txt]", steps)
		}

		// Simulate an ignored file appearing at old.txt between prepare and write.
		writeFile(t, filepath.Join(repo, "old.txt"), "do not overwrite\n")
		err = client.GitRunRollbackStep(ctx, repo, steps[0])
		if err == nil || !strings.Contains(err.Error(), "GIT_ROLLBACK_STALE_SELECTION") {
			t.Fatalf("GitRunRollbackStep error = %v, want GIT_ROLLBACK_STALE_SELECTION", err)
		}
		got, readErr := os.ReadFile(filepath.Join(repo, "old.txt"))
		if readErr != nil {
			t.Fatalf("read old.txt: %v", readErr)
		}
		if string(got) != "do not overwrite\n" {
			t.Fatalf("old.txt = %q, want %q preserved", string(got), "do not overwrite\n")
		}
	})

	t.Run("untracked file occupying rename source after prepare", func(t *testing.T) {
		repo := committedRepository(t)
		writeFile(t, filepath.Join(repo, "old.txt"), "original\n")
		runGit(t, repo, "add", "old.txt")
		runGit(t, repo, "commit", "-qm", "add old")
		runGit(t, repo, "mv", "old.txt", "new.txt")

		client := NewClient()
		ctx := testContext(t)
		steps, err := client.GitRollbackPrepare(ctx, repo, []GitChange{
			{Path: "new.txt", OriginalPath: "old.txt", Status: "R "},
		}, false)
		if err != nil {
			t.Fatalf("GitRollbackPrepare error: %v", err)
		}
		if len(steps) != 1 || steps[0].Operation != "discardAll" || !slices.Equal(steps[0].RenameSources, []string{"old.txt"}) {
			t.Fatalf("steps = %+v, want single discardAll step with renameSources=[old.txt]", steps)
		}

		writeFile(t, filepath.Join(repo, "old.txt"), "untracked replacement\n")
		err = client.GitRunRollbackStep(ctx, repo, steps[0])
		if err == nil || !strings.Contains(err.Error(), "GIT_ROLLBACK_STALE_SELECTION") {
			t.Fatalf("GitRunRollbackStep error = %v, want GIT_ROLLBACK_STALE_SELECTION", err)
		}
		got, readErr := os.ReadFile(filepath.Join(repo, "old.txt"))
		if readErr != nil {
			t.Fatalf("read old.txt: %v", readErr)
		}
		if string(got) != "untracked replacement\n" {
			t.Fatalf("old.txt = %q, want %q preserved", string(got), "untracked replacement\n")
		}
	})

	t.Run("unoccupied staged rename rolls back cleanly", func(t *testing.T) {
		repo := committedRepository(t)
		writeFile(t, filepath.Join(repo, "old.txt"), "original\n")
		runGit(t, repo, "add", "old.txt")
		runGit(t, repo, "commit", "-qm", "add old")
		runGit(t, repo, "mv", "old.txt", "new.txt")

		client := NewClient()
		ctx := testContext(t)
		steps, err := client.GitRollbackPrepare(ctx, repo, []GitChange{
			{Path: "new.txt", OriginalPath: "old.txt", Status: "R "},
		}, false)
		if err != nil {
			t.Fatalf("GitRollbackPrepare error: %v", err)
		}
		if len(steps) != 1 || !slices.Equal(steps[0].RenameSources, []string{"old.txt"}) {
			t.Fatalf("steps = %+v, want renameSources=[old.txt]", steps)
		}
		if err := client.GitRunRollbackStep(ctx, repo, steps[0]); err != nil {
			t.Fatalf("GitRunRollbackStep error: %v", err)
		}
		got, readErr := os.ReadFile(filepath.Join(repo, "old.txt"))
		if readErr != nil {
			t.Fatalf("read old.txt: %v", readErr)
		}
		if string(got) != "original\n" {
			t.Fatalf("old.txt = %q, want %q", string(got), "original\n")
		}
		if _, statErr := os.Stat(filepath.Join(repo, "new.txt")); !os.IsNotExist(statErr) {
			t.Fatalf("new.txt still exists after rename rollback: %v", statErr)
		}
	})

	t.Run("empty RenameSources slice is omitted on wire", func(t *testing.T) {
		repo := committedRepository(t)
		writeFile(t, filepath.Join(repo, "base.txt"), "changed\n")
		err := NewClient().GitRunRollbackStep(testContext(t), repo, GitRollbackStep{
			Operation:     "discardAll",
			Paths:         []string{"base.txt"},
			RenameSources: []string{},
		})
		if err != nil {
			t.Fatalf("GitRunRollbackStep with empty RenameSources error: %v", err)
		}
		got, readErr := os.ReadFile(filepath.Join(repo, "base.txt"))
		if readErr != nil {
			t.Fatalf("read base.txt: %v", readErr)
		}
		if string(got) != "base\n" {
			t.Fatalf("base.txt = %q, want %q", string(got), "base\n")
		}
	})
}

func TestNormalizeGitRollbackStepsRejectsInvalidEntries(t *testing.T) {
	if _, err := normalizeGitRollbackSteps("git.rollbackPlan", []GitRollbackStep{{Operation: "", Paths: []string{"a.txt"}}}); err == nil {
		t.Fatal("expected error for empty operation")
	}
	if _, err := normalizeGitRollbackSteps("git.rollbackPlan", []GitRollbackStep{{Operation: "unstage", Paths: nil}}); err == nil {
		t.Fatal("expected error for empty paths")
	}
	got, err := normalizeGitRollbackSteps("git.rollbackPlan", []GitRollbackStep{{Operation: "unstage", Paths: []string{"a.txt"}, RenameSources: []string{}}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got[0].RenameSources != nil {
		t.Fatalf("RenameSources = %#v, want nil", got[0].RenameSources)
	}
}
