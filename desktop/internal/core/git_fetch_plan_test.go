package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestGitFetchPlanMatchesSharedFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/fetch-plan-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name            string          `json:"name"`
			Options         json.RawMessage `json:"options"`
			ExpectedOptions GitFetchOptions `json:"expectedOptions"`
			Arguments       []string        `json:"arguments"`
		} `json:"cases"`
		InvalidRemotes []string `json:"invalidRemotes"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 || len(fixture.InvalidRemotes) == 0 {
		t.Fatalf("unexpected fixture size: cases=%d invalidRemotes=%d", len(fixture.Cases), len(fixture.InvalidRemotes))
	}

	client := NewClient()
	ctx := testContext(t)
	for _, tc := range fixture.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			opts := DefaultGitFetchOptions()
			if err := json.Unmarshal(tc.Options, &opts); err != nil {
				t.Fatalf("unmarshal options: %v", err)
			}
			plan, err := client.GitFetchPlan(ctx, opts, "")
			if err != nil {
				t.Fatalf("GitFetchPlan(%+v) error: %v", opts, err)
			}
			if !reflect.DeepEqual(plan.Options, tc.ExpectedOptions) {
				t.Fatalf("options = %+v, want %+v", plan.Options, tc.ExpectedOptions)
			}
			if !slices.Equal(plan.Arguments, tc.Arguments) {
				t.Fatalf("arguments = %v, want %v", plan.Arguments, tc.Arguments)
			}
			if plan.Commands != nil {
				t.Fatalf("commands = %v, want nil without root", plan.Commands)
			}
		})
	}
	for _, remote := range fixture.InvalidRemotes {
		t.Run("invalid_remote/"+remote, func(t *testing.T) {
			opts := DefaultGitFetchOptions()
			r := remote
			opts.Remote = &r
			_, err := client.GitFetchPlan(ctx, opts, "")
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
				t.Fatalf("GitFetchPlan(remote=%q) err = %v, want invalid_request", remote, err)
			}
		})
	}
	t.Run("prune_tags_without_prune", func(t *testing.T) {
		opts := DefaultGitFetchOptions()
		opts.Prune = false
		opts.Tags = GitFetchTagsPrune
		_, err := client.GitFetchPlan(ctx, opts, "")
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want invalid_request", err)
		}
	})
	t.Run("invalid_submodules_enum", func(t *testing.T) {
		opts := DefaultGitFetchOptions()
		opts.Submodules = GitFetchSubmodules("sometimes")
		_, err := client.GitFetchPlan(ctx, opts, "")
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want invalid_request", err)
		}
	})
}

func TestGitFetchPlanWithRepositoryRespectsSkipFetchAllFixture(t *testing.T) {
	data, err := os.ReadFile(contractfixture.CoreFixture("git/fetch-skip-boolean-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name          string `json:"name"`
			Configuration string `json:"configuration"`
			Skipped       bool   `json:"skipped"`
		} `json:"cases"`
		Invalid string `json:"invalid"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 || fixture.Invalid == "" {
		t.Fatalf("unexpected skip fixture: cases=%d invalid=%q", len(fixture.Cases), fixture.Invalid)
	}

	bare, mine, _ := remoteWithClones(t)
	runGit(t, mine, "remote", "add", "secondary", bare)
	configPath := filepath.Join(mine, ".git", "config")
	baseConfig, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	writeSecondarySkip := func(t *testing.T, line string) {
		t.Helper()
		content := string(baseConfig)
		if line != "" {
			content += "\n[remote \"secondary\"]\n\t" + line + "\n"
		}
		if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		// log-exempt: 预期的缺失：测试结束后恢复临时仓库配置；若目录已清理则无需处理。
		_ = os.WriteFile(configPath, baseConfig, 0o600)
	})

	client := NewClient()
	ctx := testContext(t)

	t.Run("single_configured_remote", func(t *testing.T) {
		writeSecondarySkip(t, "")
		origin := "origin"
		opts := DefaultGitFetchOptions()
		opts.Remote = &origin
		plan, err := client.GitFetchPlan(ctx, opts, mine)
		if err != nil {
			t.Fatalf("GitFetchPlan(origin) error: %v", err)
		}
		if len(plan.Commands) != 1 {
			t.Fatalf("commands = %v, want 1 command", plan.Commands)
		}
		cmd := plan.Commands[0]
		if len(cmd) < 2 || cmd[len(cmd)-2] != "--" || cmd[len(cmd)-1] != "origin" {
			t.Fatalf("command = %v, want trailing [-- origin]", cmd)
		}
	})

	t.Run("unconfigured_remote_rejected", func(t *testing.T) {
		writeSecondarySkip(t, "")
		missing := "missing"
		opts := DefaultGitFetchOptions()
		opts.Remote = &missing
		_, err := client.GitFetchPlan(ctx, opts, mine)
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want invalid_request", err)
		}
	})

	for _, tc := range fixture.Cases {
		t.Run("skipFetchAll/"+tc.Name, func(t *testing.T) {
			writeSecondarySkip(t, tc.Configuration)
			plan, err := client.GitFetchPlan(ctx, DefaultGitFetchOptions(), mine)
			if err != nil {
				t.Fatalf("GitFetchPlan(config=%q) error: %v", tc.Configuration, err)
			}
			wantRemotes := []string{"origin", "secondary"}
			if tc.Skipped {
				wantRemotes = []string{"origin"}
			}
			if len(plan.Commands) != len(wantRemotes) {
				t.Fatalf("commands = %v, want remotes %v", plan.Commands, wantRemotes)
			}
			for i, want := range wantRemotes {
				cmd := plan.Commands[i]
				if len(cmd) < 2 || cmd[len(cmd)-2] != "--" || cmd[len(cmd)-1] != want {
					t.Fatalf("commands[%d] = %v, want trailing [-- %s]", i, cmd, want)
				}
			}
		})
	}

	t.Run("skipFetchAll/invalid", func(t *testing.T) {
		writeSecondarySkip(t, fixture.Invalid)
		if _, err := client.GitFetchPlan(ctx, DefaultGitFetchOptions(), mine); err == nil {
			t.Fatalf("expected error for invalid skipFetchAll %q", fixture.Invalid)
		}
	})

	t.Run("all_remotes_skipped", func(t *testing.T) {
		content := fmt.Sprintf("%s\n[remote \"origin\"]\n\tskipFetchAll = true\n[remote \"secondary\"]\n\tskipFetchAll = true\n", string(baseConfig))
		if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := client.GitFetchPlan(ctx, DefaultGitFetchOptions(), mine)
		var coreErr *Error
		if !errors.As(err, &coreErr) || coreErr.Code != CodeInvalidRequest {
			t.Fatalf("err = %v, want invalid_request", err)
		}
	})
}

func TestValidateGitFetchPlanResponseRejectsMalformedPayloads(t *testing.T) {
	str := func(s string) *string { return &s }
	validOpts := DefaultGitFetchOptions()
	cases := []struct {
		name     string
		raw      gitFetchPlanWireResponse
		withRoot bool
	}{
		{
			name: "missing_options",
			raw:  gitFetchPlanWireResponse{Arguments: []*string{str("fetch")}},
		},
		{
			name: "empty_arguments",
			raw:  gitFetchPlanWireResponse{Options: &validOpts},
		},
		{
			name: "nil_argument_element",
			raw:  gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{nil}},
		},
		{
			name: "empty_argument_element",
			raw:  gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("")}},
		},
		{
			name:     "missing_commands_with_root",
			raw:      gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("fetch")}},
			withRoot: true,
		},
		{
			name:     "empty_command_with_root",
			raw:      gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("fetch")}, Commands: [][]*string{{}}},
			withRoot: true,
		},
		{
			name:     "nil_command_arg_with_root",
			raw:      gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("fetch")}, Commands: [][]*string{{nil}}},
			withRoot: true,
		},
		{
			name:     "empty_command_arg_with_root",
			raw:      gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("fetch")}, Commands: [][]*string{{str("")}}},
			withRoot: true,
		},
		{
			name:     "unexpected_commands_without_root",
			raw:      gitFetchPlanWireResponse{Options: &validOpts, Arguments: []*string{str("fetch")}, Commands: [][]*string{{str("fetch")}}},
			withRoot: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateGitFetchPlanResponse(tc.raw, tc.withRoot)
			var coreErr *Error
			if !errors.As(err, &coreErr) || coreErr.Code != CodeParseFailed {
				t.Fatalf("err = %v, want parse_failed", err)
			}
		})
	}
}
