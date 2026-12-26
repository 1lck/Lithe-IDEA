package pty

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

// start runs a script in a terminal: of the shell, or of cmd.exe behind a path
// with a space in it, as npm's commands on Windows can be.
func start(t *testing.T, sh, batch string, args ...string) *Session {
	t.Helper()
	cfg := LaunchConfig{Agent: core.AgentClaude, Binary: "/bin/sh", Args: append([]string{"-c", sh, "sh"}, args...), Cols: 80, Rows: 24}
	if runtime.GOOS == "windows" {
		dir := filepath.Join(t.TempDir(), "with space")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg.Binary, cfg.Args = filepath.Join(dir, "program.cmd"), args
		if err := os.WriteFile(cfg.Binary, []byte("@echo off\r\n"+strings.ReplaceAll(batch, "\n", "\r\n")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Start(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func shows(t *testing.T, s *Session, text string) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !strings.Contains(s.PlainText(), text); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%q is not on the screen:\n%s", text, s.PlainText())
		}
	}
}

func ends(t *testing.T, s *Session) {
	t.Helper()
	select {
	case <-s.Exited():
	case <-time.After(15 * time.Second):
		t.Fatal("the program did not end")
	}
}

func TestProgramInATerminal(t *testing.T) {
	s := start(t,
		`echo "asks $1"; read line; echo "got:$line"; exit 3`,
		"echo asks %*\nset /p line=\necho got:%line%\nexit /b 3\n",
		`effort="very high"`)
	if s.PID() <= 0 || !s.Alive() {
		t.Fatalf("pid %d alive %v", s.PID(), s.Alive())
	}
	// A batch file sees, and hands on, the arguments as they were quoted.
	want := `asks effort="very high"`
	if runtime.GOOS == "windows" {
		want = `asks "effort=\"very high\""`
	}
	shows(t, s, want)
	if err := s.Resize(100, 30); err != nil {
		t.Fatal(err)
	}
	if err := s.SendText("ping"); err != nil {
		t.Fatal(err)
	}
	if err := s.SendKeys("enter"); err != nil {
		t.Fatal(err)
	}
	ends(t, s)
	// All that it printed is there by the time it counts as ended.
	if text := s.PlainText(); !strings.Contains(text, "got:ping") {
		t.Fatalf("no answer on the screen:\n%s", text)
	}
	if err := s.Wait(); err == nil || err.Error() != "exit status 3" {
		t.Fatalf("Wait = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := s.SendText("more"); err != ErrClosed {
		t.Fatalf("SendText after Close = %v", err)
	}
}

func TestCloseEndsAProgramThatStays(t *testing.T) {
	s := start(t,
		`trap '' TERM HUP; echo ready; while :; do sleep 0.1; done`,
		"echo ready\n:again\nping -n 2 127.0.0.1 >nul\ngoto again\n")
	shows(t, s, "ready")
	began := time.Now()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	ends(t, s)
	if took := time.Since(began); took > 10*closeLimit {
		t.Fatalf("Close took %s", took)
	}
}

func TestAProgramThatIsNotThere(t *testing.T) {
	if s, err := Start(context.Background(), LaunchConfig{Agent: core.AgentClaude, Binary: "no-such-program"}); err == nil {
		_ = s.Close()
		t.Fatal("started a program that is not there")
	}
}
