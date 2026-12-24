//go:build windows

package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const nativeToolchainHelper = "LITHE_TEST_NATIVE_TOOLCHAIN"
const nativeToolchainCommand = "lithe-test-vm"

// The copied executable is a synthetic runtime, not an installed tool. Its
// version flags are intentionally not Go testing flags: production probes must
// execute the command they found on PATH without a test-only probe callback.
func TestMain(m *testing.M) {
	if os.Getenv(nativeToolchainHelper) == "1" && filepath.Base(os.Args[0]) == nativeToolchainCommand+".exe" {
		if len(os.Args) != 2 || os.Args[1] != "-version" {
			os.Exit(21)
		}
		fmt.Println("fictional-vm 8.0.1")
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func copyNativeToolchain(t *testing.T, destination string) {
	t.Helper()
	// The fixture never writes the executable; link it when possible so the
	// native loader can reuse the already validated test binary's identity.
	if err := os.Link(os.Args[0], destination); err == nil {
		return
	}
	source, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := source.Close(); err != nil {
			t.Error(err)
		}
	}()
	target, err := os.Create(destination)
	if err != nil {
		t.Fatal(err)
	}
	_, copyErr := io.Copy(target, source)
	closeErr := target.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
}

func TestToolchainCandidatesUseNativeShellPathsInUserProfiles(t *testing.T) {
	for _, profileName := range []string{"User With Spaces", "用户 甲"} {
		for _, source := range []string{"PATH", "environment"} {
			t.Run(profileName+"/"+source, func(t *testing.T) {
				profile := filepath.Join(t.TempDir(), profileName)
				home := filepath.Join(profile, "Program Files", "Fictional VM")
				bin := filepath.Join(home, "bin")
				workspace := filepath.Join(profile, "Projects", "sample project")
				for _, directory := range []string{bin, workspace} {
					if err := os.MkdirAll(directory, 0o755); err != nil {
						t.Fatal(err)
					}
				}
				copyNativeToolchain(t, filepath.Join(bin, nativeToolchainCommand+".exe"))
				t.Setenv(nativeToolchainHelper, "1")
				t.Setenv("HOME", profile)
				t.Setenv("USERPROFILE", profile)
				// Setenv registers restoration; Unsetenv tests genuine absence.
				t.Setenv("LITHE_TEST_VM_HOME", "")
				if err := os.Unsetenv("LITHE_TEST_VM_HOME"); err != nil {
					t.Fatal(err)
				}
				if source == "PATH" {
					t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
				} else {
					t.Setenv("LITHE_TEST_VM_HOME", home)
				}
				manifest := json.RawMessage(`{
  "schemaVersion":0,"id":"dev.lithe.test.native-toolchain","displayName":"Synthetic VM",
  "version":"1.0.0","pluginAPIVersion":0,"requires":{"toolDefinitions":0},
  "vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
  "permissions":[],"toolDefinitions":[{
    "id":"vm","displayName":"Synthetic VM","executableLayouts":[{"path":"bin/lithe-test-vm.exe"}],
    "executables":[
      {"id":"shell","kind":"command","command":"lithe-test-vm"},
      {"id":"environment","kind":"environment","variable":"LITHE_TEST_VM_HOME","path":"bin/lithe-test-vm.exe"},
      {"id":"installed","kind":"toolchain","scope":"installed"}
    ],
    "version":{"arguments":["-version"],"pattern":"fictional-vm (\\d+(?:\\.\\d+)*)"},
    "commands":["lithe-test-vm"],"homeVariable":"LITHE_TEST_VM_HOME",
    "discovery":[{"root":{"kind":"home"},"pattern":"managed/*"}],
    "launch":["${executable}","${arguments}"]
  }]
}`)
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				// Home, Environment, Lookup and Probe all use the native defaults.
				// The private catalog keeps existing user configuration out of the test.
				snapshot, err := Load(ctx, core.NewClient(), workspace, ".", []json.RawMessage{manifest}, Options{
					GlobalRoot: filepath.Join(profile, "Lithe data"),
				})
				if err != nil {
					t.Fatal(err)
				}
				if len(snapshot.Tools) != 1 || len(snapshot.Tools[0].Installations) != 1 {
					t.Fatalf("native shell installation missing: %+v", snapshot.Tools)
				}
				installation := snapshot.Tools[0].Installations[0]
				if filepath.Clean(installation.Home) != canonical(t, home) || installation.Version != "8.0.1" || installation.Provider != "host:shell" {
					t.Fatalf("installation = %+v, want native %s home %s", installation, source, home)
				}
			})
		}
	}
}

func TestWindowsBatchScriptCommandHomesAndProbe(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(t.TempDir(), "Program Files", "Fictional Node")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	// Upper-case .CMD extension exercises case-insensitive suffix matching on Windows.
	cmdPath := filepath.Join(home, "fictional-npm.CMD")
	if err := os.WriteFile(cmdPath, []byte("@echo off\r\nif \"%~1\"==\"--version\" (\r\n  echo 11.12.1\r\n  exit /b 0\r\n)\r\nexit /b 1\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	manifest := json.RawMessage(`{
  "schemaVersion":0,"id":"dev.lithe.test.batch-tool","displayName":"Batch Tool",
  "version":"1.0.0","pluginAPIVersion":0,"requires":{"toolDefinitions":0},
  "vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
  "permissions":[],"toolDefinitions":[{
    "id":"fictional-npm","displayName":"Fictional npm",
    "executableLayouts":[{"path":"fictional-npm.cmd","platforms":["windows"]}],
    "executables":[
      {"id":"shell","kind":"command","command":"fictional-npm"},
      {"id":"detected","kind":"toolchain","scope":"installed"}
    ],
    "version":{"arguments":["--version"],"pattern":"(\\d+(?:\\.\\d+)*)"},
    "commands":["fictional-npm"],
    "launch":["${executable}","${arguments}"]
  }]
}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot, err := Load(ctx, core.NewClient(), root, ".", []json.RawMessage{manifest}, Options{
		GlobalRoot: filepath.Join(t.TempDir(), "Lithe data"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Tools) != 1 || snapshot.Tools[0].Effective == nil {
		t.Fatalf("batch tool not resolved: %+v", snapshot.Tools)
	}
	if snapshot.Tools[0].Effective.Version != "11.12.1" {
		t.Fatalf("version = %q, want 11.12.1", snapshot.Tools[0].Effective.Version)
	}
	if canonical(t, home) != filepath.Clean(*snapshot.Tools[0].Effective.Home) {
		t.Fatalf("home = %v, want %s", snapshot.Tools[0].Effective.Home, canonical(t, home))
	}
}

// TestLoadKeepsSnapshotWhenCoreCannotNameInstallationRoot is the regression for a Core that
// refuses or fails the installation-root reading: the load degrades to "no matching installation
// root" for that executable, keeps every other fact, and reports the failure once per executable
// instead of failing the whole snapshot.
func TestLoadKeepsSnapshotWhenCoreCannotNameInstallationRoot(t *testing.T) {
	root := t.TempDir()
	home := filepath.Join(t.TempDir(), "Program Files", "Fictional Node")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	cmdPath := filepath.Join(home, "fictional-npm.CMD")
	if err := os.WriteFile(cmdPath, []byte("@echo off\r\nif \"%~1\"==\"--version\" (\r\n  echo 11.12.1\r\n  exit /b 0\r\n)\r\nexit /b 1\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	manifest := json.RawMessage(`{
  "schemaVersion":0,"id":"dev.lithe.test.batch-tool","displayName":"Batch Tool",
  "version":"1.0.0","pluginAPIVersion":0,"requires":{"toolDefinitions":0},
  "vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
  "permissions":[],"toolDefinitions":[{
    "id":"fictional-npm","displayName":"Fictional npm",
    "executableLayouts":[{"path":"fictional-npm.cmd","platforms":["windows"]}],
    "executables":[
      {"id":"shell","kind":"command","command":"fictional-npm"},
      {"id":"detected","kind":"toolchain","scope":"installed"}
    ],
    "version":{"arguments":["--version"],"pattern":"(\\d+(?:\\.\\d+)*)"},
    "commands":["fictional-npm"],
    "launch":["${executable}","${arguments}"]
  }]
}`)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var reported []string
	snapshot, err := Load(ctx, failingLayoutKernel{core.NewClient(), errors.New("unsupported core command")}, root, ".", []json.RawMessage{manifest}, Options{
		GlobalRoot: filepath.Join(t.TempDir(), "Lithe data"),
		BackgroundFailed: func(_ context.Context, operation string, err error) {
			reported = append(reported, operation+": "+err.Error())
		},
	})
	if err != nil {
		t.Fatalf("load failed instead of degrading: %v", err)
	}
	if len(snapshot.Tools) != 1 {
		t.Fatalf("tools = %+v, want the declared tool to stay in the snapshot", snapshot.Tools)
	}
	if len(reported) == 0 {
		t.Fatal("the discarded Core failure was not reported")
	}
	for _, entry := range reported {
		if !strings.HasPrefix(entry, layoutHomeOperation+": ") {
			t.Fatalf("reported %q, want the %s operation", entry, layoutHomeOperation)
		}
	}
}

func TestExecutableLayoutHomePreservesFilesystemRoots(t *testing.T) {
	tests := []struct {
		name       string
		executable string
		layout     string
		home       string
	}{
		{name: "drive root native executable", executable: `D:\bin\tool.exe`, layout: "bin/tool.exe", home: `D:\`},
		{name: "drive root batch shim", executable: `D:\tool.cmd`, layout: "tool.cmd", home: `D:\`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home, ok := executableLayoutHome(t.Context(), core.NewClient(), test.executable, []core.ToolchainExecutableLayout{{Path: test.layout, Platforms: []string{"windows"}}}, "windows", false, nil)
			if !ok || home != test.home {
				t.Fatalf("home = %q, %v; want %q", home, ok, test.home)
			}
		})
	}
}

// TestExecutableLayoutHomeEdgeInputs pins what Core answers for the two inputs a review asked to
// state explicitly: a UNC share root as the installation root, and a typed path that walks
// through "..".
func TestExecutableLayoutHomeEdgeInputs(t *testing.T) {
	layouts := []core.ToolchainExecutableLayout{{Path: "bin/tool.exe", Platforms: []string{"windows"}}}
	home, ok := executableLayoutHome(t.Context(), core.NewClient(), `\\server\share\bin\tool.exe`, layouts, "windows", false, nil)
	if !ok || home != `\\server\share\` {
		t.Fatalf("UNC root = %q, %v; want %q, true", home, ok, `\\server\share\`)
	}
	if _, ok := executableLayoutHome(t.Context(), core.NewClient(), `C:\sdk\..\sdk\bin\tool.exe`, layouts, "windows", false, nil); ok {
		t.Fatal("a path that walks through .. must not name an installation root")
	}
}

func TestFixedExecutableInputResolvesInstallationHome(t *testing.T) {
	tests := []struct {
		name     string
		layout   string
		argument string
		prepare  func(t *testing.T, home string) string
		version  string
	}{
		{
			name:     "batch shim",
			layout:   "fictional-tool.cmd",
			argument: "--version",
			prepare: func(t *testing.T, home string) string {
				t.Helper()
				path := filepath.Join(home, "fictional-tool.cmd")
				if err := os.WriteFile(path, []byte("@echo off\r\nif \"%~1\"==\"--version\" (\r\n  echo 11.12.1\r\n  exit /b 0\r\n)\r\nexit /b 1\r\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				return path
			},
			version: "11.12.1",
		},
		{
			name:     "native executable",
			layout:   "bin/" + nativeToolchainCommand + ".exe",
			argument: "-version",
			prepare: func(t *testing.T, home string) string {
				t.Helper()
				bin := filepath.Join(home, "bin")
				if err := os.MkdirAll(bin, 0o755); err != nil {
					t.Fatal(err)
				}
				path := filepath.Join(bin, nativeToolchainCommand+".exe")
				copyNativeToolchain(t, path)
				t.Setenv(nativeToolchainHelper, "1")
				return path
			},
			version: "8.0.1",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "Fictional Tool")
			if err := os.MkdirAll(home, 0o755); err != nil {
				t.Fatal(err)
			}
			executable := test.prepare(t, home)
			manifest := json.RawMessage(fmt.Sprintf(`{
  "schemaVersion":0,"id":"dev.lithe.test.fixed-tool","displayName":"Fixed Tool",
  "version":"1.0.0","pluginAPIVersion":0,"requires":{"toolDefinitions":0},
  "vendor":{"id":"dev.lithe.test","displayName":"Test","signatureRequirement":"publisherPackage"},
  "permissions":[],"toolDefinitions":[{
    "id":"fictional-tool","displayName":"Fictional Tool",
    "executableLayouts":[{"path":%q,"platforms":["windows"]}],
    "executables":[
      {"id":"shell","kind":"command","command":"fictional-tool"},
      {"id":"detected","kind":"toolchain","scope":"installed"}
    ],
    "version":{"arguments":[%q],"pattern":"(\\d+(?:\\.\\d+)*)"},
    "commands":["fictional-tool"],
    "launch":["${executable}","${arguments}"]
  }]
}`, test.layout, test.argument))
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			selection, err := Resolve(ctx, core.NewClient(), t.TempDir(), ".", "fictional-tool", "", &Fixed{Home: executable}, []json.RawMessage{manifest}, Options{
				GlobalRoot: filepath.Join(t.TempDir(), "Lithe data"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if selection.Home == nil || canonical(t, home) != filepath.Clean(*selection.Home) {
				t.Fatalf("home = %v, want %s", selection.Home, canonical(t, home))
			}
			if selection.Version != test.version {
				t.Fatalf("version = %q, want %s", selection.Version, test.version)
			}
		})
	}
}
