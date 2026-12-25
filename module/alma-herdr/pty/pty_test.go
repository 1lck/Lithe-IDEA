package pty

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
)

func TestLaunchPresetsAllFiveAgents(t *testing.T) {
	agents := SupportedAgents()
	if len(agents) != 5 {
		t.Fatalf("SupportedAgents() len = %d, want 5", len(agents))
	}

	falseVal := false
	cases := []struct {
		cfg      LaunchConfig
		wantBin  string
		wantArgs []string
	}{
		{
			cfg: LaunchConfig{
				Agent:           core.AgentClaude,
				Model:           "claude-opus-4-6",
				PermissionMode:  "bypass",
				ResumeSessionID: "sess-1",
				Args:            []string{"--verbose"},
				InheritEnv:      &falseVal,
			},
			wantBin:  "claude",
			wantArgs: []string{"--resume", "sess-1", "--model", "claude-opus-4-6", "--dangerously-skip-permissions", "--verbose"},
		},
		{
			cfg: LaunchConfig{
				Agent:           core.AgentCodex,
				Model:           "gpt-5.4",
				PermissionMode:  "bypass",
				ResumeSessionID: "codex-42",
				InheritEnv:      &falseVal,
			},
			wantBin:  "codex",
			wantArgs: []string{"resume", "codex-42", "--model", "gpt-5.4", "--dangerously-bypass-approvals-and-sandbox"},
		},
		{
			cfg: LaunchConfig{
				Agent:          core.AgentAgy,
				Model:          "gemini-4-neon",
				PermissionMode: "bypass",
				InheritEnv:     &falseVal,
			},
			wantBin:  "agy",
			wantArgs: []string{"--model", "gemini-4-neon", "--dangerously-skip-permissions"},
		},
		{
			cfg: LaunchConfig{
				Agent:          core.AgentClaude,
				Effort:         "high",
				PermissionMode: "auto",
				SessionID:      "0b0c",
				InheritEnv:     &falseVal,
			},
			wantBin:  "claude",
			wantArgs: []string{"--session-id", "0b0c", "--effort", "high", "--permission-mode", "auto"},
		},
		{
			cfg: LaunchConfig{
				Agent:           core.AgentPi,
				Model:           "claude-sonnet-4-6",
				ResumeSessionID: "pi-abc",
				InheritEnv:      &falseVal,
			},
			wantBin:  "pi",
			wantArgs: []string{"--session", "pi-abc", "--model", "claude-sonnet-4-6"},
		},
		{
			cfg: LaunchConfig{
				Agent:           core.AgentOmp,
				Model:           "anthropic/claude-opus-4-6",
				ResumeSessionID: "omp-99",
				InheritEnv:      &falseVal,
			},
			wantBin:  "omp",
			wantArgs: []string{"--session", "omp-99", "--model", "anthropic/claude-opus-4-6"},
		},
	}

	for _, tc := range cases {
		p, ok := PresetFor(tc.cfg.Agent)
		if !ok || p.Binary == "" {
			t.Fatalf("missing preset for %q", tc.cfg.Agent)
		}
		bin, args, env := BuildCommand(tc.cfg)
		if bin != tc.wantBin {
			t.Errorf("agent %s binary = %q, want %q", tc.cfg.Agent, bin, tc.wantBin)
		}
		if !slices.Equal(args, tc.wantArgs) {
			t.Errorf("agent %s args = %v, want %v", tc.cfg.Agent, args, tc.wantArgs)
		}
		if !slices.Contains(env, "TERM=xterm-256color") {
			t.Errorf("agent %s env missing TERM=xterm-256color: %v", tc.cfg.Agent, env)
		}
	}
}

func TestChildEnvLeavesOutHostSession(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "outer")
	t.Setenv("HERDR_PANE_ID", "p1")
	t.Setenv("CLAUDE_CONFIG_DIR", "/cfg")
	_, _, env := BuildCommand(LaunchConfig{Agent: core.AgentClaude})
	for _, kv := range env {
		if strings.HasPrefix(kv, "CLAUDE_CODE_SESSION_ID=") || strings.HasPrefix(kv, "HERDR_") {
			t.Errorf("child inherits %s", kv)
		}
	}
	if !slices.Contains(env, "CLAUDE_CONFIG_DIR=/cfg") {
		t.Error("the user's own settings must be kept")
	}
}

func TestMockPTYAndManager(t *testing.T) {
	mgr := NewManager()
	mock := NewMockPTY(core.AgentClaude, 80, 24)
	mgr.Register("pane-1", mock)

	d, ok := mgr.Get("pane-1")
	if !ok || d.Agent() != core.AgentClaude {
		t.Fatalf("manager Get failed: ok=%v", ok)
	}

	mock.SetScreen("─────────────\n Bash command\n │ make test\nDo you want to proceed?\n❯ 1. Yes\n  2. No")
	if !strings.Contains(mock.PlainText(), "Do you want to proceed?") {
		t.Fatalf("unexpected plain text: %q", mock.PlainText())
	}

	if err := mock.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	if err := mock.SendKeyGroups([][]string{{"alt+j"}, {"2"}, {"esc"}}, 0); err != nil {
		t.Fatal(err)
	}
	if err := mock.StopTurn(); err != nil {
		t.Fatal(err)
	}
	if err := mock.Resize(100, 30); err != nil {
		t.Fatal(err)
	}

	sent := mock.Sent()
	if len(sent) != 6 {
		t.Fatalf("sent count = %d, want 6: %+v", len(sent), sent)
	}
	if sent[0].Kind != MockInputText || sent[0].Text != "hello" {
		t.Fatalf("sent[0] = %+v", sent[0])
	}
	if sent[1].Kind != MockInputKeys || !slices.Equal(sent[1].Keys, []string{"alt+j"}) {
		t.Fatalf("sent[1] = %+v", sent[1])
	}
	if sent[4].Kind != MockInputStopTurn || !slices.Equal(sent[4].Keys, []string{"esc"}) {
		t.Fatalf("sent[4] = %+v", sent[4])
	}
	if sent[5].Kind != MockInputResize || sent[5].Cols != 100 || sent[5].Rows != 30 {
		t.Fatalf("sent[5] = %+v", sent[5])
	}

	if err := mgr.CloseAll(); err != nil {
		t.Fatal(err)
	}
	if mock.Alive() {
		t.Fatal("expected mock to be closed")
	}
	if err := mock.SendKeys("enter"); err != ErrClosed {
		t.Fatalf("SendKeys after Close = %v, want ErrClosed", err)
	}
}

func TestLiveUnixPTYSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	sess, err := Start(ctx, LaunchConfig{
		Agent:  core.AgentClaude,
		Binary: "/bin/sh",
		Args:   []string{"-c", `printf '\033]2;test-pane\007hello-from-pty\r\n'; read line; printf "got:%s\r\n" "$line"`},
		Cols:   80,
		Rows:   24,
	})
	if err != nil {
		// Sandboxed CI environments sometimes forbid /dev/ptmx allocation.
		t.Skipf("live PTY unavailable in this environment: %v", err)
	}
	defer func() { _ = sess.Close() }()

	// Wait until initial output arrives on screen.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(sess.PlainText(), "hello-from-pty") {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !strings.Contains(sess.PlainText(), "hello-from-pty") {
		t.Fatalf("expected initial output, got %q", sess.PlainText())
	}

	if err := sess.SendText("ping"); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendKeys("enter"); err != nil {
		t.Fatal(err)
	}

	select {
	case <-sess.Exited():
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for PTY child exit")
	}
	if !strings.Contains(sess.PlainText(), "got:ping") {
		t.Fatalf("expected echoed reply, got %q", sess.PlainText())
	}
}

func TestTerminalSnapshotConversionAndLaunchSpec(t *testing.T) {
	mock := NewMockPTY(core.AgentAgy, 20, 4).WithID("pane-agy-1")
	mock.SetScreen("\x1b[1;38;2;123;167;145m中A\x1b[0m")

	snap := mock.Snapshot()
	if mock.ID() != "pane-agy-1" {
		t.Fatalf("ID = %q", mock.ID())
	}
	if snap.Cols != 20 || snap.Rows != 4 || len(snap.Cells) != 4 {
		t.Fatalf("dims = %dx%d cells=%d", snap.Cols, snap.Rows, len(snap.Cells))
	}
	c0 := snap.Cells[0][0]
	c1 := snap.Cells[0][1]
	c2 := snap.Cells[0][2]
	if c0.Rune != '中' || c0.Width != 2 || !c0.Bold {
		t.Fatalf("cell 0 = %+v", c0)
	}
	r, g, b, ok := core.DecodeCellRGB(c0.FG)
	if !ok || r != 123 || g != 167 || b != 145 {
		t.Fatalf("cell 0 FG = (%d,%d,%d,%v)", r, g, b, ok)
	}
	if c1.Width != 0 || c2.Rune != 'A' || c2.Width != 1 {
		t.Fatalf("cells 1..2 = %+v, %+v", c1, c2)
	}
	if !strings.HasPrefix(snap.PlainText(), "中A") {
		t.Fatalf("PlainText = %q", snap.PlainText())
	}

	cfg := LaunchConfigFromSpec("s1", core.LaunchSpec{
		Agent:          core.AgentCodex,
		Cwd:            "/tmp/repo",
		Model:          "gpt-5.4",
		PermissionMode: core.PermissionBypass,
		Cols:           100,
		Rows:           30,
	})
	if cfg.ID != "s1" || cfg.Agent != core.AgentCodex || cfg.Cwd != "/tmp/repo" || cfg.Cols != 100 || cfg.Rows != 30 {
		t.Fatalf("LaunchConfigFromSpec = %+v", cfg)
	}
}
