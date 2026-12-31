package pluginbackend

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
)

// fakeKernel records what the runner asked Core to do.
type fakeKernel struct {
	plan             core.PluginBackendPlan
	planErr          error
	started          core.PluginBackendStarted
	startErr         error
	startedMu        sync.Mutex
	started_         core.PluginBackendStart
	startedHistory   []core.PluginBackendStart
	events           [][]core.BackendEvent
	traces           chan traceCall
	traceRefused     map[string]error
	answeredMu       sync.Mutex
	answered         []answeredRequest
	stopErr          error
	stopReceipt      *core.PluginBackendStopReceipt
	stopReceipts     []core.PluginBackendStopReceipt
	stopHook         func(context.Context, string, int) (core.PluginBackendStopReceipt, error)
	stopCalls        int
	stopWaitHistory  []int
	destroyErr       error
	destroyReceipt   *core.PluginBackendDestroyReceipt
	destroyHook      func(context.Context, string) (core.PluginBackendDestroyReceipt, error)
	destroyCalls     int
	stopped          bool
	destroyed        bool
	semanticRequests []core.PluginSemanticRequest
	semanticErr      error
	operationID      string
	// planLanguageID records the language the runner asked Core to plan, and
	// startedRole records which start entry point it chose.
	planLanguageID        string
	startedLanguageServer bool
	buildRequests         []core.PluginBuildProviderRequest
	cancelled             bool
	functionCalls         []functionCall
	describeCatalog       []core.PluginHostAPIMethod
	describeErr           error
	authorizeErr          error
	authorizeFn           func(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error)
}

type answeredRequest struct {
	session   string
	requestID string
	result    json.RawMessage
	failure   *core.PluginHostFailure
}

func (k *fakeKernel) PlanPluginBackend(context.Context, json.RawMessage, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanPluginLanguageServer(_ context.Context, _ json.RawMessage, languageID string, _ core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	k.planLanguageID = languageID
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanPluginBuildProvider(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) PlanPluginVcsProvider(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.plan, k.planErr
}

func (k *fakeKernel) StartPluginBackend(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.startedMu.Lock()
	k.started_ = request
	k.startedHistory = append(k.startedHistory, request)
	k.startedMu.Unlock()
	return k.started, k.startErr
}

func (k *fakeKernel) StartPluginLanguageServer(_ context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	k.startedMu.Lock()
	k.started_ = request
	k.startedHistory = append(k.startedHistory, request)
	k.startedLanguageServer = true
	k.startedMu.Unlock()
	return k.started, k.startErr
}

func (k *fakeKernel) WaitBackendEvents(context.Context, string, int) ([]core.BackendEvent, error) {
	if len(k.events) == 0 {
		return nil, nil
	}
	batch := k.events[0]
	k.events = k.events[1:]
	return batch, nil
}

func (k *fakeKernel) StopPluginBackend(ctx context.Context, session string, waitMilliseconds int) (core.PluginBackendStopReceipt, error) {
	k.stopped = true
	k.stopCalls++
	k.stopWaitHistory = append(k.stopWaitHistory, waitMilliseconds)
	if k.stopHook != nil {
		return k.stopHook(ctx, session, waitMilliseconds)
	}
	if len(k.stopReceipts) > 0 {
		receipt := k.stopReceipts[0]
		k.stopReceipts = k.stopReceipts[1:]
		return receipt, k.stopErr
	}
	if k.stopReceipt != nil {
		return *k.stopReceipt, k.stopErr
	}
	if k.stopErr != nil {
		return core.PluginBackendStopReceipt{}, k.stopErr
	}
	return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
}

func (k *fakeKernel) DestroyPluginBackend(ctx context.Context, session string) (core.PluginBackendDestroyReceipt, error) {
	k.destroyed = true
	k.destroyCalls++
	if k.destroyHook != nil {
		return k.destroyHook(ctx, session)
	}
	if k.destroyReceipt != nil {
		return *k.destroyReceipt, k.destroyErr
	}
	if k.destroyErr != nil {
		return core.PluginBackendDestroyReceipt{}, k.destroyErr
	}
	return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
}

// SetDetailedDiagnostics records each switch on traces when a test watches them, and refuses
// the sessions in traceRefused.
func (k *fakeKernel) SetDetailedDiagnostics(_ context.Context, session string, enabled bool) error {
	if k.traces != nil {
		k.traces <- traceCall{session: session, enabled: enabled}
	}
	if err, ok := k.traceRefused[session]; ok {
		return err
	}
	return nil
}

func (k *fakeKernel) RespondPluginHostRequest(_ context.Context, session, requestID string, result json.RawMessage, failure *core.PluginHostFailure) error {
	k.answeredMu.Lock()
	defer k.answeredMu.Unlock()
	k.answered = append(k.answered, answeredRequest{session: session, requestID: requestID, result: result, failure: failure})
	return nil
}

func (k *fakeKernel) DescribePluginHostAPI(ctx context.Context) ([]core.PluginHostAPIMethod, error) {
	if k.describeErr != nil {
		return nil, k.describeErr
	}
	if k.describeCatalog != nil {
		return k.describeCatalog, nil
	}
	return core.NewClient().DescribePluginHostAPI(ctx)
}

func (k *fakeKernel) AuthorizePluginHostAPI(ctx context.Context, method, service string, grants []string) (core.PluginHostAPIAuthorization, error) {
	if k.authorizeFn != nil {
		return k.authorizeFn(ctx, method, service, grants)
	}
	if k.authorizeErr != nil {
		return core.PluginHostAPIAuthorization{}, k.authorizeErr
	}
	return core.NewClient().AuthorizePluginHostAPI(ctx, method, service, grants)
}

func (k *fakeKernel) RequestPluginSemantics(_ context.Context, request core.PluginSemanticRequest) (string, error) {
	if k.semanticErr != nil {
		return "", k.semanticErr
	}
	k.semanticRequests = append(k.semanticRequests, request)
	return k.operationID, nil
}

func (k *fakeKernel) RequestPluginBuild(_ context.Context, request core.PluginBuildProviderRequest) (string, error) {
	k.buildRequests = append(k.buildRequests, request)
	return k.operationID, nil
}

func (k *fakeKernel) RequestPluginVcs(context.Context, core.PluginVcsRequest) (string, error) {
	return k.operationID, nil
}

func (k *fakeKernel) CancelPluginOperation(context.Context, string, string) error {
	k.cancelled = true
	return nil
}

// backendPackage creates a package holding an executable and a data file.
func backendPackage(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{"bin/server": "binary", "lib/data.js": "code"} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// The production Windows adapter validates a native image even when the
	// process transport is fake. Reuse the already built test executable.
	if runtime.GOOS == "windows" {
		current, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		image, err := os.ReadFile(current)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "bin", "server"), image, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(root, "bin", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// packagedPlan is a plan that starts the package's own program.
func packagedPlan() core.PluginBackendPlan {
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind = pluginhost.LaunchPackaged
	plan.Launch.Path = "bin/server"
	plan.RequiredPackagePaths = []string{"lib/data.js"}
	plan.Arguments = []string{"--stdio"}
	plan.InitializationOptions = json.RawMessage(`{"a":1}`)
	return plan
}

// startRequest is a valid request for the given package.
func startRequest(root string) StartRequest {
	return StartRequest{
		Manifest:         json.RawMessage(`{"id":"example","version":"1.0.0"}`),
		PackageDirectory: root,
		PluginID:         "example",
		ProviderID:       "example/provider",
		StateDirectory:   filepath.Join(root, "state"),
		Architecture:     "arm64",
		RootURI:          "file:///workspace",
		WorkingDirectory: "/workspace",
	}
}

// echoServices registers one host method that answers a fixed result.
func echoServices(t *testing.T) *pluginhost.Services {
	t.Helper()
	services := pluginhost.NewServices()
	if err := services.Register(pluginhost.MethodPrefix+"workspace/stat", func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		return json.RawMessage(`{"kind":"file"}`), nil
	}); err != nil {
		t.Fatal(err)
	}
	return services
}

func TestStartVerifiesThePlanAndStartsTheProcess(t *testing.T) {
	root := backendPackage(t)
	plan := packagedPlan()
	plan.Backend.HostServices = []string{pluginhost.MethodPrefix + "workspace/stat", pluginhost.MethodPrefix + "editor/applyEdits"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1", Channel: "plugins/example/host"}}
	runner := New(kernel, echoServices(t))

	session, err := runner.Start(context.Background(), startRequest(root))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if session.ID != "session-1" || session.PluginID != "example" || session.ProviderID != "example/provider" || session.Channel != "plugins/example/host" {
		t.Fatalf("session = %+v", session)
	}
	if want := filepath.Join(root, "bin", "server"); kernel.started_.ExecutablePath != want {
		t.Fatalf("executable = %q, want %q", kernel.started_.ExecutablePath, want)
	}
	if len(kernel.started_.HostServices) != 1 || kernel.started_.HostServices[0] != pluginhost.MethodPrefix+"workspace/stat" {
		t.Fatalf("host services = %v", kernel.started_.HostServices)
	}
	if string(kernel.started_.InitializationOptions) != `{"a":1}` {
		t.Fatalf("initialization options = %s", kernel.started_.InitializationOptions)
	}
	if kernel.started_.RootURI != "file:///workspace" {
		t.Fatalf("root uri = %v", kernel.started_.RootURI)
	}
	if len(kernel.started_.Arguments) != 1 || kernel.started_.Arguments[0] != "--stdio" {
		t.Fatalf("arguments = %v", kernel.started_.Arguments)
	}
}

func TestStartRefusesAnUnverifiedProgram(t *testing.T) {
	root := backendPackage(t)
	plan := packagedPlan()
	plan.Launch.Path = "bin/absent"
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	if _, err := New(kernel, nil).Start(context.Background(), startRequest(root)); !errors.Is(err, pluginhost.ErrPackagePath) {
		t.Fatalf("err = %v", err)
	}
	if kernel.started_.ExecutablePath != "" {
		t.Fatal("the process was started despite a refused plan")
	}
}

func TestPreparationSessionHasNoWorkspaceOrRelayAccess(t *testing.T) {
	plan := packagedPlan()
	plan.Backend.HostServices = []string{pluginhost.MethodPrefix + "workspace/stat"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "preflight"}}
	runner := New(kernel, echoServices(t))
	request := startRequest(backendPackage(t))
	request.Preparation = true
	session, err := runner.Start(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	if len(session.Granted) != 0 || len(kernel.started_.HostServices) != 0 || kernel.started_.HostOptions != nil {
		t.Fatalf("preparation inherited workspace grants: %+v", kernel.started_)
	}
	if kernel.started_.FunctionRelayEnabled == nil || *kernel.started_.FunctionRelayEnabled {
		t.Fatal("preparation was not isolated from the cross-plugin relay")
	}
	request.Preparation = false
	if _, err := runner.Start(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if kernel.started_.FunctionRelayEnabled != nil || len(kernel.started_.HostServices) != 1 {
		t.Fatal("private preparation changed the next ordinary session's grants")
	}
}

func TestStartRefusesAnUnusableRequest(t *testing.T) {
	root := backendPackage(t)
	kernel := &fakeKernel{plan: packagedPlan()}
	cases := map[string]func(*StartRequest){
		"no manifest":    func(r *StartRequest) { r.Manifest = nil },
		"relative root":  func(r *StartRequest) { r.PackageDirectory = "relative" },
		"no plugin ID":   func(r *StartRequest) { r.PluginID = "" },
		"no provider":    func(r *StartRequest) { r.ProviderID = "" },
		"no state":       func(r *StartRequest) { r.StateDirectory = "" },
		"relative state": func(r *StartRequest) { r.StateDirectory = "state" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			request := startRequest(root)
			mutate(&request)
			if _, err := New(kernel, nil).Start(context.Background(), request); !errors.Is(err, ErrRequest) {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

func TestStartRefusesWithoutKernel(t *testing.T) {
	runner := New(nil, nil)
	if _, err := runner.Start(context.Background(), StartRequest{}); err == nil {
		t.Fatal("a runner without a kernel started something")
	}
}

func TestStopStopsAndDisposes(t *testing.T) {
	kernel := &fakeKernel{}
	if err := New(kernel, nil).Stop(context.Background(), Session{ID: "session-1"}); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !kernel.stopped || !kernel.destroyed {
		t.Fatalf("stopped = %v, destroyed = %v", kernel.stopped, kernel.destroyed)
	}
}

func TestStopDisposesEvenWhenShutdownFails(t *testing.T) {
	refusal := errors.New("shutdown refused")
	kernel := &fakeKernel{
		stopErr:     refusal,
		stopReceipt: &core.PluginBackendStopReceipt{State: "failed", Disposable: true},
	}
	disposed, err := New(kernel, nil).StopAndDispose(context.Background(), Session{ID: "session-1"})
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
	if !disposed || !kernel.destroyed {
		t.Fatalf("disposed = %v, destroyed = %v, want disposable failed session disposed", disposed, kernel.destroyed)
	}
}

func TestStopDoesNotProbeDestroyWhenNotDisposable(t *testing.T) {
	t.Run("non-disposable error", func(t *testing.T) {
		refusal := errors.New("shutdown transport error")
		kernel := &fakeKernel{stopErr: refusal}
		disposed, err := New(kernel, nil).StopAndDispose(context.Background(), Session{ID: "session-1"})
		if disposed || !errors.Is(err, refusal) {
			t.Fatalf("StopAndDispose = (%v, %v), want (false, %v)", disposed, err, refusal)
		}
		if kernel.stopCalls != 1 || kernel.destroyCalls != 0 {
			t.Fatalf("stopCalls=%d destroyCalls=%d, want 1 and 0", kernel.stopCalls, kernel.destroyCalls)
		}
	})

	t.Run("stopping until cancelled", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		kernel := &fakeKernel{}
		kernel.stopHook = func(_ context.Context, _ string, _ int) (core.PluginBackendStopReceipt, error) {
			if kernel.stopCalls >= 2 {
				cancel()
			}
			return core.PluginBackendStopReceipt{State: "stopping", Disposable: false}, nil
		}
		disposed, err := New(kernel, nil).StopAndDispose(ctx, Session{ID: "session-1"})
		if disposed || !errors.Is(err, context.Canceled) {
			t.Fatalf("StopAndDispose = (%v, %v), want (false, context.Canceled)", disposed, err)
		}
		if kernel.destroyCalls != 0 {
			t.Fatalf("destroyCalls = %d, want 0 while session never became disposable", kernel.destroyCalls)
		}
	})
}

func TestStopAndDisposeDestroysWithNonCancelledContextAfterDisposable(t *testing.T) {
	origin := core.Origin{Operation: core.NewOperation(), Trigger: "test.stop"}
	ctx, cancel := context.WithCancel(core.WithOrigin(context.Background(), origin))
	defer cancel()

	var destroyCtxErr error
	var destroyHasDeadline bool
	var destroyOrigin core.Origin
	kernel := &fakeKernel{}
	kernel.stopHook = func(_ context.Context, _ string, waitMs int) (core.PluginBackendStopReceipt, error) {
		if waitMs <= 0 || waitMs > maxStopWaitMilliseconds {
			t.Errorf("waitMs = %d, want bounded positive wait", waitMs)
		}
		cancel()
		return core.PluginBackendStopReceipt{State: "stopped", Disposable: true}, nil
	}
	kernel.destroyHook = func(destroyCtx context.Context, _ string) (core.PluginBackendDestroyReceipt, error) {
		destroyCtxErr = destroyCtx.Err()
		_, destroyHasDeadline = destroyCtx.Deadline()
		destroyOrigin = core.OriginOf(destroyCtx)
		return core.PluginBackendDestroyReceipt{Destroyed: true, State: "stopped"}, nil
	}

	disposed, err := New(kernel, nil).StopAndDispose(ctx, Session{ID: "session-1"})
	if !disposed || err != nil {
		t.Fatalf("StopAndDispose = (%v, %v), want (true, nil)", disposed, err)
	}
	if kernel.destroyCalls != 1 {
		t.Fatalf("destroyCalls = %d, want 1", kernel.destroyCalls)
	}
	if destroyCtxErr != nil || !destroyHasDeadline || destroyOrigin != origin {
		t.Fatalf("destroyCtx err=%v hasDeadline=%v origin=%+v, want nil/true/%+v", destroyCtxErr, destroyHasDeadline, destroyOrigin, origin)
	}
}

func TestStopAndDisposeReportsAnUndisposedDestroyReceipt(t *testing.T) {
	kernel := &fakeKernel{
		stopReceipt:    &core.PluginBackendStopReceipt{State: "stopped", Disposable: true},
		destroyReceipt: &core.PluginBackendDestroyReceipt{Destroyed: false, State: "stopping"},
	}
	disposed, err := New(kernel, nil).StopAndDispose(context.Background(), Session{ID: "session-1"})
	if disposed {
		t.Fatal("disposed = true, want false for a negative destroy receipt")
	}
	if err == nil {
		t.Fatal("err = nil, want a non-nil error for a negative destroy receipt")
	}
	if kernel.destroyCalls != 1 {
		t.Fatalf("destroyCalls = %d, want 1", kernel.destroyCalls)
	}
}

func TestStopAndDisposeWaitsForTheServedBatchBeforeForwardingDestroyEvents(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		entered := make(chan struct{})
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		destroyStarted := make(chan struct{}, 1)
		var mu sync.Mutex
		var forwarded []string

		kernel := &fakeKernel{
			events: [][]core.BackendEvent{
				{{Type: "log", Event: "lsp.stderr.received", Level: "DEBUG"}},
				{{Type: "stateChanged", State: "stopped"}},
			},
		}
		kernel.destroyHook = func(context.Context, string) (core.PluginBackendDestroyReceipt, error) {
			select {
			case destroyStarted <- struct{}{}:
			default:
			}
			return core.PluginBackendDestroyReceipt{
				Destroyed: true,
				State:     "stopped",
				Events: []core.BackendEvent{{
					Type: "stateChanged", State: "stopped",
					Event: "lsp.session.updated", Level: "INFO",
				}},
			}, nil
		}

		runner := New(kernel, nil)
		runner.SetLogFacts(func(_ core.LogLevel, event string, _ map[string]any) {
			mu.Lock()
			forwarded = append(forwarded, event)
			mu.Unlock()
			if event == "lsp.stderr.received" {
				close(entered)
				<-release
			}
		})

		serveCtx, cancelServe := context.WithCancel(context.Background())
		defer cancelServe()
		serveDone := make(chan error, 1)
		go func() { serveDone <- runner.Serve(serveCtx, Session{ID: "session-1"}, nil) }()

		<-entered
		disposed := make(chan bool, 1)
		disposeErr := make(chan error, 1)
		go func() {
			ok, err := runner.StopAndDispose(context.Background(), Session{ID: "session-1"})
			disposed <- ok
			disposeErr <- err
		}()
		synctest.Wait()
		select {
		case <-destroyStarted:
			t.Fatal("destroy ran while the served batch was still being forwarded")
		default:
		}
		unblock()

		if ok := <-disposed; !ok {
			t.Fatal("disposed = false, want true")
		}
		if err := <-disposeErr; err != nil {
			t.Fatalf("StopAndDispose: %v", err)
		}
		if err := <-serveDone; err != nil {
			t.Fatalf("Serve: %v", err)
		}
		mu.Lock()
		defer mu.Unlock()
		want := []string{"lsp.stderr.received", "lsp.session.updated"}
		if len(forwarded) != len(want) || forwarded[0] != want[0] || forwarded[1] != want[1] {
			t.Fatalf("forwarded = %v, want %v", forwarded, want)
		}
	})
}

func TestStopRefusesEmptySession(t *testing.T) {
	if err := New(&fakeKernel{}, nil).Stop(context.Background(), Session{}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v", err)
	}
}

// A stop request only begins the shutdown: the session stays in Core so the serve loop can
// still read its last events, and the later StopAndDispose is what releases it.
func TestRequestStopStopsWithoutDisposing(t *testing.T) {
	kernel := &fakeKernel{}
	if err := New(kernel, nil).RequestStop(context.Background(), Session{ID: "session-1"}); err != nil {
		t.Fatalf("request stop: %v", err)
	}
	if !kernel.stopped || kernel.destroyed {
		t.Fatalf("stopped = %v, destroyed = %v", kernel.stopped, kernel.destroyed)
	}
}

func TestRequestStopReportsTheShutdownFailure(t *testing.T) {
	refusal := errors.New("shutdown refused")
	err := New(&fakeKernel{stopErr: refusal}, nil).RequestStop(context.Background(), Session{ID: "session-1"})
	if !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
}

func TestRequestStopRefusesAnUnopenedSession(t *testing.T) {
	if err := New(&fakeKernel{}, nil).RequestStop(context.Background(), Session{}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("empty session: err = %v", err)
	}
	if err := New(nil, nil).RequestStop(context.Background(), Session{ID: "session-1"}); err == nil {
		t.Fatal("a runner without a kernel stopped something")
	}
}

func TestAnswerSettlesReceiptWhenHandlerPanics(t *testing.T) {
	services := pluginhost.NewServices()
	method := pluginhost.MethodPrefix + "workspace/stat"
	var receipt *pluginhost.ResponseReceipt
	if err := services.Register(method, func(ctx context.Context, _ json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		receipt = pluginhost.ReceiptOf(ctx)
		panic("interrupted handler")
	}); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() {
			if got := recover(); got != "interrupted handler" {
				t.Fatalf("unexpected panic: %v", got)
			}
		}()
		_ = New(&fakeKernel{}, services).answer(t.Context(), Session{ID: "session", Granted: []string{method}}, core.BackendEvent{
			Method: method, Result: json.RawMessage(`{"hostRequestID":"request","service":"workspace"}`),
		})
	}()
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if err := receipt.Wait(ctx); !errors.Is(err, errHostResponseAborted) {
		t.Fatalf("receipt after panic: %v", err)
	}
}

func TestServeAnswersHostRequestsAndStopsAtExit(t *testing.T) {
	stat := pluginhost.MethodPrefix + "workspace/stat"
	applyEdits := pluginhost.MethodPrefix + "editor/applyEdits"
	kernel := &fakeKernel{events: [][]core.BackendEvent{
		{{Type: EventHostRequest, Method: stat, Result: json.RawMessage(`{"hostRequestID":"req-1","service":"workspace","params":{}}`)}},
		{{Type: EventHostRequest, Method: applyEdits, Result: json.RawMessage(`{"hostRequestID":"req-2","service":"editor","params":{}}`)}},
		{{Type: "stateChanged", State: "stopped"}},
	}}
	if err := New(kernel, echoServices(t)).Serve(context.Background(), Session{ID: "session-1", Granted: []string{stat, applyEdits}}, nil); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if len(kernel.answered) != 2 {
		t.Fatalf("answered = %+v", kernel.answered)
	}
	// Requests are answered concurrently, so order them by identifier.
	sort.Slice(kernel.answered, func(i, j int) bool { return kernel.answered[i].requestID < kernel.answered[j].requestID })
	first := kernel.answered[0]
	if first.requestID != "req-1" || first.session != "session-1" {
		t.Fatalf("first = %+v", first)
	}
	if string(first.result) != `{"kind":"file"}` {
		t.Fatalf("first result = %s", first.result)
	}
	if first.failure != nil {
		t.Fatalf("first failure = %+v", first.failure)
	}
	second := kernel.answered[1]
	if second.failure == nil || second.failure.Code != pluginhost.CodeMethodNotDeclared {
		t.Fatalf("second = %+v", second)
	}
	if second.result != nil {
		t.Fatalf("a refused request returned a result: %s", second.result)
	}
}

func TestServeEndsOnTerminalStateChangedAfterObservingBatch(t *testing.T) {
	for _, tc := range []struct {
		name      string
		state     string
		wantError bool
	}{
		{name: "stopped", state: "stopped", wantError: false},
		{name: "failed", state: "failed", wantError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &fakeKernel{events: [][]core.BackendEvent{{
				{Type: "log", Event: "lsp.stderr.received", Level: "DEBUG", Fields: json.RawMessage(`{"text":"before"}`)},
				{Type: "stateChanged", State: tc.state, Event: "lsp.session.updated", Level: "INFO", Fields: json.RawMessage(`{"state":"` + tc.state + `"}`)},
				{Type: "requestCompleted", OperationID: "op-tail", Event: "lsp.message.logged", Level: "INFO", Fields: json.RawMessage(`{"text":"after"}`)},
			}}}
			var observed []string
			facts := &factRecorder{}
			runner := New(kernel, echoServices(t))
			runner.SetLogFacts(facts.record)

			err := runner.Serve(context.Background(), Session{ID: "session-1"}, func(event core.BackendEvent) {
				observed = append(observed, event.Type+":"+event.State+":"+event.OperationID)
			})
			if tc.wantError {
				var coreErr *core.Error
				if !errors.As(err, &coreErr) || coreErr.Code != core.CodeProcessFailed || coreErr.Command != "lsp.waitEvents" || coreErr.Details != "sessionFailed" {
					t.Fatalf("Serve(failed) err = %v, want CodeProcessFailed/sessionFailed", err)
				}
			} else if err != nil {
				t.Fatalf("Serve(stopped) err = %v, want nil", err)
			}
			wantObserved := []string{"log::", "stateChanged:" + tc.state + ":", "requestCompleted::op-tail"}
			if len(observed) != len(wantObserved) {
				t.Fatalf("observed = %v, want %v", observed, wantObserved)
			}
			for i := range wantObserved {
				if observed[i] != wantObserved[i] {
					t.Fatalf("observed[%d] = %q, want %q", i, observed[i], wantObserved[i])
				}
			}
			if len(facts.facts) != 3 {
				t.Fatalf("forwarded %d facts, want 3: %+v", len(facts.facts), facts.facts)
			}
		})
	}
}

func TestServeRefusesRequestsWithoutIdentity(t *testing.T) {
	kernel := &fakeKernel{events: [][]core.BackendEvent{
		{{Type: EventHostRequest, Method: pluginhost.MethodPrefix + "workspace/stat", Result: json.RawMessage(`{"params":{}}`)}},
	}}
	if err := New(kernel, echoServices(t)).Serve(context.Background(), Session{ID: "session-1"}, nil); err == nil {
		t.Fatal("a host request without an identifier was answered")
	}
}

func TestServeStopsWhenTheContextEnds(t *testing.T) {
	kernel := &fakeKernel{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := New(kernel, echoServices(t)).Serve(ctx, Session{ID: "session-1"}, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestServeRefusesUnauthorizedAndMismatchedServiceHostRequests(t *testing.T) {
	services := pluginhost.NewServices()
	statMethod := pluginhost.MethodPrefix + "workspace/stat"
	disposeMethod := pluginhost.MethodPrefix + "subscriptions/dispose"
	var statCalls, disposeCalls int
	if err := services.Register(statMethod, func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		statCalls++
		return json.RawMessage(`{"kind":"file"}`), nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := services.Register(disposeMethod, func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		disposeCalls++
		return json.RawMessage(`{}`), nil
	}); err != nil {
		t.Fatal(err)
	}
	kernel := &fakeKernel{events: [][]core.BackendEvent{
		// Spoofed service: workspace/stat claimed under editor.
		{{Type: EventHostRequest, Method: statMethod, Result: json.RawMessage(`{"hostRequestID":"req-spoof","service":"editor","params":{}}`)}},
		// Missing grant: session has no grants at all.
		{{Type: EventHostRequest, Method: statMethod, Result: json.RawMessage(`{"hostRequestID":"req-denied","service":"workspace","params":{}}`)}},
		// Missing event.Method must not fall back to payload.Service.
		{{Type: EventHostRequest, Result: json.RawMessage(`{"hostRequestID":"req-empty-method","service":"lithe/host/workspace/stat","params":{}}`)}},
		// Implicit method is allowed with no grants.
		{{Type: EventHostRequest, Method: disposeMethod, Result: json.RawMessage(`{"hostRequestID":"req-implicit","service":"subscriptions","params":{}}`)}},
		{{Type: "stateChanged", State: "stopped"}},
	}}
	if err := New(kernel, services).Serve(t.Context(), Session{ID: "session-1"}, nil); err != nil {
		t.Fatalf("serve: %v", err)
	}
	if statCalls != 0 {
		t.Fatalf("stat handler ran %d times for unauthorized/mismatched requests, want 0", statCalls)
	}
	if disposeCalls != 1 {
		t.Fatalf("dispose handler ran %d times, want 1", disposeCalls)
	}
	got := map[string]answeredRequest{}
	for _, a := range kernel.answered {
		got[a.requestID] = a
	}
	for id, wantCode := range map[string]string{
		"req-spoof":        pluginhost.CodeUnavailable,
		"req-denied":       pluginhost.CodePermissionDenied,
		"req-empty-method": pluginhost.CodeUnavailable,
	} {
		ans, ok := got[id]
		if !ok || ans.failure == nil || ans.failure.Code != wantCode {
			t.Fatalf("%s = %+v, want failure code %s", id, ans, wantCode)
		}
	}
	if ans, ok := got["req-implicit"]; !ok || ans.failure != nil || string(ans.result) != `{}` {
		t.Fatalf("req-implicit = %+v, want {}", ans)
	}
}

func TestStartAdmitsAggregateGrantOnlyWhenEveryNativeMethodIsRegistered(t *testing.T) {
	root := backendPackage(t)
	noop := func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
		return json.RawMessage(`{}`), nil
	}
	plan := packagedPlan()
	plan.Backend.HostServices = []string{"workspace", "functions", pluginhost.MethodPrefix + "agents/write"}

	// Missing getFolders blocks the whole workspace grant. Core still serves
	// functions, but the retired agents service must never be granted.
	partial := pluginhost.NewServices()
	for _, m := range []string{pluginhost.MethodPrefix + "workspace/listContexts", pluginhost.MethodPrefix + "workspace/getContext"} {
		if err := partial.Register(m, noop); err != nil {
			t.Fatal(err)
		}
	}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-partial"}}
	session, err := New(kernel, partial).Start(t.Context(), startRequest(root))
	if err != nil {
		t.Fatalf("start partial: %v", err)
	}
	wantPartial := []string{"functions"}
	if !slices.Equal(session.Granted, wantPartial) {
		t.Fatalf("partial granted = %v, want %v", session.Granted, wantPartial)
	}

	// Completing the workspace handlers admits "workspace" too.
	if err := partial.Register(pluginhost.MethodPrefix+"workspace/getFolders", noop); err != nil {
		t.Fatal(err)
	}
	kernelFull := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-full"}}
	sessionFull, err := New(kernelFull, partial).Start(t.Context(), startRequest(root))
	if err != nil {
		t.Fatalf("start full: %v", err)
	}
	wantFull := []string{"workspace", "functions"}
	if !slices.Equal(sessionFull.Granted, wantFull) {
		t.Fatalf("full granted = %v, want %v", sessionFull.Granted, wantFull)
	}
}

func TestStartFailsClosedAndReportsWhenHostAPIDescribeFails(t *testing.T) {
	root := backendPackage(t)
	plan := packagedPlan()
	plan.Backend.HostServices = []string{pluginhost.MethodPrefix + "workspace/stat"}

	describeErr := errors.New("core describe unavailable")
	kernel := &fakeKernel{plan: plan, describeErr: describeErr, started: core.PluginBackendStarted{SessionID: "session-1"}}
	runner := New(kernel, echoServices(t))
	var reported []string
	var reportedErr error
	runner.SetHostAPIFailed(func(_ context.Context, stage string, err error) {
		reported = append(reported, stage)
		reportedErr = err
	})

	session, err := runner.Start(t.Context(), startRequest(root))
	if err != nil {
		t.Fatalf("start failed instead of failing closed: %v", err)
	}
	if len(session.Granted) != 0 || len(kernel.started_.HostServices) != 0 {
		t.Fatalf("describe failure still granted services: session=%v start=%v", session.Granted, kernel.started_.HostServices)
	}
	if len(reported) != 1 || reported[0] != HostAPIStageDescribe || !errors.Is(reportedErr, describeErr) {
		t.Fatalf("reported = %v, err = %v", reported, reportedErr)
	}

	// Cancellation aborts Start without reporting a failure or starting the process.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	cancelKernel := &fakeKernel{plan: plan, describeErr: context.Canceled, started: core.PluginBackendStarted{SessionID: "session-2"}}
	cancelRunner := New(cancelKernel, echoServices(t))
	var cancelReported int
	cancelRunner.SetHostAPIFailed(func(context.Context, string, error) { cancelReported++ })
	if _, err := cancelRunner.Start(ctx, startRequest(root)); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled start err = %v, want context.Canceled", err)
	}
	if cancelReported != 0 || cancelKernel.started_.ExecutablePath != "" {
		t.Fatalf("cancelled start reported=%d started=%q", cancelReported, cancelKernel.started_.ExecutablePath)
	}
}

func TestServeDeniesAndReportsWhenHostAPIAuthorizeFails(t *testing.T) {
	stat := pluginhost.MethodPrefix + "workspace/stat"
	newServices := func(calls *int) *pluginhost.Services {
		s := pluginhost.NewServices()
		if err := s.Register(stat, func(context.Context, json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
			*calls++
			return json.RawMessage(`{"kind":"file"}`), nil
		}); err != nil {
			t.Fatal(err)
		}
		return s
	}

	t.Run("core error", func(t *testing.T) {
		var calls int
		authErr := errors.New("core authorize failed")
		kernel := &fakeKernel{
			authorizeErr: authErr,
			events: [][]core.BackendEvent{
				{{Type: EventHostRequest, Method: stat, Result: json.RawMessage(`{"hostRequestID":"req-err","service":"workspace","params":{}}`)}},
				{{Type: "stateChanged", State: "stopped"}},
			},
		}
		runner := New(kernel, newServices(&calls))
		var mu sync.Mutex
		var stages []string
		var gotErr error
		runner.SetHostAPIFailed(func(_ context.Context, stage string, err error) {
			mu.Lock()
			stages = append(stages, stage)
			gotErr = err
			mu.Unlock()
		})
		if err := runner.Serve(t.Context(), Session{ID: "session-1", Granted: []string{stat}}, nil); err != nil {
			t.Fatalf("serve: %v", err)
		}
		if calls != 0 {
			t.Fatalf("handler ran %d times on authorize error", calls)
		}
		if len(stages) != 1 || stages[0] != HostAPIStageAuthorize || !errors.Is(gotErr, authErr) {
			t.Fatalf("reported = %v, err = %v", stages, gotErr)
		}
		if len(kernel.answered) != 1 || kernel.answered[0].failure == nil || kernel.answered[0].failure.Code != pluginhost.CodePermissionDenied {
			t.Fatalf("answered = %+v, want permissionDenied", kernel.answered)
		}
	})

	t.Run("deadline exceeded is logged and denied", func(t *testing.T) {
		var calls int
		kernel := &fakeKernel{
			authorizeErr: context.DeadlineExceeded,
			events: [][]core.BackendEvent{
				{{Type: EventHostRequest, Method: stat, Result: json.RawMessage(`{"hostRequestID":"req-timeout","service":"workspace","params":{}}`)}},
				{{Type: "stateChanged", State: "stopped"}},
			},
		}
		runner := New(kernel, newServices(&calls))
		var mu sync.Mutex
		var stages []string
		var gotErr error
		runner.SetHostAPIFailed(func(_ context.Context, stage string, err error) {
			mu.Lock()
			stages = append(stages, stage)
			gotErr = err
			mu.Unlock()
		})
		if err := runner.Serve(t.Context(), Session{ID: "session-1", Granted: []string{stat}}, nil); err != nil {
			t.Fatalf("serve: %v", err)
		}
		if calls != 0 {
			t.Fatalf("handler ran %d times on timeout", calls)
		}
		if len(stages) != 1 || stages[0] != HostAPIStageAuthorize || !errors.Is(gotErr, context.DeadlineExceeded) {
			t.Fatalf("reported = %v, err = %v", stages, gotErr)
		}
		if len(kernel.answered) != 1 || kernel.answered[0].failure == nil || kernel.answered[0].failure.Code != pluginhost.CodePermissionDenied {
			t.Fatalf("answered = %+v, want permissionDenied", kernel.answered)
		}
	})

	t.Run("caller cancellation skips report and handler", func(t *testing.T) {
		var calls int
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		kernel := &fakeKernel{
			authorizeFn: func(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error) {
				return core.PluginHostAPIAuthorization{}, context.Canceled
			},
		}
		runner := New(kernel, newServices(&calls))
		var reported int
		runner.SetHostAPIFailed(func(context.Context, string, error) { reported++ })
		err := runner.answer(ctx, Session{ID: "session-1", Granted: []string{stat}}, core.BackendEvent{
			Method: stat, Result: json.RawMessage(`{"hostRequestID":"req-cancel","service":"workspace","params":{}}`),
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("answer err = %v, want context.Canceled", err)
		}
		if calls != 0 || reported != 0 || len(kernel.answered) != 0 {
			t.Fatalf("cancel side effects: calls=%d reported=%d answered=%d", calls, reported, len(kernel.answered))
		}
	})

	t.Run("deadline exceeded with canceled authorize error is logged and denied", func(t *testing.T) {
		var calls int
		ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
		defer cancel()
		kernel := &fakeKernel{
			authorizeFn: func(context.Context, string, string, []string) (core.PluginHostAPIAuthorization, error) {
				return core.PluginHostAPIAuthorization{}, context.Canceled
			},
		}
		runner := New(kernel, newServices(&calls))
		var reported int
		var gotErr error
		runner.SetHostAPIFailed(func(_ context.Context, stage string, err error) {
			if stage == HostAPIStageAuthorize {
				reported++
				gotErr = err
			}
		})
		if err := runner.answer(ctx, Session{ID: "session-1", Granted: []string{stat}}, core.BackendEvent{
			Method: stat, Result: json.RawMessage(`{"hostRequestID":"req-deadline-cancel","service":"workspace","params":{}}`),
		}); err != nil {
			t.Fatalf("answer: %v", err)
		}
		if calls != 0 {
			t.Fatalf("handler ran %d times on deadline+cancel", calls)
		}
		if reported != 1 || !errors.Is(gotErr, context.Canceled) {
			t.Fatalf("reported = %d, err = %v; want 1 report of context.Canceled", reported, gotErr)
		}
		if len(kernel.answered) != 1 || kernel.answered[0].failure == nil || kernel.answered[0].failure.Code != pluginhost.CodePermissionDenied {
			t.Fatalf("answered = %+v, want permissionDenied", kernel.answered)
		}
	})
}

type waitEventsKernel struct {
	*fakeKernel
	wait func(ctx context.Context, session string, timeoutMS int) ([]core.BackendEvent, error)
}

func (k *waitEventsKernel) WaitBackendEvents(ctx context.Context, session string, timeoutMS int) ([]core.BackendEvent, error) {
	return k.wait(ctx, session, timeoutMS)
}

func TestServeRejectsMalformedHostRequestAndCancellation(t *testing.T) {
	const secret = "sentinel-secret-payload-value"
	for _, tc := range []struct {
		name      string
		event     core.BackendEvent
		wantError string
	}{
		{
			name:      "malformed hostRequest JSON",
			event:     core.BackendEvent{Type: EventHostRequest, Method: pluginhost.MethodPrefix + "workspace/stat", Result: json.RawMessage(`{"hostRequestID":"` + secret)},
			wantError: "invalid hostRequest payload",
		},
		{
			name:      "malformed hostRequestCancelled JSON",
			event:     core.BackendEvent{Type: EventHostRequestCancelled, Result: json.RawMessage(`{"hostRequestID":"` + secret)},
			wantError: "invalid hostRequestCancelled payload",
		},
		{
			name:      "missing hostRequestCancelled identifier",
			event:     core.BackendEvent{Type: EventHostRequestCancelled, Result: json.RawMessage(`{}`)},
			wantError: "cancellation carries no identifier",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			kernel := &fakeKernel{events: [][]core.BackendEvent{{tc.event}}}
			err := New(kernel, pluginhost.NewServices()).Serve(t.Context(), Session{ID: "session-1"}, nil)
			if err == nil {
				t.Fatalf("Serve returned nil, want error containing %q", tc.wantError)
			}
			if !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("Serve error = %q, want substring %q", err.Error(), tc.wantError)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("Serve error leaked payload secret: %q", err.Error())
			}
		})
	}

	t.Run("valid hostRequestCancelled cancels in-flight request", func(t *testing.T) {
		const method = pluginhost.MethodPrefix + "workspace/stat"
		started := make(chan struct{})
		cancelled := make(chan struct{})
		services := pluginhost.NewServices()
		if err := services.Register(method, func(ctx context.Context, _ json.RawMessage) (json.RawMessage, *pluginhost.Failure) {
			close(started)
			select {
			case <-ctx.Done():
				close(cancelled)
				return nil, &pluginhost.Failure{Code: pluginhost.CodeCancelled, Message: "cancelled"}
			case <-time.After(3 * time.Second):
				return json.RawMessage(`{}`), nil
			}
		}); err != nil {
			t.Fatal(err)
		}
		step := 0
		kernel := &waitEventsKernel{
			fakeKernel: &fakeKernel{},
			wait: func(context.Context, string, int) ([]core.BackendEvent, error) {
				step++
				switch step {
				case 1:
					return []core.BackendEvent{{
						Type:   EventHostRequest,
						Method: method,
						Result: json.RawMessage(`{"hostRequestID":"req-cancel-me","service":"workspace","params":{}}`),
					}}, nil
				case 2:
					select {
					case <-started:
					case <-time.After(3 * time.Second):
						return nil, errors.New("handler did not start before deadline")
					}
					return []core.BackendEvent{{
						Type:   EventHostRequestCancelled,
						Result: json.RawMessage(`{"hostRequestID":"req-cancel-me"}`),
					}}, nil
				default:
					select {
					case <-cancelled:
					case <-time.After(3 * time.Second):
						return nil, errors.New("handler was not cancelled before deadline")
					}
					return []core.BackendEvent{{Type: "stateChanged", State: "stopped"}}, nil
				}
			},
		}
		if err := New(kernel, services).Serve(t.Context(), Session{ID: "session-1", Granted: []string{method}}, nil); err != nil {
			t.Fatalf("Serve: %v", err)
		}
		select {
		case <-cancelled:
		default:
			t.Fatal("in-flight host request was not cancelled")
		}
	})
}

func TestRequestFillsTheSessionAndReturnsTheOperation(t *testing.T) {
	kernel := &fakeKernel{operationID: "operation-7"}
	runner := New(kernel, echoServices(t))
	position := core.PluginDocumentPosition{Line: 4, UTF16Column: 9}
	operation, err := runner.Request(context.Background(), Session{ID: "session-1"}, core.PluginSemanticRequest{
		Operation: "definition",
		URI:       "file:///workspace/A.java",
		Position:  &position,
	})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if operation != "operation-7" {
		t.Fatalf("operation = %q", operation)
	}
	if len(kernel.semanticRequests) != 1 {
		t.Fatalf("requests = %+v", kernel.semanticRequests)
	}
	sent := kernel.semanticRequests[0]
	// The caller does not know Core's session identity, so the runner fills it.
	if sent.SessionID != "session-1" || sent.Operation != "definition" {
		t.Fatalf("request = %+v", sent)
	}
	if sent.Position == nil || sent.Position.Line != 4 || sent.Position.UTF16Column != 9 {
		t.Fatalf("position = %+v", sent.Position)
	}
}

func TestRequestRefusesAnIncompleteRequest(t *testing.T) {
	runner := New(&fakeKernel{}, echoServices(t))
	if _, err := runner.Request(context.Background(), Session{}, core.PluginSemanticRequest{Operation: "definition"}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("err = %v", err)
	}
	if _, err := runner.Request(context.Background(), Session{ID: "session-1"}, core.PluginSemanticRequest{}); !errors.Is(err, ErrRequest) {
		t.Fatalf("err = %v", err)
	}
	if _, err := New(nil, nil).Request(context.Background(), Session{ID: "session-1"}, core.PluginSemanticRequest{Operation: "definition"}); err == nil {
		t.Fatal("a runner without a kernel submitted a request")
	}
}

func TestRequestPropagatesCoreErrors(t *testing.T) {
	refusal := errors.New("plugin.lsp.requestRefused")
	runner := New(&fakeKernel{semanticErr: refusal}, echoServices(t))
	if _, err := runner.Request(context.Background(), Session{ID: "session-1"}, core.PluginSemanticRequest{Operation: "hover"}); !errors.Is(err, refusal) {
		t.Fatalf("err = %v", err)
	}
}

func TestManagedBuildPathIsolation(t *testing.T) {
	original := map[string]string{"Path": "base", "OTHER": "kept"}
	got := appendBuildPath(original, "managed", true)
	if len(got) != 2 || got["PATH"] != "base"+string(os.PathListSeparator)+"managed" || got["OTHER"] != "kept" || original["Path"] != "base" {
		t.Fatalf("Windows PATH = %v", got)
	}
	if got := appendBuildPath(map[string]string{"PATH": ""}, "managed", false); got["PATH"] != "managed" {
		t.Fatal("empty PATH added a working directory entry")
	}
	kernel := &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "fixture"}}
	req := startRequest(backendPackage(t))
	req.BuildCommandPath = func(context.Context) (string, error) {
		t.Fatal("non-build backend requested build commands")
		return "", nil
	}
	if _, err := New(kernel, nil).Start(t.Context(), req); err != nil {
		t.Fatal(err)
	}
}

func TestStartResolvesASystemCommand(t *testing.T) {
	root := backendPackage(t)
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind = pluginhost.LaunchSystemCommand
	plan.Launch.Commands = []string{"missing", "gopls"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	runner := New(kernel, echoServices(t))
	runner.lookup = func(name string) (string, error) {
		if name == "gopls" {
			return "/opt/gopls", nil
		}
		return "", errors.New("not found")
	}
	if _, err := runner.Start(context.Background(), startRequest(root)); err != nil {
		t.Fatalf("start: %v", err)
	}
	if kernel.started_.ExecutablePath != "/opt/gopls" {
		t.Fatalf("executable = %q", kernel.started_.ExecutablePath)
	}
}

func TestStartRefusesAnUnavailableSystemCommand(t *testing.T) {
	root := backendPackage(t)
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind = pluginhost.LaunchSystemCommand
	plan.Launch.Commands = []string{"missing"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	runner := New(kernel, echoServices(t))
	runner.lookup = func(string) (string, error) { return "", errors.New("not found") }
	var missing *pluginhost.CommandMissingError
	if _, err := runner.Start(context.Background(), startRequest(root)); !errors.As(err, &missing) || len(missing.Commands) != 1 || missing.Commands[0] != "missing" {
		t.Fatalf("err = %v", err)
	}
	if kernel.started_.ExecutablePath != "" {
		t.Fatal("a process was started for an unavailable command")
	}
}

func TestArgumentsComposition(t *testing.T) {
	packaged := core.PluginBackendPlan{}
	packaged.Launch.Kind = pluginhost.LaunchPackaged
	packaged.Launch.Path = "bin/server"
	packaged.Arguments = []string{"--stdio"}
	if got := Arguments(packaged, ""); len(got) != 1 || got[0] != "--stdio" {
		t.Fatalf("packaged arguments = %v", got)
	}

	runtime := core.PluginBackendPlan{}
	runtime.Launch.Kind = pluginhost.LaunchRuntime
	runtime.Launch.PackagedRuntime = "bin/runtime"
	runtime.Launch.Entry = "lib/main.js"
	runtime.Launch.RuntimeArguments = []string{"--inspect"}
	runtime.Arguments = []string{"--stdio"}
	// The entry that is passed is the resolved one, not the plan's relative path.
	want := []string{"--inspect", "/package/lib/main.js", "--stdio"}
	got := Arguments(runtime, "/package/lib/main.js")
	if len(got) != len(want) {
		t.Fatalf("runtime arguments = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("runtime arguments = %v", got)
		}
	}
}

func TestStartUsesTheVerifiedRuntime(t *testing.T) {
	root := backendPackage(t)
	if err := os.Chmod(filepath.Join(root, "bin", "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind = pluginhost.LaunchRuntime
	plan.Launch.PackagedRuntime = "bin/server"
	plan.Launch.Entry = "lib/data.js"
	plan.Launch.RuntimeArguments = []string{"--inspect"}
	plan.Arguments = []string{"--stdio"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	session, err := New(kernel, echoServices(t)).Start(context.Background(), startRequest(root))
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if session.ID != "session-1" {
		t.Fatalf("session = %+v", session)
	}
	// A runtime launch must not start with an empty executable path.
	if want := filepath.Join(root, "bin", "server"); kernel.started_.ExecutablePath != want {
		t.Fatalf("executable = %q, want %q", kernel.started_.ExecutablePath, want)
	}
	want := []string{"--inspect", filepath.Join(root, "lib", "data.js"), "--stdio"}
	got := kernel.started_.Arguments
	if len(got) != len(want) {
		t.Fatalf("arguments = %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("arguments = %v", got)
		}
	}
}

// A language server uses the language-specific planner and the language_server
// role; a plugin backend keeps the backend plan and role.
func TestStartUsesLanguageServerPlanAndRole(t *testing.T) {
	root := backendPackage(t)
	plan := packagedPlan()
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	request := startRequest(root)
	request.ProviderID = "example/language-server"
	request.LanguageID = "java"
	if _, err := New(kernel, echoServices(t)).Start(context.Background(), request); err != nil {
		t.Fatalf("start: %v", err)
	}
	if kernel.planLanguageID != "java" {
		t.Fatalf("planned language = %q", kernel.planLanguageID)
	}
	if !kernel.startedLanguageServer {
		t.Fatal("the runner used the plugin backend start entry point")
	}
}

type packagedRemoteKernel struct {
	fakeKernel
	client *core.Client
}

func (k *packagedRemoteKernel) PlanPluginLanguageServer(ctx context.Context, manifest json.RawMessage, language string, directories core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	return k.client.PlanPluginLanguageServer(ctx, manifest, language, directories)
}

func TestRemotePackagedLanguageServerUsesDeployedFiles(t *testing.T) {
	const pluginID = "dev.lithe.test.remote-packaged"
	const deployed = "/home/fixture/.lithe-server/plugin-deployments/fixture"
	request := startRequest(t.TempDir())
	request.Manifest = json.RawMessage(`{
		"schemaVersion":0,"pluginAPIVersion":0,"id":"dev.lithe.test.remote-packaged","displayName":"Remote Packaged","version":"1.0.0",
		"vendor":{"id":"org.example","displayName":"Example","signatureRequirement":"publisherPackage"},
		"requires":{"languages":0,"languageServers":0},"permissions":["languageServer.launch"],
		"activationEvents":["onLanguage:fixture"],"languages":[{"id":"fixture","displayName":"Fixture","fileExtensions":["fixture"]}],
		"languageServers":[{"languageID":"fixture","remote":"supported","launch":{"kind":"packaged","path":"bin/server"},"arguments":["${pluginDir}/lib/config.json"]}]
	}`)
	request.PluginID = pluginID
	request.ProviderID = pluginID + "/language-server"
	request.LanguageID = "fixture"
	request.Architecture = "x86_64"
	request.ProjectCodeAllowed = true
	binding := core.NewRemoteWorkspace(request.PackageDirectory, "/home/fixture/project", nil)
	binding.Attach("remote-fixture")
	request.RemoteConnection = binding.CaptureConnection()
	deployments := 0
	request.PrepareRemote = func(ctx context.Context, paths []string) (string, error) {
		deployments++
		if core.RemoteWorkspaceOf(ctx) != binding || !slices.Equal(paths, []string{"bin/server", "lib/config.json"}) {
			t.Fatalf("deployment used unexpected host or paths: %v", paths)
		}
		return deployed, nil
	}
	kernel := &packagedRemoteKernel{client: core.NewClient()}
	kernel.started.SessionID = "remote-packaged-session"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := New(kernel, nil).Start(ctx, request); err != nil {
		t.Fatal(err)
	}
	started := kernel.started_
	if deployments != 1 || started.ExecutablePath != "" || started.RemoteExecutablePath != deployed+"/bin/server" ||
		!slices.Equal(started.Arguments, []string{deployed + "/lib/config.json"}) {
		t.Fatalf("start did not use the deployed program and assets: deployments=%d request=%+v", deployments, started)
	}
}

func TestRemoteProviderPreparesToolsOnThePlannedAttachment(t *testing.T) {
	for _, placement := range []string{"workspace", "ui"} {
		t.Run(placement, func(t *testing.T) {
			root := backendPackage(t)
			request := startRequest(root)
			request.BuildSystemID, request.Role = "provider", "build"

			workspace := core.NewRemoteWorkspace(root, "/home/fixture/project", nil)
			workspace.Attach("remote-fixture")
			request.RemoteConnection = workspace.CaptureConnection()
			t.Cleanup(func() { workspace.Detach() })

			plan := packagedPlan()
			plan.Placement = placement
			plan.BuildProvider = &core.PluginBuildProviderPlan{}
			if placement == "workspace" {
				plan.Launch.Kind = pluginhost.LaunchTool
				plan.Launch.Tool = "fixture-runtime"
				plan.Launch.Entry = "/home/fixture/deployed/server.script"
				plan.Launch.MinimumVersion = "3.9"
				plan.RequiredPackagePaths = []string{"server.script"}
			}
			request.PrepareRemote = func(ctx context.Context, paths []string) (string, error) {
				if placement != "workspace" || !request.RemoteConnection.SameAttachment(workspace.CapturedConnection(ctx)) ||
					!slices.Equal(paths, []string{"server.script"}) {
					t.Fatalf("unexpected provider deployment: %v", paths)
				}
				return "/home/fixture/deployed", nil
			}
			kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "provider-session"}}
			runner := New(kernel, nil)
			calls := 0
			const executable = "/home/fixture/runtime/bin/interpreter"
			request.PrepareRemoteTools = func(ctx context.Context) (map[string]ToolExecutable, error) {
				calls++
				if !request.RemoteConnection.SameAttachment(workspace.CapturedConnection(ctx)) {
					t.Fatal("runtime preparation did not capture the provider attachment")
				}
				return map[string]ToolExecutable{"fixture-runtime": {Path: executable, Home: "/home/fixture/runtime"}}, nil
			}
			runner.SetToolEntryResolver(func(ctx context.Context, _, _ string, input ToolEntryLaunch) (ToolExecutable, error) {
				if !request.RemoteConnection.SameAttachment(workspace.CapturedConnection(ctx)) ||
					input.Executable != executable || input.MinimumVersion != "3.9" || input.Entry != plan.Launch.Entry {
					t.Fatalf("runtime entry resolved with unexpected input: %+v", input)
				}
				return ToolExecutable{
					Path: executable, Arguments: []string{input.Entry},
					Environment: map[string]string{"FIXTURE_HOME": input.Home},
					PathPrepend: []string{"/home/fixture/runtime/bin"},
				}, nil
			})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := runner.Start(ctx, request); err != nil {
				t.Fatal(err)
			}
			started := kernel.started_
			if placement == "ui" {
				if calls != 0 || !started.UIProcess || started.RemoteExecutablePath != "" {
					t.Fatalf("UI provider used the remote launch: %d preparations, %+v", calls, started)
				}
				return
			}
			if calls != 1 || started.ExecutablePath != "" || started.RemoteExecutablePath != executable ||
				!slices.Equal(started.Arguments, []string{plan.Launch.Entry}) ||
				!slices.Equal(started.RemotePathPrepend, []string{"/home/fixture/runtime/bin"}) ||
				started.Environment["FIXTURE_HOME"] != "/home/fixture/runtime" {
				t.Fatalf("provider did not use the prepared runtime: %d preparations, %+v", calls, started)
			}
		})
	}
}

// A language-server start hands its attempt to Core with the start itself, so Core records
// the result; a plugin backend reports its own operations and hands nothing over, and a start
// that fails before Core is asked keeps the attempt for the host to record.
func TestStartHandsTheLanguageServerAttemptToCore(t *testing.T) {
	root := backendPackage(t)
	kernel := &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "session-1"}}
	request := startRequest(root)
	request.LanguageID = "java"
	request.Attempt = core.StartPluginAttempt("example", core.OperationLanguageServerStart, "action-5")
	if _, err := New(kernel, echoServices(t)).Start(context.Background(), request); err != nil {
		t.Fatalf("start: %v", err)
	}
	handoff := kernel.started_.StartupOperation
	if handoff == nil || handoff.PluginID != "example" || handoff.OperationID != "action-5" || !request.Attempt.HandedOff() {
		t.Fatalf("the language-server start carried %+v", handoff)
	}

	backend := startRequest(root)
	backend.Attempt = core.StartPluginAttempt("example", core.OperationLanguageServerStart, "action-6")
	if _, err := New(kernel, echoServices(t)).Start(context.Background(), backend); err != nil {
		t.Fatalf("backend start: %v", err)
	}
	if kernel.started_.StartupOperation != nil || backend.Attempt.HandedOff() {
		t.Fatalf("a plugin backend start handed off %+v", kernel.started_.StartupOperation)
	}

	refused := &fakeKernel{planErr: errors.New("refused")}
	early := startRequest(root)
	early.LanguageID = "java"
	early.Attempt = core.StartPluginAttempt("example", core.OperationLanguageServerStart, "action-7")
	if _, err := New(refused, echoServices(t)).Start(context.Background(), early); err == nil {
		t.Fatal("a refused plan started")
	}
	if early.Attempt.HandedOff() {
		t.Fatal("a start that never reached Core handed its attempt over")
	}
}

func TestLanguageServerStartPreservesCoreWorkspaceConfiguration(t *testing.T) {
	// Read a real wire-shaped plan so the test also catches a missing bridge field.
	var plan core.PluginBackendPlan
	if err := json.Unmarshal([]byte(`{"launch":{"kind":"systemCommand","commands":["fixture-server"]},"arguments":[],"initializationOptions":{"mode":"fixture"},"workspaceConfiguration":{"fixture":{"enabled":true,"checks":["lint"]}}}`), &plan); err != nil {
		t.Fatal(err)
	}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "settings-session"}}
	runner := New(kernel, nil)
	// The fake Core only records start; no process is spawned. The native
	// executable belongs to this test invocation and is available on every OS.
	runner.lookup = func(string) (string, error) { return os.Executable() }
	request := startRequest(t.TempDir())
	request.LanguageID = "fixture"
	if _, err := runner.Start(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(kernel.started_)
	if err != nil {
		t.Fatal(err)
	}
	var actual map[string]json.RawMessage
	if err := json.Unmarshal(wire, &actual); err != nil {
		t.Fatal(err)
	}
	if string(actual["workspaceConfiguration"]) != `{"fixture":{"enabled":true,"checks":["lint"]}}` {
		t.Fatalf("Core workspace configuration disappeared before start: %s", wire)
	}
}

type functionCall struct {
	session, operation, plugin, function string
	params                               json.RawMessage
}

func (k *fakeKernel) InvokePluginFunction(_ context.Context, session, operation, plugin, function string, params json.RawMessage) (string, error) {
	k.functionCalls = append(k.functionCalls, functionCall{session, operation, plugin, function, append(json.RawMessage(nil), params...)})
	return k.operationID, k.semanticErr
}

func TestFunctionRequestUsesRunningSessionOwner(t *testing.T) {
	kernel := &fakeKernel{operationID: "operation-function"}
	runner := New(kernel, echoServices(t))
	result, err := runner.RequestFunction(context.Background(), Session{ID: "session-function", PluginID: "dev.example.owner"}, "requested-operation", "cache.refresh", json.RawMessage(`{}`))
	if err != nil || result != "operation-function" {
		t.Fatalf("function request: %q %v", result, err)
	}
	if len(kernel.functionCalls) != 1 {
		t.Fatalf("calls: %+v", kernel.functionCalls)
	}
	call := kernel.functionCalls[0]
	if call.session != "session-function" || call.plugin != "dev.example.owner" || call.operation != "requested-operation" || call.function != "cache.refresh" || string(call.params) != "{}" {
		t.Fatalf("retargeted function: %+v", call)
	}
}

func TestFunctionRequestRejectsUnownedSessionAndPreservesCoreFailure(t *testing.T) {
	kernel := &fakeKernel{semanticErr: errors.New("fixture Core refusal")}
	runner := New(kernel, echoServices(t))
	for _, session := range []Session{{}, {ID: "session"}, {PluginID: "dev.example.owner"}} {
		if _, err := runner.RequestFunction(context.Background(), session, "operation", "cache.refresh", nil); !errors.Is(err, ErrNoSession) {
			t.Fatalf("unowned session: %v", err)
		}
	}
	if len(kernel.functionCalls) != 0 {
		t.Fatal("unowned session reached Core")
	}
	_, err := runner.RequestFunction(context.Background(), Session{ID: "session", PluginID: "dev.example.owner"}, "operation", "cache.refresh", nil)
	if !errors.Is(err, kernel.semanticErr) {
		t.Fatalf("Core failure lost: %v", err)
	}
}

func (k *fakeKernel) InvokePluginFunctionInContext(context.Context, string, string, string, string, json.RawMessage, json.RawMessage, int) (string, error) {
	return "", errors.New("fixture kernel does not serve plugin functions")
}

func (k *fakeKernel) SendPluginHostNotification(context.Context, string, string, json.RawMessage) (bool, error) {
	return false, nil
}

func (k *fakeKernel) PluginServerRequest(context.Context, string, string, string, string, string, json.RawMessage, int) (string, error) {
	return "", errors.New("fixture kernel does not forward language-server requests")
}

func (k *fakeKernel) PluginServerNotify(context.Context, string, string, string, string, json.RawMessage) (bool, error) {
	return false, nil
}

func TestStartResolvesAToolThroughTheHostToolchain(t *testing.T) {
	root := backendPackage(t)
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind = pluginhost.LaunchTool
	plan.Launch.Tool = "java"
	plan.Environment = map[string]string{"JAVA_HOME": "/plan/jdk"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "session-1"}}
	runner := New(kernel, echoServices(t))
	request := startRequest(root)
	if _, err := runner.Start(context.Background(), request); !errors.Is(err, ErrRequest) || kernel.started_.ExecutablePath != "" {
		t.Fatalf("without a resolver: err = %v, started %q", err, kernel.started_.ExecutablePath)
	}
	var asked []string
	runner.SetToolResolver(func(_ context.Context, pluginID, workingDirectory, tool string) (ToolExecutable, error) {
		asked = append(asked, pluginID, workingDirectory, tool)
		return ToolExecutable{Path: "/opt/jdk/bin/java", Environment: map[string]string{"JAVA_HOME": "/opt/jdk", "PATH": "/opt/jdk/bin"}}, nil
	})
	if _, err := runner.Start(context.Background(), request); err != nil {
		t.Fatalf("start: %v", err)
	}
	if kernel.started_.ExecutablePath != "/opt/jdk/bin/java" {
		t.Fatalf("executable = %q", kernel.started_.ExecutablePath)
	}
	if len(asked) != 3 || asked[0] != request.PluginID || asked[1] != request.WorkingDirectory || asked[2] != "java" {
		t.Fatalf("resolver asked %v", asked)
	}
	// The plan's environment wins over the selection's; the rest of the selection is kept.
	if env := kernel.started_.Environment; env["JAVA_HOME"] != "/plan/jdk" || env["PATH"] != "/opt/jdk/bin" {
		t.Fatalf("environment = %v", env)
	}
}

func TestManagedToolSelectionBelongsOnlyToOneLaunch(t *testing.T) {
	root := backendPackage(t)
	var plan core.PluginBackendPlan
	plan.Launch.Kind, plan.Launch.Tool = pluginhost.LaunchTool, "fixture-runtime"
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "managed-session"}}
	runner := New(kernel, echoServices(t))
	projectCalls := 0
	runner.SetToolResolver(func(context.Context, string, string, string) (ToolExecutable, error) {
		projectCalls++
		return ToolExecutable{Path: "/project/compiler"}, nil
	})
	request := startRequest(root)
	request.ManagedTools = map[string]ToolExecutable{"fixture-runtime": {Path: "/managed/runtime"}}
	if _, err := runner.Start(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if kernel.started_.ExecutablePath != "/managed/runtime" || projectCalls != 0 || len(kernel.started_.Environment) != 0 {
		t.Fatalf("managed selection was not isolated: %+v, calls=%d", kernel.started_, projectCalls)
	}
	if _, err := runner.Start(context.Background(), startRequest(root)); err != nil {
		t.Fatal(err)
	}
	if kernel.started_.ExecutablePath != "/project/compiler" || projectCalls != 1 {
		t.Fatalf("managed selection leaked into a subsequent launch: %+v", kernel.started_)
	}
}

func TestSharedBuildProviderDoesNotResolveToolsInTheBuildRunner(t *testing.T) {
	root := backendPackage(t)
	plan := core.PluginBackendPlan{BuildProvider: &core.PluginBuildProviderPlan{
		BuildSystemID: "fixture-build", LanguageServer: "fixture-language",
	}}
	plan.Launch.Kind, plan.Launch.Tool = pluginhost.LaunchTool, "fixture-runtime"
	kernel := &fakeKernel{plan: plan}
	runner := New(kernel, echoServices(t))
	request := startRequest(root)
	request.BuildSystemID = plan.BuildProvider.BuildSystemID
	request.BeforeResolveTool = func(context.Context) error {
		t.Fatal("a shared build provider tried to read a toolchain source")
		return nil
	}
	var shared *SharedProviderError
	if _, err := runner.Start(context.Background(), request); !errors.As(err, &shared) || shared.LanguageID != "fixture-language" {
		t.Fatalf("start = %v, want the shared language server", err)
	}
}

func TestToolEntryUsesCoreInstantiationAfterNativeVerification(t *testing.T) {
	root := backendPackage(t)
	entry := filepath.Join(root, "入口 with 空格.script")
	if err := os.WriteFile(entry, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	plan := core.PluginBackendPlan{}
	plan.Launch.Kind, plan.Launch.Tool = pluginhost.LaunchTool, "interpreter"
	plan.Launch.Entry = entry
	plan.Launch.RuntimeArguments = []string{"--runtime-option"}
	plan.Arguments = []string{"--stdio"}
	kernel := &fakeKernel{plan: plan, started: core.PluginBackendStarted{SessionID: "entry-session"}}
	runner := New(kernel, echoServices(t))
	if _, err := runner.Start(context.Background(), startRequest(root)); !errors.Is(err, ErrRequest) {
		t.Fatalf("missing template resolver: %v", err)
	}
	manifest, err := os.ReadFile(contractfixture.Path("fixtures/run/tool-reference-launch.plugin.json"))
	if err != nil {
		t.Fatal(err)
	}
	registry, err := toolchain.RegistryInput([]json.RawMessage{manifest})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	runner.SetToolEntryResolver(func(_ context.Context, _, _ string, input ToolEntryLaunch) (ToolExecutable, error) {
		if input.Entry != entry || input.Tool != "interpreter" || len(input.RuntimeArguments) != 1 || input.RuntimeArguments[0] != "--runtime-option" || len(input.Arguments) != 1 || input.Arguments[0] != "--stdio" {
			t.Fatalf("wrong verified facts for Core: %+v", input)
		}
		// Use the linked Core and its shared non-Java contract fixture. Native
		// adapters only supply facts; Core owns the tool's argument grammar.
		launch, err := core.NewClient().InstantiateToolchainLaunch(ctx, registry, input.Tool, executable, "", input.Entry, input.RuntimeArguments, input.Arguments)
		return ToolExecutable{Path: launch.Executable, Arguments: launch.Arguments}, err
	})
	if _, err := runner.Start(context.Background(), startRequest(root)); err != nil {
		t.Fatal(err)
	}
	if got := kernel.started_.Arguments; len(got) != 3 || got[0] != "--runtime-option" || got[1] != plan.Launch.Entry {
		t.Fatalf("Core arguments lost: %v", got)
	}
}

func TestRunnerForwardsLocaleAcrossRolesAndConcurrentUpdates(t *testing.T) {
	var nilRunner *Runner
	nilRunner.SetLocale("en")
	if nilRunner.Locale() != "" {
		t.Fatalf("nil runner Locale = %q, want empty", nilRunner.Locale())
	}

	root := backendPackage(t)
	kernel := &fakeKernel{plan: packagedPlan(), started: core.PluginBackendStarted{SessionID: "locale-session"}}
	runner := New(kernel, echoServices(t))
	if runner.Locale() != "" {
		t.Fatalf("initial Locale = %q, want empty", runner.Locale())
	}
	if _, err := runner.Start(context.Background(), startRequest(root)); err != nil {
		t.Fatal(err)
	}
	if kernel.started_.Locale != "" {
		t.Fatalf("default unset Locale = %q, want empty", kernel.started_.Locale)
	}

	runner.SetLocale("zh-Hans")
	if runner.Locale() != "zh-Hans" {
		t.Fatalf("Locale = %q, want zh-Hans", runner.Locale())
	}
	lsReq := startRequest(root)
	lsReq.LanguageID = "go"
	lsReq.ProjectCodeAllowed = true
	buildPlan := packagedPlan()
	buildPlan.BuildProvider = &core.PluginBuildProviderPlan{BuildSystemID: "mod"}
	buildReq := startRequest(root)
	buildReq.Role = "build"
	buildReq.BuildSystemID = "mod"
	buildReq.ProjectCodeAllowed = true
	buildReq.Plan = &buildPlan
	vcsPlan := packagedPlan()
	vcsPlan.VcsProvider = &core.VcsProviderDescriptor{Vcs: "git"}
	vcsReq := startRequest(root)
	vcsReq.Role = "vcs"
	vcsReq.VcsProviderID = "git"
	vcsReq.Plan = &vcsPlan
	overrideReq := startRequest(root)
	overrideReq.Locale = "en-US"

	for _, tc := range []struct {
		name string
		req  StartRequest
		want string
	}{
		{name: "backend", req: startRequest(root), want: "zh-Hans"},
		{name: "languageServer", req: lsReq, want: "zh-Hans"},
		{name: "build", req: buildReq, want: "zh-Hans"},
		{name: "vcs", req: vcsReq, want: "zh-Hans"},
		{name: "explicit override", req: overrideReq, want: "en-US"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := runner.Start(context.Background(), tc.req); err != nil {
				t.Fatal(err)
			}
			kernel.startedMu.Lock()
			got := kernel.started_.Locale
			kernel.startedMu.Unlock()
			if got != tc.want {
				t.Fatalf("start Locale = %q, want %q", got, tc.want)
			}
		})
	}

	const workers = 6
	const iterations = 40
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		worker := worker
		go func() {
			defer wg.Done()
			for i := 0; i < iterations; i++ {
				if worker%2 == 0 {
					value := "en"
					if i%2 == 0 {
						value = "zh-Hans"
					}
					runner.SetLocale(value)
				} else {
					_ = runner.Locale()
					if _, err := runner.Start(context.Background(), startRequest(root)); err != nil {
						t.Errorf("concurrent start failed: %v", err)
					}
				}
			}
		}()
	}
	wg.Wait()
	kernel.startedMu.Lock()
	history := append([]core.PluginBackendStart(nil), kernel.startedHistory...)
	kernel.startedMu.Unlock()
	for _, entry := range history {
		if entry.Locale != "" && entry.Locale != "zh-Hans" && entry.Locale != "en" && entry.Locale != "en-US" {
			t.Fatalf("observed torn Locale = %q", entry.Locale)
		}
	}
}

const realStopHelperEnv = "LITHE_TEST_PLUGINBACKEND_STOP_HELPER"

func TestPluginBackendRealStopHelper(t *testing.T) {
	if os.Getenv(realStopHelperEnv) != "1" {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	write := func(msg any) {
		body, err := json.Marshal(msg)
		if err != nil {
			os.Exit(2)
		}
		if _, err := fmt.Fprintf(os.Stdout, "Content-Length: %d\r\n\r\n%s", len(body), body); err != nil {
			os.Exit(3)
		}
	}
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				os.Exit(0)
			}
			line = strings.TrimSpace(line)
			if line == "" {
				break
			}
			if key, value, ok := strings.Cut(line, ":"); ok && strings.EqualFold(key, "Content-Length") {
				length, err = strconv.Atoi(strings.TrimSpace(value))
				if err != nil {
					os.Exit(4)
				}
			}
		}
		if length < 0 || length > 1<<20 {
			os.Exit(5)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader, body); err != nil {
			os.Exit(6)
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if json.Unmarshal(body, &req) != nil {
			os.Exit(7)
		}
		if req.Method == "exit" {
			os.Exit(0)
		}
		if len(req.ID) == 0 {
			continue
		}
		var result any
		if req.Method == "initialize" {
			result = map[string]any{"capabilities": map[string]any{}}
		}
		write(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}

func TestRunnerStopAndDisposeRealCoreEmitsZeroDestroyFailures(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	client := core.NewClient()

	root := t.TempDir()
	binPath := filepath.Join(root, "bin", "server")
	if err := os.MkdirAll(filepath.Dir(binPath), 0o700); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	image, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binPath, image, 0o755); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(root, "state")
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}

	manifestBytes := json.RawMessage(`{
		"schemaVersion": 0,
		"pluginAPIVersion": 0,
		"id": "org.example.real-stop-trace",
		"displayName": "Real Stop Trace Fixture",
		"version": "1.0.0",
		"requires": {"backend": 0},
		"vendor": {"id": "org.example", "displayName": "Example", "signatureRequirement": "none"},
		"permissions": ["backend.launch"],
		"activationEvents": ["onWorkspaceOpen"],
		"backend": {
			"launch": {"kind": "packaged", "path": "bin/server"},
			"arguments": ["-test.run=^TestPluginBackendRealStopHelper$"]
		}
	}`)
	validated, err := client.ValidatePluginManifest(ctx, manifestBytes, map[string][]int{"backend": {0}})
	if err != nil {
		t.Fatal(err)
	}

	runner := New(client, echoServices(t))
	facts := &factRecorder{}
	runner.SetLogFacts(facts.record)

	session, err := runner.Start(ctx, StartRequest{
		Manifest:                      validated,
		PackageDirectory:              root,
		PluginID:                      "org.example.real-stop-trace",
		ProviderID:                    "org.example.real-stop-trace/backend",
		StateDirectory:                stateDir,
		Architecture:                  core.PluginArchitecture(),
		RootURI:                       core.NativeDocumentPath{Path: root, Platform: "auto"},
		WorkingDirectory:              root,
		Environment:                   map[string]string{realStopHelperEnv: "1"},
		InitializeTimeoutMilliseconds: 15_000,
	})
	if err != nil {
		t.Fatal(err)
	}
	cleaned := false
	t.Cleanup(func() {
		if cleaned {
			return
		}
		cleanCtx, cleanCancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cleanCancel()
		_, _ = runner.StopAndDispose(cleanCtx, session)
	})

	for ready := false; !ready; {
		events, err := client.WaitBackendEvents(ctx, session.ID, 1000)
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

	op := core.NewOperation()
	stopCtx := core.WithOrigin(ctx, core.Origin{Operation: op, Trigger: "test.runnerStop"})
	disposed, err := runner.StopAndDispose(stopCtx, session)
	if !disposed || err != nil {
		t.Fatalf("StopAndDispose = (%v, %v), want (true, nil)", disposed, err)
	}
	cleaned = true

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

func TestStopAndDisposeRefusesMissingReceipt(t *testing.T) {
	kernel := &fakeKernel{stopReceipts: []core.PluginBackendStopReceipt{{}}}
	disposed, err := New(kernel, nil).StopAndDispose(t.Context(), Session{ID: "missing"})
	if disposed || err == nil || kernel.stopCalls != 1 || kernel.destroyed {
		t.Fatalf("a missing receipt was retried as a pending stop: disposed=%t, err=%v, calls=%d", disposed, err, kernel.stopCalls)
	}
}

// A wait may be blocked in Core or in the log sink. Cancellation must stop
// a competing drain before it can send an out-of-order destroy.
func TestDestroyAndForwardCancelsWhileAnotherDrainOwnsTheGate(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	kernel := &fakeKernel{events: [][]core.BackendEvent{{{Type: "log", Event: "lsp.stderr.received", Level: "DEBUG"}}}}
	r := New(kernel, nil)
	r.SetLogFacts(func(core.LogLevel, string, map[string]any) { close(entered); <-release })
	finished := make(chan error, 1)
	go func() { _, err := r.waitAndForward(t.Context(), "gated"); finished <- err }()
	defer func() {
		close(release)
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("drain did not finish")
		}
	}()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("log sink never entered")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := r.destroyAndForward(ctx, "gated"); result <- err }()
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || kernel.destroyed {
			t.Fatalf("destroy while cancelled: %v, %v", err, kernel.destroyed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled destroy stayed blocked behind a log sink")
	}
}
