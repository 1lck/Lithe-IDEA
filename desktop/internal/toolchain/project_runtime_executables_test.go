package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func projectRuntimeTestManifest(pluginID, toolID string) json.RawMessage {
	exePath := "bin/sdk"
	if runtime.GOOS == "windows" {
		exePath = "bin/sdk.exe"
	}
	doc := map[string]any{
		"schemaVersion":    0,
		"id":               pluginID,
		"displayName":      "Project Runtime Test",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]any{"toolDefinitions": 0},
		"vendor": map[string]any{
			"id":                   "dev.lithe.test",
			"displayName":          "Test",
			"signatureRequirement": "publisherPackage",
		},
		"permissions":      []string{"process.build"},
		"activationEvents": []string{},
		"languages":        []any{},
		"toolDefinitions": []any{
			map[string]any{
				"id":                toolID,
				"displayName":       "Synthetic Runtime SDK",
				"executableLayouts": []any{map[string]any{"path": exePath}},
				"executables": []any{
					map[string]any{"id": "home", "kind": "environment", "variable": "LITHE_TEST_TOOLCHAIN_RT_HOME", "path": exePath},
					map[string]any{"id": "shell", "kind": "command", "command": "synthetic-runtime-sdk"},
					map[string]any{"id": "detected", "kind": "toolchain", "scope": "installed"},
				},
				"version":      map[string]any{"arguments": []string{"--version"}, "pattern": "SDK (\\d+(?:\\.\\d+)*)"},
				"homeLayouts":  []any{map[string]any{"match": "sdk-*", "home": "."}},
				"homeVariable": "LITHE_TEST_TOOLCHAIN_RT_HOME",
				"commands":     []string{"synthetic-runtime-sdk"},
				"exports":      []any{map[string]any{"name": "LITHE_TEST_TOOLCHAIN_RT_HOME", "value": "${home}"}},
				"pathPrepend":  []string{"${home}/bin"},
				"launch":       []string{"${executable}", "${arguments}"},
			},
		},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		panic(err)
	}
	return raw
}

func writeProjectRuntimeSDK(t *testing.T, home string) (string, string) {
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

func TestResolveAppliesProjectRuntimeExecutablesPrecedence(t *testing.T) {
	const (
		pluginID = "dev.lithe.test.project-runtime"
		toolID   = "runtime-sdk"
		consumer = pluginID + "/engine"
	)
	manifest := projectRuntimeTestManifest(pluginID, toolID)
	manifests := []json.RawMessage{manifest}
	client := core.NewClient()
	probe := func(_ context.Context, _ string, _ []string) (string, int, error) {
		return "SDK 2.0\n", 0, nil
	}

	defaultHome, _ := writeProjectRuntimeSDK(t, filepath.Join(t.TempDir(), "sdk-default"))
	savedHome, savedExe := writeProjectRuntimeSDK(t, filepath.Join(t.TempDir(), "sdk-saved"))
	pinHome, pinExe := writeProjectRuntimeSDK(t, filepath.Join(t.TempDir(), "sdk-pin"))
	prefHome, prefExe := writeProjectRuntimeSDK(t, filepath.Join(t.TempDir(), "sdk-pref"))
	runHome, runExe := writeProjectRuntimeSDK(t, filepath.Join(t.TempDir(), "sdk-run"))
	_ = savedHome
	_ = runHome

	baseOptions := func(root string) Options {
		return Options{
			GlobalRoot:  t.TempDir(),
			Platform:    PlatformName(runtime.GOOS),
			Environment: map[string]string{"LITHE_TEST_TOOLCHAIN_RT_HOME": defaultHome},
			Probe:       probe,
			Consumer:    consumer,
			ProjectRuntimeExecutables: map[string]string{
				toolID: savedExe,
			},
		}
	}

	t.Run("saved runtime executable wins over environment default", func(t *testing.T) {
		root := t.TempDir()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		got, err := Resolve(ctx, client, root, ".", toolID, "", nil, manifests, baseOptions(root))
		if err != nil {
			t.Fatalf("Resolve failed: %v", err)
		}
		if filepath.Clean(got.Executable) != filepath.Clean(savedExe) {
			t.Fatalf("Executable = %q, want saved runtime executable %q", got.Executable, savedExe)
		}
	})

	t.Run("directory pin beats saved runtime executable", func(t *testing.T) {
		root := t.TempDir()
		pinDoc, err := json.Marshal(map[string]any{
			"version":    1,
			"toolchains": map[string]any{toolID: map[string]any{"executable": savedExe}},
			"pins": map[string]any{
				".": map[string]any{
					toolID: map[string]any{"home": pinHome, "version": "2.0", "provider": "host:system"},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		pinPath := filepath.Join(root, ".lithe", "toolchains", "local.json")
		if err := os.MkdirAll(filepath.Dir(pinPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(pinPath, pinDoc, 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		got, err := Resolve(ctx, client, root, ".", toolID, "", nil, manifests, baseOptions(root))
		if err != nil {
			t.Fatalf("Resolve failed: %v", err)
		}
		if filepath.Clean(got.Executable) != filepath.Clean(pinExe) {
			t.Fatalf("Executable = %q, want directory pin %q", got.Executable, pinExe)
		}
	})

	t.Run("consumer preference beats directory pin and saved runtime executable", func(t *testing.T) {
		root := t.TempDir()
		opts := baseOptions(root)
		prefs, err := json.Marshal(map[string]any{
			"version": 1,
			"workspace": map[string]any{
				"consumers": map[string]any{
					consumer: map[string]any{
						toolID: map[string]any{"home": prefHome},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		opts.ConsumerPreferences = prefs
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := os.MkdirAll(filepath.Join(root, ".lithe", "toolchains"), 0o755); err != nil {
			t.Fatal(err)
		}
		pinDoc, err := json.Marshal(map[string]any{
			"version":    1,
			"toolchains": map[string]any{toolID: map[string]any{"executable": savedExe}},
			"pins": map[string]any{
				".": map[string]any{
					toolID: map[string]any{"home": pinHome, "version": "2.0", "provider": "host:system"},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".lithe", "toolchains", "local.json"), pinDoc, 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Resolve(ctx, client, root, ".", toolID, "", nil, manifests, opts)
		if err != nil {
			t.Fatalf("Resolve failed: %v", err)
		}
		if filepath.Clean(got.Executable) != filepath.Clean(prefExe) {
			t.Fatalf("Executable = %q, want consumer preference %q", got.Executable, prefExe)
		}
	})

	t.Run("explicit run override beats consumer preference and saved runtime executable", func(t *testing.T) {
		root := t.TempDir()
		opts := baseOptions(root)
		prefs, err := json.Marshal(map[string]any{
			"version": 1,
			"workspace": map[string]any{
				"consumers": map[string]any{
					consumer: map[string]any{
						toolID: map[string]any{"home": prefHome},
					},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		opts.ConsumerPreferences = prefs
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		got, err := Resolve(ctx, client, root, ".", toolID, "", &Fixed{Executable: runExe}, manifests, opts)
		if err != nil {
			t.Fatalf("Resolve failed: %v", err)
		}
		if filepath.Clean(got.Executable) != filepath.Clean(runExe) {
			t.Fatalf("Executable = %q, want run override %q", got.Executable, runExe)
		}
	})

	t.Run("missing saved runtime executable fails closed with terminal error", func(t *testing.T) {
		root := t.TempDir()
		opts := baseOptions(root)
		missing := filepath.Join(t.TempDir(), "missing", "bin", "sdk")
		opts.ProjectRuntimeExecutables = map[string]string{toolID: missing}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_, err := Resolve(ctx, client, root, ".", toolID, "", nil, manifests, opts)
		var unavailable *UnavailableError
		if !errors.As(err, &unavailable) || !unavailable.Terminal {
			t.Fatalf("err = %v (%T), want terminal UnavailableError", err, err)
		}
	})

	t.Run("empty directory normalizes once and avoids duplicate ResolveToolchainPins", func(t *testing.T) {
		root := t.TempDir()
		spy := &pinSpyKernel{Client: client}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		got, err := Resolve(ctx, spy, root, "", toolID, "", nil, manifests, baseOptions(root))
		if err != nil {
			t.Fatalf("Resolve failed: %v", err)
		}
		if filepath.Clean(got.Executable) != filepath.Clean(savedExe) {
			t.Fatalf("Executable = %q, want saved runtime executable %q", got.Executable, savedExe)
		}
		if len(spy.pinDirectories) != 1 || spy.pinDirectories[0] != "." {
			t.Fatalf("ResolveToolchainPins directories = %v, want single call with \".\"", spy.pinDirectories)
		}
	})
}

type pinSpyKernel struct {
	*core.Client
	pinDirectories []string
}

func (k *pinSpyKernel) ResolveToolchainPins(ctx context.Context, document json.RawMessage, directory, tool string) (core.ToolchainPinResolution, error) {
	k.pinDirectories = append(k.pinDirectories, directory)
	return k.Client.ResolveToolchainPins(ctx, document, directory, tool)
}
