//go:build !windows

package loginenv

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

const loginEnvHelperVar = "LITHE_LOGINENV_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(loginEnvHelperVar) {
	case "path":
		fmt.Print(marker + "PATH=/login/bin\x00" + marker)
		os.Exit(0)
	case "cold":
		fmt.Print(marker + "PATH=/login/bin\x00LITHE_LOGIN_SECRET=super-secret-value-42\x00" + marker)
		os.Exit(0)
	case "fresh":
		fmt.Print(marker + "PATH=/fresh/bin\x00" + marker)
		os.Exit(0)
	case "missing-markers":
		fmt.Println("no-markers")
		os.Exit(1)
	case "sleep":
		// Block until killed by the process-group timeout in captureLoginEnvironment.
		sig := make(chan os.Signal, 1)
		signal.Notify(sig, os.Interrupt)
		<-sig
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// installFakeLoginShell symlinks the compiled test binary under dir/name so captureLoginEnvironment
// executes TestMain deterministically without macOS shebang/interactive-shell startup jitter.
func installFakeLoginShell(t *testing.T, dir, name, mode string) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil || exe == "" {
		exe = os.Args[0]
	}
	shell := filepath.Join(dir, name)
	if err := os.Symlink(exe, shell); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	t.Setenv(loginEnvHelperVar, mode)
}

func TestColdStartAppliesPathBeforeCacheUpdate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv(SkipVariable, "")
	t.Setenv("PATH", "/inherited/bin")
	installFakeLoginShell(t, dir, "shell", "path")
	mu.Lock()
	oldCaptured, oldActivated := captured, activated
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		captured, activated = oldCaptured, oldActivated
		mu.Unlock()
	})

	update := Activate()
	if got := os.Getenv("PATH"); got != "/login/bin:/inherited/bin" {
		t.Fatalf("PATH immediately after Activate = %q", got)
	}
	cache := cachePath()
	if _, err := os.Stat(cache); !os.IsNotExist(err) {
		t.Fatalf("expected no cache before update, got %v", err)
	}
	if update == nil {
		t.Fatal("cold start did not return a cache update")
	}
	if err := update(); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(cache); err != nil || string(got) != "/login/bin\n" {
		t.Fatalf("cached PATH after update = %q, %v", got, err)
	}
}

func TestWriteCachePreservesAnotherWritersStagedPath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "login-path")
	// A second instance has finished writing its PATH but has not renamed it yet.
	staged := path + ".tmp"
	if err := os.WriteFile(staged, []byte("/other/bin\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeCache(path, "/current/bin"); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != "/current/bin\n" {
		t.Fatalf("published PATH = %q, %v", got, err)
	}
	got, err = os.ReadFile(staged)
	if err != nil || string(got) != "/other/bin\n" {
		t.Fatalf("other writer's staged PATH = %q, %v", got, err)
	}
}

func TestFailedCacheReplacementReturnsErrorAndCleansUpStaging(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "login-path")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeCache(path, "/current/bin"); err == nil {
		t.Fatal("replaced a directory with a PATH cache")
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != "login-path" || !entries[0].IsDir() {
		t.Fatalf("unexpected files after failed replacement: %v, %v", entries, err)
	}
}

type recordedEnvEvent struct {
	level  core.LogLevel
	event  string
	op     string
	fields map[string]any
}

type envLogRecorder struct {
	mu      sync.Mutex
	records []recordedEnvEvent
}

func (r *envLogRecorder) Emit(level core.LogLevel, event, op string, fields map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.records = append(r.records, recordedEnvEvent{
		level:  level,
		event:  event,
		op:     op,
		fields: maps.Clone(fields),
	})
}

func (r *envLogRecorder) snapshot() []recordedEnvEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]recordedEnvEvent(nil), r.records...)
}

func encodeLoginEnvRecords(t *testing.T, records []recordedEnvEvent) []string {
	t.Helper()
	events := make([]core.LogEvent, len(records))
	for i, rec := range records {
		events[i] = core.LogEvent{
			Ts:     "2026-12-10T12:00:00.000Z",
			Level:  rec.level,
			Seq:    uint64(i + 1),
			Event:  rec.event,
			Op:     rec.op,
			Fields: rec.fields,
		}
	}
	batch, err := core.NewClient().EncodeLogBatch(context.Background(), core.LogBatch{
		Events:          events,
		ValidateCatalog: true,
	})
	if err != nil {
		t.Fatalf("EncodeLogBatch: %v", err)
	}
	lines := make([]string, len(batch.Results))
	for i, res := range batch.Results {
		if res.Error != nil {
			t.Fatalf("kernel rejected %s (%s) with %v: %+v", records[i].event, records[i].level, records[i].fields, res.Error)
		}
		lines[i] = res.Line
	}
	return lines
}

func saveLoginEnvGlobals(t *testing.T) {
	t.Helper()
	mu.Lock()
	oldCaptured, oldActivated := captured, activated
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		captured, activated = oldCaptured, oldActivated
		mu.Unlock()
	})
}

func TestActivateWithLoggerColdStartEmitsStartupSpanWithoutEnvValues(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv(SkipVariable, "")
	t.Setenv("PATH", "/inherited/bin")
	installFakeLoginShell(t, dir, "zsh", "cold")
	const secretKey = "LITHE_LOGIN_SECRET"
	const secretVal = "super-secret-value-42"
	saveLoginEnvGlobals(t)

	buffered := &core.BufferedLogEmitter{}
	update := ActivateWithLogger(buffered)
	if update == nil {
		t.Fatal("cold start did not return a cache update")
	}
	recorder := &envLogRecorder{}
	buffered.Attach(recorder)

	records := recorder.snapshot()
	if len(records) != 2 {
		t.Fatalf("got %d records, want 2: %+v", len(records), records)
	}
	if records[0].level != core.LevelDebug || records[0].event != "app.shell.environment.started" ||
		records[0].fields["shell"] != "zsh" || records[0].fields["source"] != sourceStartup {
		t.Fatalf("started record = %+v", records[0])
	}
	if records[1].level != core.LevelInfo || records[1].event != "app.shell.environment.finished" ||
		records[1].fields["shell"] != "zsh" || records[1].fields["source"] != sourceStartup ||
		records[1].fields["variables"] != 2 {
		t.Fatalf("finished record = %+v", records[1])
	}
	if _, ok := records[1].fields["duration_ms"].(uint64); !ok {
		t.Fatalf("duration_ms = %T (%v), want uint64", records[1].fields["duration_ms"], records[1].fields["duration_ms"])
	}
	lines := encodeLoginEnvRecords(t, records)
	for _, line := range lines {
		if strings.Contains(line, secretKey) || strings.Contains(line, secretVal) {
			t.Fatalf("secret leaked into encoded log line: %s", line)
		}
	}
	for _, rec := range records {
		for k, v := range rec.fields {
			if strings.Contains(k, secretKey) || strings.Contains(strings.ToLower(k), "secret") ||
				strings.Contains(strings.ToLower(stringifyField(v)), "secret") {
				t.Fatalf("secret leaked into emitted field %s=%v", k, v)
			}
		}
	}
}

func stringifyField(v any) string {
	s, _ := v.(string)
	return s
}

func TestActivateWithLoggerWarmStartEmitsRefreshSpanOnBackgroundUpdate(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv(SkipVariable, "")
	t.Setenv("PATH", "/inherited/bin")
	installFakeLoginShell(t, dir, "bash", "fresh")
	if err := writeCache(cachePath(), "/cached/bin"); err != nil {
		t.Fatal(err)
	}
	saveLoginEnvGlobals(t)

	recorder := &envLogRecorder{}
	update := ActivateWithLogger(recorder)
	if update == nil {
		t.Fatal("warm start did not return a refresh func")
	}
	if got := os.Getenv("PATH"); got != "/cached/bin:/inherited/bin" {
		t.Fatalf("PATH immediately after warm start = %q", got)
	}
	if got := recorder.snapshot(); len(got) != 0 {
		t.Fatalf("warm start synchronously emitted %+v, want 0 records before refresh", got)
	}
	if err := update(); err != nil {
		t.Fatalf("refresh update: %v", err)
	}
	records := recorder.snapshot()
	if len(records) != 2 {
		t.Fatalf("got %d records after refresh, want 2: %+v", len(records), records)
	}
	if records[0].event != "app.shell.environment.started" || records[0].fields["source"] != sourceRefresh ||
		records[1].event != "app.shell.environment.finished" || records[1].fields["source"] != sourceRefresh ||
		records[1].fields["shell"] != "bash" || records[1].fields["variables"] != 1 {
		t.Fatalf("refresh records = %+v", records)
	}
	encodeLoginEnvRecords(t, records)
}

func TestCaptureLoginEnvironmentEmitsWarnFailedOnFailureTimeoutAndSanitizesShell(t *testing.T) {
	t.Run("missing markers", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv(SkipVariable, "")
		installFakeLoginShell(t, dir, "my shell (test)", "missing-markers")
		recorder := &envLogRecorder{}
		if got := captureLoginEnvironment(context.Background(), recorder, sourceManual, 5*time.Second); got != nil {
			t.Fatalf("got %v, want nil when markers missing", got)
		}
		records := recorder.snapshot()
		if len(records) != 2 {
			t.Fatalf("got %d records, want 2: %+v", len(records), records)
		}
		if records[0].fields["shell"] != "my-shell-test" {
			t.Fatalf("sanitized shell = %v, want my-shell-test", records[0].fields["shell"])
		}
		if records[1].level != core.LevelWarn || records[1].event != "app.shell.environment.failed" ||
			records[1].fields["variables"] != nil || records[1].fields["error"] == "" {
			t.Fatalf("failed record = %+v", records[1])
		}
		encodeLoginEnvRecords(t, records)
	})

	t.Run("timeout kills process group", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv(SkipVariable, "")
		installFakeLoginShell(t, dir, "slowsh", "sleep")
		recorder := &envLogRecorder{}
		if got := captureLoginEnvironment(context.Background(), recorder, sourceStartup, 150*time.Millisecond); got != nil {
			t.Fatalf("got %v, want nil on timeout", got)
		}
		records := recorder.snapshot()
		if len(records) != 2 {
			t.Fatalf("got %d records, want 2: %+v", len(records), records)
		}
		if records[1].level != core.LevelWarn || records[1].event != "app.shell.environment.failed" ||
			records[1].fields["variables"] != nil {
			t.Fatalf("timeout failed record = %+v", records[1])
		}
		encodeLoginEnvRecords(t, records)
	})
}
