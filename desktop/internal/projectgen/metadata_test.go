package projectgen

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReadOptionsUsesOnlyTheChosenServiceAndLimitsTheBody(t *testing.T) {
	const accept = "application/vnd.example+json"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Accept") != accept || r.Header.Get("Cookie") != "" {
			t.Error("unexpected request")
		}
		switch r.URL.Path {
		case "/catalog/":
			_, _ = w.Write([]byte(`{"name":"demo"}`))
		case "/oversize":
			_, _ = w.Write([]byte(strings.Repeat(" ", (512<<10)+1) + "{}"))
		case "/redirect":
			http.Redirect(w, r, "/catalog/", http.StatusFound)
		case "/malformed":
			_, _ = w.Write([]byte("not an object"))
		default:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	ctx := context.Background()
	data, err := ReadOptions(ctx, server.URL+"/catalog/", accept)
	if err != nil || string(data) != `{"name":"demo"}` {
		t.Fatalf("catalog = %s, %v", data, err)
	}
	for _, address := range []string{"http://example.invalid", "https://user@example.invalid", server.URL + "/oversize", server.URL + "/redirect", server.URL + "/malformed", server.URL + "/failed", server.URL + "/catalog/?value=1"} {
		if _, err := ReadOptions(ctx, address, accept); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := ReadOptions(cancelled, server.URL+"/catalog/", accept); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled read = %v", err)
	}
}
