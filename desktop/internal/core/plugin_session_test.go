package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/editor/textmate"
)

// Core rejects any launch architecture outside the contract's names, so an
// x86_64 host that sent Go's amd64 or the marketplace's x64 could start no
// plugin backend.
func TestPluginArchitectureUsesContractNames(t *testing.T) {
	for goarch, want := range map[string]string{"amd64": "x86_64", "arm64": "arm64"} {
		if got := pluginArchitecture(goarch); got != want {
			t.Errorf("pluginArchitecture(%q) = %q, want %q", goarch, got, want)
		}
	}
}

func TestPluginBackendPlanUsesCoreManifestAndCapabilities(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/backend/backend.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	_, err = client.ValidatePluginManifest(ctx, manifest, nil)
	var rejection *MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.api.unsupported" {
		t.Fatalf("missing capabilities were accepted: %v", err)
	}
	validated, err := client.ValidatePluginManifest(ctx, manifest, map[string][]int{"backend": {0}, "ui": {0}})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	state := filepath.Join(root, "state")
	plan, err := client.PlanPluginBackend(ctx, validated, PluginBackendDirectories{PluginDirectory: root, StateDirectory: state, Architecture: "arm64"})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Launch.Kind != "packaged" || plan.Launch.Path != "bin/backend" || !reflect.DeepEqual(plan.Arguments, []string{"--state", state}) || !reflect.DeepEqual(plan.RequiredPackagePaths, []string{"bin/backend"}) {
		t.Fatalf("backend plan = %+v", plan)
	}
}

// The desktop editor consumes TextMate, so a pinned Core must validate the
// matching contract and reject the withdrawn Monarch capability version.
func TestPluginTextMateGrammarUsesPinnedCore(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/languages/language-grammar.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	grammar, err := os.ReadFile(contractfixture.Path("fixtures/languages/grammars/http.tmLanguage.json"))
	if err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	validated, err := client.ValidatePluginManifest(ctx, manifest, map[string][]int{"languages": {0}})
	if err != nil {
		t.Fatal(err)
	}
	language, err := client.DecodePluginGrammar(ctx, validated, "http", string(grammar))
	if err != nil {
		t.Fatal(err)
	}
	if language.ID != "http" || language.Grammar == nil || language.Grammar.Kind != "textmate" || language.Grammar.ScopeName != "source.http" || language.Grammar.Source != string(grammar) {
		t.Fatalf("unexpected grammar result: %+v", language)
	}
	parsed, err := textmate.ParseGrammar([]byte(language.Grammar.Source))
	if err != nil || parsed.ScopeName != language.Grammar.ScopeName {
		t.Fatalf("editor could not parse Core-validated grammar: scope=%v err=%v", parsed, err)
	}
	_, err = client.DecodePluginGrammar(ctx, validated, "http", "not JSON")
	var rejection *MarketplaceRejection
	if !errors.As(err, &rejection) || rejection.Code != "plugin.grammar.invalid" {
		t.Fatalf("invalid grammar was not rejected: %v", err)
	}
	var configured map[string]any
	if err := json.Unmarshal(manifest, &configured); err != nil {
		t.Fatal(err)
	}
	delete(configured["languages"].([]any)[0].(map[string]any), "grammar")
	configOnly, err := json.Marshal(configured)
	if err != nil {
		t.Fatal(err)
	}
	language, err = client.DecodePluginGrammar(ctx, configOnly, "http", "")
	if err != nil || language.Grammar != nil || len(language.Configuration) == 0 || string(language.Configuration) == "null" {
		t.Fatalf("configuration-only language = %+v, err=%v", language, err)
	}
}

func stopTestPluginBackend(ctx context.Context, client *Client, session string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		waitMs := 10_000
		if deadline, ok := ctx.Deadline(); ok {
			remaining := time.Until(deadline)
			if remaining <= 0 {
				return context.DeadlineExceeded
			}
			if remaining < time.Millisecond {
				waitMs = 1
			} else if ms := int(remaining / time.Millisecond); ms < waitMs {
				waitMs = ms
			}
		}
		receipt, err := client.StopPluginBackend(ctx, session, waitMs)
		if err != nil {
			return err
		}
		if receipt.Disposable {
			break
		}
	}
	destroyReceipt, err := client.DestroyPluginBackend(ctx, session)
	if err != nil {
		return err
	}
	if !destroyReceipt.Destroyed {
		return fmt.Errorf("destroy session %q returned destroyed=false (state=%q)", session, destroyReceipt.State)
	}
	return nil
}

// TestPluginBackendHelper is a real subprocess speaking only the small part
// of JSON-RPC needed to exercise Core's plugin session. It is never a product
// backend; the parent launches this test binary with a private environment.
func TestPluginBackendHelper(t *testing.T) {
	if os.Getenv("LITHE_TEST_PLUGIN_BACKEND") != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	var pending json.RawMessage
	var hostPending json.RawMessage
	configurationQueries := 0
	var initLocale any
	hasLocale := false
	reportLocale := os.Getenv("LITHE_TEST_PLUGIN_LOCALE") == "1"
	send := func(message any) {
		body, err := json.Marshal(message)
		if err != nil {
			os.Exit(7)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(8)
		}
	}
	reply := func(id json.RawMessage, result any) {
		send(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				os.Exit(2)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					os.Exit(3)
				}
			}
		}
		if length < 0 || length > 1<<20 {
			os.Exit(4)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			os.Exit(5)
		}
		var request struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
			Result json.RawMessage `json:"result"`
		}
		if json.Unmarshal(body, &request) != nil {
			os.Exit(6)
		}
		if os.Getenv("LITHE_TEST_PLUGIN_WATCHED_FILES") == "1" && request.Method == "workspace/didChangeWatchedFiles" {
			send(map[string]any{"jsonrpc": "2.0", "method": "window/logMessage", "params": map[string]any{"type": 3, "message": "watched:" + string(request.Params)}})
			continue
		}
		if os.Getenv("LITHE_TEST_PLUGIN_CONFIGURATION") == "1" {
			if request.Method == "workspace/didChangeConfiguration" {
				configurationQueries++
				send(map[string]any{"jsonrpc": "2.0", "id": fmt.Sprintf("configuration-%d", configurationQueries), "method": "workspace/configuration", "params": map[string]any{"items": []any{map[string]any{"section": "elixirLS"}}}})
				continue
			}
			if request.Method == "" && strings.HasPrefix(string(request.ID), `"configuration-`) {
				send(map[string]any{"jsonrpc": "2.0", "method": "window/logMessage", "params": map[string]any{"type": 3, "message": "configuration:" + string(request.Result)}})
				continue
			}
		}
		if request.Method == "" && string(request.ID) == `"host-read"` && len(hostPending) != 0 {
			reply(hostPending, request.Result)
			hostPending = nil
			continue
		}
		if request.Method == "exit" {
			os.Exit(0)
		}
		if request.Method == "$/cancelRequest" && len(pending) != 0 {
			reply(pending, map[string]any{"answer": "late"})
			pending = nil
		}
		if len(request.ID) == 0 {
			continue
		}
		var result any
		switch request.Method {
		case "initialize":
			if reportLocale {
				var raw map[string]any
				if json.Unmarshal(request.Params, &raw) != nil {
					os.Exit(10)
				}
				initLocale, hasLocale = raw["locale"]
			}
			result = map[string]any{"capabilities": map[string]any{"experimental": map[string]any{"litheFunctions": map[string]any{"version": 0, "functions": []any{map[string]any{"id": "snapshot.refresh"}}}}}}
		case "lithe/function/invoke":
			var parameters struct {
				Params struct {
					Input int `json:"input"`
				} `json:"params"`
			}
			if json.Unmarshal(request.Params, &parameters) != nil {
				os.Exit(9)
			}
			if parameters.Params.Input == 9 {
				pending = append(pending[:0], request.ID...)
				continue
			}
			if parameters.Params.Input == 7 {
				hostPending = append(hostPending[:0], request.ID...)
				send(map[string]any{"jsonrpc": "2.0", "id": "host-read", "method": "lithe/host/credentials/get", "params": map[string]any{"key": "test.key"}})
				continue
			}
			if reportLocale {
				result = map[string]any{"answer": "from backend", "hasLocale": hasLocale, "locale": initLocale}
			} else {
				result = map[string]any{"answer": "from backend"}
			}
		case "shutdown":
			result = nil
		default:
			result = nil
		}
		reply(request.ID, result)
	}
}

// startFixtureBackend starts this test binary's helper subprocess as the contract fixture's
// backend through Core and registers its cleanup. destroyed tells the cleanup that the test
// already destroyed the session itself.
func startFixtureBackend(ctx context.Context, t *testing.T, client *Client) (started PluginBackendStarted, root string, destroyed func()) {
	t.Helper()
	return startFixtureBackendWithLocale(ctx, t, client, "", false)
}

func startFixtureBackendWithLocale(ctx context.Context, t *testing.T, client *Client, locale string, reportLocale bool) (started PluginBackendStarted, root string, destroyed func()) {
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
	plan, err := client.PlanPluginBackend(ctx, validated, PluginBackendDirectories{PluginDirectory: filepath.Dir(executable), StateDirectory: root, Architecture: PluginArchitecture()})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Launch.Kind != "packaged" || plan.Launch.Path != filepath.Base(executable) {
		t.Fatalf("unexpected launch plan: %+v", plan)
	}
	env := map[string]string{"LITHE_TEST_PLUGIN_BACKEND": "1"}
	if reportLocale {
		env["LITHE_TEST_PLUGIN_LOCALE"] = "1"
	}
	started, err = client.StartPluginBackend(ctx, PluginBackendStart{
		ProviderID: "test-backend", PluginID: "dev.lithe.fixture.backend", Locale: locale,
		ExecutablePath: filepath.Join(filepath.Dir(executable), plan.Launch.Path),
		Arguments:      plan.Arguments, Environment: env,
		HostServices: []string{"credentials"},
		RootURI:      NativeDocumentPath{Path: root, Platform: "auto"}, WorkingDirectory: root,
		InitializeTimeoutMilliseconds: 5000, RequestTimeoutMilliseconds: 5000, ShutdownTimeoutMilliseconds: 3000,
	})
	if err != nil {
		t.Fatal(err)
	}
	cleaned := false
	t.Cleanup(func() {
		if cleaned {
			return
		}
		cleanup, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		if err := stopTestPluginBackend(cleanup, client, started.SessionID); err != nil {
			t.Errorf("stop and destroy backend: %v", err)
		}
	})
	return started, root, func() { cleaned = true }
}

func TestPluginBackendCoreSessionInvokesFunctionAndCleansUp(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	started, root, destroyed := startFixtureBackend(ctx, t, client)
	var err error
	if started.SessionID == "" || started.ProcessID == nil {
		t.Fatalf("invalid start response: %+v", started)
	}
	var lastSequence uint64
	waitFor := func(predicate func(BackendEvent) bool) BackendEvent {
		t.Helper()
		for {
			events, err := client.WaitBackendEvents(ctx, started.SessionID, 1000)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range events {
				if event.Sequence <= lastSequence || event.SessionID != started.SessionID {
					t.Fatalf("invalid event order or owner: %+v after %d", event, lastSequence)
				}
				lastSequence = event.Sequence
				if predicate(event) {
					return event
				}
			}
		}
	}
	// Core publishes the functions while it handles the initialize response and
	// marks the session ready only after it has sent `initialized`; a provider
	// serves calls only once both have happened, in whichever order they arrive.
	registered, ready := false, false
	waitFor(func(event BackendEvent) bool {
		registered = registered || event.Type == "functionsChanged" && strings.Contains(string(event.Result), "snapshot.refresh")
		ready = ready || event.Type == "stateChanged" && event.State == "ready"
		return registered && ready
	})
	candidates := []PluginFunctionProviderCandidate{{SessionID: started.SessionID, Version: "1.0.0"}}
	for _, scope := range []struct{ root, version, want string }{{root, "1.0.0", started.SessionID}, {t.TempDir(), "1.0.0", ""}, {root, "9.0.0", ""}} {
		selected, selectErr := client.SelectPluginFunctionProvider(ctx, "dev.lithe.fixture.backend", scope.version, "snapshot.refresh", scope.root, candidates)
		if selectErr != nil || selected != scope.want {
			t.Fatalf("function provider for %q version %q: %q %v", scope.root, scope.version, selected, selectErr)
		}
	}
	_, err = client.InvokePluginFunction(ctx, started.SessionID, "", "dev.example.other", "snapshot.refresh", nil)
	denied := requireCode(t, err, CodePermissionDenied)
	if denied.Details != "plugin.function.wrongPlugin" {
		t.Fatalf("wrong owner: %+v", denied)
	}
	operation, err := client.InvokePluginFunction(ctx, started.SessionID, "host-test-1", "dev.lithe.fixture.backend", "snapshot.refresh", json.RawMessage(`{"input":1}`))
	if err != nil || operation != "host-test-1" {
		t.Fatalf("invoke: %q, %v", operation, err)
	}
	completed := waitFor(func(event BackendEvent) bool {
		return event.Type == "requestCompleted" && event.OperationID == operation
	})
	if len(completed.Error) != 0 || !strings.Contains(string(completed.Result), "from backend") {
		t.Fatalf("function result: %+v", completed)
	}
	operation, err = client.InvokePluginFunction(ctx, started.SessionID, "host-service", "dev.lithe.fixture.backend", "snapshot.refresh", json.RawMessage(`{"input":7}`))
	if err != nil {
		t.Fatal(err)
	}
	hostRequest := waitFor(func(event BackendEvent) bool { return event.Type == "hostRequest" })
	var host struct {
		ID      string `json:"hostRequestID"`
		Service string `json:"service"`
	}
	if err := json.Unmarshal(hostRequest.Result, &host); err != nil || host.ID == "" || host.Service != "credentials" || hostRequest.Method != "lithe/host/credentials/get" {
		t.Fatalf("host request: %+v, %+v, %v", hostRequest, host, err)
	}
	if err := client.RespondPluginHostRequest(ctx, started.SessionID, host.ID, json.RawMessage(`{"value":1}`), &PluginHostFailure{Message: "failure"}); err == nil {
		t.Fatal("a response with both a result and an error was accepted")
	}
	if err := client.RespondPluginHostRequest(ctx, started.SessionID, host.ID, json.RawMessage(`{"secret":"fixture-only"}`), nil); err != nil {
		t.Fatal(err)
	}
	completed = waitFor(func(event BackendEvent) bool {
		return event.Type == "requestCompleted" && event.OperationID == operation
	})
	if len(completed.Error) != 0 || !strings.Contains(string(completed.Result), "fixture-only") {
		t.Fatalf("host service result: %+v", completed)
	}
	if err := client.RespondPluginHostRequest(ctx, started.SessionID, host.ID, nil, nil); err == nil {
		t.Fatal("Core accepted a second reply to the same host request")
	}
	operation, err = client.InvokePluginFunction(ctx, started.SessionID, "host-cancel", "dev.lithe.fixture.backend", "snapshot.refresh", json.RawMessage(`{"input":9}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := client.CancelPluginOperation(ctx, started.SessionID, operation); err != nil {
		t.Fatal(err)
	}
	cancelled := waitFor(func(event BackendEvent) bool {
		return event.Type == "requestCompleted" && event.OperationID == operation
	})
	if len(cancelled.Error) == 0 {
		t.Fatalf("cancellation did not produce a failure: %+v", cancelled)
	}
	operation, err = client.InvokePluginFunction(ctx, started.SessionID, "host-cancel", "dev.lithe.fixture.backend", "snapshot.refresh", json.RawMessage(`{"input":1}`))
	if err != nil {
		t.Fatal(err)
	}
	completed = waitFor(func(event BackendEvent) bool {
		return event.Type == "requestCompleted" && event.OperationID == operation
	})
	if len(completed.Error) != 0 || !strings.Contains(string(completed.Result), "from backend") {
		t.Fatalf("late reply contaminated reused operation ID: %+v", completed)
	}
	if err := stopTestPluginBackend(ctx, client, started.SessionID); err != nil {
		t.Fatal(err)
	}
	destroyed()
	if _, err := client.WaitBackendEvents(ctx, started.SessionID, 1); err == nil {
		t.Fatal("destroyed session is still accessible")
	}
}

// Core's event wait sleeps until an event is queued or its idle bound passes; the caller's
// context ending does not wake it. A stop request queues the session's lifecycle event, which
// is why the host requests the stop before it cancels a serve loop that is blocked in the wait.
// This pins that contract against the linked Core: if a stop stopped waking the wait, quitting
// would again wait out a part of the idle bound for every plugin backend.
func TestPluginBackendStopRequestWakesABlockedEventWait(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	started, _, _ := startFixtureBackend(ctx, t, client)
	for ready := false; !ready; {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			ready = ready || event.Type == "stateChanged" && event.State == "ready"
		}
	}
	// The wait starts with nothing queued and an idle bound far past this test's deadline, so
	// it can return only because the stop request queued an event. Whether the wait or the
	// request reaches Core first does not matter: queued events are kept until read.
	type waited struct {
		events []BackendEvent
		err    error
	}
	result := make(chan waited, 1)
	go func() {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 60_000)
		result <- waited{events, err}
	}()
	receipt, err := client.StopPluginBackend(ctx, started.SessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	wantDisposable := receipt.State == "stopped" || receipt.State == "failed"
	if (receipt.State != "stopping" && !wantDisposable) || receipt.Disposable != wantDisposable {
		t.Fatalf("non-blocking stop receipt = %+v, want stopping/stopped/failed with matching disposable", receipt)
	}
	select {
	case got := <-result:
		if got.err != nil {
			t.Fatal(got.err)
		}
		woken := false
		for _, event := range got.events {
			woken = woken || event.Type == "stateChanged"
		}
		if !woken {
			t.Fatalf("the wait returned without a lifecycle event: %+v", got.events)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the stop request did not wake the blocked event wait")
	}
}

// Verify accepted and rejected architecture spellings through the real Core planner.
func TestPluginLaunchArchitectureAcceptsOnlyTheContractSpelling(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/backend/backend.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	client, ctx := NewClient(), testContext(t)
	validated, err := client.ValidatePluginManifest(ctx, manifest, map[string][]int{"backend": {0}, "ui": {0}})
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	directories := func(architecture string) PluginBackendDirectories {
		return PluginBackendDirectories{PluginDirectory: root, StateDirectory: filepath.Join(root, "state"), Architecture: architecture}
	}
	for _, architecture := range []string{"arm64", "x86_64"} {
		if _, err := client.PlanPluginBackend(ctx, validated, directories(architecture)); err != nil {
			t.Errorf("architecture %q was refused: %v", architecture, err)
		}
	}
	for _, architecture := range []string{"amd64", "x64", "sparc"} {
		_, err := client.PlanPluginBackend(ctx, validated, directories(architecture))
		var rejection *MarketplaceRejection
		if !errors.As(err, &rejection) || rejection.Code != "plugin.launch.invalidRequest" {
			t.Errorf("architecture %q returned %v, want plugin.launch.invalidRequest", architecture, err)
			continue
		}
		if !strings.Contains(rejection.Message, architecture) {
			t.Errorf("the refusal for %q does not name it: %q", architecture, rejection.Message)
		}
	}
}

func TestRuntimeToolPlanKeepsAnEntryForNativeInstantiation(t *testing.T) {
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/run/tool-reference-launch.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	plan, err := NewClient().PlanPluginLanguageServer(testContext(t), manifest, "script", PluginBackendDirectories{PluginDirectory: root, StateDirectory: t.TempDir(), Architecture: PluginArchitecture(), ProjectCodeAllowed: true})
	if err != nil {
		t.Fatal(err)
	}
	if plan.Launch.Kind != "tool" || plan.Launch.Entry == "" {
		t.Fatalf("runtime lost its entry: %+v", plan.Launch)
	}
}

func TestPluginBackendLocaleWireAndValidation(t *testing.T) {
	withLocale, err := json.Marshal(PluginBackendStart{Locale: "zh-Hans"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(withLocale), `"locale":"zh-Hans"`) {
		t.Fatalf("marshaled start missing locale: %s", withLocale)
	}
	withoutLocale, err := json.Marshal(PluginBackendStart{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(withoutLocale), `"locale"`) {
		t.Fatalf("empty locale emitted wire key: %s", withoutLocale)
	}

	client, ctx := NewClient(), testContext(t)
	for _, tc := range []struct {
		name      string
		locale    string
		wantKey   bool
		wantValue string
	}{
		{name: "valid locale", locale: "zh-Hans-CN", wantKey: true, wantValue: "zh-Hans-CN"},
		{name: "omitted locale", locale: "", wantKey: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			started, _, _ := startFixtureBackendWithLocale(ctx, t, client, tc.locale, true)
			ready := false
			for !ready {
				events, waitErr := client.WaitBackendEvents(ctx, started.SessionID, 1000)
				if waitErr != nil {
					t.Fatal(waitErr)
				}
				for _, event := range events {
					ready = ready || event.Type == "stateChanged" && event.State == "ready"
				}
			}
			operation, invokeErr := client.InvokePluginFunction(ctx, started.SessionID, "locale-check", "dev.lithe.fixture.backend", "snapshot.refresh", json.RawMessage(`{}`))
			if invokeErr != nil {
				t.Fatal(invokeErr)
			}
			var completed BackendEvent
			for completed.OperationID != operation || completed.Type != "requestCompleted" {
				events, waitErr := client.WaitBackendEvents(ctx, started.SessionID, 1000)
				if waitErr != nil {
					t.Fatal(waitErr)
				}
				for _, event := range events {
					if event.OperationID == operation && event.Type == "requestCompleted" {
						completed = event
						break
					}
				}
			}
			if len(completed.Error) != 0 {
				t.Fatalf("locale check invoke failed: %s", completed.Error)
			}
			var decoded struct {
				Value struct {
					HasLocale bool    `json:"hasLocale"`
					Locale    *string `json:"locale"`
				} `json:"value"`
			}
			if err := json.Unmarshal(completed.Result, &decoded); err != nil {
				t.Fatalf("decode helper answer (%s): %v", completed.Result, err)
			}
			if decoded.Value.HasLocale != tc.wantKey || (tc.wantKey && (decoded.Value.Locale == nil || *decoded.Value.Locale != tc.wantValue)) {
				t.Fatalf("initialize.locale observed hasLocale=%v locale=%v, want hasLocale=%v locale=%q", decoded.Value.HasLocale, decoded.Value.Locale, tc.wantKey, tc.wantValue)
			}
		})
	}

	rawFixture, err := os.ReadFile(contractfixture.CoreFixture("lsp/initialize-locale-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name  string  `json:"name"`
			Input *string `json:"input"`
			Valid *bool   `json:"valid"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(rawFixture, &fixture); err != nil {
		t.Fatal(err)
	}
	missingExe := filepath.Join(t.TempDir(), "never-spawned-binary")
	for _, tc := range fixture.Cases {
		if tc.Valid == nil || *tc.Valid || tc.Input == nil || *tc.Input == "" {
			continue
		}
		for _, isLanguageServer := range []bool{false, true} {
			req := PluginBackendStart{
				ProviderID: "test-invalid-locale", PluginID: "dev.lithe.fixture.locale",
				Locale: *tc.Input, ExecutablePath: missingExe,
				RootURI: NativeDocumentPath{Path: t.TempDir(), Platform: "auto"}, WorkingDirectory: t.TempDir(),
			}
			if isLanguageServer {
				_, err = client.StartPluginLanguageServer(ctx, req)
			} else {
				_, err = client.StartPluginBackend(ctx, req)
			}
			coreErr := requireCode(t, err, CodeInvalidRequest)
			if coreErr.Details != "locale" {
				t.Fatalf("case %q (ls=%v) details = %q, want %q", tc.Name, isLanguageServer, coreErr.Details, "locale")
			}
		}
	}
}

func TestPluginBackendStopDestroySharedFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("lsp/session-stop-destroy-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		MaxStopWaitMilliseconds int `json:"maxStopWaitMilliseconds"`
		StopRequestCases        []struct {
			Name                      string          `json:"name"`
			Input                     json.RawMessage `json:"input"`
			Valid                     bool            `json:"valid"`
			ExpectedSessionID         string          `json:"expectedSessionId"`
			ExpectedWaitMilliseconds  *int            `json:"expectedWaitMilliseconds"`
			EffectiveWaitMilliseconds int             `json:"effectiveWaitMilliseconds"`
		} `json:"stopRequestCases"`
		DisposableMatrix []struct {
			State      string `json:"state"`
			Disposable bool   `json:"disposable"`
		} `json:"disposableMatrix"`
		StopResponseCases []struct {
			Name       string          `json:"name"`
			State      string          `json:"state"`
			Disposable bool            `json:"disposable"`
			Wire       json.RawMessage `json:"wire"`
		} `json:"stopResponseCases"`
		DestroyResponseCases []struct {
			Name      string          `json:"name"`
			Destroyed bool            `json:"destroyed"`
			State     string          `json:"state"`
			Events    []BackendEvent  `json:"events"`
			Wire      json.RawMessage `json:"wire"`
		} `json:"destroyResponseCases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.MaxStopWaitMilliseconds != 60_000 {
		t.Fatalf("maxStopWaitMilliseconds = %d, want 60000", fixture.MaxStopWaitMilliseconds)
	}

	for _, tc := range []struct {
		name     string
		waitMs   int
		wantWire string
	}{
		{name: "negative clamped to omitted", waitMs: -50, wantWire: `{"sessionId":"lsp-session-1"}`},
		{name: "zero omitted", waitMs: 0, wantWire: `{"sessionId":"lsp-session-1"}`},
		{name: "positive encoded", waitMs: 2500, wantWire: `{"sessionId":"lsp-session-1","waitMilliseconds":2500}`},
		{name: "above bound clamps to the shared maximum", waitMs: 120000, wantWire: `{"sessionId":"lsp-session-1","waitMilliseconds":60000}`},
	} {
		encoded, err := json.Marshal(newStopPluginBackendRequest("lsp-session-1", tc.waitMs))
		if err != nil {
			t.Fatalf("%s: marshal: %v", tc.name, err)
		}
		if string(encoded) != tc.wantWire {
			t.Fatalf("%s: wire = %s, want %s", tc.name, encoded, tc.wantWire)
		}
	}

	client, ctx := NewClient(), testContext(t)
	// A well-formed stop of a missing session is the baseline for "the session does not
	// exist"; an invalid request must fail for its own reason, not that one.
	var missingReceipt PluginBackendStopReceipt
	missingErr := client.Execute(ctx, "lsp.stopServer", json.RawMessage(`{"sessionId":"lsp-session-missing"}`), &missingReceipt)
	unknownSession := requireCode(t, missingErr, CodeInvalidRequest)
	for _, tc := range fixture.StopRequestCases {
		if !tc.Valid {
			var receipt PluginBackendStopReceipt
			err := client.Execute(ctx, "lsp.stopServer", tc.Input, &receipt)
			coreErr := requireCode(t, err, CodeInvalidRequest)
			if coreErr.Message == unknownSession.Message {
				t.Fatalf("case %q: rejected only because the session is missing (%s)", tc.Name, coreErr.Message)
			}
			continue
		}
		var parsed struct {
			SessionID        string `json:"sessionId"`
			WaitMilliseconds *int   `json:"waitMilliseconds"`
		}
		if err := json.Unmarshal(tc.Input, &parsed); err != nil {
			t.Fatalf("case %q: unmarshal input: %v", tc.Name, err)
		}
		if parsed.SessionID != tc.ExpectedSessionID {
			t.Fatalf("case %q: sessionId = %q, want %q", tc.Name, parsed.SessionID, tc.ExpectedSessionID)
		}
		if !reflect.DeepEqual(parsed.WaitMilliseconds, tc.ExpectedWaitMilliseconds) {
			t.Fatalf("case %q: waitMilliseconds = %v, want %v", tc.Name, parsed.WaitMilliseconds, tc.ExpectedWaitMilliseconds)
		}
		waitMs := 0
		if parsed.WaitMilliseconds != nil {
			waitMs = *parsed.WaitMilliseconds
		}
		if got := newStopPluginBackendRequest(parsed.SessionID, waitMs).WaitMilliseconds; got != tc.EffectiveWaitMilliseconds {
			t.Fatalf("case %q: effective wait = %d, want %d", tc.Name, got, tc.EffectiveWaitMilliseconds)
		}
	}

	disposableByState := make(map[string]bool, len(fixture.DisposableMatrix))
	for _, entry := range fixture.DisposableMatrix {
		disposableByState[entry.State] = entry.Disposable
		want := entry.State == "stopped" || entry.State == "failed"
		if entry.Disposable != want {
			t.Fatalf("disposableMatrix[%q] = %v, want %v", entry.State, entry.Disposable, want)
		}
	}

	for _, tc := range fixture.StopResponseCases {
		var receipt PluginBackendStopReceipt
		if err := json.Unmarshal(tc.Wire, &receipt); err != nil {
			t.Fatalf("stopResponseCase %q: %v", tc.Name, err)
		}
		if receipt.State != tc.State || receipt.Disposable != tc.Disposable {
			t.Fatalf("stopResponseCase %q: got %+v, want state=%q disposable=%v", tc.Name, receipt, tc.State, tc.Disposable)
		}
		if want, ok := disposableByState[receipt.State]; !ok || receipt.Disposable != want {
			t.Fatalf("stopResponseCase %q: receipt %+v disagrees with disposableMatrix", tc.Name, receipt)
		}
	}

	for _, tc := range fixture.DestroyResponseCases {
		var receipt PluginBackendDestroyReceipt
		if err := json.Unmarshal(tc.Wire, &receipt); err != nil {
			t.Fatalf("destroyResponseCase %q: %v", tc.Name, err)
		}
		if receipt.Destroyed != tc.Destroyed || receipt.State != tc.State || !reflect.DeepEqual(receipt.Events, tc.Events) {
			t.Fatalf("destroyResponseCase %q: got %+v, want destroyed=%v state=%q events=%+v", tc.Name, receipt, tc.Destroyed, tc.State, tc.Events)
		}
	}
}

func TestPluginBackendNormalStopEmitsZeroDestroyFailures(t *testing.T) {
	client, ctx := NewClient(), testContext(t)
	started, _, destroyed := startFixtureBackend(ctx, t, client)
	for ready := false; !ready; {
		events, err := client.WaitBackendEvents(ctx, started.SessionID, 1000)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			ready = ready || (event.Type == "stateChanged" && event.State == "ready")
		}
	}
	if err := client.ConfigureCoreEvents(ctx, false, nil); err != nil {
		t.Fatalf("ConfigureCoreEvents: %v", err)
	}
	if _, err := client.DrainCoreEvents(ctx); err != nil {
		t.Fatalf("DrainCoreEvents: %v", err)
	}

	op := NewOperation()
	stopCtx := WithOrigin(ctx, Origin{Operation: op, Trigger: "test.stop"})
	var stopReceipt PluginBackendStopReceipt
	for {
		var err error
		stopReceipt, err = client.StopPluginBackend(stopCtx, started.SessionID, 5_000)
		if err != nil {
			t.Fatalf("StopPluginBackend: %v", err)
		}
		if stopReceipt.Disposable {
			break
		}
	}
	if stopReceipt.State != "stopped" {
		t.Fatalf("stop receipt = %+v, want state=stopped", stopReceipt)
	}
	destroyReceipt, err := client.DestroyPluginBackend(stopCtx, started.SessionID)
	if err != nil {
		t.Fatalf("DestroyPluginBackend: %v", err)
	}
	destroyed()
	if !destroyReceipt.Destroyed || destroyReceipt.State != "stopped" {
		t.Fatalf("destroy receipt = %+v, want destroyed=true state=stopped", destroyReceipt)
	}
	sawTerminalEvent := false
	for _, event := range destroyReceipt.Events {
		if event.Type == "stateChanged" && event.State == "stopped" {
			sawTerminalEvent = true
			break
		}
	}
	if !sawTerminalEvent {
		t.Fatalf("destroy receipt did not return drained terminal stopped event: %+v", destroyReceipt.Events)
	}

	drained, err := client.DrainCoreEvents(ctx)
	if err != nil {
		t.Fatalf("DrainCoreEvents: %v", err)
	}
	failedCount, stopFinished, destroyFinished := 0, 0, 0
	for _, event := range drained.Events {
		if event.Op != op {
			continue
		}
		switch event.Event {
		case "app.core.request.failed":
			failedCount++
		case "app.core.request.finished":
			switch event.Fields["method"] {
			case "lsp.stopServer":
				stopFinished++
			case "lsp.destroyServer":
				destroyFinished++
			}
		}
	}
	if failedCount != 0 || stopFinished != 1 || destroyFinished != 1 {
		t.Fatalf("core traces for op %s: failed=%d stopFinished=%d destroyFinished=%d, events=%+v", op, failedCount, stopFinished, destroyFinished, drained.Events)
	}
}
