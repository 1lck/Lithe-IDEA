package toolchain

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func envCaseManifest() json.RawMessage {
	return json.RawMessage(`{
  "schemaVersion": 0,
  "id": "dev.lithe.test.env-case",
  "displayName": "Env Case Fixture",
  "version": "1.0.0",
  "pluginAPIVersion": 0,
  "requires": {"toolDefinitions": 1},
  "vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
  "permissions": [],
  "toolDefinitions": [{
    "id": "dev.lithe.test.env-case:tool",
    "displayName": "Fixture Tool",
    "category": "runtime",
    "audience": "user",
    "executableLayouts": [
      {"path": "bin/tool", "platforms": ["macos", "linux"]},
      {"path": "bin/tool.exe", "platforms": ["windows"]}
    ],
    "executables": [
      {"id": "home-unix", "kind": "environment", "variable": "TOOL_HOME", "path": "bin/tool", "platforms": ["macos", "linux"]},
      {"id": "home-win", "kind": "environment", "variable": "TOOL_HOME", "path": "bin/tool.exe", "platforms": ["windows"]},
      {"id": "shell", "kind": "command", "command": "tool"}
    ],
    "version": {"arguments": ["--version"], "pattern": "tool (\\d+\\.\\d+)"},
    "homeLayouts": [{"match": "*", "home": "."}],
    "discovery": [
      {"root": {"kind": "environment", "variable": "TOOL_SCAN_ROOT"}, "pattern": "*"}
    ],
    "homeVariable": "TOOL_HOME",
    "commands": ["tool"],
    "launch": ["${executable}", "${arguments}"]
  }]
}`)
}

func TestToolchainEnvironmentLookupCaseInsensitiveOnWindows(t *testing.T) {
	t.Run("windows-case-insensitive-env-lookup", func(t *testing.T) {
		exact := envLookup(map[string]string{
			"tool_home": "/lower",
			"TOOL_HOME": "/exact",
			"Tool_Home": "/mixed",
		}, "TOOL_HOME", false)
		if exact != "/exact" {
			t.Fatalf("exact match did not win: got %q, want /exact", exact)
		}

		// Without an exact key, lookup is case-insensitive and deterministic (lexicographically smallest key).
		folded := envLookup(map[string]string{
			"tool_home": "/lower",
			"Tool_Home": "/mixed",
		}, "TOOL_HOME", false)
		if folded != "/mixed" {
			t.Fatalf("case-folded lookup = %q, want /mixed", folded)
		}

		homeDir := canonical(t, t.TempDir())
		scanDir := canonical(t, t.TempDir())
		scannedTool := filepath.Join(scanDir, "sdk-1")
		envTool := filepath.Join(homeDir, "env-sdk")
		writeExecutable(t, filepath.Join(scannedTool, "bin", "tool"))
		writeExecutable(t, filepath.Join(envTool, "bin", "tool"))

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		manifest := envCaseManifest()
		registryReq, err := RegistryInput([]json.RawMessage{manifest})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := core.NewClient().ToolchainDiscoveryPlanOf(ctx, registryReq, "windows")
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Tools) != 1 {
			t.Fatalf("planned tools = %d, want 1", len(plan.Tools))
		}
		planned := plan.Tools[0]

		// declaredEnvironment must normalize mixed-case key under canonical variable name on Windows.
		declared := declaredEnvironment(planned, map[string]string{"Tool_Home": envTool}, false)
		if declared["TOOL_HOME"] != envTool {
			t.Fatalf("declaredEnvironment(windows) = %+v, want TOOL_HOME=%q", declared, envTool)
		}

		// scanRoot must match mixed-case environment variable on Windows.
		ws := &workspace{
			home:          homeDir,
			platform:      "windows",
			environment:   map[string]string{"tool_scan_root": scanDir},
			lookup:        func(string) (string, error) { return "", errors.New("no command") },
			caseSensitive: false,
			entries:       64,
			facts:         make(map[string]core.ToolchainFileFact),
		}
		gotRoot, ok := ws.scanRoot(core.ToolchainDiscoveryRoot{Kind: "environment", Variable: "TOOL_SCAN_ROOT"})
		if !ok || gotRoot != filepath.Clean(scanDir) {
			t.Fatalf("scanRoot(windows) = (%q, %v), want (%q, true)", gotRoot, ok, filepath.Clean(scanDir))
		}
	})

	t.Run("unix-case-sensitive-env-lookup", func(t *testing.T) {
		if got := envLookup(map[string]string{"Tool_Home": "/mixed"}, "TOOL_HOME", true); got != "" {
			t.Fatalf("case-sensitive lookup matched wrong case: %q", got)
		}
		homeDir := canonical(t, t.TempDir())
		scanDir := canonical(t, t.TempDir())
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		manifest := envCaseManifest()
		registryReq, err := RegistryInput([]json.RawMessage{manifest})
		if err != nil {
			t.Fatal(err)
		}
		plan, err := core.NewClient().ToolchainDiscoveryPlanOf(ctx, registryReq, "linux")
		if err != nil {
			t.Fatal(err)
		}
		declared := declaredEnvironment(plan.Tools[0], map[string]string{"Tool_Home": homeDir}, true)
		if len(declared) != 0 {
			t.Fatalf("declaredEnvironment(linux) matched wrong case: %+v", declared)
		}
		ws := &workspace{
			home:          homeDir,
			platform:      "linux",
			environment:   map[string]string{"tool_scan_root": scanDir},
			caseSensitive: true,
		}
		if got, ok := ws.scanRoot(core.ToolchainDiscoveryRoot{Kind: "environment", Variable: "TOOL_SCAN_ROOT"}); ok {
			t.Fatalf("scanRoot(linux) matched wrong case: %q", got)
		}
	})
}
