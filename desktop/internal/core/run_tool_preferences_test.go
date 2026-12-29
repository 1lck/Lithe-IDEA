package core

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestUpdateRunToolPreferencesPlansLocalLayerChanges(t *testing.T) {
	ctx := debugContext(t)
	client := NewClient()
	prefs := json.RawMessage(`{
		"version": 1,
		"workspace": {
			"consumers": {
				"dev.lithe.test/engine": {
					"dev.lithe.test:sdk": {"home": "/fixture/sdk"}
				}
			}
		}
	}`)

	t.Run("empty workspace plans creating local.yaml", func(t *testing.T) {
		root := t.TempDir()
		changes, err := client.UpdateRunToolPreferences(ctx, root, prefs)
		if err != nil {
			t.Fatalf("UpdateRunToolPreferences empty workspace failed: %v", err)
		}
		if len(changes) != 1 {
			t.Fatalf("changes = %d (%+v), want 1", len(changes), changes)
		}
		change := changes[0]
		if change.Path != ".lithe/run/local.yaml" || change.BaseSHA256 != nil || change.Content == nil {
			t.Fatalf("unexpected change: %+v", change)
		}
		if !strings.Contains(*change.Content, "preferences") || !strings.Contains(*change.Content, "/fixture/sdk") {
			t.Fatalf("planned local.yaml missing preferences: %s", *change.Content)
		}
		if _, err := os.Stat(filepath.Join(root, ".lithe", "run", "local.yaml")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("Core must not write local.yaml directly: %v", err)
		}
	})

	t.Run("existing local.yaml preserves configurations and unrelated toolchain fields", func(t *testing.T) {
		root := t.TempDir()
		localPath := filepath.Join(root, ".lithe", "run", "local.yaml")
		original := []byte("version: 2\nconfigurations:\n  - id: user:keep\n    provider: process\n    name: Keep Me\n    command: echo ok\ntoolchain:\n  customOwnerField: preserved\n  preferences:\n    version: 1\n")
		if err := os.MkdirAll(filepath.Dir(localPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(localPath, original, 0o600); err != nil {
			t.Fatal(err)
		}
		wantBase := sha256Hex(original)
		changes, err := client.UpdateRunToolPreferences(ctx, root, prefs)
		if err != nil {
			t.Fatalf("UpdateRunToolPreferences existing local.yaml failed: %v", err)
		}
		if len(changes) != 1 {
			t.Fatalf("changes = %d (%+v), want 1", len(changes), changes)
		}
		change := changes[0]
		if change.Path != ".lithe/run/local.yaml" || change.BaseSHA256 == nil || *change.BaseSHA256 != wantBase || change.Content == nil {
			t.Fatalf("unexpected change: %+v (want base %s)", change, wantBase)
		}
		for _, keep := range []string{"user:keep", "Keep Me", "customOwnerField", "preserved", "/fixture/sdk"} {
			if !strings.Contains(*change.Content, keep) {
				t.Fatalf("planned local.yaml lost %q:\n%s", keep, *change.Content)
			}
		}
	})

	t.Run("legacy local.json migrates to local.yaml and plans deleting local.json", func(t *testing.T) {
		root := t.TempDir()
		legacyPath := filepath.Join(root, ".lithe", "run", "local.json")
		legacy := []byte(`{"version":2,"configurations":[],"toolchain":{"ownerNote":"keep-me"}}`)
		if err := os.MkdirAll(filepath.Dir(legacyPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(legacyPath, legacy, 0o600); err != nil {
			t.Fatal(err)
		}
		wantBase := sha256Hex(legacy)
		changes, err := client.UpdateRunToolPreferences(ctx, root, prefs)
		if err != nil {
			t.Fatalf("UpdateRunToolPreferences legacy local.json failed: %v", err)
		}
		var wroteYAML, deletedJSON bool
		for _, change := range changes {
			switch change.Path {
			case ".lithe/run/local.yaml":
				wroteYAML = change.BaseSHA256 == nil && change.Content != nil && strings.Contains(*change.Content, "keep-me") && strings.Contains(*change.Content, "/fixture/sdk")
			case ".lithe/run/local.json":
				deletedJSON = change.BaseSHA256 != nil && *change.BaseSHA256 == wantBase && change.Content == nil
			default:
				t.Fatalf("unexpected change path %q", change.Path)
			}
		}
		if !wroteYAML || !deletedJSON {
			t.Fatalf("expected local.yaml write and local.json delete, got %+v", changes)
		}
	})

	t.Run("invalid inputs and malformed source fail closed", func(t *testing.T) {
		root := t.TempDir()
		for _, bad := range []json.RawMessage{
			nil,
			json.RawMessage(`{"version":2}`),
			json.RawMessage(`{"version":1,"workspace":{"tools":{"dev.lithe.test:sdk":{"inherit":"workspace"}}}}`),
		} {
			if _, err := client.UpdateRunToolPreferences(ctx, root, bad); err == nil {
				t.Fatalf("invalid preferences %q must fail closed", bad)
			}
		}
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		var coreErr *Error
		if _, err := client.UpdateRunToolPreferences(ctx, missing, prefs); !errors.As(err, &coreErr) || coreErr.Code != CodeWorkspaceNotFound {
			t.Fatalf("missing root err = %v, want %s", err, CodeWorkspaceNotFound)
		}
		badPath := filepath.Join(root, ".lithe", "run", "local.yaml")
		badBody := []byte(":::not valid yaml[[[")
		if err := os.MkdirAll(filepath.Dir(badPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(badPath, badBody, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := client.UpdateRunToolPreferences(ctx, root, prefs); err == nil {
			t.Fatal("malformed local.yaml must fail closed")
		}
		after, err := os.ReadFile(badPath)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != string(badBody) {
			t.Fatalf("malformed local.yaml mutated: got %q, want %q", after, badBody)
		}
	})
}

func TestUpdateRunToolPreferencesCarriesRemoteWorkspaceBinding(t *testing.T) {
	if payloadOnlyCommands["runConfig.updateToolPreferences"] {
		t.Fatal("runConfig.updateToolPreferences must not be in payloadOnlyCommands")
	}
	binding := NewRemoteWorkspace(t.TempDir(), "/srv/repo", nil)
	ctx := WithRemoteWorkspace(debugContext(t), binding)
	prefs := json.RawMessage(`{"version":1}`)

	var coreErr *Error
	if _, err := NewClient().UpdateRunToolPreferences(ctx, binding.LocalRoot(), prefs); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unattached remote updateToolPreferences = %v, want %s", err, CodeConnectionClosed)
	}

	binding.Attach("session-run-update-tool-preferences")
	wire, owner, session, err := remoteWorkspaceRequest(ctx, "runConfig.updateToolPreferences")
	if err != nil || owner != binding || session == nil || session.id != "session-run-update-tool-preferences" || wire == nil {
		t.Fatalf("remoteWorkspaceRequest = (%+v, %v, %v, %v), want attached binding", wire, owner, session, err)
	}

	coreErr = nil
	if _, err := NewClient().UpdateRunToolPreferences(ctx, binding.LocalRoot(), prefs); !errors.As(err, &coreErr) || coreErr.Code != CodeConnectionClosed {
		t.Fatalf("unknown remote session updateToolPreferences = %v, want %s", err, CodeConnectionClosed)
	}
}
