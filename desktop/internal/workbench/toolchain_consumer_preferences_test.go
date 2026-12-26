package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const consumerPrefsPluginID = "dev.lithe.test.consumer-prefs"
const consumerPrefsBuildSystemID = "engine"
const consumerPrefsToolID = "dev.lithe.test.consumer-prefs:sdk"

func consumerPrefsManifest() json.RawMessage {
	exePath := "bin/sdk"
	if runtime.GOOS == "windows" {
		exePath = "bin/sdk.exe"
	}
	doc := map[string]any{
		"schemaVersion":    0,
		"id":               consumerPrefsPluginID,
		"displayName":      "Consumer Prefs Test",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires": map[string]any{
			"toolDefinitions": 0,
			"buildSystems":    0,
		},
		"vendor": map[string]any{
			"id":                   "dev.lithe.test",
			"displayName":          "Test",
			"signatureRequirement": "publisherPackage",
		},
		"permissions":      []string{"process.build"},
		"activationEvents": []string{"onBuildSystem:" + consumerPrefsBuildSystemID},
		"languages":        []any{},
		"toolDefinitions": []any{
			map[string]any{
				"id":                consumerPrefsToolID,
				"displayName":       "Synthetic SDK",
				"executableLayouts": []any{map[string]any{"path": exePath}},
				"executables": []any{
					map[string]any{"id": "home", "kind": "environment", "variable": "LITHE_TEST_CONSUMER_SDK_HOME", "path": exePath},
					map[string]any{"id": "shell", "kind": "command", "command": "synthetic-sdk"},
					map[string]any{"id": "detected", "kind": "toolchain", "scope": "installed"},
				},
				"version":      map[string]any{"arguments": []string{"--version"}, "pattern": "SDK (\\d+(?:\\.\\d+)*)"},
				"homeLayouts":  []any{map[string]any{"match": "sdk-*", "home": "."}},
				"discovery":    []any{map[string]any{"root": map[string]any{"kind": "home"}, "pattern": "synthetic-sdks/*"}},
				"homeVariable": "LITHE_TEST_CONSUMER_SDK_HOME",
				"commands":     []string{"synthetic-sdk"},
				"exports":      []any{map[string]any{"name": "LITHE_TEST_CONSUMER_SDK_HOME", "value": "${home}"}},
				"pathPrepend":  []string{"${home}/bin"},
				"launch":       []string{"${executable}", "${arguments}"},
			},
		},
		"buildSystems": []any{
			map[string]any{
				"id":          consumerPrefsBuildSystemID,
				"displayName": "Synthetic Engine",
				"detection":   map[string]any{"markers": []string{"engine.toml"}},
				"invocation": map[string]any{
					"executables": []any{
						map[string]any{"kind": "toolchain", "toolchainID": consumerPrefsToolID},
					},
					"globalArguments": []string{},
				},
				"model": map[string]any{
					"source":  "static",
					"file":    "engine.toml",
					"decoder": "toml",
					"map": map[string]any{
						"projects": []any{map[string]any{"each": "/package", "name": "/name"}},
					},
				},
				"tasks": []any{
					map[string]any{
						"id":          "build",
						"displayName": "Build",
						"group":       "lifecycle",
						"category":    []string{"Lifecycle"},
						"scopes":      []string{"workspace", "project"},
						"arguments":   []string{"build"},
					},
				},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return raw
}

func writeSyntheticSDK(t *testing.T, home string) (string, string) {
	t.Helper()
	exe := filepath.Join(home, "bin", "sdk")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if err := os.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe, []byte("#!/bin/sh\necho SDK 2.0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	resolvedExe, err := filepath.EvalSymlinks(exe)
	if err != nil {
		t.Fatal(err)
	}
	resolvedHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	return resolvedHome, resolvedExe
}

func installConsumerPrefsPlugin(t *testing.T, h *harness, client *core.Client, manifest json.RawMessage) {
	t.Helper()
	pluginRoot := t.TempDir()
	service, err := pluginservice.Open(client, h.app.store, pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	staging, err := pluginpkg.NewStaging(pluginRoot)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, pluginpkg.ManifestFile), manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := pluginpkg.Install(pluginRoot, consumerPrefsPluginID, "1.0.0", staging); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(h.app.store).SetEnabled(consumerPrefsPluginID, true); err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
}

func writeLocalRunFile(t *testing.T, root, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(root, ".lithe", "run", name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeLocalRunJSON(t *testing.T, root, name string, doc map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return writeLocalRunFile(t, root, name, raw)
}

type countingInspectKernel struct {
	*testKernel
	inspectCalls atomic.Int64
}

func (k *countingInspectKernel) InspectRunConfigurations(ctx context.Context, request core.RunConfigInspectRequest) (core.RunConfigInspection, error) {
	k.inspectCalls.Add(1)
	return k.testKernel.InspectRunConfigurations(ctx, request)
}

func newConsumerPrefsHarness(t *testing.T, kernel Kernel, client *core.Client, manifest json.RawMessage) (*harness, *project) {
	t.Helper()
	h := newHarness(t, kernel)
	h.app.store = store.At(t.TempDir())
	installConsumerPrefsPlugin(t, h, client, manifest)
	h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
		return "SDK 2.0\n", 0, nil
	}
	h.open(t.TempDir())
	return h, h.app.project
}

func TestBuildConsumerToolchainPreferences(t *testing.T) {
	manifest := consumerPrefsManifest()
	sdkDefault := filepath.Join(t.TempDir(), "sdk-default")
	sdkConsumer := filepath.Join(t.TempDir(), "sdk-consumer")
	sdkWorkspace := filepath.Join(t.TempDir(), "sdk-workspace")
	sdkNested := filepath.Join(t.TempDir(), "sdk-nested")
	sdkRun := filepath.Join(t.TempDir(), "sdk-run")
	writeSyntheticSDK(t, sdkDefault)
	consumerHome, consumerExe := writeSyntheticSDK(t, sdkConsumer)
	workspaceHome, workspaceExe := writeSyntheticSDK(t, sdkWorkspace)
	nestedHome, _ := writeSyntheticSDK(t, sdkNested)
	runHome, runExe := writeSyntheticSDK(t, sdkRun)
	t.Setenv("LITHE_TEST_CONSUMER_SDK_HOME", sdkDefault)

	instance := buildInstance{
		BuildInstance: core.BuildInstance{Root: ".", BuildSystemID: consumerPrefsBuildSystemID},
		PluginID:      consumerPrefsPluginID,
		Manifest:      manifest,
	}
	consumerID := consumerPrefsPluginID + "/" + consumerPrefsBuildSystemID

	t.Run("consumer override wins in resolveBuildExecutable and resolveBuildRuntimes", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutable failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(consumerExe) {
			t.Fatalf("selected executable = %q, want consumer preference %q", exec.Executable, consumerExe)
		}
		views, err := h.app.resolveBuildRuntimes(ctx, p, h.app.kernel, instance, "Synthetic Engine", h.app.text.Build)
		if err != nil {
			t.Fatalf("resolveBuildRuntimes failed: %v", err)
		}
		if len(views) == 0 || filepath.Clean(views[0].executable) != filepath.Clean(consumerExe) {
			t.Fatalf("runtime views = %+v, want %q", views, consumerExe)
		}
	})

	t.Run("symbolic inherit workspace skips nested directory override", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		subInstance := instance
		subInstance.Root = "nested/child"
		if err := os.MkdirAll(filepath.Join(p.root, subInstance.Root), 0o755); err != nil {
			t.Fatal(err)
		}
		writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"tools": map[string]any{
							consumerPrefsToolID: map[string]any{"home": workspaceHome},
						},
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"inherit": "workspace"},
							},
						},
					},
					"directories": map[string]any{
						"nested": map[string]any{
							"tools": map[string]any{
								consumerPrefsToolID: map[string]any{"home": nestedHome},
							},
						},
						"nested/child": map[string]any{
							"consumers": map[string]any{
								consumerID: map[string]any{
									consumerPrefsToolID: map[string]any{"inherit": "consumer"},
								},
							},
						},
					},
				},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, subInstance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutable failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(workspaceExe) {
			t.Fatalf("selected executable = %q, want workspace preference %q", exec.Executable, workspaceExe)
		}
	})

	t.Run("legacy local.json fallback", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalRunJSON(t, p.root, "local.json", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutable with local.json failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(consumerExe) {
			t.Fatalf("selected executable = %q, want %q", exec.Executable, consumerExe)
		}
	})

	t.Run("malformed local.yaml fails closed", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalRunFile(t, p.root, "local.yaml", []byte("version: [broken"))
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil); err == nil {
			t.Fatal("malformed local.yaml must fail closed")
		}
	})

	t.Run("run tool overrides override consumer preference", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		for _, tc := range []struct {
			name  string
			fixed core.ToolchainFixed
		}{
			{"home", core.ToolchainFixed{Home: runHome}},
			{"executable", core.ToolchainFixed{Executable: runExe}},
		} {
			exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, map[string]core.ToolchainFixed{
				consumerPrefsToolID: tc.fixed,
			})
			if err != nil {
				t.Fatalf("%s override failed: %v", tc.name, err)
			}
			if filepath.Clean(exec.Executable) != filepath.Clean(runExe) {
				t.Fatalf("%s override selected %q, want %q", tc.name, exec.Executable, runExe)
			}
		}
	})

	t.Run("absent local run document skips InspectRunConfigurations", func(t *testing.T) {
		client := core.NewClient()
		spy := &countingInspectKernel{testKernel: &testKernel{Client: client}}
		h, p := newConsumerPrefsHarness(t, spy, client, manifest)
		awaitStateWithin(t, h, 10*time.Second, "initial run configuration refresh to settle", func() bool {
			return !p.runConfigs.loading
		})
		spy.inspectCalls.Store(0)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutable failed: %v", err)
		}
		if got := spy.inspectCalls.Load(); got != 0 {
			t.Fatalf("InspectRunConfigurations calls = %d, want 0 without local run document", got)
		}
		if exec.Executable == "" {
			t.Fatal("expected resolved executable")
		}
	})

	t.Run("mid-discovery modification of local.yaml fails closed with conflict", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		localPath := writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		var once sync.Once
		var mutateErr error
		h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
			once.Do(func() {
				updated, err := json.Marshal(map[string]any{
					"version":        2,
					"configurations": []any{},
					"toolchain": map[string]any{
						"preferences": map[string]any{
							"version": 1,
							"workspace": map[string]any{
								"consumers": map[string]any{
									consumerID: map[string]any{
										consumerPrefsToolID: map[string]any{"home": workspaceHome},
									},
								},
							},
						},
					},
				})
				if err != nil {
					mutateErr = err
					return
				}
				mutateErr = os.WriteFile(localPath, updated, 0o600)
			})
			return "SDK 2.0\n", 0, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if mutateErr != nil {
			t.Fatalf("failed to mutate local.yaml during probe: %v", mutateErr)
		}
		if !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("err = %v, want ErrConsumerPreferencesConflict", err)
		}
	})
}

func TestBuildConsumerIDRequiresBothParts(t *testing.T) {
	if got := buildConsumerID(buildInstance{}); got != "" {
		t.Fatalf("empty instance = %q, want empty", got)
	}
	if got := buildConsumerID(buildInstance{PluginID: "dev.lithe.test.a"}); got != "" {
		t.Fatalf("missing buildSystemID = %q, want empty", got)
	}
	if got := buildConsumerID(buildInstance{BuildInstance: core.BuildInstance{BuildSystemID: "engine"}}); got != "" {
		t.Fatalf("missing pluginID = %q, want empty", got)
	}
	if got := buildConsumerID(buildInstance{PluginID: "dev.lithe.test.a", BuildInstance: core.BuildInstance{BuildSystemID: "engine"}}); got != "dev.lithe.test.a/engine" {
		t.Fatalf("complete instance = %q, want dev.lithe.test.a/engine", got)
	}
}

func TestAddBuildToolHintFailsClosedOnPreferenceErrors(t *testing.T) {
	manifest := consumerPrefsManifest()
	sdkDefault := filepath.Join(t.TempDir(), "sdk-default")
	sdkConsumer := filepath.Join(t.TempDir(), "sdk-consumer")
	writeSyntheticSDK(t, sdkDefault)
	consumerHome, _ := writeSyntheticSDK(t, sdkConsumer)
	t.Setenv("LITHE_TEST_CONSUMER_SDK_HOME", sdkDefault)

	instance := buildInstance{
		BuildInstance: core.BuildInstance{Root: ".", BuildSystemID: consumerPrefsBuildSystemID},
		PluginID:      consumerPrefsPluginID,
		Manifest:      manifest,
	}
	consumerID := consumerPrefsPluginID + "/" + consumerPrefsBuildSystemID

	t.Run("malformed local.yaml aborts preparation", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalRunFile(t, p.root, "local.yaml", []byte("version: [broken"))
		var request core.BuildPlanRequest
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := h.app.addBuildToolHintWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, &request, nil)
		if err == nil {
			t.Fatal("expected fail-closed error on malformed local.yaml")
		}
		if request.Tool != nil {
			t.Fatalf("request.Tool = %+v, want nil on error", request.Tool)
		}
	})

	t.Run("mid-discovery conflict aborts preparation", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		localPath := writeLocalRunJSON(t, p.root, "local.yaml", map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								consumerPrefsToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		var once sync.Once
		var mutateErr error
		h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
			once.Do(func() {
				mutateErr = os.WriteFile(localPath, []byte(`{"version":2,"configurations":[],"toolchain":{"preferences":{"version":1}}}`), 0o600)
			})
			return "SDK 2.0\n", 0, nil
		}
		var request core.BuildPlanRequest
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := h.app.addBuildToolHintWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, &request, nil)
		if mutateErr != nil {
			t.Fatalf("failed to mutate local.yaml during probe: %v", mutateErr)
		}
		if !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("err = %v, want ErrConsumerPreferencesConflict", err)
		}
		if request.Tool != nil {
			t.Fatalf("request.Tool = %+v, want nil on conflict", request.Tool)
		}
	})

	t.Run("terminal run tool override missing aborts preparation", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		missingHome := filepath.Join(t.TempDir(), "does-not-exist")
		var request core.BuildPlanRequest
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := h.app.addBuildToolHintWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, &request, map[string]core.ToolchainFixed{
			consumerPrefsToolID: {Home: missingHome},
		})
		var unavailable *toolchain.UnavailableError
		if !errors.As(err, &unavailable) || !unavailable.Terminal {
			t.Fatalf("err = %v (%T), want terminal UnavailableError", err, err)
		}
		if request.Tool != nil {
			t.Fatalf("request.Tool = %+v, want nil on terminal override error", request.Tool)
		}
	})

	t.Run("nil kernel returns error without reading app field", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := h.app.loadPluginPreferenceSources(ctx, nil, instance.Manifest, p.root); err == nil {
			t.Fatal("expected error for nil kernel in loadPluginPreferenceSources")
		}
		if _, err := h.app.resolveBuildExecutableWithTools(ctx, nil, p, instance, h.app.text.Build, nil); err == nil {
			t.Fatal("expected error for nil kernel")
		}
	})

	t.Run("ordinary missing tool still proceeds without hint", func(t *testing.T) {
		client := core.NewClient()
		h, p := newConsumerPrefsHarness(t, &testKernel{Client: client}, client, manifest)
		t.Setenv("LITHE_TEST_CONSUMER_SDK_HOME", "")
		t.Setenv("PATH", t.TempDir())
		var request core.BuildPlanRequest
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := h.app.addBuildToolHintWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, &request, nil); err != nil {
			t.Fatalf("ordinary missing tool should omit hint without aborting, got %v", err)
		}
		if request.Tool != nil {
			t.Fatalf("request.Tool = %+v, want nil when tool is missing", request.Tool)
		}
	})
}
