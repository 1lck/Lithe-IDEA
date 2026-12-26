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

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

const (
	projectToolchainPluginID      = "dev.lithe.test.project-toolchain"
	projectToolchainBuildSystemID = "engine"
	projectToolchainToolID        = "runtime-sdk"
)

func projectToolchainManifest() json.RawMessage {
	exePath := "bin/sdk"
	if runtime.GOOS == "windows" {
		exePath = "bin/sdk.exe"
	}
	doc := map[string]any{
		"schemaVersion":    0,
		"id":               projectToolchainPluginID,
		"displayName":      "Project Toolchain Test",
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
		"activationEvents": []string{"onBuildSystem:" + projectToolchainBuildSystemID},
		"languages":        []any{},
		"toolDefinitions": []any{
			map[string]any{
				"id":                projectToolchainToolID,
				"displayName":       "Synthetic Runtime SDK",
				"executableLayouts": []any{map[string]any{"path": exePath}},
				"executables": []any{
					map[string]any{"id": "home", "kind": "environment", "variable": "LITHE_TEST_PROJECT_RUNTIME_HOME", "path": exePath},
					map[string]any{"id": "shell", "kind": "command", "command": "synthetic-runtime-sdk"},
					map[string]any{"id": "detected", "kind": "toolchain", "scope": "installed"},
				},
				"version":      map[string]any{"arguments": []string{"--version"}, "pattern": "SDK (\\d+(?:\\.\\d+)*)"},
				"homeLayouts":  []any{map[string]any{"match": "sdk-*", "home": "."}},
				"discovery":    []any{map[string]any{"root": map[string]any{"kind": "home"}, "pattern": "synthetic-runtime-sdks/*"}},
				"homeVariable": "LITHE_TEST_PROJECT_RUNTIME_HOME",
				"commands":     []string{"synthetic-runtime-sdk"},
				"exports":      []any{map[string]any{"name": "LITHE_TEST_PROJECT_RUNTIME_HOME", "value": "${home}"}},
				"pathPrepend":  []string{"${home}/bin"},
				"launch":       []string{"${executable}", "${arguments}"},
			},
		},
		"buildSystems": []any{
			map[string]any{
				"id":          projectToolchainBuildSystemID,
				"displayName": "Synthetic Engine",
				"detection":   map[string]any{"markers": []string{"engine.toml"}},
				"invocation": map[string]any{
					"executables": []any{
						map[string]any{"kind": "toolchain", "toolchainID": projectToolchainToolID},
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

func writeProjectToolchainSDK(t *testing.T, home string) (string, string) {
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

func writeLocalToolchainsFile(t *testing.T, root string, data []byte) string {
	t.Helper()
	path := filepath.Join(root, ".lithe", "toolchains", "local.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeLocalToolchainsJSON(t *testing.T, root string, doc map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return writeLocalToolchainsFile(t, root, raw)
}

func newProjectToolchainHarness(t *testing.T, kernel Kernel, client *core.Client, manifest json.RawMessage) (*harness, *project) {
	t.Helper()
	h := newHarness(t, kernel)
	h.app.store = store.At(t.TempDir())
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
	if _, err := pluginpkg.Install(pluginRoot, projectToolchainPluginID, "1.0.0", staging); err != nil {
		t.Fatal(err)
	}
	if err := pluginstate.New(h.app.store).SetEnabled(projectToolchainPluginID, true); err != nil {
		t.Fatal(err)
	}
	h.app.plugins = service
	h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
		return "SDK 2.0\n", 0, nil
	}
	h.open(t.TempDir())
	return h, h.app.project
}

func TestBuildProjectToolchainRuntimeExecutables(t *testing.T) {
	manifest := projectToolchainManifest()
	sdkDefault := filepath.Join(t.TempDir(), "sdk-default")
	sdkSaved := filepath.Join(t.TempDir(), "sdk-saved")
	writeProjectToolchainSDK(t, sdkDefault)
	_, savedExe := writeProjectToolchainSDK(t, sdkSaved)
	t.Setenv("LITHE_TEST_PROJECT_RUNTIME_HOME", sdkDefault)

	instance := buildInstance{
		BuildInstance: core.BuildInstance{Root: ".", BuildSystemID: projectToolchainBuildSystemID},
		PluginID:      projectToolchainPluginID,
		Manifest:      manifest,
	}

	t.Run("saved runtimeExecutablePaths applies without local run document", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalToolchainsJSON(t, p.root, map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				projectToolchainToolID: map[string]any{"executable": savedExe},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutableWithTools failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(savedExe) {
			t.Fatalf("selected executable = %q, want saved runtime executable %q", exec.Executable, savedExe)
		}
	})

	t.Run("malformed local toolchains json fails closed without local run document", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalToolchainsJSON(t, p.root, map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				"INVALID:ID": map[string]any{"executable": savedExe},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if _, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil); err == nil {
			t.Fatal("malformed .lithe/toolchains/local.json must fail closed in resolveBuildExecutableWithTools")
		}
		var request core.BuildPlanRequest
		if err := h.app.addBuildToolHintWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, &request, nil); err == nil {
			t.Fatal("malformed .lithe/toolchains/local.json must fail closed in addBuildToolHintWithTools")
		}
		if request.Tool != nil {
			t.Fatalf("request.Tool = %+v, want nil on malformed local toolchains", request.Tool)
		}
	})

	t.Run("local toolchains json enforces 1 MiB limit with ErrTooLarge", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		prefix := `{"version":1,"toolchains":{}}`
		padded := func(size int) []byte {
			buf := make([]byte, size)
			copy(buf, prefix)
			for i := len(prefix); i < size; i++ {
				buf[i] = ' '
			}
			return buf
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		// Exact 1 MiB valid JSON is accepted.
		writeLocalToolchainsFile(t, p.root, padded(maxLocalToolchainsDocumentBytes))
		if _, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil); err != nil {
			t.Fatalf("1 MiB valid .lithe/toolchains/local.json failed: %v", err)
		}

		// 1 MiB + 1 byte valid JSON fails closed with configfile.ErrTooLarge.
		writeLocalToolchainsFile(t, p.root, padded(maxLocalToolchainsDocumentBytes+1))
		if _, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil); !errors.Is(err, configfile.ErrTooLarge) {
			t.Fatalf("err = %v, want configfile.ErrTooLarge for %d-byte local toolchains json", err, maxLocalToolchainsDocumentBytes+1)
		}
	})
}

func TestNormalizeProjectToolchainPath(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"", "."},
		{"   ", "."},
		{".", "."},
		{"./", "."},
		{"/", "/"},
		{"///", "/"},
		{"nested/child/", "nested/child"},
		{"nested/child///", "nested/child"},
		{"nested/child", "nested/child"},
		{"/nested/", "/nested"},
		{"nested/../other/", "nested/../other"},
	}
	for _, tc := range cases {
		if got := normalizeProjectToolchainPath(tc.input); got != tc.want {
			t.Errorf("normalizeProjectToolchainPath(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

type projectToolchainSpyKernel struct {
	*testKernel
	inspectCalls          atomic.Int64
	projectToolchainCalls atomic.Int64
	mu                    sync.Mutex
	paths                 []string
}

func (k *projectToolchainSpyKernel) InspectRunConfigurations(ctx context.Context, request core.RunConfigInspectRequest) (core.RunConfigInspection, error) {
	k.inspectCalls.Add(1)
	return k.testKernel.InspectRunConfigurations(ctx, request)
}

func (k *projectToolchainSpyKernel) ProjectToolchain(ctx context.Context, request core.RunProjectToolchainRequest) (core.RunProjectToolchain, error) {
	k.projectToolchainCalls.Add(1)
	k.mu.Lock()
	k.paths = append(k.paths, request.Path)
	k.mu.Unlock()
	return k.testKernel.ProjectToolchain(ctx, request)
}

func (k *projectToolchainSpyKernel) recordedPaths() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := make([]string, len(k.paths))
	copy(out, k.paths)
	return out
}

func (k *projectToolchainSpyKernel) resetPaths() {
	k.mu.Lock()
	k.paths = nil
	k.mu.Unlock()
}

func TestBuildProjectToolchainWiringAndPrecedence(t *testing.T) {
	manifest := projectToolchainManifest()
	sdkDefault := filepath.Join(t.TempDir(), "sdk-default")
	sdkSaved := filepath.Join(t.TempDir(), "sdk-saved")
	sdkPin := filepath.Join(t.TempDir(), "sdk-pin")
	sdkConsumer := filepath.Join(t.TempDir(), "sdk-consumer")
	sdkRun := filepath.Join(t.TempDir(), "sdk-run")
	writeProjectToolchainSDK(t, sdkDefault)
	_, savedExe := writeProjectToolchainSDK(t, sdkSaved)
	pinHome, pinExe := writeProjectToolchainSDK(t, sdkPin)
	consumerHome, consumerExe := writeProjectToolchainSDK(t, sdkConsumer)
	runHome, runExe := writeProjectToolchainSDK(t, sdkRun)
	t.Setenv("LITHE_TEST_PROJECT_RUNTIME_HOME", sdkDefault)

	instance := buildInstance{
		BuildInstance: core.BuildInstance{Root: ".", BuildSystemID: projectToolchainBuildSystemID},
		PluginID:      projectToolchainPluginID,
		Manifest:      manifest,
	}
	consumerID := projectToolchainPluginID + "/" + projectToolchainBuildSystemID

	t.Run("precedence run override > consumer preference > directory pin > runtimeExecutablePaths", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalToolchainsJSON(t, p.root, map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				projectToolchainToolID: map[string]any{"executable": savedExe},
			},
			"pins": map[string]any{
				".": map[string]any{
					projectToolchainToolID: map[string]any{"home": pinHome, "version": "2.0", "provider": "host:system"},
				},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()

		// Directory pin beats saved runtimeExecutablePaths.
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("pin resolution failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(pinExe) {
			t.Fatalf("pin executable = %q, want %q", exec.Executable, pinExe)
		}

		// Consumer preference beats directory pin and saved runtimeExecutablePaths.
		runPath := filepath.Join(p.root, ".lithe", "run", "local.yaml")
		if err := os.MkdirAll(filepath.Dir(runPath), 0o755); err != nil {
			t.Fatal(err)
		}
		runDoc, err := json.Marshal(map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								projectToolchainToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(runPath, runDoc, 0o600); err != nil {
			t.Fatal(err)
		}
		exec, err = h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("consumer preference resolution failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(consumerExe) {
			t.Fatalf("consumer executable = %q, want %q", exec.Executable, consumerExe)
		}

		// Explicit run override beats consumer preference, pin, and saved runtimeExecutablePaths.
		exec, err = h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, map[string]core.ToolchainFixed{
			projectToolchainToolID: {Home: runHome},
		})
		if err != nil {
			t.Fatalf("run override resolution failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(runExe) {
			t.Fatalf("run override executable = %q, want %q", exec.Executable, runExe)
		}
	})

	t.Run("absent local sources skip both ProjectToolchain and InspectRunConfigurations", func(t *testing.T) {
		client := core.NewClient()
		spy := &projectToolchainSpyKernel{testKernel: &testKernel{Client: client}}
		h, p := newProjectToolchainHarness(t, spy, client, manifest)
		awaitStateWithin(t, h, 10*time.Second, "initial run configuration refresh to settle", func() bool {
			return !p.runConfigs.loading
		})
		spy.inspectCalls.Store(0)
		spy.projectToolchainCalls.Store(0)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutableWithTools failed: %v", err)
		}
		if exec.Executable == "" {
			t.Fatal("expected resolved executable")
		}
		if got := spy.projectToolchainCalls.Load(); got != 0 {
			t.Fatalf("ProjectToolchain calls = %d, want 0", got)
		}
		if got := spy.inspectCalls.Load(); got != 0 {
			t.Fatalf("InspectRunConfigurations calls = %d, want 0", got)
		}
	})

	t.Run("present local.yaml calls ProjectToolchain with provider relative path instead of InspectRunConfigurations", func(t *testing.T) {
		client := core.NewClient()
		spy := &projectToolchainSpyKernel{testKernel: &testKernel{Client: client}}
		h, p := newProjectToolchainHarness(t, spy, client, manifest)
		subInstance := instance
		subInstance.Root = "nested/child"
		if err := os.MkdirAll(filepath.Join(p.root, subInstance.Root), 0o755); err != nil {
			t.Fatal(err)
		}
		runPath := filepath.Join(p.root, ".lithe", "run", "local.yaml")
		if err := os.MkdirAll(filepath.Dir(runPath), 0o755); err != nil {
			t.Fatal(err)
		}
		runDoc, err := json.Marshal(map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								projectToolchainToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(runPath, runDoc, 0o600); err != nil {
			t.Fatal(err)
		}
		awaitStateWithin(t, h, 10*time.Second, "initial run configuration refresh to settle", func() bool {
			return !p.runConfigs.loading
		})
		spy.inspectCalls.Store(0)
		spy.projectToolchainCalls.Store(0)
		spy.resetPaths()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, subInstance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutableWithTools failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(consumerExe) {
			t.Fatalf("executable = %q, want %q", exec.Executable, consumerExe)
		}
		if got := spy.inspectCalls.Load(); got != 0 {
			t.Fatalf("InspectRunConfigurations calls = %d, want 0", got)
		}
		if got := spy.projectToolchainCalls.Load(); got == 0 {
			t.Fatal("ProjectToolchain was not called")
		}
		paths := spy.recordedPaths()
		if len(paths) == 0 || paths[0] != "nested/child" {
			t.Fatalf("ProjectToolchain paths = %v, want nested/child", paths)
		}
	})

	t.Run("local.yaml takes precedence over legacy local.json", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		runDir := filepath.Join(p.root, ".lithe", "run")
		if err := os.MkdirAll(runDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeRunDoc := func(name, home string) {
			t.Helper()
			doc, err := json.Marshal(map[string]any{
				"version":        2,
				"configurations": []any{},
				"toolchain": map[string]any{
					"preferences": map[string]any{
						"version": 1,
						"workspace": map[string]any{
							"consumers": map[string]any{
								consumerID: map[string]any{
									projectToolchainToolID: map[string]any{"home": home},
								},
							},
						},
					},
				},
			})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(runDir, name), doc, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		writeRunDoc("local.yaml", consumerHome)
		writeRunDoc("local.json", runHome)
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if err != nil {
			t.Fatalf("resolveBuildExecutableWithTools failed: %v", err)
		}
		if filepath.Clean(exec.Executable) != filepath.Clean(consumerExe) {
			t.Fatalf("executable = %q, want %q from local.yaml (not legacy local.json %q)", exec.Executable, consumerExe, runExe)
		}
	})

	t.Run("creating local toolchains json mid-discovery when only local.yaml existed fails closed with conflict", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		runPath := filepath.Join(p.root, ".lithe", "run", "local.yaml")
		if err := os.MkdirAll(filepath.Dir(runPath), 0o755); err != nil {
			t.Fatal(err)
		}
		runDoc, err := json.Marshal(map[string]any{
			"version":        2,
			"configurations": []any{},
			"toolchain": map[string]any{
				"preferences": map[string]any{
					"version": 1,
					"workspace": map[string]any{
						"consumers": map[string]any{
							consumerID: map[string]any{
								projectToolchainToolID: map[string]any{"home": consumerHome},
							},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(runPath, runDoc, 0o600); err != nil {
			t.Fatal(err)
		}
		toolchainsPath := filepath.Join(p.root, ".lithe", "toolchains", "local.json")
		var once sync.Once
		var mutateErr error
		h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
			once.Do(func() {
				if err := os.MkdirAll(filepath.Dir(toolchainsPath), 0o755); err != nil {
					mutateErr = err
					return
				}
				mutateErr = os.WriteFile(toolchainsPath, []byte(`{"version":1,"toolchains":{}}`), 0o600)
			})
			return "SDK 2.0\n", 0, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err = h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if mutateErr != nil {
			t.Fatalf("failed to create local toolchains json during probe: %v", mutateErr)
		}
		if !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("err = %v, want ErrConsumerPreferencesConflict", err)
		}
	})

	t.Run("mid-discovery modification of local toolchains json fails closed with conflict", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		toolchainsPath := writeLocalToolchainsJSON(t, p.root, map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				projectToolchainToolID: map[string]any{"executable": savedExe},
			},
		})
		var once sync.Once
		var mutateErr error
		h.app.toolchainProbe = func(_ context.Context, _ string, _ []string) (string, int, error) {
			once.Do(func() {
				mutateErr = os.WriteFile(toolchainsPath, []byte(`{"version":1,"toolchains":{}}`), 0o600)
			})
			return "SDK 2.0\n", 0, nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
		if mutateErr != nil {
			t.Fatalf("failed to mutate local toolchains json during probe: %v", mutateErr)
		}
		if !errors.Is(err, toolchain.ErrConsumerPreferencesConflict) {
			t.Fatalf("err = %v, want ErrConsumerPreferencesConflict", err)
		}
	})

	t.Run("concurrent resolveBuildExecutableWithTools calls are race-free", func(t *testing.T) {
		client := core.NewClient()
		h, p := newProjectToolchainHarness(t, &testKernel{Client: client}, client, manifest)
		writeLocalToolchainsJSON(t, p.root, map[string]any{
			"version": 1,
			"toolchains": map[string]any{
				projectToolchainToolID: map[string]any{"executable": savedExe},
			},
		})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		const workers = 4
		errs := make([]error, workers)
		exes := make([]string, workers)
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := range workers {
			go func(idx int) {
				defer wg.Done()
				exec, err := h.app.resolveBuildExecutableWithTools(ctx, h.app.kernel, p, instance, h.app.text.Build, nil)
				errs[idx] = err
				exes[idx] = exec.Executable
			}(i)
		}
		wg.Wait()
		for i := range workers {
			if errs[i] != nil {
				t.Fatalf("worker %d failed: %v", i, errs[i])
			}
			if filepath.Clean(exes[i]) != filepath.Clean(savedExe) {
				t.Fatalf("worker %d executable = %q, want %q", i, exes[i], savedExe)
			}
		}
	})
}
