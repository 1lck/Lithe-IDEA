package agents

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/installedpackagetest"
)

func TestEnsurePricesFileSeedsBundledSnapshotAndRespectsNewerCache(t *testing.T) {
	dir := t.TempDir()
	freshNow := bundledPricesAt.Add(2 * time.Hour)

	path, stale, err := EnsurePricesFile(dir, freshNow)
	if err != nil {
		t.Fatalf("EnsurePricesFile failed: %v", err)
	}
	if stale {
		t.Fatalf("expected seeded snapshot to be fresh at +2h, got stale")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read seeded prices file: %v", err)
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		t.Fatalf("seeded prices file is not valid JSON object: %v", err)
	}
	for _, provider := range []string{"anthropic", "openai", "google", "deepseek"} {
		if _, ok := root[provider]; !ok {
			t.Fatalf("bundled prices snapshot missing provider %q", provider)
		}
	}

	// A newer cached file is preserved and not overwritten by the older bundled copy.
	newerTime := bundledPricesAt.Add(6 * time.Hour)
	customPayload := []byte(`{"custom":{"models":{"m":{"cost":{"input":1,"output":2}}}}}`)
	if err := writePricesAtomically(path, customPayload, newerTime); err != nil {
		t.Fatalf("write newer cache: %v", err)
	}
	path2, stale2, err := EnsurePricesFile(dir, newerTime.Add(time.Hour))
	if err != nil {
		t.Fatalf("second EnsurePricesFile failed: %v", err)
	}
	if path2 != path || stale2 {
		t.Fatalf("got (%q, stale=%v), want (%q, stale=false)", path2, stale2, path)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read preserved cache: %v", err)
	}
	if string(got) != string(customPayload) {
		t.Fatalf("newer cached file was overwritten")
	}

	// Past 24 hours it reports stale without discarding the existing file.
	_, stale3, err := EnsurePricesFile(dir, newerTime.Add(25*time.Hour))
	if err != nil {
		t.Fatalf("stale EnsurePricesFile failed: %v", err)
	}
	if !stale3 {
		t.Fatalf("expected stale=true after 25h")
	}
}

func TestRefreshPricesFileFetchesAtomicallyAndRejectsInvalidJSON(t *testing.T) {
	dir := t.TempDir()
	seedNow := bundledPricesAt.Add(48 * time.Hour)
	path, _, err := EnsurePricesFile(dir, seedNow)
	if err != nil {
		t.Fatalf("seed prices: %v", err)
	}

	var responseStatus int
	var responseBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(responseStatus)
		_, _ = w.Write([]byte(responseBody))
	}))
	defer server.Close()

	prevURL := modelsDevPricesURL
	modelsDevPricesURL = server.URL
	defer func() { modelsDevPricesURL = prevURL }()

	// Invalid HTML response leaves existing file intact.
	responseStatus = http.StatusOK
	responseBody = "<html>blocked</html>"
	if _, updated, err := RefreshPricesFile(context.Background(), dir, server.Client(), seedNow); err == nil || updated {
		t.Fatalf("expected error on HTML body, got updated=%v err=%v", updated, err)
	}
	if raw, err := os.ReadFile(path); err != nil || len(raw) == 0 || raw[0] != '{' {
		t.Fatalf("existing prices file was corrupted after bad refresh")
	}

	// Valid JSON object replaces the file atomically.
	responseStatus = http.StatusOK
	responseBody = `{"openai":{"models":{"gpt-test":{"cost":{"input":2,"output":8}}}}}`
	updatedPath, updated, err := RefreshPricesFile(context.Background(), dir, server.Client(), seedNow)
	if err != nil || !updated || updatedPath != path {
		t.Fatalf("RefreshPricesFile got (%q, %v, %v), want (%q, true, nil)", updatedPath, updated, err, path)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read refreshed prices: %v", err)
	}
	if string(raw) != responseBody {
		t.Fatalf("refreshed body = %q, want %q", string(raw), responseBody)
	}

	// Immediately refreshing again is a no-op while fresh.
	if _, updatedAgain, err := RefreshPricesFile(context.Background(), dir, server.Client(), seedNow.Add(time.Minute)); err != nil || updatedAgain {
		t.Fatalf("expected fresh cache skip, got updated=%v err=%v", updatedAgain, err)
	}
}

func TestPricesCacheLeavesInstalledPackageUnchanged(t *testing.T) {
	if !installedpackagetest.Run(t) {
		return
	}
	base, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	cacheDir := filepath.Join(base, "Lithe", "agent-sessions")
	path, _, err := EnsurePricesFile(cacheDir, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	installedpackagetest.Outside(t, path)
}
