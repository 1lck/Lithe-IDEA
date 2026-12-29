package core

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestProjectToolchainReadsPreferencesAndRuntimeExecutables(t *testing.T) {
	rawFixture, err := os.ReadFile(contractfixture.CoreFixture("toolchains/consumer-preferences.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Document json.RawMessage `json:"document"`
	}
	if err := json.Unmarshal(rawFixture, &fixture); err != nil {
		t.Fatal(err)
	}
	ctx := debugContext(t)
	client := NewClient()

	t.Run("empty workspace returns empty runtime map and nil preferences", func(t *testing.T) {
		root := t.TempDir()
		got, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{Root: root, Path: "."})
		if err != nil {
			t.Fatalf("ProjectToolchain empty workspace failed: %v", err)
		}
		if got.Toolchain.RuntimeExecutablePaths == nil || len(got.Toolchain.RuntimeExecutablePaths) != 0 {
			t.Fatalf("RuntimeExecutablePaths = %#v, want non-nil empty map", got.Toolchain.RuntimeExecutablePaths)
		}
		if got.ToolPreferences != nil {
			t.Fatalf("ToolPreferences = %s, want nil", got.ToolPreferences)
		}
		if got.DefinedTools != nil {
			t.Fatalf("DefinedTools = %#v, want nil", got.DefinedTools)
		}
	})

	t.Run("reads local.yaml toolPreferences and local toolchains runtimeExecutablePaths", func(t *testing.T) {
		root := t.TempDir()
		localRun := map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain":      map[string]any{"preferences": json.RawMessage(fixture.Document)},
		}
		writeJSONFile(t, filepath.Join(root, ".lithe", "run", "local.yaml"), localRun)
		savedExe := filepath.Join(t.TempDir(), "runtime", "bin", "sdk")
		writeJSONFile(t, filepath.Join(root, ".lithe", "toolchains", "local.json"), map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				"project-runtime": map[string]any{"executable": savedExe},
			},
		})
		got, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{Root: root, Path: "."})
		if err != nil {
			t.Fatalf("ProjectToolchain failed: %v", err)
		}
		if got.Toolchain.RuntimeExecutablePaths["project-runtime"] != savedExe {
			t.Fatalf("RuntimeExecutablePaths = %#v, want project-runtime=%q", got.Toolchain.RuntimeExecutablePaths, savedExe)
		}
		var wantPrefs, gotPrefs bytes.Buffer
		if err := json.Compact(&wantPrefs, fixture.Document); err != nil {
			t.Fatal(err)
		}
		if err := json.Compact(&gotPrefs, got.ToolPreferences); err != nil {
			t.Fatal(err)
		}
		if gotPrefs.String() != wantPrefs.String() {
			t.Fatalf("ToolPreferences = %s, want %s", gotPrefs.String(), wantPrefs.String())
		}
	})

	t.Run("reads legacy local.json fallback when local.yaml is absent", func(t *testing.T) {
		root := t.TempDir()
		localRun := map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain":      map[string]any{"preferences": json.RawMessage(fixture.Document)},
		}
		writeJSONFile(t, filepath.Join(root, ".lithe", "run", "local.json"), localRun)
		got, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{Root: root, Path: "."})
		if err != nil {
			t.Fatalf("ProjectToolchain legacy local.json failed: %v", err)
		}
		if len(got.ToolPreferences) == 0 {
			t.Fatal("expected ToolPreferences from legacy local.json")
		}
	})

	t.Run("localDocument overrides disk local.yaml", func(t *testing.T) {
		root := t.TempDir()
		writeJSONFile(t, filepath.Join(root, ".lithe", "run", "local.yaml"), map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain":      map[string]any{"preferences": json.RawMessage(fixture.Document)},
		})
		override := json.RawMessage(`{"version":2,"configurations":[],"toolchain":{"preferences":{"version":1}}}`)
		got, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
			Root:          root,
			Path:          ".",
			LocalDocument: override,
		})
		if err != nil {
			t.Fatalf("ProjectToolchain with localDocument failed: %v", err)
		}
		var compacted bytes.Buffer
		if err := json.Compact(&compacted, got.ToolPreferences); err != nil {
			t.Fatal(err)
		}
		if compacted.String() != `{"version":1}` {
			t.Fatalf("ToolPreferences = %s, want {\"version\":1}", compacted.String())
		}
	})
}

func TestProjectToolchainConfigurationDefinedToolsAndRootValidation(t *testing.T) {
	ctx := debugContext(t)
	client := NewClient()
	root := t.TempDir()
	sdkHome := filepath.Join(t.TempDir(), "sdk")
	if err := os.MkdirAll(filepath.Join(root, "services", "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	runs := json.RawMessage(`[
		{
			"projectPath": "services/api",
			"name": "API Server",
			"reference": {
				"pluginID": "dev.lithe.test.project-toolchain",
				"buildSystemID": "engine",
				"root": "services/api",
				"run": "server",
				"projectID": "api",
				"targetID": "main",
				"userArguments": []
			}
		}
	]`)
	gen, err := client.GenerateRunConfigurations(ctx, root, runs)
	if err != nil {
		t.Fatalf("GenerateRunConfigurations failed: %v", err)
	}
	if len(gen.Generated.Configurations) != 1 {
		t.Fatalf("generated count = %d, want 1", len(gen.Generated.Configurations))
	}
	var cfg struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(gen.Generated.Configurations[0], &cfg); err != nil {
		t.Fatal(err)
	}
	providerOpts, err := json.Marshal(ProviderRunOptionsSnapshot{
		RuntimeArguments: []string{},
		Entrypoint:       "",
		Options:          map[string]json.RawMessage{},
		Tools: map[string]map[string]string{
			"dev.lithe.test.project-toolchain:sdk": {"home": sdkHome},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	changes, err := client.UpdateRunConfigurationOptions(ctx, RunOptionsEdit{
		Root:               root,
		Scope:              "local",
		ConfigurationID:    cfg.ID,
		WorkingDirectory:   "services/api",
		Arguments:          "",
		Environment:        map[string]string{},
		ProviderRunOptions: providerOpts,
	})
	if err != nil {
		t.Fatalf("UpdateRunConfigurationOptions failed: %v", err)
	}
	for _, change := range changes {
		target := filepath.Join(root, filepath.FromSlash(change.Path))
		if change.Content == nil {
			if err := os.Remove(target); err != nil && !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, []byte(*change.Content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	got, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
		Root:            root,
		Path:            "services/api",
		ConfigurationID: cfg.ID,
	})
	if err != nil {
		t.Fatalf("ProjectToolchain matching root failed: %v", err)
	}
	want := ToolchainFixed{Home: sdkHome}
	if got.DefinedTools["dev.lithe.test.project-toolchain:sdk"] != want {
		t.Fatalf("DefinedTools = %#v, want %#v", got.DefinedTools, want)
	}

	if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
		Root:            root,
		Path:            "other",
		ConfigurationID: cfg.ID,
	}); err == nil {
		t.Fatal("mismatched provider root must fail closed")
	}

	if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
		Root:            root,
		Path:            "services/api",
		ConfigurationID: "user:missing",
	}); err == nil {
		t.Fatal("missing configurationId must fail closed")
	}

	// Disabled configuration must be rejected as unavailable.
	writeJSONFile(t, filepath.Join(root, ".lithe", "run", "local.yaml"), map[string]any{
		"version": 2,
		"configurations": []any{
			map[string]any{"id": cfg.ID, "disabled": true},
		},
	})
	if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
		Root:            root,
		Path:            "services/api",
		ConfigurationID: cfg.ID,
	}); err == nil {
		t.Fatal("disabled configurationId must fail closed")
	}
}

func TestProjectToolchainRejectsInvalidInputsAndMalformedSources(t *testing.T) {
	ctx := debugContext(t)
	client := NewClient()

	t.Run("invalid relative paths", func(t *testing.T) {
		root := t.TempDir()
		for _, bad := range []string{"../escape", "/abs", "a//b", "a/./b", "a\x01b"} {
			if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{Root: root, Path: bad}); err == nil {
				t.Fatalf("path %q must be rejected", bad)
			}
		}
	})

	t.Run("invalid toolPreferences in localDocument", func(t *testing.T) {
		root := t.TempDir()
		invalid := json.RawMessage(`{"version":2,"configurations":[],"toolchain":{"preferences":{"version":1,"workspace":{"tools":{"dev.lithe.test:sdk":{"inherit":"workspace"}}}}}}`)
		if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{
			Root:          root,
			Path:          ".",
			LocalDocument: invalid,
		}); err == nil {
			t.Fatal("invalid toolPreferences must be rejected")
		}
	})

	t.Run("malformed local toolchains json leaves file bytes unchanged", func(t *testing.T) {
		cases := []struct {
			name string
			body string
		}{
			{"missing toolchains object", `{"version":1}`},
			{"invalid identifier key", `{"version":1,"toolchains":{"Invalid:ID":{"executable":"/tmp/x"}}}`},
			{"non-object entry", `{"version":1,"toolchains":{"runtime-sdk":"/tmp/x"}}`},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				root := t.TempDir()
				target := filepath.Join(root, ".lithe", "toolchains", "local.json")
				if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
				if _, err := client.ProjectToolchain(ctx, RunProjectToolchainRequest{Root: root, Path: "."}); err == nil {
					t.Fatalf("case %q must fail closed", tc.name)
				}
				after, err := os.ReadFile(target)
				if err != nil {
					t.Fatal(err)
				}
				if string(after) != tc.body {
					t.Fatalf("source bytes mutated: got %q, want %q", after, tc.body)
				}
			})
		}
	})
}

func TestProjectToolchainCarriesRemoteWorkspaceBinding(t *testing.T) {
	if payloadOnlyCommands["runConfig.projectToolchain"] {
		t.Fatal("runConfig.projectToolchain must not be in payloadOnlyCommands")
	}
	binding := NewRemoteWorkspace(t.TempDir(), "/srv/repo", nil)
	ctx := WithRemoteWorkspace(debugContext(t), binding)

	var coreErr *Error
	if _, err := NewClient().ProjectToolchain(ctx, RunProjectToolchainRequest{Root: binding.LocalRoot(), Path: "."}); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unattached remote projectToolchain = %v, want %s", err, CodeConnectionClosed)
	}

	binding.Attach("session-run-project-toolchain")
	wire, owner, session, err := remoteWorkspaceRequest(ctx, "runConfig.projectToolchain")
	if err != nil || owner != binding || session == nil || session.id != "session-run-project-toolchain" || wire == nil {
		t.Fatalf("remoteWorkspaceRequest = (%+v, %v, %v, %v), want attached binding", wire, owner, session, err)
	}

	coreErr = nil
	if _, err := NewClient().ProjectToolchain(ctx, RunProjectToolchainRequest{Root: binding.LocalRoot(), Path: "."}); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unknown remote session projectToolchain = %v, want %s", err, CodeConnectionClosed)
	}
}

func writeJSONFile(t *testing.T, path string, doc any) {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
