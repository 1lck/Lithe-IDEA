package core

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func TestBuildDecodeDiagnosticsFixtureReplay(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.Path("fixtures/build-systems/build-plans.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name          string `json:"name"`
			Plugin        string `json:"plugin"`
			BuildSystemID string `json:"buildSystemID"`
			Operation     string `json:"operation"`
			Request       struct {
				WorkspaceRoot string `json:"workspaceRoot"`
				Root          string `json:"root"`
				Output        string `json:"output"`
			} `json:"request"`
			Expected struct {
				Status      string            `json:"status"`
				Diagnostics []BuildDiagnostic `json:"diagnostics"`
			} `json:"expected"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	replayed := 0
	for _, tc := range fixture.Cases {
		if tc.Operation != "decodeDiagnostics" {
			continue
		}
		replayed++
		t.Run(tc.Name, func(t *testing.T) {
			manifest, err := os.ReadFile(filepath.Join(contractfixture.Path("fixtures/build-systems"), tc.Plugin))
			if err != nil {
				t.Fatal(err)
			}
			workspace := t.TempDir()
			for _, want := range tc.Expected.Diagnostics {
				target := filepath.Join(workspace, filepath.FromSlash(want.Path))
				if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte("fixture\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			workspaceSlash := filepath.ToSlash(workspace)
			got, err := client.DecodeBuildDiagnostics(ctx, manifest, tc.BuildSystemID, BuildDecodeDiagnosticsRequest{
				WorkspaceRoot: strings.ReplaceAll(tc.Request.WorkspaceRoot, "${workspace}", workspace),
				Root:          tc.Request.Root,
				Output:        strings.ReplaceAll(tc.Request.Output, "${workspace}", workspaceSlash),
			})
			if err != nil {
				t.Fatalf("DecodeBuildDiagnostics failed: %v", err)
			}
			if !reflect.DeepEqual(got, tc.Expected.Diagnostics) {
				t.Fatalf("diagnostics = %+v, want %+v", got, tc.Expected.Diagnostics)
			}
		})
	}
	if replayed != 3 {
		t.Fatalf("replayed %d decodeDiagnostics fixture cases, want 3", replayed)
	}
}

func TestBuildDecodeDiagnosticsCanonicalBoundariesAndErrors(t *testing.T) {
	canonicalManifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-diag",
		"displayName": "Build Diag Test",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.build"],
		"activationEvents": ["onBuildSystem:fixture"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture",
			"displayName": "Fixture",
			"detection": {"markers": ["fixture.marker"]},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-build"}]},
			"diagnostics": {"decoder": "litheDiagnostics"}
		}]
	}`)
	unavailableManifest := json.RawMessage(`{
		"schemaVersion": 0,
		"id": "dev.lithe.test.build-nodiag",
		"displayName": "Build No Diag Test",
		"version": "1.0.0",
		"pluginAPIVersion": 0,
		"requires": {"buildSystems": 0},
		"vendor": {"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions": ["process.build"],
		"activationEvents": ["onBuildSystem:fixture"],
		"languages": [],
		"buildSystems": [{
			"id": "fixture",
			"displayName": "Fixture",
			"detection": {"markers": ["fixture.marker"]},
			"invocation": {"executables": [{"kind": "command", "command": "fixture-build"}]}
		}]
	}`)

	client, ctx := NewClient(), testContext(t)
	workspace := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	insideFile := filepath.Join(workspace, "src", "app.txt")
	if err := os.MkdirAll(filepath.Dir(insideFile), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(insideFile, []byte("inside\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("canonical strips ANSI deduplicates and returns empty non-nil slice", func(t *testing.T) {
		col := 4
		output := strings.Join([]string{
			"\x1b[31m{\"lithe\":\"diagnostic\",\"path\":\"src/app.txt\",\"line\":2,\"column\":4,\"severity\":\"warning\",\"message\":\"unused\"}\x1b[0m",
			"{\"lithe\":\"diagnostic\",\"path\":\"src/app.txt\",\"line\":2,\"column\":4,\"severity\":\"warning\",\"message\":\"unused\"}",
			"plain log line",
		}, "\n")
		got, err := client.DecodeBuildDiagnostics(ctx, canonicalManifest, "fixture", BuildDecodeDiagnosticsRequest{
			WorkspaceRoot: workspace,
			Root:          ".",
			Output:        output,
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []BuildDiagnostic{{Path: "src/app.txt", Line: 2, Column: &col, Severity: "warning", Message: "unused"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}

		empty, err := client.DecodeBuildDiagnostics(ctx, canonicalManifest, "fixture", BuildDecodeDiagnosticsRequest{
			WorkspaceRoot: workspace,
			Root:          ".",
			Output:        "",
		})
		if err != nil {
			t.Fatal(err)
		}
		if empty == nil || len(empty) != 0 {
			t.Fatalf("empty output = %#v, want non-nil empty slice", empty)
		}
	})

	t.Run("symlink escaping workspace is dropped", func(t *testing.T) {
		link := filepath.Join(workspace, "src", "escape.txt")
		createSymlinkOrSkip(t, outsideFile, link)
		output := "{\"lithe\":\"diagnostic\",\"path\":\"src/escape.txt\",\"line\":1,\"severity\":\"error\",\"message\":\"leak\"}\n" +
			"{\"lithe\":\"diagnostic\",\"path\":\"src/app.txt\",\"line\":1,\"severity\":\"error\",\"message\":\"kept\"}"
		got, err := client.DecodeBuildDiagnostics(ctx, canonicalManifest, "fixture", BuildDecodeDiagnosticsRequest{
			WorkspaceRoot: workspace,
			Root:          ".",
			Output:        output,
		})
		if err != nil {
			t.Fatal(err)
		}
		want := []BuildDiagnostic{{Path: "src/app.txt", Line: 1, Severity: "error", Message: "kept"}}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("undeclared diagnostics returns plugin.build.unavailable", func(t *testing.T) {
		_, err := client.DecodeBuildDiagnostics(ctx, unavailableManifest, "fixture", BuildDecodeDiagnosticsRequest{
			WorkspaceRoot: workspace,
			Root:          ".",
			Output:        "src/app.txt:1: error: boom",
		})
		var rejected *MarketplaceRejection
		if !errors.As(err, &rejected) || rejected.Code != CodeBuildUnavailable {
			t.Fatalf("err = %v (%T), want MarketplaceRejection %q", err, err, CodeBuildUnavailable)
		}
	})

	t.Run("non-absolute workspaceRoot returns invalidSelection", func(t *testing.T) {
		_, err := client.DecodeBuildDiagnostics(ctx, canonicalManifest, "fixture", BuildDecodeDiagnosticsRequest{
			WorkspaceRoot: "relative/path",
			Root:          ".",
			Output:        "",
		})
		var rejected *MarketplaceRejection
		if !errors.As(err, &rejected) || rejected.Code != "plugin.build.invalidSelection" {
			t.Fatalf("err = %v (%T), want MarketplaceRejection %q", err, err, "plugin.build.invalidSelection")
		}
	})
}
