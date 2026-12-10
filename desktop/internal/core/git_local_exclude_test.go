package core

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitLocalExcludePlanMatchesCoreFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/local-exclude-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name    string `json:"name"`
			Request struct {
				Path           string `json:"path"`
				ExistingBase64 []byte `json:"existingBase64"`
				IgnoreCase     bool   `json:"ignoreCase"`
			} `json:"request"`
			Addition string `json:"addition"`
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
		t.Fatal("local exclude fixture is missing cases or invalid entries")
	}

	client := NewClient()
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			got, err := client.GitLocalExcludePlan(testContext(t), tc.Request.Path, tc.Request.ExistingBase64, tc.Request.IgnoreCase)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.Addition {
				t.Fatalf("addition = %q, want %q", got, tc.Addition)
			}
		})
	}
	for _, tc := range fixture.Invalid {
		t.Run("invalid/"+tc.Name, func(t *testing.T) {
			var response struct {
				Addition string `json:"addition"`
			}
			err := client.Execute(testContext(t), "git.localExcludePlan", tc.Request, &response)
			requireCode(t, err, CodeInvalidRequest)

			var typed struct {
				Path           string `json:"path"`
				ExistingBase64 []byte `json:"existingBase64"`
				IgnoreCase     bool   `json:"ignoreCase"`
			}
			if json.Unmarshal(tc.Request, &typed) == nil {
				_, err := client.GitLocalExcludePlan(testContext(t), typed.Path, typed.ExistingBase64, typed.IgnoreCase)
				var coreErr *Error
				if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
					t.Fatalf("GitLocalExcludePlan(%s) error = %v, want %s", tc.Request, err, CodeInvalidRequest)
				}
			}
		})
	}
}

func TestGitWatchContextIgnoreCase(t *testing.T) {
	repo := committedRepository(t)
	client := NewClient()
	ctx := testContext(t)

	runGit(t, repo, "config", "core.ignoreCase", "true")
	watch, ok, err := client.GitWatchContextOf(ctx, repo)
	if err != nil || !ok || watch.IgnoreCase != nil {
		t.Fatalf("GitWatchContextOf(ignoreCase=true) = %+v, %v, %v; want omitted ignoreCase", watch, ok, err)
	}
	watch, ok, err = client.GitWatchContextWithIgnoreCase(ctx, repo)
	if err != nil || !ok || watch.IgnoreCase == nil || !*watch.IgnoreCase {
		t.Fatalf("GitWatchContextWithIgnoreCase(true) = %+v, %v, %v; want ignoreCase=true", watch, ok, err)
	}

	runGit(t, repo, "config", "core.ignoreCase", "false")
	watch, ok, err = client.GitWatchContextWithIgnoreCase(ctx, repo)
	if err != nil || !ok || watch.IgnoreCase == nil || *watch.IgnoreCase {
		t.Fatalf("GitWatchContextWithIgnoreCase(false) = %+v, %v, %v; want ignoreCase=false", watch, ok, err)
	}

	if _, ok, err := client.GitWatchContextWithIgnoreCase(ctx, t.TempDir()); err != nil || ok {
		t.Fatalf("GitWatchContextWithIgnoreCase(outside) = %v, %v; want no context", ok, err)
	}
}
