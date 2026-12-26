package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func texts(page core.ChatPage) string {
	var out []string
	for _, it := range page.Items {
		out = append(out, string(it.Kind)+": "+it.Text)
	}
	return strings.Join(out, "\n")
}

func fakeBackend(t *testing.T, home string) *LiveBackend {
	t.Helper()
	b := New(Config{
		DiscoverOptions: transcript.DiscoverOptions{HomeDir: home},
		PollInterval:    20 * time.Millisecond,
		KeyGroupPause:   30 * time.Millisecond,
		SettleDelay:     50 * time.Millisecond,
		DriverFactory: func(ctx context.Context, id string, spec core.LaunchSpec) (pty.Driver, error) {
			cfg := pty.LaunchConfigFromSpec(id, spec)
			cfg.Binary = os.Args[0]
			cfg.Env = append(cfg.Env, "HERDR_FAKE_CLI="+string(spec.Agent), "HERDR_FAKE_HOME="+home)
			return pty.Start(ctx, cfg)
		},
	})
	if err := b.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

func TestResumeFailureIsToldInChat(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude", "projects", "-gone")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","uuid":"u1","timestamp":"2026-12-25T10:00:00Z","cwd":"/no/such/folder","message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "gone-1.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	b := fakeBackend(t, home)
	id := b.Sessions()[0].ID
	if err := b.SendMessage(context.Background(), id, "still there?"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the reason in the chat", func() bool {
		return strings.Contains(texts(b.ChatPage(id, 0)), "notice: Not sent. Its folder /no/such/folder no longer exists.")
	})
	if s, _ := b.Session(id); s.Connecting || s.Status != core.StatusIdle {
		t.Fatalf("session left as %+v", s)
	}
}

// A session another Claude process is running must not be opened a second time.
func TestSessionRunningElsewhereIsReadOnly(t *testing.T) {
	// Exercise JSON path escaping even on hosts with slash separators.
	home := filepath.Join(t.TempDir(), `chat\logs`)
	dir := filepath.Join(home, ".claude", "projects", "-x")
	sessions := filepath.Join(home, ".claude", "sessions")
	for _, d := range []string{dir, sessions} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cwd, err := json.Marshal(home)
	if err != nil {
		t.Fatal(err)
	}
	line := `{"type":"user","uuid":"u1","timestamp":"2026-12-25T10:00:00Z","cwd":` + string(cwd) + `,"message":{"role":"user","content":"hi"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "busy-1.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	reg := filepath.Join(sessions, "1.json")
	if err := os.WriteFile(reg, fmt.Appendf(nil, `{"pid":%d,"sessionId":"busy-1","status":"busy"}`, os.Getpid()), 0o644); err != nil {
		t.Fatal(err)
	}
	b := New(Config{DiscoverOptions: transcript.DiscoverOptions{HomeDir: home}})
	defer b.Close()
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	s := b.Sessions()[0]
	if !s.External || s.Status != core.StatusWorking {
		t.Fatalf("external %v status %q, want a working session of another process", s.External, s.Status)
	}
	if err := b.SendMessage(context.Background(), s.ID, "hello"); err != ErrRunningElsewhere {
		t.Fatalf("SendMessage = %v, want ErrRunningElsewhere", err)
	}
	if got := texts(b.ChatPage(s.ID, 0)); got != "user: hi" {
		t.Fatalf("chat = %q, want only the original message", got)
	}

	if err := os.Remove(reg); err != nil {
		t.Fatal(err)
	}
	if err := b.DiscoverNow(); err != nil {
		t.Fatal(err)
	}
	if s, _ = b.Session(s.ID); s.External || s.Status != core.StatusDone {
		t.Fatalf("after it ended: external %v status %q", s.External, s.Status)
	}
}
