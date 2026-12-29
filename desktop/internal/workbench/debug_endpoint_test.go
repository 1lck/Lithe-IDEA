package workbench

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
)

func openDirtyAttachWorkspace(t *testing.T, manifest string, wrap func(Kernel) Kernel) (*harness, *project, *document, string, *treeRecordingLog) {
	t.Helper()
	h := debugPluginHarness(t, "dev.lithe.test.debug-attach", manifest, true)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	h.app.settings.DisableAutoSave = true
	if wrap != nil {
		h.app.kernel = wrap(h.app.kernel)
	}
	root, source := fixtureWorkspace(t)
	p := openDebugPanel(t, h, root)
	if !debugAttachOnly(p.debug.adapters[0]) {
		t.Fatalf("adapters = %+v, want the attach-only adapter", p.debug.adapters)
	}
	h.app.openFileAtPosition(p, source, 2, 0)
	h.settle()
	d := p.docs.byPath(source)
	if d == nil {
		t.Fatal("missing document")
	}
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "// edited\n"}); err != nil {
		t.Fatal(err)
	}
	if !d.dirty() {
		t.Fatal("the edit left the document clean")
	}
	return h, p, d, source, logger
}

func hasRejectedEvent(logger *treeRecordingLog, operation, reason string) bool {
	for _, ev := range loggedEvents(logger, operationRejectedEvent) {
		if ev.Fields["operation"] == operation && ev.Fields["reason"] == reason {
			return true
		}
	}
	return false
}

func hasFailedEvent(logger *treeRecordingLog, event, operation string) bool {
	for _, ev := range loggedEvents(logger, event) {
		if ev.Fields["operation"] == operation {
			return true
		}
	}
	return false
}

func TestDebugAttachFormRejectsInvalidHostAndOutOfRangePortBeforeSaving(t *testing.T) {
	h, p, d, source, logger := openDirtyAttachWorkspace(t, debugAttachManifest, nil)
	cases := []struct {
		name string
		host string
		port string
	}{
		{name: "scheme in host", host: "http://localhost", port: "5005"},
		{name: "port in host", host: "host:5005", port: "5005"},
		{name: "incomplete ipv4", host: "1.2.3", port: "5005"},
		{name: "zero port", host: "127.0.0.1", port: "0"},
		{name: "port above uint16", host: "127.0.0.1", port: "65536"},
		{name: "negative port", host: "127.0.0.1", port: "-1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			beforeRejected := len(loggedEvents(logger, operationRejectedEvent))
			p.debug.failure = ""
			h.app.debugAttach.host.SetText(tc.host)
			h.app.debugAttach.port.SetText(tc.port)
			h.app.startDebug(p)
			if p.debug.activeSession() != nil || p.debug.remote != nil {
				releaseLaunchedDebug(h, p)
				t.Fatalf("invalid endpoint %s:%s started a session or prompt", tc.host, tc.port)
			}
			if p.debug.failure != h.app.text.Debug.AttachInvalid {
				t.Fatalf("failure = %q, want %q", p.debug.failure, h.app.text.Debug.AttachInvalid)
			}
			if !d.dirty() {
				t.Fatalf("invalid endpoint %s:%s saved dirty document before rejection", tc.host, tc.port)
			}
			data, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "// edited") {
				t.Fatalf("invalid endpoint %s:%s wrote dirty edit to disk", tc.host, tc.port)
			}
			events := loggedEvents(logger, operationRejectedEvent)
			if len(events) <= beforeRejected {
				t.Fatalf("expected operation_rejected event for %s:%s", tc.host, tc.port)
			}
			last := events[len(events)-1]
			if last.Fields["operation"] != "debug_attach" || last.Fields["reason"] != "invalid_endpoint" {
				t.Fatalf("rejected event = %+v, want debug_attach/invalid_endpoint", last)
			}
		})
	}
}

func TestDebugRemoteAttachPromptsBeforeSavingDirtyDocuments(t *testing.T) {
	gate := &captureDebugLaunch{configurations: make(chan core.DebugLaunchConfiguration, 2)}
	h, p, d, source, _ := openDirtyAttachWorkspace(t, debugAttachManifest, func(base Kernel) Kernel {
		gate.Kernel = base
		return gate
	})
	h.app.debugAttach.host.SetText("debug.example.test")
	h.app.debugAttach.port.SetText("5005")
	h.app.startDebug(p)
	awaitRemotePrompt(t, h, p)
	if p.debug.remote.endpoint != "debug.example.test:5005" {
		t.Fatalf("endpoint = %q, want debug.example.test:5005", p.debug.remote.endpoint)
	}
	if p.debug.activeSession() != nil || len(gate.configurations) != 0 {
		t.Fatalf("remote attach started before confirmation: session=%v launches=%d", p.debug.activeSession(), len(gate.configurations))
	}
	if !d.dirty() {
		t.Fatal("dirty document was saved before the user confirmed the remote attach")
	}
	data, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "// edited") {
		t.Fatal("dirty edit reached disk before remote attach confirmation")
	}

	h.settle()
	h.clickNamed(h.app.text.Debug.RemoteCancel)
	awaitStateWithin(t, h, 10*time.Second, "remote attach cancelled", func() bool {
		return p.debug.remote == nil
	})
	if !d.dirty() {
		t.Fatal("cancelling remote attach saved the dirty document")
	}

	h.app.startDebug(p)
	awaitRemotePrompt(t, h, p)
	h.settle()
	h.clickNamed(h.app.text.Debug.RemoteAttach)
	awaitStateWithin(t, h, 30*time.Second, "confirmed remote attach", func() bool {
		return len(gate.configurations) == 1
	})
	config := <-gate.configurations
	if config.Request != "attach" || config.Arguments["hostName"] != "debug.example.test" {
		t.Fatalf("attach config = %+v", config)
	}
	awaitDocumentState(t, h, func() bool { return !d.dirty() && !d.saving })
	data, err = os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "// edited") {
		t.Fatalf("confirmed attach did not save dirty document first: %q", data)
	}
	releaseLaunchedDebug(h, p)

	// Re-running a remote attach asks for confirmation again without saving first.
	input := d.view.TextInput(app.TextInputContext{ID: d.hit})
	if _, err := input.OnEvent(app.TextEvent{Kind: app.TextInsert, Text: "// second\n"}); err != nil {
		t.Fatal(err)
	}
	if !d.dirty() {
		t.Fatal("second edit left document clean")
	}
	if p.debug.rerun == nil {
		t.Fatal("missing rerun closure after confirmed remote attach")
	}
	p.debug.rerun()
	awaitRemotePrompt(t, h, p)
	if !d.dirty() {
		t.Fatal("rerunning remote attach saved dirty document before confirmation")
	}
	h.settle()
	h.clickNamed(h.app.text.Debug.RemoteCancel)
	awaitStateWithin(t, h, 10*time.Second, "rerun remote prompt cancelled", func() bool {
		return p.debug.remote == nil
	})
}

func TestRunAttachRejectsRemoteAndInvalidEndpointsBeforeStarting(t *testing.T) {
	manifest := strings.Replace(debugAttachManifest, `"requests": ["attach"]`, `"requests": ["attach"], "configurationTypes": ["fixture-attach"]`, 1)
	h := debugPluginHarness(t, "dev.lithe.test.debug-attach", manifest, true)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	root, _ := fixtureWorkspace(t)
	h.open(root)
	p := h.app.project

	cases := []struct {
		name   string
		host   string
		port   int
		reason string
	}{
		{name: "remote host", host: "debug.example.org", port: 5005, reason: "remote_endpoint"},
		{name: "zero port", host: "127.0.0.1", port: 0, reason: "invalid_endpoint"},
		{name: "empty host", host: "", port: 5005, reason: "invalid_endpoint"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := h.app.attachDebugForRun(ctx, pluginservice.RunDebugRequest{
					PluginID: "dev.lithe.test.debug-attach", WorkspaceRoot: root,
					ConfigurationType: "fixture-attach", Host: tc.host, Port: tc.port,
				})
				done <- err
			}()
			err := awaitValueWithin(t, h, 10*time.Second, done, "run attach result")
			if err == nil {
				releaseLaunchedDebug(h, p)
				t.Fatalf("attachDebugForRun(%s:%d) succeeded, want error", tc.host, tc.port)
			}
			if p.debug.activeSession() != nil {
				releaseLaunchedDebug(h, p)
				t.Fatalf("attachDebugForRun(%s:%d) started a debug session", tc.host, tc.port)
			}
			if h.app.chrome.isOpen(catalogIndex[itemDebug]) {
				t.Fatalf("attachDebugForRun(%s:%d) opened the Debug window on refusal", tc.host, tc.port)
			}
			if !hasRejectedEvent(logger, "debug_run_attach", tc.reason) {
				t.Fatalf("expected operation_rejected debug_run_attach/%s, got %+v", tc.reason, loggedEvents(logger, operationRejectedEvent))
			}
		})
	}
}

func TestAttachServiceDebugSessionRejectsRemoteAndInvalidEndpoints(t *testing.T) {
	manifest := strings.Replace(debugAttachManifest, `"requests": ["attach"]`, `"requests": ["attach"], "configurationTypes": ["fixture-attach"]`, 1)
	h := debugPluginHarness(t, "dev.lithe.test.debug-attach", manifest, true)
	logger := &treeRecordingLog{}
	h.app.logSink = logger
	root, _ := fixtureWorkspace(t)
	p := openDebugPanel(t, h, root)
	adapter := p.debug.adapters[0]

	cases := []struct {
		name   string
		host   string
		port   int
		reason string
	}{
		{name: "remote ipv4", host: "10.0.0.5", port: 5005, reason: "remote_endpoint"},
		{name: "malformed host", host: "host:5005", port: 5005, reason: "invalid_endpoint"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			op := &buildOperation{stopped: make(chan struct{})}
			p.build.running = append(p.build.running, op)
			t.Cleanup(func() { p.build.release(op) })
			h.app.notice = ""
			debug := connectionDebug{
				adapter: adapter,
				launch: core.RunLaunchDebug{
					AdapterID:         adapter.PluginID + "/" + adapter.Declaration.ID,
					ConfigurationType: "fixture-attach",
					Target:            core.RunDebugConnection{Kind: "connection", Host: tc.host, Port: tc.port},
				},
			}
			h.app.attachServiceDebugSession(p, op, debug)
			if p.debug.activeSession() != nil {
				releaseLaunchedDebug(h, p)
				t.Fatalf("attachServiceDebugSession(%s:%d) started a session", tc.host, tc.port)
			}
			if !op.cancelled {
				t.Fatalf("attachServiceDebugSession(%s:%d) did not stop the build operation", tc.host, tc.port)
			}
			if h.app.notice == "" {
				t.Fatalf("attachServiceDebugSession(%s:%d) did not notify the user", tc.host, tc.port)
			}
			if !hasRejectedEvent(logger, "build_debug_attach", tc.reason) {
				t.Fatalf("expected operation_rejected build_debug_attach/%s, got %+v", tc.reason, loggedEvents(logger, operationRejectedEvent))
			}
			p.build.release(op)
		})
	}
}

type failingValidateEndpointKernel struct {
	Kernel
	err error
}

func (k *failingValidateEndpointKernel) ValidateDebugAdapterEndpoint(context.Context, string, int) (core.DebugAdapterEndpoint, error) {
	return core.DebugAdapterEndpoint{}, k.err
}

func TestDebugValidateEndpointFailsClosedOnCoreError(t *testing.T) {
	manifest := strings.Replace(debugAttachManifest, `"requests": ["attach"]`, `"requests": ["attach"], "configurationTypes": ["fixture-attach"]`, 1)
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "parse failed", err: &core.Error{Command: "debug.validateAdapterEndpoint", Code: core.CodeParseFailed, Message: "corrupt reply"}},
		{name: "deadline exceeded", err: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, p, d, _, logger := openDirtyAttachWorkspace(t, manifest, func(base Kernel) Kernel {
				return &failingValidateEndpointKernel{Kernel: base, err: tc.err}
			})
			h.app.debugAttach.host.SetText("127.0.0.1")
			h.app.debugAttach.port.SetText("5005")
			h.app.startDebug(p)
			if p.debug.activeSession() != nil || p.debug.remote != nil {
				releaseLaunchedDebug(h, p)
				t.Fatal("startDebug proceeded after Core endpoint validation error")
			}
			if p.debug.failure == "" || !d.dirty() {
				t.Fatalf("failure=%q dirty=%v, want failure set and dirty document untouched", p.debug.failure, d.dirty())
			}
			if !hasFailedEvent(logger, operationFailedEvent, "debug_validate_endpoint") {
				t.Fatalf("expected operation_failed(debug_validate_endpoint), got %+v", loggedEvents(logger, operationFailedEvent))
			}

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := h.app.attachDebugForRun(ctx, pluginservice.RunDebugRequest{
					PluginID: "dev.lithe.test.debug-attach", WorkspaceRoot: p.root,
					ConfigurationType: "fixture-attach", Host: "127.0.0.1", Port: 5005,
				})
				done <- err
			}()
			err := awaitValueWithin(t, h, 10*time.Second, done, "run attach Core error")
			if !errors.Is(err, tc.err) {
				t.Fatalf("attachDebugForRun err = %v, want %v", err, tc.err)
			}
			if !hasFailedEvent(logger, operationFailedEvent, "debug_run_attach") {
				t.Fatalf("expected operation_failed(debug_run_attach), got %+v", loggedEvents(logger, operationFailedEvent))
			}
		})
	}

	t.Run("cancelled project context does not log operation_failed", func(t *testing.T) {
		h, p, d, _, logger := openDirtyAttachWorkspace(t, manifest, func(base Kernel) Kernel {
			return &failingValidateEndpointKernel{Kernel: base, err: context.Canceled}
		})
		p.cancel()
		h.app.debugAttach.host.SetText("127.0.0.1")
		h.app.debugAttach.port.SetText("5005")
		h.app.startDebug(p)
		if p.debug.activeSession() != nil || !d.dirty() {
			t.Fatalf("cancelled startDebug should do nothing: session=%v dirty=%v", p.debug.activeSession(), d.dirty())
		}
		if hasFailedEvent(logger, operationFailedEvent, "debug_validate_endpoint") {
			t.Fatalf("cancelled project context logged operation_failed: %+v", loggedEvents(logger, operationFailedEvent))
		}
	})
}
