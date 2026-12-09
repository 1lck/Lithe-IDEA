package workbench

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteserver"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type memoryCredentialBackend struct {
	mu     sync.Mutex
	items  map[string]string
	getErr error
}

func (m *memoryCredentialBackend) Get(service, account string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.getErr != nil {
		return "", m.getErr
	}
	if v, ok := m.items[service+"|"+account]; ok {
		return v, nil
	}
	return "", credentials.ErrNotFound
}

func (m *memoryCredentialBackend) Set(service, account, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.items == nil {
		m.items = map[string]string{}
	}
	m.items[service+"|"+account] = secret
	return nil
}

func (m *memoryCredentialBackend) Delete(service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.items[service+"|"+account]; !ok {
		return credentials.ErrNotFound
	}
	delete(m.items, service+"|"+account)
	return nil
}

type blockingCredentialBackend struct {
	started     chan [2]string
	release     chan struct{}
	releaseOnce sync.Once
	inFlight    sync.WaitGroup
}

func newBlockingCredentialBackend(t testing.TB) *blockingCredentialBackend {
	t.Helper()
	b := &blockingCredentialBackend{
		started: make(chan [2]string, 16),
		release: make(chan struct{}),
	}
	t.Cleanup(func() {
		b.unblock()
		b.waitExited(t, 5*time.Second)
	})
	return b
}

func (b *blockingCredentialBackend) unblock() {
	b.releaseOnce.Do(func() { close(b.release) })
}

func (b *blockingCredentialBackend) waitExited(t testing.TB, timeout time.Duration) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		b.inFlight.Wait()
		close(done)
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
		t.Errorf("blockingCredentialBackend Get did not exit within %v", timeout)
	}
}

func (b *blockingCredentialBackend) Get(service, account string) (string, error) {
	b.inFlight.Add(1)
	defer b.inFlight.Done()
	b.started <- [2]string{service, account}
	<-b.release
	return "", credentials.ErrNotFound
}

func (b *blockingCredentialBackend) Set(string, string, string) error { return nil }

func (b *blockingCredentialBackend) Delete(string, string) error { return credentials.ErrNotFound }

func newGitHubCredentialHarness(t *testing.T, kernel Kernel, backend credentials.Backend) (*harness, string, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark","projectOpenDestination":"thisWindow"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:            kernel,
		Store:             store.At(dir),
		Languages:         []string{"en-US"},
		githubCredentials: credentials.New(backend, nil),
	})
	h.app.settings.ProjectOpenDestination = settingswindow.ProjectOpenThisWindow
	t.Cleanup(func() { h.disposeTabs() })
	root := t.TempDir()
	alpha, beta := filepath.Join(root, "alpha"), filepath.Join(root, "beta")
	for _, folder := range []string{alpha, beta} {
		if err := os.Mkdir(folder, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return h, alpha, beta
}

func awaitCredentialStart(t *testing.T, started <-chan [2]string, timeout time.Duration) [2]string {
	t.Helper()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case got := <-started:
		return got
	case <-timer.C:
		t.Fatalf("timed out after %v waiting for credential Get", timeout)
		return [2]string{}
	}
}

// A packaged build is launched without LITHE_GITHUB_CLIENT_ID, so sign-in must not depend on it:
// the Viva client used to read the OAuth client only from that variable and showed every user
// "GitHub sign-in is not configured for this build" on the Git settings page.
func TestGitHubSignInIsAvailableWithoutClientIDVariable(t *testing.T) {
	t.Setenv("LITHE_GITHUB_CLIENT_ID", "")
	if got := githubClientID(); got == "" {
		t.Fatal("githubClientID() is empty without LITHE_GITHUB_CLIENT_ID; the product's OAuth client must be built in")
	}
	h := newHarness(t, &testKernel{Client: core.NewClient()})
	if snapshot := h.app.githubAccountSnapshot(); !snapshot.available {
		t.Fatalf("the Git settings page reports GitHub sign-in unavailable with a kernel that plans GitHub requests: %+v", snapshot)
	}
}

// LITHE_GITHUB_CLIENT_ID still replaces the built-in client, for a fork's or a development OAuth app.
func TestGitHubClientIDVariableReplacesBuiltInClient(t *testing.T) {
	t.Setenv("LITHE_GITHUB_CLIENT_ID", "  dev-client  ")
	if got := githubClientID(); got != "dev-client" {
		t.Fatalf("githubClientID() = %q, want the trimmed variable %q", got, "dev-client")
	}
}

// Headless harnesses default to an in-memory GitHub credential store and carry it through
// windowSessions.options so newly opened tabs never touch the host keychain.
func TestNewHarnessIsolatesGitHubCredentialsAcrossTabs(t *testing.T) {
	h, alpha, beta := newTabsHarness(t)
	if h.app.github.credentials == nil {
		t.Fatal("newHarness did not isolate githubCredentials from credentials.Default()")
	}
	if h.app.sessions.options.githubCredentials != h.app.github.credentials {
		t.Fatal("windowSessions.options did not retain the isolated githubCredentials store")
	}
	h.open(alpha)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab2 := h.app.sessions.active
	if tab2 == h.app {
		t.Fatal("openTab did not open a second tab")
	}
	if tab2.github.credentials != h.app.github.credentials {
		t.Fatal("the second project tab did not inherit the window's isolated githubCredentials store")
	}
}

// Opening a second project tab reads GitHub credentials exclusively from the injected store and
// releases its background task once the store returns.
func TestSecondTabLoadsGitHubAccountFromInjectedCredentials(t *testing.T) {
	backend := newBlockingCredentialBackend(t)
	h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
	h.open(alpha)
	h.app.sessions.openTab(beta)

	want := [2]string{credentials.Service(githubCredentialPlugin), githubCredentialKey}
	if got := awaitCredentialStart(t, backend.started, 5*time.Second); got != want {
		t.Fatalf("credential Get called with %v, want %v", got, want)
	}
	tab2 := h.app.sessions.active
	if tab2 == h.app || tab2.tasks.running.Count() == 0 {
		t.Fatalf("expected active second tab with running credential load task, got same=%v running=%d", tab2 == h.app, tab2.tasks.running.Count())
	}

	backend.unblock()
	backend.waitExited(t, 2*time.Second)
	h.settleTabs()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := tab2.tasks.running.WaitContext(ctx); err != nil {
		t.Fatalf("tab2 background tasks did not finish after unblock: %v", err)
	}
	if extra := len(backend.started); extra != 0 {
		t.Fatalf("unexpected extra credential Get calls: %d", extra)
	}
}

// Closing a tab or shutting down the window cancels an in-flight GitHub credential load so
// teardown never blocks on a slow or stalled credential store.
func TestGitHubAccountLoadCancelsOnTabCloseAndShutdown(t *testing.T) {
	t.Run("tabClose", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.open(alpha)
		h.app.sessions.openTab(beta)
		awaitCredentialStart(t, backend.started, 5*time.Second)

		tab2 := h.app.sessions.active
		tab2.closeProject()
		h.await("second tab to close", func() bool { return len(h.app.sessions.list) == 1 })

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := tab2.tasks.running.WaitContext(ctx); err != nil {
			t.Fatalf("closing tab did not cancel in-flight loadGitHubAccount: %v", err)
		}
	})

	t.Run("disposeTabs", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.open(alpha)
		h.app.sessions.openTab(beta)
		awaitCredentialStart(t, backend.started, 5*time.Second)

		tab2 := h.app.sessions.active
		h.disposeTabs()

		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := tab2.tasks.running.WaitContext(ctx); err != nil {
			t.Fatalf("disposeTabs did not cancel in-flight loadGitHubAccount: %v", err)
		}
	})

	t.Run("shutdownSessions", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.open(alpha)
		h.app.sessions.openTab(beta)
		awaitCredentialStart(t, backend.started, 5*time.Second)

		tab2 := h.app.sessions.active
		start := time.Now()
		h.app.shutdownSessions()
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("shutdownSessions took %v waiting on blocked loadGitHubAccount", elapsed)
		}
		if got := tab2.tasks.running.Count(); got != 0 {
			t.Fatalf("tab2 running tasks = %d after shutdownSessions, want 0", got)
		}
	})

	t.Run("closed", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.loadGitHubAccount()
		awaitCredentialStart(t, backend.started, 5*time.Second)

		h.app.closed()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := h.app.tasks.running.WaitContext(ctx); err != nil {
			t.Fatalf("App.closed did not cancel in-flight loadGitHubAccount: %v", err)
		}
	})
}

// Workspace session restore and opening a remote tab both use windowSessions.options and inherit
// the injected GitHub credential store.
func TestOpenRemoteTabAndWorkspaceRestoreUseInjectedGitHubCredentials(t *testing.T) {
	want := [2]string{credentials.Service(githubCredentialPlugin), githubCredentialKey}

	t.Run("restoreProjects", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		backend.unblock()
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.sessions.restoreProjects([]string{alpha, beta}, beta)
		if got := awaitCredentialStart(t, backend.started, 5*time.Second); got != want {
			t.Fatalf("restoreProjects credential Get = %v, want %v", got, want)
		}
		h.settleTabs()
		if len(h.app.sessions.list) != 2 {
			t.Fatalf("restored tabs = %d, want 2", len(h.app.sessions.list))
		}
		if h.app.sessions.list[1].github.credentials != h.app.github.credentials {
			t.Fatal("restored tab did not inherit githubCredentials")
		}
	})

	t.Run("openRemoteTab", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		backend.unblock()
		k := &remoteHostKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, alpha, _ := newGitHubCredentialHarness(t, k, backend)
		timers := &remoteTimers{}
		anchor := filepath.Join(t.TempDir(), remoteplaceholder.AnchorName)
		h.app.remoteBundle = func() (remoteserver.Bundle, error) {
			return remoteserver.Bundle{Version: "0.0.0-test", Builds: []remoteserver.Build{{
				Target: "x86_64-unknown-linux-musl", Path: "/bundle/lithe-server", SHA256: strings.Repeat("0", 64),
			}}}, nil
		}
		h.app.remoteAnchor = func() (string, error) { return anchor, nil }
		h.app.remoteAfter = timers.start
		h.open(alpha)

		var session core.RemoteSession
		k.set(func(k *remoteHostKernel) {
			session = *k.close.session(1, nil)
		})
		target := remoteTarget{
			connectionID: "conn-1",
			name:         remoteTestHost,
			host:         remoteHost{ssh: core.SSHConnection{Host: remoteTestHost, User: "dev"}},
			session:      session,
			remoteRoot:   remoteTestHome + "/project",
			root:         remoteplaceholder.Root(anchor, "conn-1", remoteTestHome+"/project"),
		}
		h.app.sessions.openRemoteTab(h.app, target)
		if got := awaitCredentialStart(t, backend.started, 5*time.Second); got != want {
			t.Fatalf("openRemoteTab credential Get = %v, want %v", got, want)
		}
		h.settleTabs()
		if len(h.app.sessions.list) != 2 || h.app.sessions.active.project == nil || h.app.sessions.active.project.remote == nil {
			t.Fatalf("openRemoteTab did not open remote project tab: tabs=%d", len(h.app.sessions.list))
		}
	})
}

// Signing out removes the stored token from the injected credential store rather than the host keychain.
func TestGitHubSignOutUsesInjectedCredentials(t *testing.T) {
	service := credentials.Service(githubCredentialPlugin)
	backend := &memoryCredentialBackend{
		items: map[string]string{service + "|" + githubCredentialKey: "tok-123"},
	}
	h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
	h.app.signOutGitHub()
	h.settle()
	if _, err := backend.Get(service, githubCredentialKey); err != credentials.ErrNotFound {
		t.Fatalf("token remained in injected credential store after signOutGitHub: err=%v", err)
	}
}

// Unexpected credential store failures record app.background.operation_failed, while user or
// teardown cancellations are exempted without emitting a failure event.
func TestGitHubAccountLoadLogsStoreFailureButNotCancellation(t *testing.T) {
	countLoadFailures := func(logs *treeRecordingLog) int {
		logs.mu.Lock()
		defer logs.mu.Unlock()
		n := 0
		for _, ev := range logs.events {
			if ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "github_account_credentials_load" {
				n++
			}
		}
		return n
	}

	t.Run("storeError", func(t *testing.T) {
		backend := &memoryCredentialBackend{getErr: errors.New("keychain locked")}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		logs := &treeRecordingLog{}
		h.app.logSink = logs

		h.app.loadGitHubAccount()
		h.settle()
		if got := countLoadFailures(logs); got != 1 {
			t.Fatalf("github_account_credentials_load logged %d times, want 1", got)
		}
	})

	t.Run("cancelled", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		logs := &treeRecordingLog{}
		h.app.logSink = logs

		h.app.loadGitHubAccount()
		awaitCredentialStart(t, backend.started, 5*time.Second)
		h.app.cancelGitHubAccount()
		h.settle()
		if got := countLoadFailures(logs); got != 0 {
			t.Fatalf("cancelled load logged %d failure(s), want 0", got)
		}
	})
}
