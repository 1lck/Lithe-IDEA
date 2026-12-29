package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/buildprovider"
	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginpkg"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

func TestPluginServerBuildReadinessIsRealAndAttachable(t *testing.T) {
	server := &pluginServer{}
	first := server.attachBuild(nil, pluginbackend.Session{ID: "shared"})
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := first.WaitReady(cancelled); !errors.Is(err, context.Canceled) {
		t.Fatalf("a new session reported ready before initialize: %v", err)
	}
	server.forwardBuild(core.BackendEvent{Type: "stateChanged", State: "ready"})
	if err := first.WaitReady(context.Background()); err != nil {
		t.Fatalf("the ready event did not reach the attached client: %v", err)
	}
	// A duplicated ready event must be harmless.
	server.forwardBuild(core.BackendEvent{Type: "stateChanged", State: "ready"})
	second := server.attachBuild(nil, pluginbackend.Session{ID: "shared"})
	if err := second.WaitReady(context.Background()); err != nil {
		t.Fatalf("an already-ready session was not attachable: %v", err)
	}
	_ = first.Close(context.Background())
	_ = second.Close(context.Background())
}

func TestPluginServerAttachAfterExitIsClosed(t *testing.T) {
	for _, terminalState := range []string{"stopped", "failed"} {
		t.Run(terminalState, func(t *testing.T) {
			server := &pluginServer{}
			server.forwardBuild(core.BackendEvent{Type: "stateChanged", State: terminalState})
			client := server.attachBuild(nil, pluginbackend.Session{ID: "shared"})
			if err := client.WaitReady(context.Background()); !errors.Is(err, buildprovider.ErrClosed) {
				t.Fatalf("attaching to an ended (%s) session returned %v, want ErrClosed", terminalState, err)
			}

			readyThenEnded := &pluginServer{}
			readyThenEnded.forwardBuild(core.BackendEvent{Type: "stateChanged", State: "ready"})
			readyThenEnded.forwardBuild(core.BackendEvent{Type: "stateChanged", State: terminalState})
			client = readyThenEnded.attachBuild(nil, pluginbackend.Session{ID: "shared"})
			if err := client.WaitReady(context.Background()); !errors.Is(err, buildprovider.ErrClosed) {
				t.Fatalf("attaching to a ready-then-%s session returned %v, want ErrClosed", terminalState, err)
			}
		})
	}
}

func TestPluginServerLifecycleWithoutAStack(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	// A window without a plugin stack starts nothing and stops nothing; every entry
	// point must tolerate that rather than panic on a nil service.
	h.app.startPluginServer("java")
	if len(h.app.pluginServers) != 0 {
		t.Fatalf("servers = %v", h.app.pluginServers)
	}
	h.app.stopPluginServer("example")
	h.app.stopAllPluginServers()
	if h.app.pluginServers != nil {
		t.Fatalf("servers = %v", h.app.pluginServers)
	}
}

func TestStopPluginServerDropsTheLanguageMapping(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	// The bookkeeping is window-thread state, so it can be exercised without a real
	// server behind it.
	h.app.pluginServers = map[string]*pluginServer{"example": {cancel: func() {}}}
	h.app.pluginServerLanguages = map[string]string{"java": "example"}
	h.app.pluginServerStarting = map[string]bool{}
	h.app.stopPluginServer("example")
	if len(h.app.pluginServers) != 0 {
		t.Fatalf("servers = %v", h.app.pluginServers)
	}
	if len(h.app.pluginServerLanguages) != 0 {
		t.Fatalf("languages = %v", h.app.pluginServerLanguages)
	}
}

func TestStartPluginServerIgnoresAnEmptyLanguage(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.app.startPluginServer("")
	if len(h.app.pluginServerStarting) != 0 {
		t.Fatalf("starting = %v", h.app.pluginServerStarting)
	}
}

func TestFinishPluginServerStartFailureNotifiesAndDeduplicates(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project

	h.app.finishPluginServerStart(p, "java", "dev.lithe.test.lsp", "1.0.0", nil, errors.New("missing runtime"))
	if len(h.app.notifications.list) != 1 {
		t.Fatalf("notifications = %d, want 1", len(h.app.notifications.list))
	}
	notice := h.app.notifications.list[0]
	if notice.kind != ui.ToastError || !strings.Contains(notice.text, "missing runtime") {
		t.Fatalf("notice = %+v", notice)
	}
	failed := h.app.pluginServerFailed["java"]
	if failed == nil || failed.pluginID != "dev.lithe.test.lsp" || failed.message != "missing runtime" {
		t.Fatalf("failed = %+v", failed)
	}

	// Repeating the same failure in the same project must not spam another toast.
	h.app.finishPluginServerStart(p, "java", "dev.lithe.test.lsp", "1.0.0", nil, errors.New("missing runtime"))
	if len(h.app.notifications.list) != 1 || h.app.notifications.list[0].count != 1 {
		t.Fatalf("duplicate failure notified again: %+v", h.app.notifications.list)
	}

	// A different error message notifies again and updates the recorded failure.
	h.app.finishPluginServerStart(p, "java", "dev.lithe.test.lsp", "1.0.0", nil, errors.New("bad version"))
	if len(h.app.notifications.list) != 2 || h.app.pluginServerFailed["java"].message != "bad version" {
		t.Fatalf("updated failure state: notices=%d failed=%+v", len(h.app.notifications.list), h.app.pluginServerFailed["java"])
	}

	h.app.stopAllPluginServers()
	if len(h.app.pluginServerFailed) != 0 || len(h.app.pluginServerNotifiedErrors) != 0 {
		t.Fatalf("stopAllPluginServers left failure state: failed=%v notified=%v", h.app.pluginServerFailed, h.app.pluginServerNotifiedErrors)
	}
}

func TestPluginServerExitedWithErrorRetainsFailureAndLogs(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	server := &pluginServer{
		session: &pluginservice.LanguageSession{PluginID: "dev.lithe.test.lsp", Version: "1.2.0", LanguageID: "java"},
		project: p,
		cancel:  func() {},
	}
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.lsp": server}
	h.app.pluginServerLanguages = map[string]string{"java": "dev.lithe.test.lsp"}

	h.app.pluginServerExited("dev.lithe.test.lsp", server, errors.New("exited early"))
	if len(h.app.pluginServers) != 0 || len(h.app.pluginServerLanguages) != 0 {
		t.Fatalf("exited server still registered: servers=%v langs=%v", h.app.pluginServers, h.app.pluginServerLanguages)
	}
	if h.app.pluginSettingsRuntime("dev.lithe.test.lsp").Running {
		t.Fatal("failed server still reported Running in plugin settings")
	}
	failed := h.app.pluginServerFailed["java"]
	if failed == nil || failed.message != "exited early" {
		t.Fatalf("failed = %+v", failed)
	}
	if len(h.app.notifications.list) != 1 || !strings.Contains(h.app.notifications.list[0].text, "exited early") {
		t.Fatalf("notifications = %+v", h.app.notifications.list)
	}
}

func TestRetryFailedLSPServerClearsFailureState(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	h.app.pluginServerFailed = map[string]*failedPluginServer{
		"java": {pluginID: "dev.lithe.test.lsp", languageID: "java", project: p, message: "missing runtime"},
	}
	h.app.pluginServerNotifiedErrors = map[string]string{"java": "missing runtime"}

	h.app.retryFailedLSPServer("java")
	if len(h.app.pluginServerFailed) != 0 || len(h.app.pluginServerNotifiedErrors) != 0 {
		t.Fatalf("retryFailedLSPServer did not clear failure state: failed=%v notified=%v", h.app.pluginServerFailed, h.app.pluginServerNotifiedErrors)
	}
}

type failingLSPPlanKernel struct {
	*testKernel
	mu           sync.Mutex
	msg          string
	err          error
	attempts     atomic.Int32
	evaluateHook func(context.Context, *core.LSPActivationState, core.LSPActivationEvent, uint64) (core.LSPActivationResult, error)
}

func (k *failingLSPPlanKernel) PlanPluginLanguageServer(context.Context, json.RawMessage, string, core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	k.attempts.Add(1)
	k.mu.Lock()
	msg, err := k.msg, k.err
	k.mu.Unlock()
	if err != nil {
		return core.PluginBackendPlan{}, err
	}
	return core.PluginBackendPlan{}, errors.New(msg)
}

func (k *failingLSPPlanKernel) EvaluateLSPActivation(ctx context.Context, state *core.LSPActivationState, event core.LSPActivationEvent, nowMs uint64) (core.LSPActivationResult, error) {
	k.mu.Lock()
	hook := k.evaluateHook
	k.mu.Unlock()
	if hook != nil {
		return hook(ctx, state, event, nowMs)
	}
	return k.testKernel.EvaluateLSPActivation(ctx, state, event, nowMs)
}

// settingsFixturePlugins is a plugin service with Core's settings-documents fixture installed and
// enabled: dev.example.settings, whose language server serves the "fixture" language and does
// not declare it runs no project code.
func settingsFixturePlugins(t *testing.T, kernel pluginservice.Kernel) *pluginservice.Service {
	t.Helper()
	preferences, plugins := t.TempDir(), t.TempDir()
	raw, err := os.ReadFile(contractfixture.CoreFixture("plugins/settings-documents.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Manifest json.RawMessage `json:"manifest"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(plugins, "dev.example.settings", "1.0.0")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, pluginpkg.ManifestFile), fixture.Manifest, 0o600); err != nil {
		t.Fatal(err)
	}
	service, err := pluginservice.Open(kernel, store.At(preferences), plugins)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.Manager.SetEnabled("dev.example.settings", true); err != nil {
		t.Fatal(err)
	}
	return service
}

func TestRetryFailedPluginServersPreservesNotifiedErrorDeduplication(t *testing.T) {
	kernel := &failingLSPPlanKernel{testKernel: &testKernel{Client: core.NewClient()}, msg: "missing jdtls"}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	h.open(t.TempDir())

	h.app.startPluginServer("fixture")
	awaitStateWithin(t, h, 5*time.Second, "initial lsp failure", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return !h.app.pluginServerStarting["fixture"] && h.app.pluginServerFailed["fixture"] != nil
	})
	if len(h.app.notifications.list) != 1 {
		t.Fatalf("initial notifications = %d, want 1", len(h.app.notifications.list))
	}

	// Retrying after a toolchain save must not spam the exact same error toast again.
	h.app.retryFailedPluginServers()
	awaitStateWithin(t, h, 5*time.Second, "retried lsp failure", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return !h.app.pluginServerStarting["fixture"] && h.app.pluginServerFailed["fixture"] != nil
	})
	if len(h.app.notifications.list) != 1 || h.app.notifications.list[0].count != 1 {
		t.Fatalf("notifications after identical retry failure = %+v, want 1 with count=1 (deduplicated)", h.app.notifications.list)
	}

	// A new failure message after changing toolchains must still notify the user.
	kernel.mu.Lock()
	kernel.msg = "bad jdk version"
	kernel.mu.Unlock()
	h.app.retryFailedPluginServers()
	awaitStateWithin(t, h, 5*time.Second, "updated lsp failure", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		failed := h.app.pluginServerFailed["fixture"]
		return !h.app.pluginServerStarting["fixture"] && failed != nil && strings.Contains(failed.message, "bad jdk version")
	})
	if len(h.app.notifications.list) != 2 {
		t.Fatalf("notifications after new failure = %d, want 2: %+v", len(h.app.notifications.list), h.app.notifications.list)
	}
}

func TestWaitReadyPluginServerWrapsErrNoSession(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project
	h.app.pluginServerMu.Lock()
	h.app.pluginServerFailed = map[string]*failedPluginServer{
		"java": {pluginID: "dev.lithe.test.lsp", languageID: "java", project: p, message: "missing jdtls"},
	}
	h.app.pluginServerMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := h.app.waitReadyPluginServer(ctx, p, "dev.lithe.test.lsp", "java")
	if !errors.Is(err, pluginbackend.ErrNoSession) {
		t.Fatalf("waitReadyPluginServer err = %v, want errors.Is(_, pluginbackend.ErrNoSession)", err)
	}
	if err == nil || !strings.Contains(err.Error(), "missing jdtls") {
		t.Fatalf("waitReadyPluginServer err = %v, want recorded detail %q", err, "missing jdtls")
	}
}

func TestLSPActivationPolicyBackoffAndExplicitRetry(t *testing.T) {
	kernel := &failingLSPPlanKernel{testKernel: &testKernel{Client: core.NewClient()}, msg: "missing jdtls"}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	var nowMs atomic.Uint64
	nowMs.Store(1000)
	h.app.lspActivationClock = nowMs.Load
	h.open(t.TempDir())

	awaitAttempts := func(want int32, label string) {
		t.Helper()
		awaitStateWithin(t, h, 5*time.Second, label, func() bool {
			h.app.pluginServerMu.Lock()
			defer h.app.pluginServerMu.Unlock()
			return !h.app.pluginServerStarting["fixture"] && h.app.pluginServerFailed["fixture"] != nil && kernel.attempts.Load() == want
		})
	}
	assertActivation := func(wantFailures uint32, wantAtMs uint64) {
		t.Helper()
		h.app.pluginServerMu.Lock()
		got := h.app.pluginServerActivation["fixture"]
		h.app.pluginServerMu.Unlock()
		if got == nil || got.ConsecutiveFailures != wantFailures || got.LastFailureAtMs != wantAtMs {
			t.Fatalf("activation state = %+v, want {ConsecutiveFailures:%d LastFailureAtMs:%d}", got, wantFailures, wantAtMs)
		}
	}

	h.app.startPluginServer("fixture")
	awaitAttempts(1, "first lsp failure")
	assertActivation(1, 1000)

	// 1ms before cooldown ends: automatic start must be skipped.
	nowMs.Store(5999)
	h.app.startPluginServer("fixture")
	h.settle()
	if got := kernel.attempts.Load(); got != 1 {
		t.Fatalf("automatic start bypassed cooldown at 5999ms: attempts = %d, want 1", got)
	}

	// At exact cooldown end: 2nd failure restarts cooldown.
	nowMs.Store(6000)
	h.app.startPluginServer("fixture")
	awaitAttempts(2, "second lsp failure")
	assertActivation(2, 6000)

	// 1ms before 2nd cooldown ends: blocked.
	nowMs.Store(10999)
	h.app.startPluginServer("fixture")
	h.settle()
	if got := kernel.attempts.Load(); got != 2 {
		t.Fatalf("automatic start bypassed cooldown at 10999ms: attempts = %d, want 2", got)
	}

	// 3rd consecutive failure exhausts automatic starts.
	nowMs.Store(11000)
	h.app.startPluginServer("fixture")
	awaitAttempts(3, "third lsp failure")
	assertActivation(3, 11000)

	// Even long after cooldown, automatic start stays blocked.
	nowMs.Store(999999)
	h.app.startPluginServer("fixture")
	h.settle()
	if got := kernel.attempts.Load(); got != 3 {
		t.Fatalf("automatic start ran after 3 consecutive failures: attempts = %d, want 3", got)
	}

	// Explicit retry resets the failure history before running attempt 4.
	nowMs.Store(1000000)
	h.app.retryFailedLSPServer("fixture")
	awaitAttempts(4, "explicit retry lsp failure")
	assertActivation(1, 1000000)

	// Explicit toolchain retry also bypasses cooldown and resets the counter.
	nowMs.Store(1000100)
	h.app.retryFailedPluginServers()
	awaitAttempts(5, "explicit retryFailedPluginServers failure")
	assertActivation(1, 1000100)
}

type sharedBuildClearFailureKernel struct {
	*buildBackendTestKernel
	readyGate chan struct{}
	sentReady atomic.Bool
}

func (k *sharedBuildClearFailureKernel) PlanPluginLanguageServer(_ context.Context, _ json.RawMessage, _ string, _ core.PluginBackendDirectories) (core.PluginBackendPlan, error) {
	var plan core.PluginBackendPlan
	plan.Launch.Kind = "systemCommand"
	plan.Launch.Commands = []string{"synthetic-fixture-ls"}
	return plan, nil
}

func (k *sharedBuildClearFailureKernel) StartPluginLanguageServer(ctx context.Context, request core.PluginBackendStart) (core.PluginBackendStarted, error) {
	return k.StartPluginBackend(ctx, request)
}

func (k *sharedBuildClearFailureKernel) WaitBackendEvents(ctx context.Context, _ string, _ int) ([]core.BackendEvent, error) {
	if k.sentReady.CompareAndSwap(false, true) {
		select {
		case <-k.readyGate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return []core.BackendEvent{{Type: "stateChanged", State: "ready"}}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestSharedBuildProviderClearsStaleFailureState(t *testing.T) {
	const (
		pluginID = "dev.example.settings"
		langID   = "fixture"
	)
	readyGate := make(chan struct{})
	var closeGate sync.Once
	releaseReady := func() { closeGate.Do(func() { close(readyGate) }) }
	t.Cleanup(releaseReady)

	binDir := t.TempDir()
	cmdName := "synthetic-fixture-ls"
	if runtime.GOOS == "windows" {
		cmdName += ".exe"
	}
	if err := os.WriteFile(filepath.Join(binDir, cmdName), []byte("stub"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir)

	kernel := &sharedBuildClearFailureKernel{
		buildBackendTestKernel: &buildBackendTestKernel{
			testKernel: &testKernel{Client: core.NewClient()},
			sessions:   make(map[string]bool),
		},
		readyGate: readyGate,
	}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	h.open(t.TempDir())
	p := h.app.project
	p.pluginContext = h.app.plugins.Contexts.Open(p.root).ContextRef

	h.app.pluginServerMu.Lock()
	h.app.pluginServerFailed = map[string]*failedPluginServer{
		langID:  {pluginID: pluginID, languageID: langID, project: p, message: "previous failure"},
		"other": {pluginID: "dev.lithe.test.other", languageID: "other", project: p, message: "unrelated failure"},
	}
	h.app.pluginServerNotifiedErrors = map[string]string{
		langID:  "previous failure",
		"other": "unrelated failure",
	}
	h.app.pluginServerActivation = map[string]*core.LSPActivationState{
		langID: {ConsecutiveFailures: 2, LastFailureAtMs: 500},
	}
	h.app.pluginServerMu.Unlock()

	ctx, cancel := context.WithTimeout(p.ctx, 5*time.Second)
	defer cancel()
	type startResult struct {
		client *buildprovider.Client
		err    error
	}
	done := make(chan startResult, 1)
	instance := buildInstance{PluginID: pluginID}
	h.app.tasks.running.Add(1)
	go func() {
		defer h.app.tasks.running.Done()
		client, err := h.app.sharedBuildProvider(ctx, p, instance, langID, nil, 0)
		done <- startResult{client: client, err: err}
	}()
	t.Cleanup(func() {
		releaseReady()
		cancel()
		h.app.stopAllPluginServers()
	})

	var earlyErr error
	var exitedEarly bool
	awaitStateWithin(t, h, 5*time.Second, "shared build language server registration", func() bool {
		select {
		case res := <-done:
			earlyErr = res.err
			exitedEarly = true
			return true
		default:
		}
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return h.app.pluginServers[pluginID] != nil
	})
	if exitedEarly {
		t.Fatalf("sharedBuildProvider exited before registering server: %v", earlyErr)
	}

	h.app.pluginServerMu.Lock()
	clearedFailed := h.app.pluginServerFailed[langID]
	clearedNotified := h.app.pluginServerNotifiedErrors[langID]
	otherFailed := h.app.pluginServerFailed["other"]
	otherNotified := h.app.pluginServerNotifiedErrors["other"]
	activationBeforeReady := cloneLSPActivationState(h.app.pluginServerActivation[langID])
	h.app.pluginServerMu.Unlock()

	if clearedFailed != nil || clearedNotified != "" {
		t.Errorf("sharedBuildProvider left stale failure state: failed=%+v notified=%q", clearedFailed, clearedNotified)
	}
	if otherFailed == nil || otherNotified != "unrelated failure" {
		t.Errorf("sharedBuildProvider cleared unrelated failure state: failed=%+v notified=%q", otherFailed, otherNotified)
	}
	if activationBeforeReady == nil || activationBeforeReady.ConsecutiveFailures != 2 {
		t.Errorf("sharedBuildProvider cleared activation state before ready: %+v", activationBeforeReady)
	}

	releaseReady()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	var res startResult
	select {
	case res = <-done:
	case <-timer.C:
		t.Fatal("timed out waiting for sharedBuildProvider to attach after ready")
	}
	if res.err != nil {
		t.Fatalf("sharedBuildProvider returned error: %v", res.err)
	}
	if got := kernel.startCount(pluginID); got != 1 {
		t.Fatalf("fake kernel StartPluginLanguageServer count = %d, want 1", got)
	}
	t.Cleanup(func() { _ = res.client.Close(context.Background()) })

	awaitStateWithin(t, h, 5*time.Second, "activation state cleared on ready", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return h.app.pluginServerActivation[langID] == nil
	})
}

func TestLSPActivationPolicyReadyClearsHistoryAndEarlyExitCounts(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	h := newHarness(t, kernel)
	var nowMs atomic.Uint64
	nowMs.Store(1000)
	h.app.lspActivationClock = nowMs.Load
	h.open(t.TempDir())
	p := h.app.project

	h.app.recordLSPActivationFailure(p, "fixture")
	h.app.pluginServerMu.Lock()
	h.app.pluginServerFailed = map[string]*failedPluginServer{
		"fixture": {pluginID: "dev.lithe.test.lsp", languageID: "fixture", project: p, message: "boom"},
	}
	// Clearing UI failure records when a session spawns must keep activation history until ready.
	h.app.clearFailedPluginServerLocked("dev.lithe.test.lsp", "fixture")
	state := h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if state == nil || state.ConsecutiveFailures != 1 {
		t.Fatalf("clearFailedPluginServerLocked dropped activation state: %+v", state)
	}

	exiting := &pluginServer{
		session: &pluginservice.LanguageSession{PluginID: "dev.lithe.test.lsp", LanguageID: "fixture"},
		project: p,
		cancel:  func() {},
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.lsp": exiting}
	h.app.pluginServerLanguages = map[string]string{"fixture": "dev.lithe.test.lsp"}
	h.app.pluginServerMu.Unlock()

	nowMs.Store(2000)
	h.app.pluginServerExited("dev.lithe.test.lsp", exiting, errors.New("crashed before ready"))
	h.app.pluginServerMu.Lock()
	state = h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if state == nil || state.ConsecutiveFailures != 2 || state.LastFailureAtMs != 2000 {
		t.Fatalf("early exit activation state = %+v, want {2, 2000}", state)
	}

	ready := &pluginServer{
		session: &pluginservice.LanguageSession{PluginID: "dev.lithe.test.lsp", LanguageID: "fixture"},
		project: p,
		cancel:  func() {},
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.lsp": ready}
	h.app.pluginServerLanguages = map[string]string{"fixture": "dev.lithe.test.lsp"}
	h.app.pluginServerMu.Unlock()

	h.app.recordPluginServerReady(ready)
	h.app.pluginServerMu.Lock()
	state = h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if state != nil {
		t.Fatalf("ready server left activation state = %+v, want nil", state)
	}
}

func TestLSPActivationPolicySafeModeDoesNotBackOff(t *testing.T) {
	kernel := &failingLSPPlanKernel{
		testKernel: &testKernel{Client: core.NewClient()},
		err:        &core.MarketplaceRejection{Code: core.LaunchUntrustedWorkspace},
	}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	h.open(t.TempDir())
	h.app.project.trust.codeAllowed.Store(false)

	h.app.startPluginServer("fixture")
	awaitStateWithin(t, h, 5*time.Second, "safe mode refusal", func() bool {
		h.app.pluginServerMu.Lock()
		defer h.app.pluginServerMu.Unlock()
		return !h.app.pluginServerStarting["fixture"] && h.app.pluginServerFailed["fixture"] != nil
	})
	h.app.pluginServerMu.Lock()
	failed := h.app.pluginServerFailed["fixture"]
	state := h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if failed == nil || !failed.untrusted {
		t.Fatalf("failed record = %+v, want untrusted safe mode", failed)
	}
	if state != nil {
		t.Fatalf("safe mode recorded activation failure state = %+v, want nil", state)
	}
}

func TestLSPActivationPolicyCoreFailureFailsClosedAndLogs(t *testing.T) {
	kernel := &failingLSPPlanKernel{testKernel: &testKernel{Client: core.NewClient()}, msg: "should not run"}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	logger := &notificationReadLog{}
	h.app.logSink = logger
	h.open(t.TempDir())
	p := h.app.project

	existing := &core.LSPActivationState{ConsecutiveFailures: 1, LastFailureAtMs: 1234}
	h.app.pluginServerMu.Lock()
	h.app.pluginServerActivation = map[string]*core.LSPActivationState{"fixture": cloneLSPActivationState(existing)}
	h.app.pluginServerMu.Unlock()

	kernel.mu.Lock()
	kernel.evaluateHook = func(context.Context, *core.LSPActivationState, core.LSPActivationEvent, uint64) (core.LSPActivationResult, error) {
		return core.LSPActivationResult{}, errors.New("policy unavailable")
	}
	kernel.mu.Unlock()

	h.app.startPluginServer("fixture")
	h.settle()
	if got := kernel.attempts.Load(); got != 0 {
		t.Fatalf("Core policy failure still launched server: attempts = %d, want 0", got)
	}
	h.app.recordLSPActivationFailure(p, "fixture")

	ready := &pluginServer{
		session: &pluginservice.LanguageSession{PluginID: "dev.lithe.test.lsp", LanguageID: "fixture"},
		project: p,
		cancel:  func() {},
	}
	h.app.pluginServerMu.Lock()
	h.app.pluginServers = map[string]*pluginServer{"dev.lithe.test.lsp": ready}
	h.app.pluginServerLanguages = map[string]string{"fixture": "dev.lithe.test.lsp"}
	h.app.pluginServerMu.Unlock()
	h.app.recordPluginServerReady(ready)

	h.app.pluginServerMu.Lock()
	got := h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if got == nil || *got != *existing {
		t.Fatalf("Core policy failure mutated activation state = %+v, want %+v", got, existing)
	}

	failLogs := 0
	for _, entry := range logger.snapshot() {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "lsp_activation_policy" {
			failLogs++
		}
	}
	if failLogs != 3 {
		t.Fatalf("lsp_activation_policy failure logs = %d, want 3 (entries=%+v)", failLogs, logger.snapshot())
	}
}

func TestLSPActivationPolicyCleanupOnDetachAndStopAll(t *testing.T) {
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	h.open(t.TempDir())
	p := h.app.project

	h.app.pluginServerMu.Lock()
	h.app.pluginServerActivation = map[string]*core.LSPActivationState{
		"java":   {ConsecutiveFailures: 2, LastFailureAtMs: 100},
		"python": {ConsecutiveFailures: 1, LastFailureAtMs: 200},
	}
	h.app.pluginServerFailed = map[string]*failedPluginServer{
		"java":   {pluginID: "dev.lithe.test.java", languageID: "java", project: p, message: "err"},
		"python": {pluginID: "dev.lithe.test.python", languageID: "python", project: p, message: "err"},
	}
	h.app.pluginServerMu.Unlock()

	h.app.detachPluginServer("dev.lithe.test.java")
	h.app.pluginServerMu.Lock()
	javaState := h.app.pluginServerActivation["java"]
	pythonState := h.app.pluginServerActivation["python"]
	h.app.pluginServerMu.Unlock()
	if javaState != nil {
		t.Fatalf("detachPluginServer left java activation state = %+v, want nil", javaState)
	}
	if pythonState == nil || pythonState.ConsecutiveFailures != 1 {
		t.Fatalf("detachPluginServer disturbed python activation state = %+v, want {1, 200}", pythonState)
	}

	h.app.stopAllPluginServers()
	h.app.pluginServerMu.Lock()
	remaining := h.app.pluginServerActivation
	h.app.pluginServerMu.Unlock()
	if len(remaining) != 0 {
		t.Fatalf("stopAllPluginServers left activation state = %+v, want empty", remaining)
	}
}

func TestLSPActivationPolicyLifecycleScopeAndExtraTransitions(t *testing.T) {
	kernel := &failingLSPPlanKernel{testKernel: &testKernel{Client: core.NewClient()}, msg: "missing jdtls"}
	h := newHarness(t, kernel)
	h.app.plugins = settingsFixturePlugins(t, kernel)
	var nowMs atomic.Uint64
	nowMs.Store(1000)
	h.app.lspActivationClock = nowMs.Load
	h.open(t.TempDir())
	p := h.app.project
	fixtureFile := filepath.Join(p.root, "Main.fixture")
	if err := os.WriteFile(fixtureFile, []byte("fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := h.openTreeFileTab(p, fixtureFile)
	doc.languageID = "fixture"

	awaitAttempts := func(want int32, label string) {
		t.Helper()
		awaitStateWithin(t, h, 5*time.Second, label, func() bool {
			h.app.pluginServerMu.Lock()
			defer h.app.pluginServerMu.Unlock()
			return !h.app.pluginServerStarting["fixture"] && h.app.pluginServerFailed["fixture"] != nil && kernel.attempts.Load() == want
		})
	}

	// Exhaust automatic starts for dev.example.settings serving "fixture".
	h.app.startPluginServer("fixture")
	awaitAttempts(1, "failure 1")
	nowMs.Store(6000)
	h.app.startPluginServer("fixture")
	awaitAttempts(2, "failure 2")
	nowMs.Store(11000)
	h.app.startPluginServer("fixture")
	awaitAttempts(3, "failure 3")

	// Disabling/uninstalling or enabling an unrelated plugin must not unlock "fixture".
	nowMs.Store(999999)
	h.app.applyPluginLifecycleChange(true)
	h.settle()
	if got := kernel.attempts.Load(); got != 3 {
		t.Fatalf("unrelated disable/uninstall lifecycle reset lockout: attempts = %d, want 3", got)
	}
	h.app.allowLocalPluginPrograms("dev.lithe.test.unrelated")
	h.app.applyPluginLifecycleChange(true)
	h.settle()
	if got := kernel.attempts.Load(); got != 3 {
		t.Fatalf("unrelated enable/install lifecycle reset lockout: attempts = %d, want 3", got)
	}

	// Re-enabling or reinstalling the failing plugin itself clears its lockout and starts again.
	h.app.allowLocalPluginPrograms("dev.example.settings")
	h.app.applyPluginLifecycleChange(true)
	awaitAttempts(4, "same plugin re-enabled")

	// A nil session without error clears activation history.
	h.app.finishPluginServerStart(p, "fixture", "dev.example.settings", "1.0.0", nil, nil)
	h.app.pluginServerMu.Lock()
	stateAfterNil := h.app.pluginServerActivation["fixture"]
	h.app.pluginServerMu.Unlock()
	if stateAfterNil != nil {
		t.Fatalf("nil session left activation state = %+v, want nil", stateAfterNil)
	}

	// detachPluginServer also clears activation history owned via pluginServerPreparations or pluginServers.
	ctxPrep, cancelPrep := context.WithCancel(context.Background())
	t.Cleanup(cancelPrep)
	h.app.pluginServerMu.Lock()
	h.app.pluginServerActivation = map[string]*core.LSPActivationState{
		"prep-lang":   {ConsecutiveFailures: 2, LastFailureAtMs: 500},
		"server-lang": {ConsecutiveFailures: 1, LastFailureAtMs: 600},
		"other-lang":  {ConsecutiveFailures: 3, LastFailureAtMs: 700},
	}
	h.app.pluginServerPreparations = map[string]*pluginServerPreparation{
		"prep-lang": {project: p, cancel: cancelPrep, pluginID: "dev.lithe.test.prep"},
	}
	h.app.pluginServers = map[string]*pluginServer{
		"dev.lithe.test.live": {session: &pluginservice.LanguageSession{PluginID: "dev.lithe.test.live", LanguageID: "server-lang"}, project: p, cancel: func() {}},
	}
	h.app.pluginServerLanguages = map[string]string{"server-lang": "dev.lithe.test.live"}
	h.app.pluginServerMu.Unlock()

	h.app.detachPluginServer("dev.lithe.test.prep")
	h.app.detachPluginServer("dev.lithe.test.live")
	if ctxPrep.Err() != context.Canceled {
		t.Fatal("detachPluginServer did not cancel preparation")
	}
	h.app.pluginServerMu.Lock()
	prepState := h.app.pluginServerActivation["prep-lang"]
	liveState := h.app.pluginServerActivation["server-lang"]
	otherState := h.app.pluginServerActivation["other-lang"]
	h.app.pluginServerMu.Unlock()
	if prepState != nil || liveState != nil {
		t.Fatalf("detachPluginServer left activation state: prep=%+v live=%+v", prepState, liveState)
	}
	if otherState == nil || otherState.ConsecutiveFailures != 3 {
		t.Fatalf("detachPluginServer disturbed unrelated language: %+v", otherState)
	}
}

func TestPluginStateRetentionFailureLogsWithoutPath(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	logger := &notificationReadLog{}
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   t.TempDir(),
		Store:        store.At(storeDir),
		Logs:         logger,
	})
	if h.app.plugins == nil || h.app.plugins.StateRetentionFailed == nil {
		t.Fatal("openPlugins did not wire StateRetentionFailed")
	}
	const secretPath = "/private/secret-workspace-path/state-entry"
	h.app.plugins.StateRetentionFailed(context.Background(), &os.PathError{
		Op:   "remove",
		Path: secretPath,
		Err:  os.ErrPermission,
	})
	var matched []notificationReadLogEntry
	for _, entry := range logger.snapshot() {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "language_server_state_retention" {
			matched = append(matched, entry)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("state retention failure logs = %d, want 1 (entries=%+v)", len(matched), logger.snapshot())
	}
	encoded, err := json.Marshal(matched[0].fields)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secretPath) {
		t.Fatalf("logged fields leaked raw path: %s", encoded)
	}
}

func TestPluginTempCleanupFailureLogsWithoutPath(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	logger := &notificationReadLog{}
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   t.TempDir(),
		Store:        store.At(storeDir),
		Logs:         logger,
	})
	if h.app.plugins == nil || h.app.plugins.TempCleanupFailed == nil {
		t.Fatal("openPlugins did not wire TempCleanupFailed")
	}
	const secretPath = "/private/secret-temp-dir/lithe-server-123"
	h.app.plugins.TempCleanupFailed(context.Background(), &os.PathError{
		Op:   "removeall",
		Path: secretPath,
		Err:  os.ErrPermission,
	})
	var matched []notificationReadLogEntry
	for _, entry := range logger.snapshot() {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "language_server_temporary_cleanup" {
			matched = append(matched, entry)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("temp cleanup failure logs = %d, want 1 (entries=%+v)", len(matched), logger.snapshot())
	}
	encoded, err := json.Marshal(matched[0].fields)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), secretPath) {
		t.Fatalf("logged fields leaked raw path: %s", encoded)
	}
}

func TestOpenPluginsLogsHostSecretPersistErrorWithoutPath(t *testing.T) {
	kernel := &testKernel{Client: core.NewClient()}
	logger := &notificationReadLog{}
	storeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(storeDir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	pluginRoot := t.TempDir()
	secretDir := filepath.Join(pluginRoot, pluginpkg.StateDirectory, "host-secret")
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		t.Fatal(err)
	}
	_ = newHarnessWithOptions(t, Options{
		Kernel:       kernel,
		PluginKernel: kernel,
		PluginRoot:   pluginRoot,
		Store:        store.At(storeDir),
		Logs:         logger,
	})
	var matched []notificationReadLogEntry
	for _, entry := range logger.snapshot() {
		if entry.event == "app.background.operation_failed" && entry.fields["operation"] == "plugin_host_secret" {
			matched = append(matched, entry)
		}
	}
	if len(matched) != 1 {
		t.Fatalf("host secret failure logs = %d, want 1 (entries=%+v)", len(matched), logger.snapshot())
	}
	encoded, err := json.Marshal(matched[0].fields)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), pluginRoot) || strings.Contains(string(encoded), "host-secret") {
		t.Fatalf("logged fields leaked raw path: %s", encoded)
	}
}
