package core

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitNormalizeChangeTargetsFollowSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/change-targets-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Targets []GitChangeTarget `json:"targets"`
			} `json:"request"`
			Indices []int `json:"indices"`
		} `json:"cases"`
		Invalid []struct {
			Name    string          `json:"name"`
			Request json.RawMessage `json:"request"`
		} `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 || len(fixture.Invalid) == 0 {
		t.Fatalf("fixture cases=%d invalid=%d, want both non-empty", len(fixture.Cases), len(fixture.Invalid))
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.GitNormalizeChangeTargets(ctx, tc.Request.Targets)
			if err != nil {
				t.Fatalf("GitNormalizeChangeTargets() error = %v", err)
			}
			if got == nil {
				t.Fatal("GitNormalizeChangeTargets() returned nil slice, want non-nil")
			}
			if !slices.Equal(got, tc.Indices) {
				t.Fatalf("indices = %v, want %v", got, tc.Indices)
			}
		})
	}
	for _, tc := range fixture.Invalid {
		t.Run("invalid/"+tc.Name, func(t *testing.T) {
			var parsed struct {
				Targets []GitChangeTarget `json:"targets"`
			}
			var coreErr *Error
			if tc.Name == "unknown field" {
				var out struct {
					Indices []int `json:"indices"`
				}
				err := client.Execute(ctx, "git.normalizeChangeTargets", tc.Request, &out)
				if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
					t.Fatalf("raw Execute error = %v, want %s", err, CodeInvalidRequest)
				}
				return
			}
			if err := json.Unmarshal(tc.Request, &parsed); err != nil {
				t.Fatalf("unmarshal invalid fixture %q: %v", tc.Name, err)
			}
			got, err := client.GitNormalizeChangeTargets(ctx, parsed.Targets)
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("GitNormalizeChangeTargets() = %v, %v; want %s", got, err, CodeInvalidRequest)
			}
		})
	}

	got, err := client.GitNormalizeChangeTargets(ctx, nil)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("nil targets = %v (nil=%v), %v; want non-nil empty slice", got, got == nil, err)
	}
}

func TestGitNormalizeChangeTargetsIsPayloadOnlyOverRemoteWorkspace(t *testing.T) {
	if !payloadOnlyCommands["git.normalizeChangeTargets"] {
		t.Fatal("git.normalizeChangeTargets must be in payloadOnlyCommands")
	}
	client := NewClient()
	binding := NewRemoteWorkspace("/cache/remote/1/abc/repo", "/srv/repo", nil)
	targets := []GitChangeTarget{
		{Root: "/srv/repo", Path: "bulk/", UntrackedDirectory: true},
		{Root: "/srv/repo", Path: "bulk/f000.txt"},
		{Root: "/srv/repo", Path: "bulk-other.txt"},
	}
	for _, attached := range []bool{false, true} {
		if attached {
			binding.Attach("session-7")
		}
		ctx := WithRemoteWorkspace(context.Background(), binding)
		if wire, _, _, err := remoteWorkspaceRequest(ctx, "git.normalizeChangeTargets"); wire != nil || err != nil {
			t.Fatalf("attached=%v remoteWorkspaceRequest = %+v, %v; want nil, nil", attached, wire, err)
		}
		got, err := client.GitNormalizeChangeTargets(ctx, targets)
		if err != nil {
			t.Fatalf("attached=%v GitNormalizeChangeTargets() error = %v", attached, err)
		}
		if want := []int{0, 2}; !slices.Equal(got, want) {
			t.Fatalf("attached=%v indices = %v, want %v", attached, got, want)
		}
	}
}

func TestGitChangeIsUntrackedDirectorySummary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change GitChange
		want   bool
	}{
		{"summary directory", GitChange{Path: "bulk/", Status: "??", Untracked: true, UntrackedFileCount: 105}, true},
		{"malformed summary without trailing slash", GitChange{Path: "bulk", Status: "??", Untracked: true, UntrackedFileCount: 105}, true},
		{"nested repository", GitChange{Path: "nested/", Status: "??", Untracked: true, UntrackedFileCount: 0}, false},
		{"plain untracked file", GitChange{Path: "a.txt", Status: "??", Untracked: true}, false},
		{"tracked file", GitChange{Path: "a.txt", Status: " M", Worktree: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.change.IsUntrackedDirectorySummary(); got != tc.want {
				t.Fatalf("IsUntrackedDirectorySummary(%+v) = %v, want %v", tc.change, got, tc.want)
			}
		})
	}
}
