package netproxy

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

// proxyServer is a local HTTP proxy that answers every request it carries itself, and records
// the hosts it was asked for and the credentials it was handed.
type proxyServer struct {
	server *httptest.Server
	mu     sync.Mutex
	hosts  []string
	auth   []string
	status int
}

func newProxyServer(t *testing.T, status int) *proxyServer {
	t.Helper()
	p := &proxyServer{status: status}
	p.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		p.hosts = append(p.hosts, r.Host)
		p.auth = append(p.auth, r.Header.Get("Proxy-Authorization"))
		p.mu.Unlock()
		if p.status/100 == 3 {
			w.Header().Set("Location", "http://elsewhere.invalid/")
		}
		w.WriteHeader(p.status)
	}))
	t.Cleanup(p.server.Close)
	return p
}

// policy is a custom policy naming the proxy.
func (p *proxyServer) policy(t *testing.T) core.NetworkProxyPolicy {
	t.Helper()
	host, port, err := net.SplitHostPort(p.server.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	number, _ := strconv.Atoi(port)
	return core.NetworkProxyPolicy{Policy: "custom", ProxyType: "http", Host: host, Port: number, Configured: true}
}

func (p *proxyServer) seen() ([]string, []string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.hosts...), append([]string(nil), p.auth...)
}

func checkContext(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// TestCheckSendsOneRequestThroughTheProxyWithItsAccount checks the connection check: the request
// goes through the policy's server with the account's credentials, a redirect is the answer and
// is not followed, and the policy in force is left alone.
func TestCheckSendsOneRequestThroughTheProxyWithItsAccount(t *testing.T) {
	proxy := newProxyServer(t, http.StatusFound)
	policy := proxy.policy(t)
	policy.Username, policy.Password = "ada", "secret"

	status, elapsed, err := Check(checkContext(t), policy, "http://lithe-check.invalid/")
	// A loopback request can complete within a single Windows clock tick.
	if err != nil || status != http.StatusFound || elapsed < 0 {
		t.Fatalf("check = %d after %v, %v", status, elapsed, err)
	}
	hosts, auth := proxy.seen()
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada:secret"))
	if len(hosts) != 1 || hosts[0] != "lithe-check.invalid" || auth[0] != want {
		t.Fatalf("the proxy carried %q with credentials %q", hosts, auth)
	}
	if current.Load() != nil {
		t.Fatal("the check replaced the policy in force")
	}
}

// TestCheckGoesDirectToAnExcludedHostAndReportsTheCause checks that the check follows the
// policy's exclusions, as the application's requests do, and that a failure is the cause alone,
// without the request it was for.
func TestCheckGoesDirectToAnExcludedHostAndReportsTheCause(t *testing.T) {
	proxy := newProxyServer(t, http.StatusNoContent)
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(direct.Close)
	policy := proxy.policy(t)
	policy.ExclusionRules = []core.NetworkProxyExclusionRule{{Kind: "ip", Value: "127.0.0.1"}}

	if status, _, err := Check(checkContext(t), policy, direct.URL); err != nil || status != http.StatusOK {
		t.Fatalf("the excluded host = %d, %v", status, err)
	}
	if hosts, _ := proxy.seen(); len(hosts) != 0 {
		t.Fatalf("the proxy carried a request for an excluded host: %q", hosts)
	}

	proxy.server.Close()
	_, _, err := Check(checkContext(t), proxy.policy(t), "http://lithe-check.invalid/")
	if err == nil || strings.Contains(err.Error(), "lithe-check.invalid") {
		t.Fatalf("a closed proxy = %v, want the cause without the request", err)
	}
}

// TestBypassesReplaysTheCoreFixture checks that the exclusion rules Core reads from each case's
// entries are the ones the fixture lists, and that Bypasses sends exactly the fixture's hosts
// direct under them.
func TestBypassesReplaysTheCoreFixture(t *testing.T) {
	raw, err := os.ReadFile(contractfixture.CoreFixture("network/proxy-bypass-v1.json"))
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Cases []struct {
			Name              string                           `json:"name"`
			Exclusions        []string                         `json:"exclusions"`
			ExclusionRules    []core.NetworkProxyExclusionRule `json:"exclusionRules"`
			InvalidExclusions []string                         `json:"invalidExclusions"`
			Hosts             map[string]bool                  `json:"hosts"`
		} `json:"cases"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if len(fixture.Cases) == 0 {
		t.Fatal("the fixture has no cases")
	}
	client := core.NewClient()
	for _, c := range fixture.Cases {
		policy, err := client.ProxyPolicy(checkContext(t), core.NetworkProxyRequest{
			Mode: "custom", ProxyType: "http", Host: "proxy.example", Port: 8080, Exclusions: c.Exclusions,
		})
		if err != nil {
			t.Fatalf("%s: %v", c.Name, err)
		}
		if !reflect.DeepEqual(policy.ExclusionRules, c.ExclusionRules) ||
			!reflect.DeepEqual(append([]string{}, policy.InvalidExclusions...), c.InvalidExclusions) {
			t.Fatalf("%s: Core read %+v and %q, want %+v and %q", c.Name,
				policy.ExclusionRules, policy.InvalidExclusions, c.ExclusionRules, c.InvalidExclusions)
		}
		for host, want := range c.Hosts {
			if got := Bypasses(host, policy.ExclusionRules); got != want {
				t.Errorf("%s: Bypasses(%q) = %v, want %v", c.Name, host, got, want)
			}
		}
	}
}

func resetPolicyOnCleanup(t *testing.T) {
	t.Helper()
	prev := current.Load()
	t.Cleanup(func() {
		current.Store(prev)
		if transport, ok := http.DefaultTransport.(*http.Transport); ok {
			transport.CloseIdleConnections()
		}
	})
}

func sameProxyResult(gotURL *url.URL, gotErr error, wantURL *url.URL, wantErr error) bool {
	if (gotErr == nil) != (wantErr == nil) {
		return false
	}
	if gotErr != nil && gotErr.Error() != wantErr.Error() {
		return false
	}
	if gotURL == nil || wantURL == nil {
		return gotURL == nil && wantURL == nil
	}
	return gotURL.String() == wantURL.String()
}

// TestProxyResolvesSystemDirectCustomAndExclusions checks proxyFor across nil/system/direct
// policies, HTTP and SOCKS5 custom proxies, optional credentials, IPv6 brackets, nil URLs,
// and exclusion matching.
func TestProxyResolvesSystemDirectCustomAndExclusions(t *testing.T) {
	resetPolicyOnCleanup(t)

	targetReq, err := http.NewRequest(http.MethodGet, "https://example.invalid/path", nil)
	if err != nil {
		t.Fatal(err)
	}
	envProxy, envErr := http.ProxyFromEnvironment(targetReq)
	for _, tc := range []struct {
		name   string
		policy *core.NetworkProxyPolicy
	}{
		{name: "nil policy", policy: nil},
		{name: "empty policy", policy: &core.NetworkProxyPolicy{}},
		{name: "system policy", policy: &core.NetworkProxyPolicy{Policy: "system", Host: "ignored.invalid", Port: 8080}},
	} {
		got, err := proxyFor(tc.policy, targetReq)
		if !sameProxyResult(got, err, envProxy, envErr) {
			t.Fatalf("%s: proxyFor = (%v, %v), want (%v, %v)", tc.name, got, err, envProxy, envErr)
		}
	}

	if got, err := proxyFor(&core.NetworkProxyPolicy{Policy: "direct", Host: "ignored.invalid", Port: 8080}, targetReq); got != nil || err != nil {
		t.Fatalf("direct policy = (%v, %v), want (nil, nil)", got, err)
	}
	if got, err := proxyFor(&core.NetworkProxyPolicy{Policy: "custom", Host: "proxy.invalid", Port: 8080}, &http.Request{}); got != nil || err != nil {
		t.Fatalf("nil URL request = (%v, %v), want (nil, nil)", got, err)
	}

	for _, tc := range []struct {
		name   string
		policy core.NetworkProxyPolicy
		target string
		want   string
	}{
		{
			name:   "http without auth",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "http", Host: "proxy.invalid", Port: 8080},
			target: "https://service.invalid/",
			want:   "http://proxy.invalid:8080",
		},
		{
			name:   "http username only",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "http", Host: "proxy.invalid", Port: 8080, Username: "ada"},
			target: "https://service.invalid/",
			want:   "http://ada@proxy.invalid:8080",
		},
		{
			name:   "http username and password",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "http", Host: "proxy.invalid", Port: 8080, Username: "ada", Password: "secret"},
			target: "https://service.invalid/",
			want:   "http://ada:secret@proxy.invalid:8080",
		},
		{
			name:   "http ipv6 host",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "http", Host: "::1", Port: 8080},
			target: "https://service.invalid/",
			want:   "http://[::1]:8080",
		},
		{
			name:   "socks5 without auth",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "socks5", Host: "proxy.invalid", Port: 1080},
			target: "https://service.invalid/",
			want:   "socks5://proxy.invalid:1080",
		},
		{
			name:   "socks5 with auth",
			policy: core.NetworkProxyPolicy{Policy: "custom", ProxyType: "socks5", Host: "proxy.invalid", Port: 1080, Username: "ada", Password: "secret"},
			target: "https://service.invalid/",
			want:   "socks5://ada:secret@proxy.invalid:1080",
		},
		{
			name: "excluded suffix bypasses custom proxy",
			policy: core.NetworkProxyPolicy{
				Policy:         "custom",
				ProxyType:      "http",
				Host:           "proxy.invalid",
				Port:           8080,
				ExclusionRules: []core.NetworkProxyExclusionRule{{Kind: "suffix", Value: "internal.invalid"}},
			},
			target: "https://api.internal.invalid/v1",
			want:   "",
		},
	} {
		req, err := http.NewRequest(http.MethodGet, tc.target, nil)
		if err != nil {
			t.Fatal(err)
		}
		got, err := proxyFor(&tc.policy, req)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", tc.name, err)
		}
		if tc.want == "" {
			if got != nil {
				t.Fatalf("%s: got %v, want direct (nil)", tc.name, got)
			}
			continue
		}
		if got == nil || got.String() != tc.want {
			t.Fatalf("%s: got %v, want %q", tc.name, got, tc.want)
		}
	}
}

// TestSetCopiesPolicyAndInstallRoutesDefaultTransport verifies that Set copies the policy,
// Install wires http.DefaultTransport idempotently, and switching to direct stops sending
// requests through the previously active proxy.
func TestSetCopiesPolicyAndInstallRoutesDefaultTransport(t *testing.T) {
	resetPolicyOnCleanup(t)
	Install()
	Install()

	proxy := newProxyServer(t, http.StatusAccepted)
	var directHits sync.Mutex
	var directCount int
	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		directHits.Lock()
		directCount++
		directHits.Unlock()
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(direct.Close)

	policy := proxy.policy(t)
	policy.Username, policy.Password = "ada", "secret"
	Set(policy)
	policy.Host = "mutated.invalid"
	policy.Password = "mutated"

	probeReq, err := http.NewRequest(http.MethodGet, "http://lithe-routed.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	gotURL, err := Proxy(probeReq)
	if err != nil || gotURL == nil || gotURL.Host == "mutated.invalid:0" || gotURL.User.String() != "ada:secret" {
		t.Fatalf("Proxy after mutating caller policy = (%v, %v), want copied policy with ada:secret", gotURL, err)
	}

	req, err := http.NewRequestWithContext(checkContext(t), http.MethodGet, "http://lithe-routed.invalid/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("DefaultClient through installed proxy failed: %v", err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", resp.StatusCode, http.StatusAccepted)
	}
	hosts, auth := proxy.seen()
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("ada:secret"))
	if len(hosts) != 1 || hosts[0] != "lithe-routed.invalid" || auth[0] != wantAuth {
		t.Fatalf("proxy saw %q with auth %q", hosts, auth)
	}

	Set(core.NetworkProxyPolicy{Policy: "direct"})
	directReq, err := http.NewRequestWithContext(checkContext(t), http.MethodGet, direct.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	directResp, err := http.DefaultClient.Do(directReq)
	if err != nil {
		t.Fatalf("DefaultClient after switching to direct failed: %v", err)
	}
	_ = directResp.Body.Close()
	if directResp.StatusCode != http.StatusOK {
		t.Fatalf("direct status = %d, want 200", directResp.StatusCode)
	}
	directHits.Lock()
	gotDirect := directCount
	directHits.Unlock()
	if gotDirect != 1 {
		t.Fatalf("direct hits = %d, want 1", gotDirect)
	}
	if hosts, _ := proxy.seen(); len(hosts) != 1 {
		t.Fatalf("proxy carried an extra request after switching to direct: %q", hosts)
	}
}

// TestCheckHandlesInvalidTargetDirectPolicyAndCancelledContext verifies Check's failure
// and direct paths with bounded contexts.
func TestCheckHandlesInvalidTargetDirectPolicyAndCancelledContext(t *testing.T) {
	if _, _, err := Check(checkContext(t), core.NetworkProxyPolicy{Policy: "direct"}, "://bad-url"); err == nil {
		t.Fatal("invalid target URL succeeded")
	}

	direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("Check method = %q, want HEAD", r.Method)
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(direct.Close)
	status, _, err := Check(checkContext(t), core.NetworkProxyPolicy{Policy: "direct"}, direct.URL)
	if err != nil || status != http.StatusOK {
		t.Fatalf("direct Check = (%d, %v), want (200, nil)", status, err)
	}

	proxy := newProxyServer(t, http.StatusNoContent)
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := Check(cancelledCtx, proxy.policy(t), "http://lithe-check.invalid/"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled Check error = %v, want context.Canceled", err)
	}
}
