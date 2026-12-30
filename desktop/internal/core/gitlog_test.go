package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/contractfixture"
)

const historyWaitRef = "refs/heads/test-history-wait-"

// Close stdout before signalling readiness. Only the owner stopping this
// process should end the wait. The HTTP timeout bounds a broken implementation.
func waitAfterHistoryOutput(ref string) int {
	if err := os.Stdout.Close(); err != nil {
		return 2
	}
	client := http.Client{Timeout: 10 * time.Second}
	if response, err := client.Get("http://127.0.0.1:" + strings.TrimPrefix(ref, historyWaitRef)); err == nil {
		response.Body.Close()
	}
	return 1
}

func TestGitHistoryCancellationAfterOutput(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client := NewClient()
	base := testContext(t)
	if err := client.ConfigureCoreEvents(base, true, nil); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := client.ConfigureCoreEvents(base, false, nil); err != nil {
			t.Error(err)
		}
	}()
	for _, want := range []error{context.Canceled, context.DeadlineExceeded} {
		t.Run(want.Error(), func(t *testing.T) {
			op := NewOperation()
			ctx := WithOrigin(WithGitExecutable(base, func() string { return exe }), Origin{Operation: op})
			// Shorten the workbench's 30 s context without sending a Core deadline.
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			var ready atomic.Bool
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ready.Store(true)
				if want == context.Canceled {
					cancel()
				}
				select {
				case <-r.Context().Done():
				case <-base.Done():
				}
			}))
			defer server.Close()
			ref := historyWaitRef + strings.TrimPrefix(server.URL, "http://127.0.0.1:")
			_, err := client.GitHistoryPage(ctx, t.TempDir(), ref, "", 1, 0)
			if !ready.Load() {
				t.Fatalf("helper did not reach EOF before the request ended: %v", err)
			}
			if err != want {
				t.Fatalf("history error = %v, want %v", err, want)
			}
			drain, err := client.DrainCoreEvents(base)
			if err != nil {
				t.Fatal(err)
			}
			var request, command int
			for _, e := range drain.Events {
				if e.Op != op {
					continue
				}
				switch e.Event {
				case "app.core.request.finished":
					if e.Fields["method"] == "git.historyPage" && e.Fields["cancelled"] == true {
						request++
					}
				case "vcs.git.command.traced":
					if e.Fields["cancelled"] == true && e.Fields["close_reason"] == "request_cancelled" {
						command++
					}
				default:
					t.Fatalf("unexpected history event: %+v", e)
				}
			}
			if request != 1 || command != 1 {
				t.Fatalf("cancelled requests = %d, stopped commands = %d", request, command)
			}
		})
	}
}

func TestGitCommitFilesDecodesSharedFixtures(t *testing.T) {
	for _, name := range []string{"commit-files-literal-path-v1", "commit-files-response-v1"} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(contractfixture.CoreFixture("git/" + name + ".json"))
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Cases []struct {
					Name     string
					Expected json.RawMessage
				}
			}
			if err := json.Unmarshal(data, &fixture); err != nil {
				t.Fatal(err)
			}
			if len(fixture.Cases) == 0 {
				t.Fatal("missing commit-file fixture cases")
			}
			for _, tc := range fixture.Cases {
				t.Run(tc.Name, func(t *testing.T) {
					var decoded gitFilesResponse
					if err := json.Unmarshal(tc.Expected, &decoded); err != nil {
						t.Fatal(err)
					}
					encoded, err := json.Marshal(decoded)
					if err != nil {
						t.Fatal(err)
					}

					var got, want any
					if err := json.Unmarshal(encoded, &got); err != nil {
						t.Fatal(err)
					}
					if err := json.Unmarshal(tc.Expected, &want); err != nil {
						t.Fatal(err)
					}
					if !reflect.DeepEqual(got, want) {
						t.Fatalf("commit-file response %s, want %s", encoded, tc.Expected)
					}
				})
			}
		})
	}
}
