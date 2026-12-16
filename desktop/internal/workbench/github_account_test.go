package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/githubapi"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteplaceholder"
	"github.com/1lck/Lithe-IDEA/desktop/internal/remoteserver"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
)

type memoryCredentialBackend struct {
	mu     sync.Mutex
	items  map[string]string
	getErr error
	setErr error
	delErr error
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
	if m.setErr != nil {
		return m.setErr
	}
	if m.items == nil {
		m.items = map[string]string{}
	}
	m.items[service+"|"+account] = secret
	return nil
}

func (m *memoryCredentialBackend) Delete(service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.delErr != nil {
		return m.delErr
	}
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

// Opening a second project tab shares the window's GitHub account without reading the
// credential store again, and sign-in/sign-out stays synchronized across every tab.
func TestSecondTabSharesGitHubAccountWithoutReloadingCredentials(t *testing.T) {
	service := credentials.Service(githubCredentialPlugin)
	backend := &memoryCredentialBackend{
		items: map[string]string{service + "|" + githubCredentialKey: "tok-shared"},
	}
	counting := &countingCredentialBackend{Backend: backend}
	h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, counting)
	h.app.github.mu.Lock()
	h.app.github.client = &deviceFlowClientStub{
		doFn: func(_ context.Context, req core.GitHubRequest, token string) (json.RawMessage, error) {
			if req.Operation != "currentUser" || token != "tok-shared" {
				return nil, errors.New("unexpected validation request")
			}
			return json.RawMessage(`{"login":"octocat"}`), nil
		},
	}
	h.app.github.mu.Unlock()

	h.app.loadGitHubAccount()
	h.settle()
	if got := counting.gets(); got != 1 {
		t.Fatalf("initial loadGitHubAccount Get count = %d, want 1", got)
	}

	h.open(alpha)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab2 := h.app.sessions.active
	if tab2 == h.app {
		t.Fatal("openTab did not open a second tab")
	}
	if got := counting.gets(); got != 1 {
		t.Fatalf("opening a second project tab triggered extra credential Get calls: total = %d, want 1", got)
	}
	if snap := tab2.githubAccountSnapshot(); !snap.connected || snap.login != "octocat" || tab2.githubToken() != "tok-shared" {
		t.Fatalf("second tab did not share loaded GitHub account: snapshot=%+v token=%q", snap, tab2.githubToken())
	}

	tab2.signOutGitHub()
	h.settleTabs()
	if snap := h.app.githubAccountSnapshot(); snap.connected || snap.login != "" || h.app.githubToken() != "" {
		t.Fatalf("first tab did not reflect sign-out from second tab: snapshot=%+v token=%q", snap, h.app.githubToken())
	}
}

type lockedGitHubBackend struct {
	memoryCredentialBackend
	silentReads, interactiveReads int
}

func (b *lockedGitHubBackend) GetNoUI(string, string) (string, error) {
	b.silentReads++
	return "", errors.New("interaction required")
}

func (b *lockedGitHubBackend) Get(service, account string) (string, error) {
	b.interactiveReads++
	return b.memoryCredentialBackend.Get(service, account)
}

func TestGitHubRestoreOncePerWindow(t *testing.T) {
	backend := &lockedGitHubBackend{}
	h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
	h.app.loadGitHubAccount()
	h.app.loadGitHubAccount()
	h.settle()
	settings := h.app.githubSettings()
	if settings.Snapshot().Connected || h.app.githubToken() != "" {
		t.Fatal("locked credential connected the account")
	}
	settings.Snapshot()
	h.app.loadGitHubAccount()
	h.settle()
	h.app.signOutGitHub()
	h.settle()
	h.app.loadGitHubAccount()
	h.settle()
	if backend.silentReads != 1 || backend.interactiveReads != 0 {
		t.Fatalf("silent reads = %d, interactive reads = %d; want 1, 0", backend.silentReads, backend.interactiveReads)
	}
}

func TestGitHubRestoreRefreshesOpenPullRequests(t *testing.T) {
	backend := &memoryCredentialBackend{}
	if err := backend.Set(credentials.Service(githubCredentialPlugin), githubCredentialKey, "fixture-token"); err != nil {
		t.Fatal(err)
	}
	kernel := &pullRequestRepositoryKernel{testKernel: &testKernel{Client: core.NewClient()}}
	h, root, _ := newGitHubCredentialHarness(t, kernel, backend)
	a := h.app
	client := &pullRequestClientStub{respond: func(_ context.Context, req core.GitHubRequest) (json.RawMessage, error) {
		if req.Operation == "currentUser" {
			return json.RawMessage(`{"login":"octocat"}`), nil
		}
		return pullRequestFixtureResponse(req)
	}}
	a.github.mu.Lock()
	a.github.client = client
	a.github.mu.Unlock()
	h.open(root)
	a.openPullRequests(a.project)
	h.await("signed-out PR panel", func() bool { return a.pullRequests.loaded && a.pullRequests.err != "" })
	a.loadGitHubAccount()
	h.await("restored repository list", func() bool { return len(a.pullRequests.repositoryList.rows) != 0 })
	if a.pullRequests.err != "" || len(client.requests("listRepositoryInbox")) != 1 || len(client.requests("listPullRequests")) != 0 {
		t.Fatal("expected one successful PR list request after account restoration")
	}
	a.signOutGitHub()
	h.settleChain()
	if len(a.pullRequests.repositoryList.rows) != 0 || h.shows("Restore editor tabs") ||
		!h.showsWrapped(i18n.Shared(a.language(), "desktop.github.signInFirst")) {
		t.Fatal("sign out retained the private repository list or lost the login prompt")
	}
}

type countingCredentialBackend struct {
	credentials.Backend
	mu       sync.Mutex
	getCount int
}

func (c *countingCredentialBackend) Get(service, account string) (string, error) {
	c.mu.Lock()
	c.getCount++
	c.mu.Unlock()
	return c.Backend.Get(service, account)
}

func (c *countingCredentialBackend) gets() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.getCount
}

// Closing the window cancels an in-flight shared GitHub credential load so teardown never blocks
// on a slow or stalled credential store, while closing a sibling tab leaves the window's load intact.
func TestGitHubAccountLoadCancelsOnTabCloseAndShutdown(t *testing.T) {
	t.Run("siblingTabCloseKeepsWindowLoad", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.open(alpha)
		h.app.loadGitHubAccount()
		awaitCredentialStart(t, backend.started, 5*time.Second)

		h.app.sessions.openTab(beta)
		tab2 := h.app.sessions.active
		tab2.closeProject()
		h.await("second tab to close", func() bool { return len(h.app.sessions.list) == 1 })

		if h.app.tasks.running.Count() == 0 {
			t.Fatal("closing a sibling tab cancelled the window's in-flight loadGitHubAccount")
		}
		if extra := len(backend.started); extra != 0 {
			t.Fatalf("opening a sibling tab triggered %d extra credential Get calls", extra)
		}

		backend.unblock()
		backend.waitExited(t, 2*time.Second)
		h.settleTabs()
	})

	t.Run("shutdownSessions", func(t *testing.T) {
		backend := newBlockingCredentialBackend(t)
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.open(alpha)
		h.app.sessions.openTab(beta)
		h.app.loadGitHubAccount()
		awaitCredentialStart(t, backend.started, 5*time.Second)

		start := time.Now()
		h.app.shutdownSessions()
		if elapsed := time.Since(start); elapsed >= 2*time.Second {
			t.Fatalf("shutdownSessions took %v waiting on blocked loadGitHubAccount", elapsed)
		}
		if got := h.app.tasks.running.Count(); got != 0 {
			t.Fatalf("first tab running tasks = %d after shutdownSessions, want 0", got)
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

// Workspace session restore and opening a remote tab share the window's GitHub account without
// reading the credential store again for each tab.
func TestOpenRemoteTabAndWorkspaceRestoreShareGitHubAccount(t *testing.T) {
	t.Run("restoreProjects", func(t *testing.T) {
		counting := &countingCredentialBackend{Backend: &memoryCredentialBackend{}}
		h, alpha, beta := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, counting)
		h.app.github.mu.Lock()
		h.app.github.connected, h.app.github.login, h.app.github.token = true, "octocat", "tok-restored"
		h.app.github.mu.Unlock()

		h.app.sessions.restoreProjects([]string{alpha, beta}, beta)
		h.settleTabs()
		if len(h.app.sessions.list) != 2 {
			t.Fatalf("restored tabs = %d, want 2", len(h.app.sessions.list))
		}
		if got := counting.gets(); got != 0 {
			t.Fatalf("restoreProjects triggered %d credential Get calls, want 0", got)
		}
		restored := h.app.sessions.list[1]
		if restored.github.credentials != h.app.github.credentials {
			t.Fatal("restored tab did not inherit githubCredentials")
		}
		if snap := restored.githubAccountSnapshot(); !snap.connected || snap.login != "octocat" || restored.githubToken() != "tok-restored" {
			t.Fatalf("restored tab did not share window GitHub account: snapshot=%+v token=%q", snap, restored.githubToken())
		}
	})

	t.Run("openRemoteTab", func(t *testing.T) {
		counting := &countingCredentialBackend{Backend: &memoryCredentialBackend{}}
		k := &remoteHostKernel{testKernel: &testKernel{Client: core.NewClient()}}
		h, alpha, _ := newGitHubCredentialHarness(t, k, counting)
		h.app.github.mu.Lock()
		h.app.github.connected, h.app.github.login, h.app.github.token = true, "octocat", "tok-remote"
		h.app.github.mu.Unlock()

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
		h.settleTabs()
		if len(h.app.sessions.list) != 2 || h.app.sessions.active.project == nil || h.app.sessions.active.project.remote == nil {
			t.Fatalf("openRemoteTab did not open remote project tab: tabs=%d", len(h.app.sessions.list))
		}
		if got := counting.gets(); got != 0 {
			t.Fatalf("openRemoteTab triggered %d credential Get calls, want 0", got)
		}
		remoteTab := h.app.sessions.active
		if snap := remoteTab.githubAccountSnapshot(); !snap.connected || snap.login != "octocat" || remoteTab.githubToken() != "tok-remote" {
			t.Fatalf("remote tab did not share window GitHub account: snapshot=%+v token=%q", snap, remoteTab.githubToken())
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

type nonGitHubKernel struct{ Kernel }

type deviceFlowClientStub struct {
	mu         sync.Mutex
	startCalls int
	awaitCalls int
	doCalls    []struct {
		req   core.GitHubRequest
		token string
	}
	startFn func(context.Context, string) (githubapi.DeviceCode, error)
	awaitFn func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error)
	doFn    func(context.Context, core.GitHubRequest, string) (json.RawMessage, error)
}

func (s *deviceFlowClientStub) StartDevice(ctx context.Context, clientID string) (githubapi.DeviceCode, error) {
	s.mu.Lock()
	s.startCalls++
	fn := s.startFn
	s.mu.Unlock()
	return fn(ctx, clientID)
}

func (s *deviceFlowClientStub) AwaitDevice(ctx context.Context, tr githubapi.Transitioner, clientID string, code githubapi.DeviceCode, started time.Time, waiting func()) (string, error) {
	s.mu.Lock()
	s.awaitCalls++
	fn := s.awaitFn
	s.mu.Unlock()
	return fn(ctx, tr, clientID, code, started, waiting)
}

func (s *deviceFlowClientStub) Do(ctx context.Context, req core.GitHubRequest, token string) (json.RawMessage, error) {
	s.mu.Lock()
	s.doCalls = append(s.doCalls, struct {
		req   core.GitHubRequest
		token string
	}{req: req, token: token})
	fn := s.doFn
	s.mu.Unlock()
	return fn(ctx, req, token)
}

func awaitSignal(t testing.TB, what string, ch <-chan struct{}) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out after 5s waiting for %s", what)
	}
}

func stubOpenURL(t testing.TB, fn func(string) error) {
	t.Helper()
	previous := openURL
	openURL = fn
	t.Cleanup(func() { openURL = previous })
}

func TestGitHubDeviceSignInLifecycleStoresTokenValidatesAndRestores(t *testing.T) {
	t.Setenv("LITHE_GITHUB_CLIENT_ID", "fixture-client-id")
	var (
		openMu     sync.Mutex
		openedURLs []string
	)
	stubOpenURL(t, func(address string) error {
		openMu.Lock()
		openedURLs = append(openedURLs, address)
		openMu.Unlock()
		return nil
	})

	startEntered := make(chan struct{})
	startRelease := make(chan struct{})
	awaitEntered := make(chan struct{})
	awaitRelease := make(chan struct{})
	doEntered := make(chan struct{})
	doRelease := make(chan struct{})
	deviceCode := githubapi.DeviceCode{
		DeviceCode:      "dev-code-1",
		UserCode:        "ABCD-EFGH",
		VerificationURI: "https://github.com/login/device",
		ExpiresIn:       900,
		Interval:        5,
	}
	const fixtureToken = "gho_fixture_secret_token"
	client := &deviceFlowClientStub{
		startFn: func(ctx context.Context, clientID string) (githubapi.DeviceCode, error) {
			if clientID != "fixture-client-id" {
				t.Errorf("StartDevice clientID = %q, want %q", clientID, "fixture-client-id")
			}
			close(startEntered)
			select {
			case <-startRelease:
				return deviceCode, nil
			case <-ctx.Done():
				return githubapi.DeviceCode{}, ctx.Err()
			}
		},
		awaitFn: func(ctx context.Context, tr githubapi.Transitioner, clientID string, code githubapi.DeviceCode, _ time.Time, _ func()) (string, error) {
			if tr == nil || clientID != "fixture-client-id" || code != deviceCode {
				t.Errorf("AwaitDevice args = (tr=%v, clientID=%q, code=%+v)", tr != nil, clientID, code)
			}
			close(awaitEntered)
			select {
			case <-awaitRelease:
				return fixtureToken, nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		},
		doFn: func(ctx context.Context, req core.GitHubRequest, token string) (json.RawMessage, error) {
			if req.Operation != "currentUser" || token != fixtureToken {
				t.Errorf("Do args = (%+v, token=%q)", req, token)
			}
			close(doEntered)
			select {
			case <-doRelease:
				return json.RawMessage(`{"login":"octocat","url":"https://github.com/octocat","avatarUrl":null}`), nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	}

	// A denied silent startup read must not prevent a user-initiated save.
	locked := &lockedGitHubBackend{}
	backend := &locked.memoryCredentialBackend
	h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, locked)
	h.app.loadGitHubAccount()
	h.settle()
	t.Cleanup(func() {
		for _, ch := range []chan struct{}{startRelease, awaitRelease, doRelease} {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
	})
	h.app.github.mu.Lock()
	h.app.github.client = client
	h.app.github.mu.Unlock()

	settings := h.app.githubSettings()
	if snap := settings.Snapshot(); !snap.Available || snap.Connected || snap.Starting || snap.Waiting || snap.Validating {
		t.Fatalf("initial snapshot = %+v, want available idle disconnected", snap)
	}

	settings.SignIn()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	awaitSignal(t, "StartDevice", startEntered)

	if snap := settings.Snapshot(); !snap.Available || !snap.Starting || snap.Waiting || snap.Validating || snap.Connected || snap.UserCode != "" {
		t.Fatalf("starting snapshot = %+v", snap)
	}
	// Triggering SignIn again while Starting must not launch a duplicate device flow.
	settings.SignIn()
	if err := h.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	client.mu.Lock()
	startCalls := client.startCalls
	client.mu.Unlock()
	if startCalls != 1 {
		t.Fatalf("startCalls while busy = %d, want 1", startCalls)
	}

	close(startRelease)
	awaitSignal(t, "AwaitDevice", awaitEntered)

	openMu.Lock()
	gotURLs := append([]string(nil), openedURLs...)
	openMu.Unlock()
	if len(gotURLs) != 1 || gotURLs[0] != deviceCode.VerificationURI {
		t.Fatalf("opened verification URLs = %v, want [%q]", gotURLs, deviceCode.VerificationURI)
	}
	if snap := settings.Snapshot(); !snap.Waiting || snap.Starting || snap.Validating || snap.Connected || snap.UserCode != "ABCD-EFGH" || snap.VerificationURI != "https://github.com/login/device" || snap.Error != "" {
		t.Fatalf("waiting snapshot = %+v", snap)
	}
	service := credentials.Service(githubCredentialPlugin)
	if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
		t.Fatalf("token stored prematurely before validation: err=%v", err)
	}

	close(awaitRelease)
	awaitSignal(t, "currentUser validation", doEntered)
	if snap := settings.Snapshot(); !snap.Validating || snap.Starting || snap.Waiting || snap.Connected || snap.Login == fixtureToken || snap.Error == fixtureToken {
		t.Fatalf("validating snapshot = %+v", snap)
	}

	close(doRelease)
	h.settle()
	if snap := settings.Snapshot(); !snap.Connected || snap.Login != "octocat" || snap.Starting || snap.Waiting || snap.Validating || snap.UserCode != "" || snap.VerificationURI != "" || snap.Error != "" {
		t.Fatalf("connected snapshot = %+v", snap)
	}
	if gotToken, err := backend.Get(service, githubCredentialKey); err != nil || gotToken != fixtureToken {
		t.Fatalf("stored token = (%q, %v), want %q", gotToken, err, fixtureToken)
	}

	// Simulate app restart with a fresh App sharing the persisted credential store.
	h2, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
	restoreStub := &deviceFlowClientStub{
		doFn: func(ctx context.Context, req core.GitHubRequest, token string) (json.RawMessage, error) {
			if req.Operation != "currentUser" || token != fixtureToken {
				t.Errorf("restore Do args = (%+v, %q)", req, token)
			}
			return json.RawMessage(`{"login":"octocat","url":"https://github.com/octocat","avatarUrl":null}`), nil
		},
	}
	h2.app.github.mu.Lock()
	h2.app.github.client = restoreStub
	h2.app.github.mu.Unlock()
	h2.app.loadGitHubAccount()
	h2.settle()
	if snap := h2.app.githubSettings().Snapshot(); !snap.Connected || snap.Login != "octocat" || snap.Error != "" {
		t.Fatalf("restored snapshot = %+v", snap)
	}

	h2.app.githubSettings().SignOut()
	if err := h2.driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h2.settle()
	if snap := h2.app.githubSettings().Snapshot(); snap.Connected || snap.Login != "" || snap.Error != "" {
		t.Fatalf("signed-out snapshot = %+v", snap)
	}
	h2.app.github.mu.Lock()
	remainingToken := h2.app.github.token
	h2.app.github.mu.Unlock()
	if remainingToken != "" {
		t.Fatal("in-memory token remained after SignOut")
	}
	if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
		t.Fatalf("token remained in credential store after SignOut: err=%v", err)
	}
}

func TestGitHubDeviceSignInCancelExpiredDeniedAndErrorHandling(t *testing.T) {
	service := credentials.Service(githubCredentialPlugin)
	startAndSettle := func(t *testing.T, h *harness) {
		t.Helper()
		h.app.githubSettings().SignIn()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}

	t.Run("cancelDuringStart", func(t *testing.T) {
		opened := 0
		stubOpenURL(t, func(string) error { opened++; return nil })
		entered := make(chan struct{})
		release := make(chan struct{})
		client := &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				close(entered)
				<-release
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
			awaitFn: func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error) {
				t.Error("AwaitDevice should not be called after cancelling during StartDevice")
				return "", context.Canceled
			},
		}
		backend := &memoryCredentialBackend{}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		t.Cleanup(func() {
			select {
			case <-release:
			default:
				close(release)
			}
		})
		h.app.github.mu.Lock()
		h.app.github.client = client
		h.app.github.mu.Unlock()

		settings := h.app.githubSettings()
		settings.SignIn()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		awaitSignal(t, "StartDevice", entered)

		settings.Cancel()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		close(release)
		h.settle()

		if opened != 0 {
			t.Fatalf("openURL called %d times after cancelDuringStart, want 0", opened)
		}
		if snap := settings.Snapshot(); snap.Connected || snap.Starting || snap.Waiting || snap.Validating || snap.Error != "" {
			t.Fatalf("snapshot after cancelDuringStart = %+v", snap)
		}
		if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
			t.Fatalf("unexpected stored token: err=%v", err)
		}
	})

	t.Run("cancelDuringWait", func(t *testing.T) {
		stubOpenURL(t, func(string) error { return nil })
		awaitEntered := make(chan struct{})
		client := &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
			awaitFn: func(ctx context.Context, _ githubapi.Transitioner, _ string, _ githubapi.DeviceCode, _ time.Time, _ func()) (string, error) {
				close(awaitEntered)
				<-ctx.Done()
				return "", ctx.Err()
			},
		}
		backend := &memoryCredentialBackend{}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.github.mu.Lock()
		h.app.github.client = client
		h.app.github.mu.Unlock()

		settings := h.app.githubSettings()
		settings.SignIn()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		awaitSignal(t, "AwaitDevice", awaitEntered)

		settings.Cancel()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		h.settle()
		if snap := settings.Snapshot(); snap.Connected || snap.Starting || snap.Waiting || snap.Validating || snap.Error != "" || snap.UserCode != "" {
			t.Fatalf("snapshot after cancelDuringWait = %+v", snap)
		}
		if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
			t.Fatalf("unexpected stored token: err=%v", err)
		}
	})

	for _, tc := range []struct {
		name    string
		err     error
		wantKey string
	}{
		{name: "expired", err: githubapi.ErrDeviceExpired, wantKey: "desktop.github.expired"},
		{name: "denied", err: githubapi.ErrDeviceDenied, wantKey: "desktop.github.denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stubOpenURL(t, func(string) error { return nil })
			client := &deviceFlowClientStub{
				startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
					return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
				},
				awaitFn: func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error) {
					return "", tc.err
				},
			}
			backend := &memoryCredentialBackend{}
			h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
			h.app.github.mu.Lock()
			h.app.github.client = client
			h.app.github.mu.Unlock()

			startAndSettle(t, h)

			wantErr := i18n.Shared(h.app.language(), tc.wantKey)
			if snap := h.app.githubAccountSnapshot(); snap.connected || snap.phase != githubIdle || snap.err != wantErr {
				t.Fatalf("snapshot = %+v, want idle disconnected with error %q", snap, wantErr)
			}
			if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
				t.Fatalf("unexpected stored token: err=%v", err)
			}
		})
	}

	t.Run("openURLFailureLogsAndContinues", func(t *testing.T) {
		stubOpenURL(t, func(string) error { return errors.New("browser unavailable") })
		client := &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
			awaitFn: func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error) {
				return "gho_ok", nil
			},
			doFn: func(context.Context, core.GitHubRequest, string) (json.RawMessage, error) {
				return json.RawMessage(`{"login":"octocat","url":"https://github.com/octocat","avatarUrl":null}`), nil
			},
		}
		backend := &memoryCredentialBackend{}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		logs := &treeRecordingLog{}
		h.app.logSink = logs
		h.app.github.mu.Lock()
		h.app.github.client = client
		h.app.github.mu.Unlock()

		startAndSettle(t, h)

		if snap := h.app.githubAccountSnapshot(); !snap.connected || snap.login != "octocat" || snap.err != "" {
			t.Fatalf("snapshot = %+v, want connected even when openURL fails", snap)
		}
		logs.mu.Lock()
		openFailures := 0
		for _, ev := range logs.events {
			if ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "github_device_open_url" {
				openFailures++
			}
		}
		logs.mu.Unlock()
		if openFailures != 1 {
			t.Fatalf("github_device_open_url logged %d times, want 1", openFailures)
		}
	})

	t.Run("validationFailureDoesNotStoreToken", func(t *testing.T) {
		stubOpenURL(t, func(string) error { return nil })
		client := &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
			awaitFn: func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error) {
				return "gho_unverified", nil
			},
			doFn: func(context.Context, core.GitHubRequest, string) (json.RawMessage, error) {
				return nil, errors.New("bad credentials")
			},
		}
		backend := &memoryCredentialBackend{}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.github.mu.Lock()
		h.app.github.client = client
		h.app.github.mu.Unlock()

		startAndSettle(t, h)
		if snap := h.app.githubAccountSnapshot(); snap.connected || !strings.Contains(snap.err, "bad credentials") {
			t.Fatalf("snapshot = %+v, want disconnected with validation error", snap)
		}
		if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
			t.Fatalf("unvalidated token was stored: err=%v", err)
		}
	})

	t.Run("credentialStoreWriteFailure", func(t *testing.T) {
		stubOpenURL(t, func(string) error { return nil })
		client := &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
			awaitFn: func(context.Context, githubapi.Transitioner, string, githubapi.DeviceCode, time.Time, func()) (string, error) {
				return "gho_ok", nil
			},
			doFn: func(context.Context, core.GitHubRequest, string) (json.RawMessage, error) {
				return json.RawMessage(`{"login":"octocat","url":"https://github.com/octocat","avatarUrl":null}`), nil
			},
		}
		backend := &memoryCredentialBackend{setErr: errors.New("keychain locked")}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.github.mu.Lock()
		h.app.github.client = client
		h.app.github.mu.Unlock()

		startAndSettle(t, h)
		if snap := h.app.githubAccountSnapshot(); snap.connected || !strings.Contains(snap.err, "keychain locked") {
			t.Fatalf("snapshot = %+v, want disconnected with keychain write error", snap)
		}
	})

	t.Run("signOutDeleteFailureNotifiesAndLogs", func(t *testing.T) {
		backend := &memoryCredentialBackend{
			items:  map[string]string{service + "|" + githubCredentialKey: "tok-123"},
			delErr: errors.New("keychain busy"),
		}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		logs := &treeRecordingLog{}
		h.app.logSink = logs
		h.app.github.mu.Lock()
		h.app.github.connected, h.app.github.login, h.app.github.token = true, "octocat", "tok-123"
		h.app.github.mu.Unlock()

		h.app.signOutGitHub()
		h.settle()

		if snap := h.app.githubAccountSnapshot(); snap.connected || snap.login != "" || h.app.github.token != "" {
			t.Fatalf("account state was not cleared locally: %+v", snap)
		}
		wantNotice := i18n.SharedFormat(h.app.language(), "desktop.github.signOutFailed", map[string]string{"reason": "keychain busy"})
		if !h.notified(wantNotice) {
			t.Fatalf("expected error notice %q in %+v", wantNotice, h.app.notifications.list)
		}
		logs.mu.Lock()
		signOutFailures := 0
		for _, ev := range logs.events {
			if ev.Event == operationFailedEvent && ev.Fields["operation"] == "github_sign_out" {
				signOutFailures++
			}
		}
		logs.mu.Unlock()
		if signOutFailures != 1 {
			t.Fatalf("github_sign_out logged %d times, want 1", signOutFailures)
		}
	})

	t.Run("loadValidationFailurePreservesStoredToken", func(t *testing.T) {
		backend := &memoryCredentialBackend{
			items: map[string]string{service + "|" + githubCredentialKey: "tok-saved"},
		}
		h, _, _ := newGitHubCredentialHarness(t, &testKernel{Client: core.NewClient()}, backend)
		h.app.github.mu.Lock()
		h.app.github.client = &deviceFlowClientStub{
			doFn: func(context.Context, core.GitHubRequest, string) (json.RawMessage, error) {
				return nil, errors.New("network down")
			},
		}
		h.app.github.mu.Unlock()

		h.app.loadGitHubAccount()
		h.settle()
		if snap := h.app.githubAccountSnapshot(); snap.connected || snap.login != "" {
			t.Fatalf("snapshot = %+v, want disconnected when validation fails", snap)
		}
		if got, err := backend.Get(service, githubCredentialKey); err != nil || got != "tok-saved" {
			t.Fatalf("stored token = (%q, %v), want preserved %q", got, err, "tok-saved")
		}
	})

	t.Run("unavailableKernel", func(t *testing.T) {
		stubOpenURL(t, func(string) error { return nil })
		backend := &memoryCredentialBackend{}
		h, _, _ := newGitHubCredentialHarness(t, nonGitHubKernel{Kernel: &testKernel{Client: core.NewClient()}}, backend)
		if snap := h.app.githubAccountSnapshot(); snap.available {
			t.Fatalf("snapshot.available = true with nonGitHubKernel, want false")
		}
		h.app.startGitHubSignIn()
		h.settle()
		if snap := h.app.githubAccountSnapshot(); snap.phase != githubIdle || snap.connected || snap.err != "" {
			t.Fatalf("startGitHubSignIn with nonGitHubKernel changed state: %+v", snap)
		}

		// Even if a client is present, lacking Transitioner on the kernel fails cleanly with errGitHubUnavailable.
		h.app.github.mu.Lock()
		h.app.github.client = &deviceFlowClientStub{
			startFn: func(context.Context, string) (githubapi.DeviceCode, error) {
				return githubapi.DeviceCode{DeviceCode: "dev-1", UserCode: "ABCD-EFGH", VerificationURI: "https://github.com/login/device"}, nil
			},
		}
		h.app.github.mu.Unlock()
		h.app.startGitHubSignIn()
		h.settle()
		wantErr := i18n.SharedFormat(h.app.language(), "desktop.github.failed", map[string]string{"reason": errGitHubUnavailable.Error()})
		if snap := h.app.githubAccountSnapshot(); snap.connected || snap.phase != githubIdle || snap.err != wantErr {
			t.Fatalf("snapshot without Transitioner = %+v, want %q", snap, wantErr)
		}
		if _, err := backend.Get(service, githubCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
			t.Fatalf("unexpected stored token: err=%v", err)
		}
	})
}
