package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logstore"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
)

type hostAPIFailureKernel struct {
	*testKernel
	describeErr  error
	authorizeErr error
	mu           sync.Mutex
	started      core.PluginBackendStart
	answered     []core.PluginHostFailure
	events       [][]core.BackendEvent
}

func (k *hostAPIFailureKernel) DescribePluginHostAPI(context.Context) ([]core.PluginHostAPIMethod, error) {
	return nil, k.describeErr
}

func (k *hostAPIFailureKernel) AuthorizePluginHostAPI(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error) {
	return core.PluginHostAPIAuthorization{}, k.authorizeErr
}

func (k *hostAPIFailureKernel) StartPluginBackend(_ context.Context, req core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.mu.Lock()
	k.started = req
	k.mu.Unlock()
	return core.PluginBackendStarted{SessionID: "host-api-session"}, nil
}

func (k *hostAPIFailureKernel) WaitBackendEvents(context.Context, string, int) ([]core.BackendEvent, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if len(k.events) == 0 {
		return []core.BackendEvent{{Type: "stateChanged", State: "stopped"}}, nil
	}
	batch := k.events[0]
	k.events = k.events[1:]
	return batch, nil
}

func (k *hostAPIFailureKernel) RespondPluginHostRequest(_ context.Context, _, _ string, _ json.RawMessage, failure *core.PluginHostFailure) error {
	if failure != nil {
		k.mu.Lock()
		k.answered = append(k.answered, *failure)
		k.mu.Unlock()
	}
	return nil
}

func TestOpenPluginsWiresHostAPIFailureLoggingAndFailsClosed(t *testing.T) {
	describeErr := errors.New("core describe failed")
	authorizeErr := errors.New("core authorize failed")
	// workspace/listContexts is already registered by pluginservice.Open.
	listMethod := pluginhost.MethodPrefix + "workspace/listContexts"
	kernel := &hostAPIFailureKernel{
		testKernel:   &testKernel{Client: core.NewClient()},
		describeErr:  describeErr,
		authorizeErr: authorizeErr,
		events: [][]core.BackendEvent{
			{{Type: pluginbackend.EventHostRequest, Method: listMethod, Result: json.RawMessage(`{"hostRequestID":"req-1","service":"workspace","params":{}}`)}},
			{{Type: "stateChanged", State: "stopped"}},
		},
	}

	logDir := t.TempDir()
	logs, err := logstore.Open(logstore.Options{Kernel: kernel.Client, Dir: logDir, Version: "0.1.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(logs.Close)

	pluginRoot := t.TempDir()
	const pluginID = "dev.lithe.test.host-api"
	manifest, err := json.Marshal(map[string]any{
		"schemaVersion":    0,
		"id":               pluginID,
		"displayName":      "Host API fixture",
		"version":          "1.0.0",
		"pluginAPIVersion": 0,
		"requires":         map[string]int{"backend": 0},
		"vendor":           map[string]string{"id": "dev.lithe.test", "displayName": "Test", "signatureRequirement": "publisherPackage"},
		"permissions":      []string{"backend.launch", "workspace.metadata"},
		"activationEvents": []string{"onWorkspaceOpen"},
		"backend":          map[string]any{"launch": map[string]string{"kind": "packaged", "path": "fixture.exe"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(pluginRoot, pluginID, "1.0.0")
	writeFixture(t, dir, map[string]string{pluginpkg.ManifestFile: string(manifest)})
	copyTestBinary(t, filepath.Join(dir, "fixture.exe"))

	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        themedTestStore(t, "light"),
		Logs:         logs,
	})
	h.settle()

	session, err := h.app.plugins.Backend.Start(t.Context(), pluginbackend.StartRequest{
		Manifest:         manifest,
		PackageDirectory: dir,
		PluginID:         pluginID,
		ProviderID:       pluginID + "/backend",
		StateDirectory:   t.TempDir(),
		Architecture:     core.PluginArchitecture(),
	})
	if err != nil {
		t.Fatalf("Start failed instead of failing closed: %v", err)
	}
	if len(session.Granted) != 0 || len(kernel.started.HostServices) != 0 {
		t.Fatalf("describe failure granted services: session=%v start=%v", session.Granted, kernel.started.HostServices)
	}
	if err := h.app.plugins.Backend.Serve(t.Context(), session, nil); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if len(kernel.answered) != 1 || kernel.answered[0].Code != pluginhost.CodePermissionDenied {
		t.Fatalf("answered = %+v, want %s", kernel.answered, pluginhost.CodePermissionDenied)
	}
	if h.app.plugins.BackendIssue == nil {
		t.Fatal("openPlugins left service.BackendIssue nil")
	}
	h.app.plugins.BackendIssue(t.Context(), errors.New("serve loop failed"))
	collection, err := logs.QueryWindow(t.Context(), logstore.Query{Session: "current"})
	if err != nil {
		t.Fatal(err)
	}
	if total, recent := logs.Rejections(); total != 0 {
		t.Fatalf("logstore rejected %d events: %+v", total, recent)
	}
	found := map[string]bool{}
	for _, record := range collection.Result.Records {
		if record.Event == "app.background.operation_failed" {
			if op := record.Fields["operation"]; op != "" {
				found[op] = true
			}
		}
	}
	for _, want := range []string{"plugin_host_api_describe", "plugin_host_api_authorize", "plugin_backend_serve"} {
		if !found[want] {
			t.Fatalf("missing %s log entry; got operations=%v records=%d", want, found, len(collection.Result.Records))
		}
	}
}

func TestCanIdleStopPluginBackendLogsNonCancelFailures(t *testing.T) {
	const pluginID = "dev.lithe.test.idle-probe"
	for _, tc := range []struct {
		name     string
		answer   string
		failure  error
		wantStop bool
		wantLog  bool
	}{
		{name: "deadline exceeded logs and keeps alive", failure: context.DeadlineExceeded, wantStop: false, wantLog: true},
		{name: "kernel error logs and keeps alive", failure: errors.New("sessions unavailable"), wantStop: false, wantLog: true},
		{name: "cancellation skips log and keeps alive", failure: context.Canceled, wantStop: false, wantLog: false},
		{name: "matching live session keeps alive", answer: `{"sessions":[{"session":"s-1","pluginID":"dev.lithe.test.idle-probe","agentID":"a-1"}]}`, wantStop: false, wantLog: false},
		{name: "other plugin session allows stop", answer: `{"sessions":[{"session":"s-2","pluginID":"dev.lithe.test.other","agentID":"a-2"}]}`, wantStop: true, wantLog: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs, err := logstore.Open(logstore.Options{Kernel: core.NewClient(), Dir: t.TempDir(), Version: "0.1.0"})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(logs.Close)
			fake := &agentstest.Core{}
			if tc.failure != nil {
				fake.Failures = map[string]error{"agents.sessions": tc.failure}
			}
			if tc.answer != "" {
				fake.Answers = map[string]string{"agents.sessions": tc.answer}
			}
			a := &App{
				agentKernel: agents.NewClient(fake),
				logSink:     logs,
			}
			if got := a.canIdleStopPluginBackend(pluginID); got != tc.wantStop {
				t.Fatalf("canIdleStopPluginBackend = %v, want %v", got, tc.wantStop)
			}
			if total, recent := logs.Rejections(); total != 0 {
				t.Fatalf("logstore rejected %d events: %+v", total, recent)
			}
			collection, err := logs.QueryWindow(t.Context(), logstore.Query{Session: "current"})
			if err != nil {
				t.Fatal(err)
			}
			var found int
			for _, record := range collection.Result.Records {
				if record.Event == "app.background.operation_failed" && record.Fields["operation"] == "plugin_backend_idle_probe" {
					found++
				}
			}
			wantCount := 0
			if tc.wantLog {
				wantCount = 1
			}
			if found != wantCount {
				t.Fatalf("idle probe log count = %d, want %d (records=%d)", found, wantCount, len(collection.Result.Records))
			}
		})
	}
}
