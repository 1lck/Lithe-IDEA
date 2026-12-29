package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func TestToolchainProviderRoundPreservesAnswersAtItsDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		var contacted, timedOut []string
		success := core.ToolchainProviderReply{ID: json.RawMessage(`"ready"`), Response: json.RawMessage(`{"result":{}}`)}
		timeout := core.ToolchainProviderReply{ID: json.RawMessage(`"timeout"`), Response: json.RawMessage(`{"error":{}}`)}
		client := ProviderClient{
			Request: func(query context.Context, _, version string, params core.ToolchainQueryParams) (core.ToolchainProviderReply, error) {
				if version != "1.0.0" {
					t.Fatalf("queried provider version %q", version)
				}
				contacted = append(contacted, params.ProviderID)
				if params.ProviderID == "ready" {
					return success, nil
				}
				<-query.Done()
				return core.ToolchainProviderReply{}, query.Err()
			},
			FailureReply: func(replyContext context.Context, params core.ToolchainQueryParams, code string) (core.ToolchainProviderReply, error) {
				if replyContext.Err() != nil || code != core.ToolchainProviderTimeout {
					t.Fatalf("failure reply context = %v, code = %q", replyContext.Err(), code)
				}
				timedOut = append(timedOut, params.ProviderID)
				return timeout, nil
			},
		}
		planned := core.ToolchainDiscoveryPlanTool{Tool: "fixture", Providers: []string{"test:ready", "test:slow", "test:queued"}}
		round, _, err := client.round(ctx, &workspace{platform: "macos"}, nil, planned, ".", nil, map[string]string{"test": "1.0.0"})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(contacted, []string{"ready", "slow"}) || !slices.Equal(timedOut, []string{"slow", "queued"}) {
			t.Fatalf("contacted %v, timed out %v", contacted, timedOut)
		}
		if len(round.answers) != 3 || !slices.Equal(round.answers[0].response, success.Response) ||
			!slices.Equal(round.answers[1].response, timeout.Response) || !slices.Equal(round.answers[2].response, timeout.Response) {
			t.Fatalf("round answers = %+v", round.answers)
		}
	})
}

func TestToolchainProviderRoundHonorsCallerDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		client := ProviderClient{
			Request: func(query context.Context, _, _ string, _ core.ToolchainQueryParams) (core.ToolchainProviderReply, error) {
				<-query.Done()
				return core.ToolchainProviderReply{}, query.Err()
			},
			FailureReply: func(context.Context, core.ToolchainQueryParams, string) (core.ToolchainProviderReply, error) {
				t.Fatal("the caller's deadline was converted into a provider failure")
				return core.ToolchainProviderReply{}, nil
			},
		}
		planned := core.ToolchainDiscoveryPlanTool{Tool: "fixture", Providers: []string{"test:slow"}}
		round, _, err := client.round(ctx, &workspace{platform: "macos"}, nil, planned, ".", nil, map[string]string{"test": "1.0.0"})
		if round != nil || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("round = %+v, error = %v", round, err)
		}
	})
}

func TestLoadKeepsOneManagedDownloadAcrossProviderRetry(t *testing.T) {
	const manifest = `{
  "schemaVersion": 0,
  "id": "dev.lithe.test.retry",
  "displayName": "Toolchain fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"backend": 0, "toolDefinitions": 0, "toolchainProviders": 0},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": ["backend.launch", "toolchains.provide"],
  "backend": {
    "launch": {"kind": "packaged", "path": "provider.exe"}
  },
  "toolchainProviders": [{"id": "fixture", "displayName": "Fixture provider", "tools": ["dev.lithe.test.retry:tool"],
    "watchFiles": [{"reader": "native", "pattern": ".fixture-version"}]}],
  "toolDefinitions": [{
    "id": "dev.lithe.test.retry:tool",
    "displayName": "Fixture tool",
    "executableLayouts": [{"path": "bin/fixture"}],
    "executables": [
      {"id": "provider", "kind": "toolchain", "scope": "project"},
      {"id": "shell", "kind": "command", "command": "fixture-tool"},
      {"id": "installed", "kind": "toolchain", "scope": "installed"}
    ],
    "version": {"arguments": ["--version"], "pattern": "Fixture (\\d+(?:\\.\\d+)*)"},
    "commands": ["fixture-tool"],
    "launch": ["${executable}", "${arguments}"]
  }]
}`
	const pluginID = "dev.lithe.test.retry"
	const toolID = pluginID + ":tool"
	client := core.NewClient()
	providers := &ProviderClient{Decode: client.DecodeToolchainReply}
	t.Cleanup(func() { providers.Invalidate()() })
	var queries int
	providers.Request = func(_ context.Context, _, _ string, params core.ToolchainQueryParams) (core.ToolchainProviderReply, error) {
		queries++
		if queries == 1 {
			providers.Invalidate()()
		}
		response, err := json.Marshal(map[string]any{
			"jsonrpc": "2.0", "id": "fixture",
			"result": map[string]any{"operationID": params.OperationID, "generation": params.Generation, "providerID": params.ProviderID, "installations": []any{}, "statements": []any{}, "watch": []string{}},
		})
		return core.ToolchainProviderReply{ID: json.RawMessage(`"fixture"`), Response: response}, err
	}
	options := fixtureOptions(t.TempDir(), "", nil)
	options.Providers = providers
	options.ProviderScope = &ProviderScope{
		Context:  core.ToolchainQueryContext{ID: "fixture", Generation: 1},
		RootID:   func(string) string { return "root" },
		Validate: func() error { return nil },
	}
	options.Downloads = make(map[string][]Download)
	var factCalls int
	options.ManagedFacts = func(_ context.Context, _ []json.RawMessage, _ []core.ToolchainIdentity, downloads map[string][]Download) (map[string][]string, map[string]string, []ManagedDependency) {
		factCalls++
		downloads[toolID] = append(downloads[toolID], Download{PluginID: pluginID})
		return nil, nil, nil
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	snapshot, err := Load(ctx, client, t.TempDir(), ".", []json.RawMessage{json.RawMessage(manifest)}, options)
	if err != nil {
		t.Fatal(err)
	}
	if queries != 2 || factCalls != 2 {
		t.Fatalf("want one retry, got %d queries and %d managed facts calls", queries, factCalls)
	}
	if len(snapshot.Tools) != 1 || len(snapshot.Tools[0].Downloads) != 1 {
		t.Fatalf("want one download after retry, got tools %+v", snapshot.Tools)
	}
	if len(options.Downloads) != 0 {
		t.Fatalf("Load modified the caller's downloads: %+v", options.Downloads)
	}
}
