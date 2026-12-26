package buildprovider

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
)

func TestVcsExecutionForwardsNegotiatedReportAndBoundsFields(t *testing.T) {
	var got []VcsExecution
	var errs []error
	client := Attach(nil, pluginbackend.Session{ID: "vcs-1"}, true, WithVcsExecution(func(exec VcsExecution, err error) {
		if err != nil {
			errs = append(errs, err)
			return
		}
		got = append(got, exec)
	}))
	defer client.Close(context.Background())

	client.Observe(core.BackendEvent{
		Type:   "vcsProvider",
		Result: json.RawMessage(`{"vcs":"svn","capabilities":{"status":0}}`),
	})

	// Valid notification with unknown fields ignored and exitCode 0.
	client.Observe(core.BackendEvent{
		Type:    "log",
		Message: VcsExecutionMethod,
		Detail:  `{"command":["svn","status","--xml"],"exitCode":0,"durationMilliseconds":17,"stderr":"","extra":true}`,
	})

	// Negative duration clamped to 0, nil exitCode preserved, oversized multi-byte UTF-8
	// command argument & stderr truncated cleanly at valid rune boundaries, and extra args capped.
	longArg := strings.Repeat("中", 2000)
	longStderr := strings.Repeat("错", 6000) + "\n"
	args := make([]string, 0, vcsExecutionMaxCommandArgs+10)
	args = append(args, "svn", longArg)
	for i := 0; i < vcsExecutionMaxCommandArgs+8; i++ {
		args = append(args, "x")
	}
	payload, err := json.Marshal(map[string]any{
		"command":              args,
		"exitCode":             nil,
		"durationMilliseconds": -25,
		"stderr":               longStderr,
	})
	if err != nil {
		t.Fatal(err)
	}
	client.Observe(core.BackendEvent{
		Type:    "log",
		Message: VcsExecutionMethod,
		Detail:  string(payload),
	})

	if len(errs) != 0 {
		t.Fatalf("unexpected decode errors: %v", errs)
	}
	if len(got) != 2 {
		t.Fatalf("got %d execution events, want 2", len(got))
	}
	if got[0].ExitCode == nil || *got[0].ExitCode != 0 || got[0].DurationMilliseconds != 17 || len(got[0].Command) != 3 {
		t.Fatalf("first execution = %+v", got[0])
	}
	second := got[1]
	if second.ExitCode != nil || second.DurationMilliseconds != 0 {
		t.Fatalf("second exitCode/duration = %v / %d, want nil / 0", second.ExitCode, second.DurationMilliseconds)
	}
	if len(second.Command) != vcsExecutionMaxCommandArgs {
		t.Fatalf("command arg count = %d, want %d", len(second.Command), vcsExecutionMaxCommandArgs)
	}
	if len(second.Command[1]) > vcsExecutionMaxArgBytes || !utf8.ValidString(second.Command[1]) {
		t.Fatalf("truncated command arg len=%d validUTF8=%v", len(second.Command[1]), utf8.ValidString(second.Command[1]))
	}
	if len(second.Stderr) > vcsExecutionMaxStderrBytes || !utf8.ValidString(second.Stderr) {
		t.Fatalf("truncated stderr len=%d validUTF8=%v", len(second.Stderr), utf8.ValidString(second.Stderr))
	}
}

func TestVcsExecutionRejectsInvalidDetailWithoutEchoingPayload(t *testing.T) {
	var errs []error
	var got []VcsExecution
	client := Attach(nil, pluginbackend.Session{ID: "vcs-2"}, true, WithVcsExecution(func(exec VcsExecution, err error) {
		if err != nil {
			errs = append(errs, err)
			return
		}
		got = append(got, exec)
	}))
	defer client.Close(context.Background())

	client.Observe(core.BackendEvent{
		Type:   "vcsProvider",
		Result: json.RawMessage(`{"vcs":"svn","capabilities":{"status":0}}`),
	})

	secret := "secret-token-value"
	cases := []string{
		"",
		"not-json-" + secret,
		`{"command":[],"exitCode":0,"durationMilliseconds":1,"stderr":"` + secret + `"}`,
		`{"command":["   "],"exitCode":1}`,
		`{"command":["svn"],"stderr":"` + strings.Repeat("a", vcsExecutionMaxDetailBytes) + `"}`,
	}
	for _, detail := range cases {
		client.Observe(core.BackendEvent{
			Type:    "log",
			Message: VcsExecutionMethod,
			Detail:  detail,
		})
	}

	if len(got) != 0 {
		t.Fatalf("expected 0 valid events, got %+v", got)
	}
	if len(errs) != len(cases) {
		t.Fatalf("expected %d decode errors, got %d", len(cases), len(errs))
	}
	for i, err := range errs {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("error %d leaked detail payload: %v", i, err)
		}
	}
}

func TestVcsExecutionIgnoresNonVcsClosedAndConcurrentObserve(t *testing.T) {
	var mu sync.Mutex
	var count int
	client := Attach(nil, pluginbackend.Session{ID: "plain-1"}, true, WithVcsExecution(func(VcsExecution, error) {
		mu.Lock()
		count++
		mu.Unlock()
	}))

	// Non-VCS session (no vcsProvider negotiated) must ignore lithe/vcs/execution.
	client.Observe(core.BackendEvent{
		Type:    "log",
		Message: VcsExecutionMethod,
		Detail:  `{"command":["svn","status"],"exitCode":0,"durationMilliseconds":5,"stderr":""}`,
	})
	mu.Lock()
	if count != 0 {
		t.Fatalf("non-VCS session delivered %d execution reports, want 0", count)
	}
	mu.Unlock()

	// Negotiated session delivers reports, then ignores late reports after Close while racing.
	vcsClient := Attach(nil, pluginbackend.Session{ID: "vcs-race"}, true, WithVcsExecution(func(VcsExecution, error) {
		mu.Lock()
		count++
		mu.Unlock()
	}))
	vcsClient.Observe(core.BackendEvent{
		Type:   "vcsProvider",
		Result: json.RawMessage(`{"vcs":"svn","capabilities":{"status":0}}`),
	})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				vcsClient.Observe(core.BackendEvent{
					Type:    "log",
					Message: VcsExecutionMethod,
					Detail:  `{"command":["svn","status"],"exitCode":0,"durationMilliseconds":1,"stderr":""}`,
				})
			}
		}()
	}
	if err := vcsClient.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	wg.Wait()

	mu.Lock()
	beforeLate := count
	mu.Unlock()
	vcsClient.Observe(core.BackendEvent{
		Type:    "log",
		Message: VcsExecutionMethod,
		Detail:  `{"command":["svn","info"],"exitCode":0,"durationMilliseconds":1,"stderr":""}`,
	})
	mu.Lock()
	afterLate := count
	mu.Unlock()
	if afterLate != beforeLate {
		t.Fatalf("closed session delivered late execution event: before=%d after=%d", beforeLate, afterLate)
	}
	_ = client.Close(context.Background())
}
