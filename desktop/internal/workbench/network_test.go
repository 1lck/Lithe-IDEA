package workbench

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/logwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/netproxy"
	"github.com/1lck/Lithe-IDEA/desktop/internal/settingswindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/vivaui/viva/ui"
)

type staleNetworkKernel struct {
	*testKernel
	firstStarted chan struct{}
	releaseFirst chan struct{}
	firstDone    chan struct{}
	startOnce    sync.Once
	doneOnce     sync.Once
}

func (k *staleNetworkKernel) ProxyPolicy(ctx context.Context, req core.NetworkProxyRequest) (core.NetworkProxyPolicy, error) {
	if req.Mode == "custom" && req.Host == "stale.invalid" {
		k.startOnce.Do(func() { close(k.firstStarted) })
		defer k.doneOnce.Do(func() { close(k.firstDone) })
		select {
		case <-k.releaseFirst:
		case <-ctx.Done():
			return core.NetworkProxyPolicy{}, ctx.Err()
		}
		return core.NetworkProxyPolicy{
			Policy: "custom", ProxyType: "http", Host: "stale.invalid", Port: 8080, Configured: true,
		}, nil
	}
	return k.Client.ProxyPolicy(ctx, req)
}

type failingNetworkKernel struct {
	*testKernel
	err    error
	called bool
}

func (k *failingNetworkKernel) ProxyPolicy(context.Context, core.NetworkProxyRequest) (core.NetworkProxyPolicy, error) {
	k.called = true
	return core.NetworkProxyPolicy{}, k.err
}

type failingSecretReader struct {
	err error
}

func (r failingSecretReader) Get(context.Context, string, string) (string, bool, error) {
	return "", false, r.err
}

type networkRecordingLog struct {
	logwindow.Source
	mu     sync.Mutex
	events []core.LogEvent
}

func (l *networkRecordingLog) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, core.LogEvent{
		Level:  level,
		Event:  event,
		Op:     op,
		Fields: maps.Clone(fields),
	})
}

func (l *networkRecordingLog) snapshot() []core.LogEvent {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]core.LogEvent, len(l.events))
	for i, ev := range l.events {
		ev.Fields = maps.Clone(ev.Fields)
		out[i] = ev
	}
	return out
}

func (l *networkRecordingLog) assertNoSecret(t *testing.T, secret string) {
	t.Helper()
	for _, ev := range l.snapshot() {
		if strings.Contains(ev.Op, secret) || strings.Contains(ev.Event, secret) || strings.Contains(ev.Msg, secret) {
			t.Fatalf("secret %q leaked into log event metadata: %+v", secret, ev)
		}
		for k, v := range ev.Fields {
			if strings.Contains(k, secret) || strings.Contains(fmt.Sprint(v), secret) {
				t.Fatalf("secret %q leaked into log event field %q: %+v", secret, k, ev)
			}
		}
	}
}

type originRecordingNetworkKernel struct {
	*testKernel
	mu      sync.Mutex
	origins []core.Origin
	err     error
}

func (k *originRecordingNetworkKernel) ProxyPolicy(ctx context.Context, req core.NetworkProxyRequest) (core.NetworkProxyPolicy, error) {
	k.mu.Lock()
	k.origins = append(k.origins, core.OriginOf(ctx))
	err := k.err
	k.mu.Unlock()
	if err != nil {
		return core.NetworkProxyPolicy{}, err
	}
	return k.Client.ProxyPolicy(ctx, req)
}

func (k *originRecordingNetworkKernel) setErr(err error) {
	k.mu.Lock()
	k.err = err
	k.mu.Unlock()
}

func (k *originRecordingNetworkKernel) recordedOrigins() []core.Origin {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]core.Origin(nil), k.origins...)
}

func awaitNetwork(t *testing.T, h *harness) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for {
		idle := h.app.network.tasks.idleChan()
		if idle == nil {
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump after network idle: %v", err)
			}
			if h.app.network.tasks.idleChan() == nil {
				return
			}
			continue
		}
		select {
		case <-idle:
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump after network idle: %v", err)
			}
		case <-h.driver.Wakes():
			if err := h.driver.Pump(); err != nil {
				t.Fatalf("pump while waiting for network: %v", err)
			}
		case <-deadline.C:
			t.Fatalf("timed out waiting for network task (count=%d)", h.app.network.tasks.Count())
		}
	}
}

func awaitSettingsFlushed(t *testing.T, h *harness) {
	t.Helper()
	if idle := h.app.settingsPublication.settingsSaveIdle(); idle != nil {
		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-idle:
		case <-timer.C:
			t.Fatal("timed out waiting for settings save")
		}
	}
}

func awaitChannel(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatalf("timed out waiting for %s", what)
	}
}

func resetNetproxyOnCleanup(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		netproxy.Set(core.NetworkProxyPolicy{Policy: "system"})
	})
}

func newNetworkHarness(t *testing.T, dir string, kernel Kernel, backend credentials.Backend) *harness {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return newHarnessWithOptions(t, Options{
		Kernel:             kernel,
		Store:              store.At(dir),
		Languages:          []string{"en-US"},
		networkCredentials: credentials.New(backend, nil),
	})
}

func TestSetNetworkPersistsSettingsStoresSecretAndAppliesLivePolicy(t *testing.T) {
	resetNetproxyOnCleanup(t)
	var mu sync.Mutex
	var proxyHosts, proxyAuth []string
	proxyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		proxyHosts = append(proxyHosts, r.Host)
		proxyAuth = append(proxyAuth, r.Header.Get("Proxy-Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(proxyServer.Close)
	proxyHost, portText, err := net.SplitHostPort(proxyServer.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	proxyPort, _ := strconv.Atoi(portText)

	var directCount int
	directServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		directCount++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(directServer.Close)

	dir := t.TempDir()
	backend := &memoryCredentialBackend{}
	h := newNetworkHarness(t, dir, &testKernel{Client: core.NewClient()}, backend)
	awaitNetwork(t, h)

	custom := settingswindow.NetworkSettings{
		Mode:       "custom",
		ProxyType:  "http",
		Host:       proxyHost,
		Port:       proxyPort,
		Username:   "ada",
		Exclusions: []string{"127.0.0.1", "*"},
	}
	password := "s3cr3t"
	h.app.setNetwork(custom, &password)
	awaitNetwork(t, h)
	awaitSettingsFlushed(t, h)

	rawSettings, err := os.ReadFile(filepath.Join(dir, settingsFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawSettings), "s3cr3t") {
		t.Fatal("settings.json persisted the proxy password in plaintext")
	}
	var saved settings
	if found, err := h.store.Load(settingsFile, &saved); err != nil || !found {
		t.Fatalf("load settings: found=%v err=%v", found, err)
	}
	if saved.Network.Mode != "custom" || saved.Network.Host != proxyHost || saved.Network.Port != proxyPort ||
		!saved.Network.HasPassword || saved.Network.PasswordIdentity == nil ||
		saved.Network.PasswordIdentity.Host != proxyHost {
		t.Fatalf("saved network settings = %+v", saved.Network)
	}
	storedSecret, err := backend.Get(credentials.Service(networkCredentialNamespace), networkCredentialKey)
	if err != nil || storedSecret != "s3cr3t" {
		t.Fatalf("secret store = (%q, %v), want %q", storedSecret, err, "s3cr3t")
	}

	transport := &http.Transport{Proxy: netproxy.Proxy}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	proxyReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://lithe-proxy-target.invalid/", nil)
	resp, err := client.Do(proxyReq)
	if err != nil {
		t.Fatalf("request through live netproxy failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("proxied status = %d, want 204", resp.StatusCode)
	}
	directReq, _ := http.NewRequestWithContext(ctx, http.MethodGet, directServer.URL, nil)
	directResp, err := client.Do(directReq)
	if err != nil {
		t.Fatalf("direct request to excluded 127.0.0.1 failed: %v", err)
	}
	_ = directResp.Body.Close()
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada:s3cr3t"))
	mu.Lock()
	if len(proxyHosts) != 1 || proxyHosts[0] != "lithe-proxy-target.invalid" || proxyAuth[0] != wantAuth || directCount != 1 {
		t.Fatalf("proxyHosts=%q proxyAuth=%q directCount=%d", proxyHosts, proxyAuth, directCount)
	}
	mu.Unlock()

	// Keeping password (nil) on the same endpoint keeps the stored credential active.
	h.app.setNetwork(saved.Network, nil)
	awaitNetwork(t, h)
	if got, err := netproxy.Proxy(proxyReq); err != nil || got == nil || got.User.String() != "ada:s3cr3t" {
		t.Fatalf("after nil-password update on same endpoint: proxy=%v err=%v", got, err)
	}

	// Changing host without retyping a password withholds the stored password from the new endpoint.
	moved := saved.Network
	moved.Host = "other-proxy.invalid"
	h.app.setNetwork(moved, nil)
	awaitNetwork(t, h)
	if got, err := netproxy.Proxy(proxyReq); err != nil || got == nil || got.Host != "other-proxy.invalid:"+portText || got.User.String() != "ada" {
		t.Fatalf("after endpoint change without password: proxy=%v err=%v", got, err)
	}

	// Clearing password with an empty string deletes it from the secret store and clears HasPassword.
	empty := ""
	h.app.setNetwork(custom, &empty)
	awaitNetwork(t, h)
	if h.app.settings.Network.HasPassword || h.app.settings.Network.PasswordIdentity != nil {
		t.Fatalf("after clearing password, settings = %+v", h.app.settings.Network)
	}
	if _, err := backend.Get(credentials.Service(networkCredentialNamespace), networkCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
		t.Fatalf("after clearing password, secret store error = %v, want ErrNotFound", err)
	}
	if got, err := netproxy.Proxy(proxyReq); err != nil || got == nil || got.User.String() != "ada" {
		t.Fatalf("after clearing password: proxy=%v err=%v", got, err)
	}

	// Direct and system modes update the live policy.
	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "direct"}, nil)
	awaitNetwork(t, h)
	if got, err := netproxy.Proxy(proxyReq); err != nil || got != nil {
		t.Fatalf("direct mode proxy = (%v, %v), want (nil, nil)", got, err)
	}

	h.app.setNetwork(settingswindow.NetworkSettings{Mode: ""}, nil)
	awaitNetwork(t, h)
	wantEnv, wantEnvErr := http.ProxyFromEnvironment(proxyReq)
	gotEnv, gotEnvErr := netproxy.Proxy(proxyReq)
	if (gotEnvErr == nil) != (wantEnvErr == nil) || (gotEnv == nil) != (wantEnv == nil) || (gotEnv != nil && gotEnv.String() != wantEnv.String()) {
		t.Fatalf("system mode proxy = (%v, %v), want (%v, %v)", gotEnv, gotEnvErr, wantEnv, wantEnvErr)
	}
}

func TestApplyNetworkOnStartupLoadsStoredSettingsAndSecret(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	backend := &memoryCredentialBackend{}
	if err := backend.Set(credentials.Service(networkCredentialNamespace), networkCredentialKey, "boot-secret"); err != nil {
		t.Fatal(err)
	}
	initial := settings{
		Theme: "dark",
		Network: settingswindow.NetworkSettings{
			Mode:        "custom",
			ProxyType:   "socks5",
			Host:        "proxy.example",
			Port:        1080,
			Username:    "ada",
			HasPassword: true,
			PasswordIdentity: &core.NetworkProxyIdentity{
				ProxyType: "socks5",
				Host:      "proxy.example",
				Port:      1080,
				Username:  "ada",
			},
		},
	}
	if _, err := store.At(dir).SaveWithBackup(settingsFile, initial); err != nil {
		t.Fatal(err)
	}
	h := newHarnessWithOptions(t, Options{
		Kernel:             &testKernel{Client: core.NewClient()},
		Store:              store.At(dir),
		Languages:          []string{"en-US"},
		networkCredentials: credentials.New(backend, nil),
	})
	awaitNetwork(t, h)

	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	got, err := netproxy.Proxy(req)
	if err != nil || got == nil || got.String() != "socks5://ada:boot-secret@proxy.example:1080" {
		t.Fatalf("startup netproxy.Proxy = (%v, %v), want socks5://ada:boot-secret@proxy.example:1080", got, err)
	}
}

func TestSetNetworkCredentialSaveFailureNotifiesLogsAndStillApplies(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	backend := &memoryCredentialBackend{setErr: errors.New("keychain locked")}
	h := newNetworkHarness(t, dir, &testKernel{Client: core.NewClient()}, backend)
	awaitNetwork(t, h)
	logger := &networkRecordingLog{}
	h.app.logSink = logger

	password := "s3cr3t"
	h.app.setNetwork(settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "proxy.example", Port: 8080, Username: "ada",
	}, &password)
	awaitNetwork(t, h)

	var foundError bool
	for _, entry := range h.app.notifications.list {
		if strings.Contains(entry.text, password) || strings.Contains(entry.detail, password) {
			t.Fatalf("secret leaked into notification: %+v", entry)
		}
		if entry.kind == ui.ToastError && strings.Contains(entry.text, "keychain locked") {
			foundError = true
		}
	}
	if !foundError {
		t.Fatalf("expected error notification mentioning keychain locked, got %+v", h.app.notifications.list)
	}
	logger.assertNoSecret(t, password)
	var foundLog bool
	logged := logger.snapshot()
	for _, event := range logged {
		if event.Event == operationFailedEvent && event.Fields["operation"] == "network_credentials_save" {
			foundLog = true
			break
		}
	}
	if !foundLog {
		t.Fatalf("expected %s for network_credentials_save, got %+v", operationFailedEvent, logged)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	got, err := netproxy.Proxy(req)
	if err != nil || got == nil || got.String() != "http://ada@proxy.example:8080" {
		t.Fatalf("live proxy after secret save failure = (%v, %v), want http://ada@proxy.example:8080", got, err)
	}
}

func TestApplyNetworkDropsStalePolicyFromEarlierRequest(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	kernel := &staleNetworkKernel{
		testKernel:   &testKernel{Client: core.NewClient()},
		firstStarted: make(chan struct{}),
		releaseFirst: make(chan struct{}),
		firstDone:    make(chan struct{}),
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(kernel.releaseFirst) }) }
	h := newNetworkHarness(t, dir, kernel, &memoryCredentialBackend{})
	t.Cleanup(release)
	awaitNetwork(t, h)

	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "custom", Host: "initial.invalid", Port: 9000}, nil)
	awaitNetwork(t, h)
	probeReq, err := http.NewRequest(http.MethodGet, "http://example.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := netproxy.Proxy(probeReq); err != nil || got == nil || got.Host != "initial.invalid:9000" {
		t.Fatalf("initial custom proxy = %v, %v; want initial.invalid:9000", got, err)
	}

	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "custom", Host: "stale.invalid", Port: 8080}, nil)
	awaitChannel(t, kernel.firstStarted, "stale ProxyPolicy to start")

	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "direct"}, nil)

	// Wait until the newer direct policy replaces initial.invalid:9000 before releasing the stale one.
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		u, err := netproxy.Proxy(probeReq)
		if err == nil && u == nil {
			break
		}
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatalf("timed out waiting for direct policy before releasing stale call (proxy=%v, err=%v)", u, err)
		}
	}

	release()
	awaitChannel(t, kernel.firstDone, "stale ProxyPolicy to return")
	awaitNetwork(t, h)

	if got, err := netproxy.Proxy(probeReq); err != nil || got != nil {
		t.Fatalf("stale ProxyPolicy overwrote newer direct policy: proxy=%v err=%v", got, err)
	}
}

func TestCheckNetworkReportsFailuresAndNilCheckerWithoutKernel(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	secretErr := errors.New("secret store unavailable")
	kernel := &failingNetworkKernel{testKernel: &testKernel{}, err: errors.New("kernel unavailable")}
	outcome := checkNetwork(ctx, kernel, failingSecretReader{err: secretErr}, "http://lithe-check.invalid/", settingswindow.NetworkSettings{
		Mode: "custom", Host: "proxy.example", Port: 8080, HasPassword: true,
	}, nil)
	if !errors.Is(outcome.Err, secretErr) || kernel.called {
		t.Fatalf("secret failure outcome = %+v (kernel.called=%v)", outcome, kernel.called)
	}

	outcome = checkNetwork(ctx, kernel, savedSecret("pw"), "http://lithe-check.invalid/", settingswindow.NetworkSettings{
		Mode: "custom", Host: "proxy.example", Port: 8080, HasPassword: true,
	}, nil)
	if !errors.Is(outcome.Err, kernel.err) || !kernel.called {
		t.Fatalf("kernel failure outcome = %+v (kernel.called=%v)", outcome, kernel.called)
	}

	if checker := (&App{kernel: nil}).networkChecker(); checker != nil {
		t.Fatal("networkChecker returned non-nil without a kernel")
	}
}

func TestSettingsWindowOptionsWireNetworkCallbacksAndTabsInheritCredentials(t *testing.T) {
	resetNetproxyOnCleanup(t)
	h, alpha, beta := newTabsHarness(t)
	awaitNetwork(t, h)
	if h.app.network.credentials == nil {
		t.Fatal("newHarness did not isolate networkCredentials from credentials.Default()")
	}
	if h.app.sessions.options.networkCredentials != h.app.network.credentials {
		t.Fatal("windowSessions.options did not retain the isolated networkCredentials store")
	}

	opts := h.app.settingsWindowOptions()
	if opts.SetNetwork == nil || opts.CheckNetwork == nil {
		t.Fatalf("settingsWindowOptions missing network callbacks: SetNetwork=%v CheckNetwork=%v",
			opts.SetNetwork != nil, opts.CheckNetwork != nil)
	}
	opts.SetNetwork(settingswindow.NetworkSettings{Mode: "direct"}, nil)
	h.await("SetNetwork callback to reach workbench", func() bool {
		return h.app.settings.Network.Mode == "direct"
	})
	awaitNetwork(t, h)
	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	if got, err := netproxy.Proxy(req); err != nil || got != nil {
		t.Fatalf("after settingsWindow SetNetwork(direct), proxy = (%v, %v), want (nil, nil)", got, err)
	}

	h.open(alpha)
	h.app.sessions.openTab(beta)
	h.settleTabs()
	tab2 := h.app.sessions.active
	if tab2 == h.app || tab2.network.credentials != h.app.network.credentials {
		t.Fatal("second project tab did not inherit the isolated networkCredentials store")
	}
}

type blockingNetworkCredentialBackend struct {
	*memoryCredentialBackend
	mu          sync.Mutex
	blockSecret string
	started     chan struct{}
	release     chan struct{}
	blockGet    bool
	getStarted  chan struct{}
	getRelease  chan struct{}
}

func (b *blockingNetworkCredentialBackend) arm(secret string) (started <-chan struct{}, release func()) {
	b.mu.Lock()
	startedCh := make(chan struct{})
	releaseCh := make(chan struct{})
	b.blockSecret = secret
	b.started = startedCh
	b.release = releaseCh
	b.mu.Unlock()
	var once sync.Once
	return startedCh, func() { once.Do(func() { close(releaseCh) }) }
}

func (b *blockingNetworkCredentialBackend) armGet() (started <-chan struct{}, release func()) {
	b.mu.Lock()
	startedCh := make(chan struct{})
	releaseCh := make(chan struct{})
	b.blockGet = true
	b.getStarted = startedCh
	b.getRelease = releaseCh
	b.mu.Unlock()
	var once sync.Once
	return startedCh, func() { once.Do(func() { close(releaseCh) }) }
}

func (b *blockingNetworkCredentialBackend) Get(service, account string) (string, error) {
	b.mu.Lock()
	match := b.blockGet
	started := b.getStarted
	release := b.getRelease
	if match {
		b.blockGet = false
	}
	b.mu.Unlock()
	if match {
		close(started)
		<-release
	}
	return b.memoryCredentialBackend.Get(service, account)
}

func (b *blockingNetworkCredentialBackend) Set(service, account, secret string) error {
	b.mu.Lock()
	match := b.blockSecret != "" && secret == b.blockSecret
	started := b.started
	release := b.release
	if match {
		b.blockSecret = ""
	}
	b.mu.Unlock()
	if match {
		close(started)
		<-release
	}
	return b.memoryCredentialBackend.Set(service, account, secret)
}

func TestSetNetworkSerializesOverlappingPasswordWritesByGeneration(t *testing.T) {
	resetNetproxyOnCleanup(t)
	mem := &memoryCredentialBackend{}
	backend := &blockingNetworkCredentialBackend{memoryCredentialBackend: mem}
	h := newNetworkHarness(t, t.TempDir(), &testKernel{Client: core.NewClient()}, backend)
	awaitNetwork(t, h)

	started1, release1 := backend.arm("pw1")
	t.Cleanup(release1)
	pw1 := "pw1"
	h.app.setNetwork(settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "first.invalid", Port: 8080, Username: "u1",
	}, &pw1)
	awaitChannel(t, started1, "first password write to block")

	pw2 := "pw2"
	h.app.setNetwork(settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "second.invalid", Port: 9090, Username: "u2",
	}, &pw2)
	release1()
	awaitNetwork(t, h)

	storedSecret, err := mem.Get(credentials.Service(networkCredentialNamespace), networkCredentialKey)
	if err != nil || storedSecret != "pw2" {
		t.Fatalf("stored secret after overlapping Set = (%q, %v), want %q", storedSecret, err, "pw2")
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	gotProxy, err := netproxy.Proxy(req)
	if err != nil || gotProxy == nil || gotProxy.String() != "http://u2:pw2@second.invalid:9090" {
		t.Fatalf("live proxy after overlapping Set = (%v, %v), want http://u2:pw2@second.invalid:9090", gotProxy, err)
	}

	// An overlapping clear/direct update must remove the earlier write rather than leaving pw3 behind.
	started3, release3 := backend.arm("pw3")
	t.Cleanup(release3)
	pw3 := "pw3"
	h.app.setNetwork(settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "third.invalid", Port: 7070, Username: "u3",
	}, &pw3)
	awaitChannel(t, started3, "third password write to block")

	empty := ""
	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "direct"}, &empty)
	release3()
	awaitNetwork(t, h)

	if storedSecret, err := mem.Get(credentials.Service(networkCredentialNamespace), networkCredentialKey); !errors.Is(err, credentials.ErrNotFound) {
		t.Fatalf("stored secret after overlapping clear = (%q, %v), want ErrNotFound", storedSecret, err)
	}
	if gotProxy, err := netproxy.Proxy(req); err != nil || gotProxy != nil {
		t.Fatalf("live proxy after overlapping clear = (%v, %v), want (nil, nil)", gotProxy, err)
	}

	// A password write followed immediately by a password-keeping update must persist the password
	// before the follow-up reads it and applies the newer exclusions/endpoint.
	pw4 := "pw4"
	fourth := settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "fourth.invalid", Port: 8443, Username: "u4",
	}
	h.app.setNetwork(fourth, &pw4)
	fourthUpdated := settingswindow.NetworkSettings{
		Mode:             "custom",
		ProxyType:        "http",
		Host:             "fourth.invalid",
		Port:             8443,
		Username:         "u4",
		HasPassword:      true,
		PasswordIdentity: networkIdentity(fourth),
		Exclusions:       []string{"bypass.invalid"},
	}
	h.app.setNetwork(fourthUpdated, nil)
	awaitNetwork(t, h)

	storedSecret, err = mem.Get(credentials.Service(networkCredentialNamespace), networkCredentialKey)
	if err != nil || storedSecret != "pw4" {
		t.Fatalf("stored secret after password+keep update = (%q, %v), want %q", storedSecret, err, "pw4")
	}
	if gotProxy, err = netproxy.Proxy(req); err != nil || gotProxy == nil || gotProxy.String() != "http://u4:pw4@fourth.invalid:8443" {
		t.Fatalf("live proxy after password+keep update = (%v, %v), want http://u4:pw4@fourth.invalid:8443", gotProxy, err)
	}
	bypassReq, _ := http.NewRequest(http.MethodGet, "https://bypass.invalid/", nil)
	if gotBypass, err := netproxy.Proxy(bypassReq); err != nil || gotBypass != nil {
		t.Fatalf("excluded host proxy after password+keep update = (%v, %v), want (nil, nil)", gotBypass, err)
	}
}

func TestApplyNetworkLogsCredentialReadFailureAndDegrades(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	const storedSecret = "never-log-this-secret"
	mem := &memoryCredentialBackend{
		items: map[string]string{
			credentials.Service(networkCredentialNamespace) + "|" + networkCredentialKey: storedSecret,
		},
		getErr: errors.New("keychain locked"),
	}
	backend := &blockingNetworkCredentialBackend{memoryCredentialBackend: mem}
	stored := settingswindow.NetworkSettings{
		Mode:        "custom",
		ProxyType:   "http",
		Host:        "proxy.example",
		Port:        8080,
		Username:    "ada",
		HasPassword: true,
		PasswordIdentity: &core.NetworkProxyIdentity{
			ProxyType: "http",
			Host:      "proxy.example",
			Port:      8080,
			Username:  "ada",
		},
	}
	if _, err := store.At(dir).SaveWithBackup(settingsFile, settings{Theme: "dark", Network: stored}); err != nil {
		t.Fatal(err)
	}
	logger := &networkRecordingLog{}
	h := newHarnessWithOptions(t, Options{
		Kernel:             &testKernel{Client: core.NewClient()},
		Store:              store.At(dir),
		Languages:          []string{"en-US"},
		Logs:               logger,
		networkCredentials: credentials.New(backend, nil),
	})
	awaitNetwork(t, h)

	events := logger.snapshot()
	var foundLoadErr bool
	for _, ev := range events {
		if ev.Level == backgroundFailedLevel && ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "network_credentials_load" {
			foundLoadErr = true
			if ev.Op != "" {
				t.Fatalf("startup network_credentials_load op = %q, want empty", ev.Op)
			}
			if !strings.Contains(fmt.Sprint(ev.Fields["error"]), "keychain locked") {
				t.Fatalf("startup network_credentials_load error = %v, want keychain locked", ev.Fields["error"])
			}
		}
	}
	if !foundLoadErr {
		t.Fatalf("expected %s for network_credentials_load on startup, got %+v", backgroundFailedEvent, events)
	}
	logger.assertNoSecret(t, storedSecret)

	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	got, err := netproxy.Proxy(req)
	if err != nil || got == nil || got.String() != "http://ada@proxy.example:8080" {
		t.Fatalf("degraded startup proxy = (%v, %v), want http://ada@proxy.example:8080", got, err)
	}

	// A superseded password-keeping read error must not log network_credentials_load.
	beforeCount := len(logger.snapshot())
	startedGet, releaseGet := backend.armGet()
	t.Cleanup(releaseGet)
	h.app.setNetwork(stored, nil)
	awaitChannel(t, startedGet, "superseded secret read to block")

	h.app.setNetwork(settingswindow.NetworkSettings{Mode: "direct"}, nil)
	releaseGet()
	awaitNetwork(t, h)

	for _, ev := range logger.snapshot()[beforeCount:] {
		if ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "network_credentials_load" {
			t.Fatalf("superseded secret read should not log network_credentials_load, got %+v", ev)
		}
	}
}

func TestSetNetworkRecordsActionAndThreadsOpAcrossCredentialsAndPolicy(t *testing.T) {
	resetNetproxyOnCleanup(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFile), []byte(`{"theme":"dark"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	mem := &memoryCredentialBackend{}
	kernel := &originRecordingNetworkKernel{testKernel: &testKernel{Client: core.NewClient()}}
	logger := &networkRecordingLog{}
	h := newHarnessWithOptions(t, Options{
		Kernel:             kernel,
		Store:              store.At(dir),
		Languages:          []string{"en-US"},
		Logs:               logger,
		networkCredentials: credentials.New(mem, nil),
	})
	awaitNetwork(t, h)

	opts := h.app.settingsWindowOptions()
	if opts.SetNetwork == nil {
		t.Fatal("settingsWindowOptions.SetNetwork is nil")
	}

	applyFromSettings := func(next settingswindow.NetworkSettings, password *string) {
		t.Helper()
		genBefore := h.app.network.applyGen.Load()
		opts.SetNetwork(next, password)
		h.await("SetNetwork callback to apply", func() bool {
			return h.app.network.applyGen.Load() > genBefore
		})
		awaitNetwork(t, h)
	}

	// Case A: saving a password records settings.network.save and propagates its op to Core ProxyPolicy.
	custom := settingswindow.NetworkSettings{
		Mode:      "custom",
		ProxyType: "http",
		Host:      "proxy.example",
		Port:      8080,
		Username:  "ada",
	}
	pwA := "secret-alpha"
	eventsBefore := len(logger.snapshot())
	originsBefore := len(kernel.recordedOrigins())
	applyFromSettings(custom, &pwA)

	if h.app.op != (operation{}) {
		t.Fatalf("h.app.op leaked after SetNetwork: %+v", h.app.op)
	}
	var op1 string
	for _, ev := range logger.snapshot()[eventsBefore:] {
		if ev.Level == core.LevelInfo && ev.Event == "app.action.performed" &&
			ev.Fields["action"] == "settings.network.save" && ev.Fields["surface"] == string(surfaceButton) {
			op1 = ev.Op
			break
		}
	}
	if op1 == "" {
		t.Fatalf("Case A: missing app.action.performed(settings.network.save) with non-empty op, got %+v", logger.snapshot()[eventsBefore:])
	}
	originsA := kernel.recordedOrigins()[originsBefore:]
	if len(originsA) == 0 || originsA[len(originsA)-1] != (core.Origin{Operation: op1, Trigger: "settings.network.save"}) {
		t.Fatalf("Case A: ProxyPolicy origins = %+v, want op=%q trigger=%q", originsA, op1, "settings.network.save")
	}
	logger.assertNoSecret(t, pwA)

	// Case B: credential save failure shares op with action, notification entry, and ProxyPolicy.
	mem.mu.Lock()
	mem.setErr = errors.New("keychain write denied")
	mem.mu.Unlock()
	pwB := "top-secret-pw"
	eventsBefore = len(logger.snapshot())
	originsBefore = len(kernel.recordedOrigins())
	applyFromSettings(custom, &pwB)

	eventsB := logger.snapshot()[eventsBefore:]
	var op2, saveErrOp string
	for _, ev := range eventsB {
		switch {
		case ev.Event == "app.action.performed" && ev.Fields["action"] == "settings.network.save":
			op2 = ev.Op
		case ev.Level == operationFailedLevel && ev.Event == operationFailedEvent && ev.Fields["operation"] == "network_credentials_save":
			saveErrOp = ev.Op
		}
	}
	if op2 == "" || op2 == op1 {
		t.Fatalf("Case B: invalid action op2=%q (op1=%q), events=%+v", op2, op1, eventsB)
	}
	if saveErrOp != op2 {
		t.Fatalf("Case B: network_credentials_save op = %q, want %q; events=%+v", saveErrOp, op2, eventsB)
	}
	if len(h.app.notifications.list) == 0 || h.app.notifications.list[0].op != op2 {
		t.Fatalf("Case B: top error notification op = %+v, want %q", h.app.notifications.list, op2)
	}
	for _, entry := range h.app.notifications.list {
		if strings.Contains(entry.text, pwB) || strings.Contains(entry.detail, pwB) {
			t.Fatalf("Case B: secret leaked into notification: %+v", entry)
		}
	}
	originsB := kernel.recordedOrigins()[originsBefore:]
	if len(originsB) == 0 || originsB[len(originsB)-1] != (core.Origin{Operation: op2, Trigger: "settings.network.save"}) {
		t.Fatalf("Case B: ProxyPolicy origins = %+v, want op=%q", originsB, op2)
	}
	logger.assertNoSecret(t, pwB)

	// Case C: password-keeping read failure + ProxyPolicy failure share op and preserve event order.
	mem.mu.Lock()
	mem.setErr = nil
	mem.getErr = errors.New("keychain read denied")
	mem.mu.Unlock()
	kernel.setErr(errors.New("policy eval failed"))
	eventsBefore = len(logger.snapshot())
	originsBefore = len(kernel.recordedOrigins())
	kept := custom
	kept.HasPassword = true
	kept.PasswordIdentity = networkIdentity(custom)
	applyFromSettings(kept, nil)

	eventsC := logger.snapshot()[eventsBefore:]
	var op3 string
	loadIdx, policyIdx := -1, -1
	for i, ev := range eventsC {
		switch {
		case ev.Event == "app.action.performed" && ev.Fields["action"] == "settings.network.save":
			op3 = ev.Op
		case ev.Level == backgroundFailedLevel && ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "network_credentials_load":
			if ev.Op == op3 && op3 != "" {
				loadIdx = i
			}
		case ev.Level == backgroundFailedLevel && ev.Event == backgroundFailedEvent && ev.Fields["operation"] == "network_proxy_policy":
			if ev.Op == op3 && op3 != "" {
				policyIdx = i
			}
		}
	}
	if op3 == "" || loadIdx < 0 || policyIdx < 0 || loadIdx >= policyIdx {
		t.Fatalf("Case C: op3=%q loadIdx=%d policyIdx=%d events=%+v", op3, loadIdx, policyIdx, eventsC)
	}
	originsC := kernel.recordedOrigins()[originsBefore:]
	if len(originsC) == 0 || originsC[len(originsC)-1] != (core.Origin{Operation: op3, Trigger: "settings.network.save"}) {
		t.Fatalf("Case C: ProxyPolicy origins = %+v, want op=%q", originsC, op3)
	}

	// Case D: deleting an absent credential succeeds cleanly without dead ErrNotFound handling.
	mem.mu.Lock()
	mem.getErr = nil
	delete(mem.items, credentials.Service(networkCredentialNamespace)+"|"+networkCredentialKey)
	mem.mu.Unlock()
	kernel.setErr(nil)
	eventsBefore = len(logger.snapshot())
	noticesBefore := len(h.app.notifications.list)
	empty := ""
	applyFromSettings(settingswindow.NetworkSettings{Mode: "direct"}, &empty)

	eventsD := logger.snapshot()[eventsBefore:]
	var op4 string
	for _, ev := range eventsD {
		if ev.Event == "app.action.performed" && ev.Fields["action"] == "settings.network.save" {
			op4 = ev.Op
		}
		if ev.Event == operationFailedEvent && ev.Fields["operation"] == "network_credentials_save" {
			t.Fatalf("Case D: unexpected network_credentials_save failure on absent secret: %+v", ev)
		}
	}
	if op4 == "" {
		t.Fatalf("Case D: missing app.action.performed(settings.network.save), got %+v", eventsD)
	}
	if len(h.app.notifications.list) != noticesBefore {
		t.Fatalf("Case D: unexpected notification added on absent secret delete: %+v", h.app.notifications.list)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.invalid/", nil)
	if got, err := netproxy.Proxy(req); err != nil || got != nil {
		t.Fatalf("Case D: direct mode proxy = (%v, %v), want (nil, nil)", got, err)
	}
}
