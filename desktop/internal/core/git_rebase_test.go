package core

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func equalRebaseStep(a, b RebaseStep) bool {
	return a.Hash == b.Hash && a.Action == b.Action && equalStringPtr(a.Message, b.Message)
}

func equalRebaseIssue(a, b *RebasePlanIssue) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Code == b.Code && equalStringPtr(a.Hash, b.Hash)
}

func TestGitRebasePlanPreviewFollowsSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/rebase-plan-preview-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Commits []RebaseCommit `json:"commits"`
		Cases   []struct {
			Name     string            `json:"name"`
			Steps    []RebaseStep      `json:"steps"`
			Response RebasePlanPreview `json:"response"`
		} `json:"cases"`
		Invalid []struct {
			Name  string       `json:"name"`
			Steps []RebaseStep `json:"steps"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 || len(fixture.Invalid) == 0 {
		t.Fatal("rebase-plan-preview-v1.json is missing cases or invalid entries")
	}

	// Include non-empty parents to ensure GitRebasePlanPreview strips fields rejected by PlanCommit.
	commits := make([]RebaseCommit, len(fixture.Commits))
	for i, commit := range fixture.Commits {
		commits[i] = RebaseCommit{
			Hash:    commit.Hash,
			Parents: []string{"1111111111111111111111111111111111111111"},
			Message: commit.Message,
		}
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.GitRebasePlanPreview(ctx, commits, tc.Steps)
			if err != nil {
				t.Fatalf("GitRebasePlanPreview() error: %v", err)
			}
			if !equalRebaseIssue(got.Issue, tc.Response.Issue) {
				t.Fatalf("issue = %+v, want %+v", got.Issue, tc.Response.Issue)
			}
			if got.OutputCommitCount != tc.Response.OutputCommitCount {
				t.Fatalf("outputCommitCount = %d, want %d", got.OutputCommitCount, tc.Response.OutputCommitCount)
			}
			if len(got.Steps) != len(tc.Response.Steps) {
				t.Fatalf("len(steps) = %d, want %d", len(got.Steps), len(tc.Response.Steps))
			}
			for i := range got.Steps {
				if got.Steps[i] != tc.Response.Steps[i] {
					t.Fatalf("steps[%d] = %+v, want %+v", i, got.Steps[i], tc.Response.Steps[i])
				}
			}
			if len(got.StartSteps) != len(tc.Response.StartSteps) {
				t.Fatalf("len(startSteps) = %d, want %d", len(got.StartSteps), len(tc.Response.StartSteps))
			}
			for i := range got.StartSteps {
				if !equalRebaseStep(got.StartSteps[i], tc.Response.StartSteps[i]) {
					t.Fatalf("startSteps[%d] = %+v, want %+v", i, got.StartSteps[i], tc.Response.StartSteps[i])
				}
			}
		})
	}
	for _, tc := range fixture.Invalid {
		t.Run("invalid/"+tc.Name, func(t *testing.T) {
			if got, err := client.GitRebasePlanPreview(ctx, commits, tc.Steps); err == nil {
				t.Fatalf("GitRebasePlanPreview() = %+v, nil; want error", got)
			}
		})
	}
}

func TestGitRebasePlanPreviewBoundaries(t *testing.T) {
	const (
		hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	client := NewClient()
	ctx := testContext(t)

	t.Run("empty plan", func(t *testing.T) {
		got, err := client.GitRebasePlanPreview(ctx, nil, nil)
		if err != nil {
			t.Fatalf("empty GitRebasePlanPreview() error: %v", err)
		}
		if got.Issue != nil || got.OutputCommitCount != 0 || len(got.Steps) != 0 || len(got.StartSteps) != 0 {
			t.Fatalf("empty plan = %+v, want nil issue, 0 count, empty slices", got)
		}
	})

	t.Run("unknown commit hash", func(t *testing.T) {
		_, err := client.GitRebasePlanPreview(
			ctx,
			[]RebaseCommit{{Hash: hashA, Message: "one\n"}},
			[]RebaseStep{{Hash: hashB, Action: "pick"}},
		)
		if err == nil {
			t.Fatal("unknown hash returned nil error, want error")
		}
	})

	t.Run("NUL byte in reword message", func(t *testing.T) {
		got, err := client.GitRebasePlanPreview(
			ctx,
			[]RebaseCommit{{Hash: hashA, Message: "one\n"}},
			[]RebaseStep{{Hash: hashA, Action: "reword", Message: new("bad\x00msg")}},
		)
		if err != nil {
			t.Fatalf("GitRebasePlanPreview() error: %v", err)
		}
		if got.Issue == nil || got.Issue.Code != "invalidMessage" || got.Issue.Hash == nil || *got.Issue.Hash != hashA {
			t.Fatalf("issue = %+v, want invalidMessage for %s", got.Issue, hashA)
		}
	})

	t.Run("single oversized message reports step hash", func(t *testing.T) {
		oversized := strings.Repeat("x", 8*1024*1024+1)
		got, err := client.GitRebasePlanPreview(
			ctx,
			[]RebaseCommit{{Hash: hashA, Message: "one\n"}},
			[]RebaseStep{{Hash: hashA, Action: "reword", Message: new(oversized)}},
		)
		if err != nil {
			t.Fatalf("GitRebasePlanPreview() error: %v", err)
		}
		if got.Issue == nil || got.Issue.Code != "invalidMessage" || got.Issue.Hash == nil || *got.Issue.Hash != hashA {
			t.Fatalf("issue = %+v, want invalidMessage for %s", got.Issue, hashA)
		}
	})

	t.Run("combined messages exceeding budget report nil hash", func(t *testing.T) {
		fiveMiB := strings.Repeat("a", 5*1024*1024)
		got, err := client.GitRebasePlanPreview(
			ctx,
			[]RebaseCommit{
				{Hash: hashA, Message: "one\n"},
				{Hash: hashB, Message: "two\n"},
			},
			[]RebaseStep{
				{Hash: hashA, Action: "reword", Message: new(fiveMiB)},
				{Hash: hashB, Action: "reword", Message: new(fiveMiB)},
			},
		)
		if err != nil {
			t.Fatalf("GitRebasePlanPreview() error: %v", err)
		}
		if got.Issue == nil || got.Issue.Code != "invalidMessage" || got.Issue.Hash != nil {
			t.Fatalf("issue = %+v, want invalidMessage with nil hash", got.Issue)
		}
	})
}

func TestValidateRebasePlanPreviewRejectsMalformedResponses(t *testing.T) {
	const (
		hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	)
	steps := []RebaseStep{{Hash: hashA, Action: "pick"}}
	valid := RebasePlanPreview{
		Steps:             []RebasePlanPreviewStep{{Hash: hashA, Action: "pick", Message: "one\n"}},
		StartSteps:        []RebaseStep{{Hash: hashA, Action: "pick"}},
		OutputCommitCount: 1,
	}
	if _, err := validateRebasePlanPreview(valid, steps); err != nil {
		t.Fatalf("valid response rejected: %v", err)
	}
	emptyHash := ""
	cases := []struct {
		name string
		plan RebasePlanPreview
	}{
		{
			name: "output count exceeds input steps",
			plan: RebasePlanPreview{
				Steps:             valid.Steps,
				StartSteps:        valid.StartSteps,
				OutputCommitCount: 2,
			},
		},
		{
			name: "preview step hash mismatch",
			plan: RebasePlanPreview{
				Steps:             []RebasePlanPreviewStep{{Hash: hashB, Action: "pick", Message: "one\n"}},
				StartSteps:        valid.StartSteps,
				OutputCommitCount: 1,
			},
		},
		{
			name: "start step hash mismatch",
			plan: RebasePlanPreview{
				Steps:             valid.Steps,
				StartSteps:        []RebaseStep{{Hash: hashB, Action: "pick"}},
				OutputCommitCount: 1,
			},
		},
		{
			name: "issue with empty hash",
			plan: RebasePlanPreview{
				Issue:             &RebasePlanIssue{Code: "emptyRewordMessage", Hash: &emptyHash},
				Steps:             valid.Steps,
				StartSteps:        valid.StartSteps,
				OutputCommitCount: 1,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := validateRebasePlanPreview(tc.plan, steps); err == nil {
				t.Fatalf("validateRebasePlanPreview() = %+v, nil; want error", got)
			}
		})
	}
}
