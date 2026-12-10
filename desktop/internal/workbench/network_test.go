package workbench

import (
	"context"
	"encoding/base64"
	"errors"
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
	logger := &treeRecordingLog{}
	h.app.logSink = logger

	password := "s3cr3t"
	h.app.setNetwork(settingswindow.NetworkSettings{
		Mode: "custom", ProxyType: "http", Host: "proxy.example", Port: 8080, Username: "ada",
	}, &password)
	awaitNetwork(t, h)

	var foundError bool
	for _, entry := range h.app.notifications.list {
		if entry.kind == ui.ToastError && strings.Contains(entry.text, "keychain locked") {
			foundError = true
			break
		}
	}
	if !foundError {
		t.Fatalf("expected error notification mentioning keychain locked, got %+v", h.app.notifications.list)
	}
	logger.mu.Lock()
	var foundLog bool
	for _, event := range logger.events {
		if event.Event == operationFailedEvent && event.Fields["operation"] == "network_credentials_save" {
			foundLog = true
			break
		}
	}
	logged := append([]core.LogEvent(nil), logger.events...)
	logger.mu.Unlock()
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
