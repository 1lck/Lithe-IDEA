package core

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

func startWatchedFilesFixtureBackend(ctx context.Context, t *testing.T, client *Client) (started PluginBackendStarted, root string, stop func()) {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root = t.TempDir()
	fixture, err := os.ReadFile(contractfixture.Path("fixtures/backend/backend.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(fixture, &manifest); err != nil {
		t.Fatal(err)
	}
	backend := manifest["backend"].(map[string]any)
	backend["launch"].(map[string]any)["path"] = filepath.Base(executable)
	backend["arguments"] = []string{"-test.run=^TestPluginBackendHelper$"}
	input, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	validated, err := client.ValidatePluginManifest(ctx, input, map[string][]int{"backend": {0}, "ui": {0}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := client.PlanPluginBackend(ctx, validated, PluginBackendDirectories{
		PluginDirectory: filepath.Dir(executable),
		StateDirectory:  root,
		Architecture:    PluginArchitecture(),
	})
	if err != nil {
		t.Fatal(err)
	}
	started, err = client.StartPluginBackend(ctx, PluginBackendStart{
		ProviderID:                    "test-watched-files",
		PluginID:                      "dev.lithe.test.watched-files",
		ExecutablePath:                filepath.Join(filepath.Dir(executable), plan.Launch.Path),
		Arguments:                     plan.Arguments,
		Environment:                   map[string]string{"LITHE_TEST_PLUGIN_BACKEND": "1", "LITHE_TEST_PLUGIN_WATCHED_FILES": "1"},
		RootURI:                       NativeDocumentPath{Path: root, Platform: "auto"},
		WorkingDirectory:              root,
		InitializeTimeoutMilliseconds: 5000,
		RequestTimeoutMilliseconds:    5000,
		ShutdownTimeoutMilliseconds:   3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	cleaned := false
	cleanup := func() {
		if cleaned {
			return
		}
		cleaned = true
		stopCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := stopTestPluginBackend(stopCtx, client, started.SessionID); err != nil {
			t.Errorf("stop and destroy backend: %v", err)
		}
	}
	t.Cleanup(cleanup)
	return started, root, cleanup
}

func waitForWatchedFilesLog(t *testing.T, ctx context.Context, client *Client, sessionID string) map[string]any {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		events, err := client.WaitBackendEvents(ctx, sessionID, 250)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			var fields struct {
				Diagnostic string `json:"diagnostic"`
			}
			if len(event.Fields) > 0 {
				if err := json.Unmarshal(event.Fields, &fields); err != nil {
					t.Fatalf("decode event fields %s: %v", event.Fields, err)
				}
			}
			if raw, ok := strings.CutPrefix(fields.Diagnostic, "watched:"); ok {
				var params map[string]any
				if err := json.Unmarshal([]byte(raw), &params); err != nil {
					t.Fatalf("decode watched params %q: %v", raw, err)
				}
				return params
			}
			if event.Type == "exit" || (event.Type == "stateChanged" && event.State == "failed") {
				t.Fatalf("watched-files peer ended before notification: %+v", event)
			}
		}
	}
	t.Fatal("timed out waiting for workspace/didChangeWatchedFiles logMessage")
	return nil
}

func TestPluginWorkspaceFilesChangedForwardsNormalizedEvents(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	started, root, _ := startWatchedFilesFixtureBackend(ctx, t, client)

	// Wait for the backend session to become ready before sending post-init notifications.
	readyDeadline := time.Now().Add(5 * time.Second)
	ready := false
	for !ready && time.Now().Before(readyDeadline) {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 250)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if event.Type == "stateChanged" && event.State == "ready" {
				ready = true
				break
			}
			if event.Type == "exit" || (event.Type == "stateChanged" && event.State == "failed") {
				t.Fatalf("fixture backend ended before ready: %+v", event)
			}
		}
	}
	if !ready {
		t.Fatal("fixture backend did not reach ready state")
	}

	// Empty batches are a no-op and must not emit a notification or fail.
	if err := client.NotifyPluginWorkspaceFilesChanged(ctx, started.SessionID, nil); err != nil {
		t.Fatalf("empty batch failed: %v", err)
	}

	createdPath := filepath.Join(root, "a_created.txt")
	deletedPath := filepath.Join(root, "z_deleted.txt")
	changedURI, err := client.PluginDocumentURI(ctx, filepath.Join(root, "m_changed.txt"), "auto")
	if err != nil {
		t.Fatal(err)
	}
	createdURI, err := client.PluginDocumentURI(ctx, createdPath, "auto")
	if err != nil {
		t.Fatal(err)
	}
	deletedURI, err := client.PluginDocumentURI(ctx, deletedPath, "auto")
	if err != nil {
		t.Fatal(err)
	}

	err = client.NotifyPluginWorkspaceFilesChanged(ctx, started.SessionID, []PluginWorkspaceFileChange{
		{Path: createdPath, Kind: PluginWorkspaceFileCreated},
		{URI: changedURI, Kind: PluginWorkspaceFileCreated},
		{URI: changedURI, Kind: PluginWorkspaceFileChanged}, // Collapses to last kind.
		{Path: deletedPath, Platform: "auto", Kind: PluginWorkspaceFileDeleted},
	})
	if err != nil {
		t.Fatalf("NotifyPluginWorkspaceFilesChanged failed: %v", err)
	}

	params := waitForWatchedFilesLog(t, ctx, client, started.SessionID)
	// The peer echoes the wire message via window/logMessage. Core redacts home
	// directories in that diagnostic, including Windows temp paths under Users.
	loggedURI := func(uri string) string {
		t.Helper()
		logged, err := client.RedactText(ctx, uri)
		if err != nil {
			t.Fatal(err)
		}
		return logged
	}
	want := []any{
		map[string]any{"uri": loggedURI(createdURI), "type": float64(1)},
		map[string]any{"uri": loggedURI(changedURI), "type": float64(2)},
		map[string]any{"uri": loggedURI(deletedURI), "type": float64(3)},
	}
	if got := params["changes"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("workspace/didChangeWatchedFiles changes = %#v, want %#v", got, want)
	}
}

func TestPluginWorkspaceFilesChangedRejectsInvalidInputsAndTerminalSession(t *testing.T) {
	// Setting both URI and Path must be rejected before crossing the wire.
	_, err := json.Marshal(PluginWorkspaceFileChange{
		URI:  "file:///workspace/a.txt",
		Path: "/workspace/a.txt",
		Kind: PluginWorkspaceFileChanged,
	})
	if err == nil {
		t.Fatal("expected error when both URI and Path are set")
	}

	client, ctx := NewClient(), testContext(t)
	err = client.NotifyPluginWorkspaceFilesChanged(ctx, "missing-session", []PluginWorkspaceFileChange{
		{URI: "file:///workspace/a.txt", Kind: PluginWorkspaceFileChanged},
	})
	requireCode(t, err, CodeInvalidRequest)

	started, _, stop := startWatchedFilesFixtureBackend(ctx, t, client)
	err = client.NotifyPluginWorkspaceFilesChanged(ctx, started.SessionID, []PluginWorkspaceFileChange{
		{URI: "relative/not-a-uri.txt", Kind: PluginWorkspaceFileChanged},
	})
	requireCode(t, err, CodeInvalidRequest)

	stop()
	err = client.NotifyPluginWorkspaceFilesChanged(ctx, started.SessionID, []PluginWorkspaceFileChange{
		{URI: "file:///workspace/a.txt", Kind: PluginWorkspaceFileChanged},
	})
	requireCode(t, err, CodeInvalidRequest)
}
