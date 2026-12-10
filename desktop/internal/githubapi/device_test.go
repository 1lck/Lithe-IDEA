package githubapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

type transitionStep struct {
	request  core.DeviceTransitionRequest
	response core.DeviceTransition
}

// fastCoreTransitioner forwards every step to the real pinned Rust Core, feeds deterministic
// monotonic elapsed times, records Core's planned transition, and zeros WaitMilliseconds so tests
// exercise Core's state machine without wall-clock sleeps.
type fastCoreTransitioner struct {
	core        *core.Client
	mu          sync.Mutex
	elapsedMS   uint64
	transitions []transitionStep
}

func (f *fastCoreTransitioner) GitHubDeviceTransition(ctx context.Context, req core.DeviceTransitionRequest) (core.DeviceTransition, error) {
	f.mu.Lock()
	req.ElapsedMilliseconds = f.elapsedMS
	f.mu.Unlock()

	step, err := f.core.GitHubDeviceTransition(ctx, req)
	if err != nil {
		return core.DeviceTransition{}, err
	}

	f.mu.Lock()
	f.transitions = append(f.transitions, transitionStep{request: req, response: step})
	if step.Action == "wait" {
		f.elapsedMS += step.WaitMilliseconds
	}
	f.mu.Unlock()

	if step.Action == "wait" {
		step.WaitMilliseconds = 0
	}
	return step, nil
}

type stubTransitioner struct {
	fn func(context.Context, core.DeviceTransitionRequest) (core.DeviceTransition, error)
}

func (s *stubTransitioner) GitHubDeviceTransition(ctx context.Context, req core.DeviceTransitionRequest) (core.DeviceTransition, error) {
	return s.fn(ctx, req)
}

type stubPlanner struct {
	plan      func(context.Context, core.GitHubRequest) (core.GitHubPlan, error)
	normalize func(context.Context, string, *string, int, string) (json.RawMessage, error)
}

func (s *stubPlanner) GitHubRequestPlan(ctx context.Context, req core.GitHubRequest) (core.GitHubPlan, error) {
	return s.plan(ctx, req)
}

func (s *stubPlanner) GitHubNormalizeResponse(ctx context.Context, operation string, tagPrefix *string, status int, body string) (json.RawMessage, error) {
	return s.normalize(ctx, operation, tagPrefix, status, body)
}

func TestStartDevicePlansWebRequestAndParsesCode(t *testing.T) {
	type capturedRequest struct {
		method string
		path   string
		accept string
		apiVer string
		ua     string
		ct     string
		auth   string
		body   map[string]string
	}
	var captured capturedRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body map[string]string
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("unmarshal body: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		captured = capturedRequest{
			method: r.Method,
			path:   r.URL.Path,
			accept: r.Header.Get("Accept"),
			apiVer: r.Header.Get("X-GitHub-Api-Version"),
			ua:     r.Header.Get("User-Agent"),
			ct:     r.Header.Get("Content-Type"),
			auth:   r.Header.Get("Authorization"),
			body:   body,
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"device_code":"dev-42","user_code":"WXYZ-1234","verification_uri":"https://github.com/login/device","expires_in":900,"interval":5}`))
	}))
	defer srv.Close()

	client := New(core.NewClient())
	client.webURL = srv.URL
	client.apiURL = "http://127.0.0.1:0"

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	code, err := client.StartDevice(ctx, "client-fixture")
	if err != nil {
		t.Fatalf("StartDevice: %v", err)
	}
	wantCode := DeviceCode{
		DeviceCode:      "dev-42",
		UserCode:        "WXYZ-1234",
		VerificationURI: "https://github.com/login/device",
		ExpiresIn:       900,
		Interval:        5,
	}
	if code != wantCode {
		t.Fatalf("DeviceCode = %+v, want %+v", code, wantCode)
	}
	if captured.method != http.MethodPost || captured.path != "/login/device/code" {
		t.Fatalf("request = %s %s, want POST /login/device/code", captured.method, captured.path)
	}
	if captured.accept != "application/vnd.github+json" || captured.apiVer != "2022-11-28" || captured.ua != "Lithe" || captured.ct != "application/json" {
		t.Fatalf("unexpected headers: %+v", captured)
	}
	if captured.auth != "" {
		t.Fatalf("unauthenticated deviceCode sent Authorization header %q", captured.auth)
	}
	if want := map[string]string{"client_id": "client-fixture", "scope": "repo read:user"}; !reflect.DeepEqual(captured.body, want) {
		t.Fatalf("body = %v, want %v", captured.body, want)
	}

	t.Run("doesNotFollowRedirect", func(t *testing.T) {
		redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/redirected", http.StatusFound)
		}))
		defer redirectSrv.Close()

		c := New(core.NewClient())
		c.webURL = redirectSrv.URL
		if _, err := c.StartDevice(ctx, "client-fixture"); err == nil {
			t.Fatal("StartDevice followed HTTP 302 redirect instead of failing")
		}
	})

	t.Run("rejectsInvalidOrEmptyDeviceCode", func(t *testing.T) {
		okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{}`))
		}))
		defer okSrv.Close()
		for _, payload := range []string{`not-json`, `{"user_code":"ABCD-EFGH"}`, `{"device_code":""}`} {
			c := New(&stubPlanner{
				plan: func(context.Context, core.GitHubRequest) (core.GitHubPlan, error) {
					return core.GitHubPlan{Host: "web", Method: http.MethodPost, Path: "/login/device/code"}, nil
				},
				normalize: func(context.Context, string, *string, int, string) (json.RawMessage, error) {
					return json.RawMessage(payload), nil
				},
			})
			c.webURL = okSrv.URL
			if _, err := c.StartDevice(ctx, "client-fixture"); err == nil {
				t.Fatalf("StartDevice accepted malformed normalized payload %s", payload)
			}
		}
	})
}

func TestAwaitDevicePollsPendingSlowDownAndAuthorizes(t *testing.T) {
	var (
		mu       sync.Mutex
		requests []map[string]string
		auths    []string
	)
	responses := []string{
		`{"error":"authorization_pending"}`,
		`{"error":"slow_down","interval":10}`,
		`{"access_token":"gho_fixture_token","token_type":"bearer","scope":"repo read:user"}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/login/oauth/access_token" {
			t.Errorf("unexpected token request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read token request: %v", err)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		var body map[string]string
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("unmarshal token request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mu.Lock()
		idx := len(requests)
		requests = append(requests, body)
		auths = append(auths, r.Header.Get("Authorization"))
		mu.Unlock()
		if idx >= len(responses) {
			t.Errorf("received unexpected poll #%d", idx+1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responses[idx]))
	}))
	defer srv.Close()

	coreClient := core.NewClient()
	client := New(coreClient)
	client.webURL = srv.URL
	transitions := &fastCoreTransitioner{core: coreClient}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	waitingCalls := 0
	token, err := client.AwaitDevice(ctx, transitions, "client-fixture", DeviceCode{
		DeviceCode: "dev-99",
		ExpiresIn:  120,
		Interval:   5,
	}, time.Now(), func() {
		waitingCalls++
	})
	if err != nil {
		t.Fatalf("AwaitDevice: %v", err)
	}
	if token != "gho_fixture_token" {
		t.Fatalf("token = %q, want %q", token, "gho_fixture_token")
	}
	if waitingCalls != 3 {
		t.Fatalf("waiting callback called %d times, want 3", waitingCalls)
	}
	if len(requests) != 3 {
		t.Fatalf("token endpoint polled %d times, want 3", len(requests))
	}
	wantBody := map[string]string{
		"client_id":   "client-fixture",
		"device_code": "dev-99",
		"grant_type":  "urn:ietf:params:oauth:grant-type:device_code",
	}
	for i, req := range requests {
		if !reflect.DeepEqual(req, wantBody) {
			t.Fatalf("poll #%d body = %v, want %v", i+1, req, wantBody)
		}
		if auths[i] != "" {
			t.Fatalf("poll #%d unexpectedly sent Authorization header %q", i+1, auths[i])
		}
	}

	wantTransitions := []struct {
		event    string
		action   string
		interval uint64
		waitMS   uint64
	}{
		{event: "start", action: "wait", interval: 5, waitMS: 5000},
		{event: "tick", action: "poll", interval: 5, waitMS: 0},
		{event: "pending", action: "wait", interval: 5, waitMS: 5000},
		{event: "tick", action: "poll", interval: 5, waitMS: 0},
		{event: "slowDown", action: "wait", interval: 15, waitMS: 15000},
		{event: "tick", action: "poll", interval: 15, waitMS: 0},
		{event: "authorized", action: "authorize", interval: 15, waitMS: 0},
	}
	if len(transitions.transitions) != len(wantTransitions) {
		t.Fatalf("recorded %d transitions, want %d: %+v", len(transitions.transitions), len(wantTransitions), transitions.transitions)
	}
	for i, want := range wantTransitions {
		got := transitions.transitions[i]
		if got.request.Event != want.event || got.response.Action != want.action || got.response.IntervalSeconds != want.interval || got.response.WaitMilliseconds != want.waitMS {
			t.Fatalf("transition[%d] = req(%+v) resp(%+v), want event=%q action=%q interval=%d waitMS=%d",
				i, got.request, got.response, want.event, want.action, want.interval, want.waitMS)
		}
	}
}

func TestAwaitDeviceHandlesTerminalOutcomesAndMalformedResponses(t *testing.T) {
	newPollOnceServer := func(t *testing.T, body string) (*Client, *fastCoreTransitioner, *int) {
		t.Helper()
		calls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
		t.Cleanup(srv.Close)
		coreClient := core.NewClient()
		c := New(coreClient)
		c.webURL = srv.URL
		return c, &fastCoreTransitioner{core: coreClient}, &calls
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	code := DeviceCode{DeviceCode: "dev-1", ExpiresIn: 120, Interval: 5}

	t.Run("serverExpired", func(t *testing.T) {
		c, tr, calls := newPollOnceServer(t, `{"error":"expired_token"}`)
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if !errors.Is(err, ErrDeviceExpired) || *calls != 1 {
			t.Fatalf("err=%v calls=%d, want ErrDeviceExpired after 1 poll", err, *calls)
		}
	})

	t.Run("deadlineExpiredBeforeFirstPoll", func(t *testing.T) {
		polls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			polls++
		}))
		defer srv.Close()

		coreClient := core.NewClient()
		c := New(coreClient)
		c.webURL = srv.URL
		_, err := c.AwaitDevice(ctx, coreClient, "client-fixture", DeviceCode{
			DeviceCode: "dev-expired",
			ExpiresIn:  10,
			Interval:   5,
		}, time.Now().Add(-20*time.Second), nil)
		if !errors.Is(err, ErrDeviceExpired) || polls != 0 {
			t.Fatalf("err=%v polls=%d, want ErrDeviceExpired with 0 HTTP polls", err, polls)
		}
	})

	t.Run("denied", func(t *testing.T) {
		c, tr, calls := newPollOnceServer(t, `{"error":"access_denied"}`)
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if !errors.Is(err, ErrDeviceDenied) || *calls != 1 {
			t.Fatalf("err=%v calls=%d, want ErrDeviceDenied after 1 poll", err, *calls)
		}
	})

	t.Run("failedWithDescription", func(t *testing.T) {
		c, tr, _ := newPollOnceServer(t, `{"error":"bad_verification_code","error_description":"code mismatch"}`)
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if err == nil || !strings.Contains(err.Error(), "code mismatch") {
			t.Fatalf("err=%v, want error containing %q", err, "code mismatch")
		}
	})

	t.Run("failedWithoutDescription", func(t *testing.T) {
		c, tr, _ := newPollOnceServer(t, `{"error":"unsupported_grant_type"}`)
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if err == nil || !strings.Contains(err.Error(), "unsupported_grant_type") {
			t.Fatalf("err=%v, want error containing %q", err, "unsupported_grant_type")
		}
	})

	t.Run("emptyTokenOnAuthorize", func(t *testing.T) {
		c := New(core.NewClient())
		tr := &stubTransitioner{fn: func(context.Context, core.DeviceTransitionRequest) (core.DeviceTransition, error) {
			return core.DeviceTransition{Action: "authorize"}, nil
		}}
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if err == nil || !strings.Contains(err.Error(), "no token") {
			t.Fatalf("err=%v, want missing token error", err)
		}
	})

	t.Run("invalidTokenJSON", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(`{}`))
		}))
		defer srv.Close()
		c := New(&stubPlanner{
			plan: func(context.Context, core.GitHubRequest) (core.GitHubPlan, error) {
				return core.GitHubPlan{Host: "web", Method: http.MethodPost, Path: "/login/oauth/access_token"}, nil
			},
			normalize: func(context.Context, string, *string, int, string) (json.RawMessage, error) {
				return json.RawMessage(`not-json`), nil
			},
		})
		c.webURL = srv.URL
		tr := &stubTransitioner{fn: func(context.Context, core.DeviceTransitionRequest) (core.DeviceTransition, error) {
			return core.DeviceTransition{Action: "poll"}, nil
		}}
		_, err := c.AwaitDevice(ctx, tr, "client-fixture", code, time.Now(), nil)
		if err == nil || !strings.Contains(err.Error(), "invalid device token response") {
			t.Fatalf("err=%v, want invalid device token response", err)
		}
	})
}

func TestAwaitDeviceCancelsDeterministicallyAndNeverLeaksToken(t *testing.T) {
	t.Run("cancelDuringWait", func(t *testing.T) {
		polls := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			polls++
		}))
		defer srv.Close()

		c := New(core.NewClient())
		c.webURL = srv.URL
		tr := &stubTransitioner{fn: func(context.Context, core.DeviceTransitionRequest) (core.DeviceTransition, error) {
			return core.DeviceTransition{Action: "wait", IntervalSeconds: 60, WaitMilliseconds: 60_000}, nil
		}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		enteredWait := make(chan struct{})
		var once sync.Once
		errCh := make(chan error, 1)
		go func() {
			_, err := c.AwaitDevice(ctx, tr, "client-fixture", DeviceCode{DeviceCode: "dev-wait", ExpiresIn: 300, Interval: 60}, time.Now(), func() {
				once.Do(func() { close(enteredWait) })
			})
			errCh <- err
		}()

		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-enteredWait:
		case <-timer.C:
			t.Fatal("timed out waiting for AwaitDevice to enter wait")
		}
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
		case <-timer.C:
			t.Fatal("AwaitDevice did not stop after cancellation during wait")
		}
		if polls != 0 {
			t.Fatalf("polls = %d, want 0", polls)
		}
	})

	t.Run("cancelDuringPoll", func(t *testing.T) {
		polled := make(chan struct{})
		release := make(chan struct{})
		var once sync.Once
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			once.Do(func() { close(polled) })
			select {
			case <-r.Context().Done():
			case <-release:
			}
		}))
		defer srv.Close()
		defer close(release)

		c := New(core.NewClient())
		c.webURL = srv.URL
		tr := &stubTransitioner{fn: func(context.Context, core.DeviceTransitionRequest) (core.DeviceTransition, error) {
			return core.DeviceTransition{Action: "poll"}, nil
		}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		errCh := make(chan error, 1)
		go func() {
			_, err := c.AwaitDevice(ctx, tr, "client-fixture", DeviceCode{DeviceCode: "dev-poll", ExpiresIn: 300, Interval: 5}, time.Now(), nil)
			errCh <- err
		}()

		timer := time.NewTimer(5 * time.Second)
		defer timer.Stop()
		select {
		case <-polled:
		case <-timer.C:
			t.Fatal("timed out waiting for HTTP poll")
		}
		cancel()
		select {
		case err := <-errCh:
			if !errors.Is(err, context.Canceled) {
				t.Fatalf("err = %v, want context.Canceled", err)
			}
		case <-timer.C:
			t.Fatal("AwaitDevice did not stop after cancellation during poll")
		}
	})

	t.Run("currentUserTokenSafetyAndRedaction", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		c := New(core.NewClient())
		if _, err := c.Do(ctx, core.GitHubRequest{Operation: "currentUser"}, ""); !errors.Is(err, ErrNotSignedIn) {
			t.Fatalf("empty token error = %v, want ErrNotSignedIn", err)
		}

		const secretToken = "gho_secret_should_not_appear"
		c.http.Transport = githubRoundTrip(func(*http.Request) (*http.Response, error) {
			return nil, errors.New("dial failure: " + secretToken)
		})
		_, err := c.Do(ctx, core.GitHubRequest{Operation: "currentUser"}, secretToken)
		if err == nil || strings.Contains(err.Error(), secretToken) {
			t.Fatalf("transport error leaked token or was nil: %v", err)
		}
	})
}
