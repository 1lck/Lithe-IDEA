package pluginservice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginstate"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

func TestRunEnsureConfigurationHandlerDispatchAndRefusals(t *testing.T) {
	manifestBytes, err := os.ReadFile(contractfixture.Path("fixtures/run-configuration-types/workspace-launch.plugin.json"))
	if err != nil {
		t.Fatalf("read fixture manifest: %v", err)
	}
	var manifest struct {
		ID      string `json:"id"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}

	preferences := store.At(t.TempDir())
	pluginRoot := t.TempDir()
	installedDir := filepath.Join(pluginRoot, manifest.ID, manifest.Version)
	if err := os.MkdirAll(installedDir, 0o700); err != nil {
		t.Fatalf("mkdir package: %v", err)
	}
	if err := os.WriteFile(filepath.Join(installedDir, pluginpkg.ManifestFile), manifestBytes, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if err := pluginstate.New(preferences).SetEnabled(manifest.ID, true); err != nil {
		t.Fatalf("enable plugin: %v", err)
	}

	service, err := Open(&fakeKernel{}, preferences, pluginRoot)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() {
		service.Runs.StopAll()
		service.Contexts.CloseAll()
	})

	catalog := hostAPICatalog(t)
	if granted := pluginhost.GrantServices([]string{methodRunEnsureConfiguration}, catalog, service.HostServices); strings.Join(granted, ",") != methodRunEnsureConfiguration {
		t.Fatalf("granted = %v, want [%s]", granted, methodRunEnsureConfiguration)
	}

	workspaceRoot := t.TempDir()
	workspace := service.Contexts.Open(workspaceRoot)
	params := `{` + contextJSONOf(workspace) + `,"type":"application","name":"Demo","values":{"entry":"demo.Start"},"matchFields":["entry"],"select":true}`

	// Without a wired workbench callback the method reports unavailable.
	if _, refusal := respond(t, service, manifest.ID, "run/ensureConfiguration", params); refusal == nil || refusal.Code != CodeUnavailable {
		t.Fatalf("unwired callback refusal = %+v, want %s", refusal, CodeUnavailable)
	}

	var got RunEnsureRequest
	service.Runs.EnsureConfiguration = func(_ context.Context, req RunEnsureRequest) (RunEnsureResult, error) {
		got = req
		return RunEnsureResult{ConfigurationID: "user:demo", Created: true}, nil
	}

	raw, refusal := respond(t, service, manifest.ID, "run/ensureConfiguration", params)
	if refusal != nil {
		t.Fatalf("unexpected refusal: %+v", refusal)
	}
	var answer RunEnsureResult
	if err := json.Unmarshal(raw, &answer); err != nil {
		t.Fatalf("decode answer: %v", err)
	}
	if answer.ConfigurationID != "user:demo" || !answer.Created {
		t.Fatalf("answer = %+v, want {user:demo true}", answer)
	}
	if got.PluginID != manifest.ID || got.Type != "application" || got.Start != "none" || !got.Select || got.WorkspaceRoot != workspace.Path {
		t.Fatalf("forwarded request = %+v", got)
	}

	// Structured HostError propagates its stable code and details verbatim.
	service.Runs.EnsureConfiguration = func(context.Context, RunEnsureRequest) (RunEnsureResult, error) {
		return RunEnsureResult{}, &HostError{
			Code:    CodePreconditionFailed,
			Message: "This run configuration type does not support debugging.",
			Details: map[string]any{"field": "start"},
		}
	}
	_, refusal = respond(t, service, manifest.ID, "run/ensureConfiguration", params)
	if refusal == nil || refusal.Code != CodePreconditionFailed || !strings.Contains(string(refusal.Details), `"field":"start"`) {
		t.Fatalf("HostError refusal = %+v (details=%s)", refusal, string(refusal.Details))
	}

	// Closed workspace context is refused with plugin.host.contextExpired.
	service.Contexts.Close(workspace.Path)
	_, refusal = respond(t, service, manifest.ID, "run/ensureConfiguration", params)
	if refusal == nil || refusal.Code != CodeContextExpired {
		t.Fatalf("closed context refusal = %+v, want %s", refusal, CodeContextExpired)
	}
}
