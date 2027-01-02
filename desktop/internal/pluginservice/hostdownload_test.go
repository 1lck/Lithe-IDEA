package pluginservice

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginhost"
)

const downloadContent = "the content of a driver"

// downloadFixture runs downloads of plugin a and reads the events its backend gets.
type downloadFixture struct {
	t         *testing.T
	service   *Service
	workspace WorkspaceContext
	kernel    *notifyKernel
	state     string
}

func newDownloadFixture(t *testing.T) *downloadFixture {
	service, workspace, kernel := workflowService(t, &workflowWindow{})
	state, err := service.contextState("a", workspace)
	if err != nil {
		t.Fatal(err)
	}
	return &downloadFixture{t: t, service: service, workspace: workspace, kernel: kernel, state: state}
}

func (f *downloadFixture) start(params map[string]any) (string, *pluginhost.Failure) {
	f.t.Helper()
	params["context"] = f.workspace.ContextRef
	result, refusal := respond(f.t, f.service, "a", "network/download", string(mustMarshal(params)))
	if refusal != nil {
		return "", refusal
	}
	var created struct{ SubscriptionID string }
	if err := json.Unmarshal(result, &created); err != nil || created.SubscriptionID == "" {
		f.t.Fatalf("download = %s, %v", result, err)
	}
	return created.SubscriptionID, nil
}

// events returns what subscription id reported so far.
func (f *downloadFixture) events(id string) []map[string]any {
	f.kernel.mu.Lock()
	defer f.kernel.mu.Unlock()
	var events []map[string]any
	for _, sent := range f.kernel.sent {
		_, raw, _ := strings.Cut(sent, notifySubscription+" ")
		var notification struct {
			SubscriptionID string
			Event          map[string]any
		}
		if json.Unmarshal([]byte(raw), &notification) == nil && notification.SubscriptionID == id {
			events = append(events, notification.Event)
		}
	}
	return events
}

// finish starts a download and returns its last event, after the subscription ended.
func (f *downloadFixture) finish(params map[string]any) map[string]any {
	f.t.Helper()
	id, refusal := f.start(params)
	if refusal != nil {
		f.t.Fatal(refusal)
	}
	f.awaitEnd()
	events := f.events(id)
	if len(events) == 0 {
		f.t.Fatal("the download ended without an event")
	}
	return events[len(events)-1]
}

func (f *downloadFixture) awaitEnd() {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for resourcesHeldBy(f.service, "session-a") != 0 {
		if time.Now().After(deadline) {
			f.t.Fatal("the download did not end")
		}
		time.Sleep(time.Millisecond)
	}
}

// files lists what the state directory holds, slash-separated.
func (f *downloadFixture) files() []string {
	f.t.Helper()
	var files []string
	err := filepath.WalkDir(f.state, func(path string, entry os.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			relative, _ := filepath.Rel(f.state, path)
			files = append(files, filepath.ToSlash(relative))
		}
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return files
}

func serve(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return server
}

func TestDownloadWritesTheFileAndReportsItsDigest(t *testing.T) {
	f := newDownloadFixture(t)
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Encoding") != "identity" || r.Header.Get("X-Token") != "secret" {
			t.Errorf("headers = %v", r.Header)
		}
		_, _ = w.Write([]byte(downloadContent))
	})
	sum := sha256.Sum256([]byte(downloadContent))
	digest := hex.EncodeToString(sum[:])
	target := filepath.Join(f.state, "drivers", "driver.jar")
	event := f.finish(map[string]any{"url": server.URL, "path": "drivers/driver.jar", "sha256": digest, "headers": map[string]string{"X-Token": "secret"}})
	if event["state"] != "finished" || event["path"] != target || event["sha256"] != digest || event["bytes"] != float64(len(downloadContent)) || event["status"] != float64(200) {
		t.Fatalf("event = %v", event)
	}
	if content, err := os.ReadFile(target); err != nil || string(content) != downloadContent {
		t.Fatalf("file = %q, %v", content, err)
	}
	if files := f.files(); len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
}

func TestAFailedDownloadKeepsTheEarlierFile(t *testing.T) {
	f := newDownloadFixture(t)
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.WriteHeader(http.StatusNotFound)
		case "/broken":
			w.Header().Set("Content-Length", "100")
			_, _ = w.Write([]byte("half"))
		case "/endless":
			// No stated length, so the limit is found while reading.
			w.(http.Flusher).Flush()
			_, _ = w.Write([]byte(downloadContent))
		case "/slow":
			select {
			case <-r.Context().Done():
			case <-time.After(5 * time.Second):
			}
		default:
			_, _ = w.Write([]byte(downloadContent))
		}
	})
	target := filepath.Join(f.state, "driver.jar")
	if err := os.WriteFile(target, []byte("earlier"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, path, code, reason string
		options                  map[string]any
	}{
		{"status", "/missing?token=private", CodeFailed, downloadHTTPStatus, nil},
		{"cut off", "/broken?token=private", CodeFailed, downloadNetwork, nil},
		{"digest", "/file", CodeFailed, downloadChecksumMismatch, map[string]any{"sha256": strings.Repeat("0", 64)}},
		{"stated size", "/file", CodeLimitExceeded, "", map[string]any{"maximumBytes": 5}},
		{"real size", "/endless", CodeLimitExceeded, "", map[string]any{"maximumBytes": 5}},
		{"timeout", "/slow", CodeTimeout, "", map[string]any{"timeoutMilliseconds": 50}},
	} {
		t.Run(c.name, func(t *testing.T) {
			params := map[string]any{"url": server.URL + c.path, "path": "driver.jar"}
			for key, value := range c.options {
				params[key] = value
			}
			event := f.finish(params)
			reason, _ := event["reason"].(string)
			if event["state"] != "failed" || event["code"] != c.code || reason != c.reason || strings.Contains(event["message"].(string), "private") {
				t.Fatalf("event = %v", event)
			}
			if c.reason == downloadHTTPStatus && event["status"] != float64(404) {
				t.Fatalf("event = %v", event)
			}
			if content, _ := os.ReadFile(target); string(content) != "earlier" || len(f.files()) != 1 {
				t.Fatalf("file = %q, files = %v", content, f.files())
			}
		})
	}
}

func TestADownloadStaysInTheStateDirectory(t *testing.T) {
	f := newDownloadFixture(t)
	server := serve(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(downloadContent)) })
	if _, refusal := f.start(map[string]any{"url": server.URL, "path": "../driver.jar"}); refusal == nil || refusal.Code != CodeInvalidParams {
		t.Fatalf("refusal = %+v", refusal)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(f.state, "link")); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	event := f.finish(map[string]any{"url": server.URL, "path": "link/driver.jar"})
	if event["state"] != "failed" || event["code"] != CodeFailed {
		t.Fatalf("event = %v", event)
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Fatalf("the download left the directory: %v, %v", entries, err)
	}
}

func TestDisposingADownloadCancelsItSilently(t *testing.T) {
	f := newDownloadFixture(t)
	started := make(chan struct{}, maxDownloads)
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("half"))
		w.(http.Flusher).Flush()
		started <- struct{}{}
		<-r.Context().Done()
	})
	var ids []string
	for range maxDownloads {
		id, refusal := f.start(map[string]any{"url": server.URL, "path": "driver.jar"})
		if refusal != nil {
			t.Fatal(refusal)
		}
		ids = append(ids, id)
		<-started
	}
	if _, refusal := f.start(map[string]any{"url": server.URL, "path": "driver.jar"}); refusal == nil || refusal.Code != CodeLimitExceeded {
		t.Fatalf("one download too many = %+v", refusal)
	}
	for _, id := range ids {
		if _, refusal := respond(t, f.service, "a", "subscriptions/dispose", `{"subscriptionID":"`+id+`"}`); refusal != nil {
			t.Fatal(refusal)
		}
	}
	deadline := time.Now().Add(10 * time.Second)
	for len(f.files()) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("cancelled downloads left %v", f.files())
		}
		time.Sleep(time.Millisecond)
	}
	for _, id := range ids {
		for _, event := range f.events(id) {
			if event["state"] != "progress" {
				t.Fatalf("a disposed download reported %v", event)
			}
		}
	}
}

func TestADownloadRedirectKeepsSecretsWithTheirOrigin(t *testing.T) {
	f := newDownloadFixture(t)
	other := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Referer") != "" || r.Header.Get("Accept") != "application/zip" {
			t.Errorf("headers at the other origin = %v", r.Header)
		}
		_, _ = w.Write([]byte(downloadContent))
	})
	server := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Token") != "secret" {
			t.Errorf("the first origin lost its header at %s", r.URL.Path)
		}
		switch r.URL.Path {
		case "/start":
			http.Redirect(w, r, "/next?token=private", http.StatusFound)
		case "/next":
			http.Redirect(w, r, other.URL, http.StatusFound)
		default:
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	})
	headers := map[string]string{"X-Token": "secret", "Authorization": "Bearer private", "Accept": "application/zip"}
	if event := f.finish(map[string]any{"url": server.URL + "/start", "path": "a.zip", "headers": headers}); event["state"] != "finished" {
		t.Fatalf("event = %v", event)
	}
	if event := f.finish(map[string]any{"url": server.URL + "/loop", "path": "b.zip", "headers": headers}); event["reason"] != downloadNetwork {
		t.Fatalf("event = %v", event)
	}
	at := func(address string) *http.Request {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Request{URL: u, Header: http.Header{"X-Token": {"secret"}}}
	}
	if err := checkDownloadRedirect(at("http://example.test/"), []*http.Request{at("https://example.test/")}); err != errDownloadInsecure {
		t.Fatalf("a downgrade = %v", err)
	}
	same := at("https://EXAMPLE.test:443/b")
	if err := checkDownloadRedirect(same, []*http.Request{at("https://example.test/a")}); err != nil || same.Header.Get("X-Token") == "" {
		t.Fatalf("the same origin = %v, %v", err, same.Header)
	}
}
