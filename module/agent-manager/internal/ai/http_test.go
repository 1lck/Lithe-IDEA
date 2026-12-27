package ai

import (
	"context"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHeadersFollowTheProviderAuthentication(t *testing.T) {
	for _, test := range []struct {
		protocol, authentication string
		want                     map[string]string
	}{
		{protocolAnthropic, "apiKey", map[string]string{"x-api-key": "secret", "anthropic-version": "2023-06-01"}},
		{protocolAnthropic, "bearer", map[string]string{"Authorization": "Bearer secret", "anthropic-version": "2023-06-01"}},
		{protocolResponses, "bearer", map[string]string{"Authorization": "Bearer secret"}},
	} {
		test.want["Content-Type"] = "application/json"
		if got := headers(test.protocol, test.authentication, "secret"); !maps.Equal(got, test.want) {
			t.Errorf("%s %s = %v", test.protocol, test.authentication, got)
		}
	}
}

func TestPostBoundsTheAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			_, _ = io.WriteString(w, strings.Repeat("x", responseLimit+1))
		case "/redirect":
			http.Redirect(w, r, "/ok", http.StatusFound)
		case "/error":
			http.Error(w, "echoed secret body", http.StatusUnauthorized)
		default:
			_, _ = io.WriteString(w, `{"ok":true}`)
		}
	}))
	defer server.Close()
	send := func(ctx context.Context, path string) (string, error) {
		data, err := post(ctx, testProvider, HTTPRequest{URL: server.URL + path, Body: []byte(`{}`)})
		return string(data), err
	}
	ctx := testContext(t)
	if data, err := send(ctx, "/ok"); err != nil || data != `{"ok":true}` {
		t.Fatalf("ok = %q %v", data, err)
	}
	if _, err := send(ctx, "/big"); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("big = %v", err)
	}
	var status *HTTPError
	if _, err := send(ctx, "/redirect"); !errors.As(err, &status) || status.Status != http.StatusFound {
		t.Fatalf("redirect was followed or hidden: %v", err)
	}
	if _, err := send(ctx, "/error"); !errors.As(err, &status) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := send(cancelled, "/ok"); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled = %v", err)
	}
}
