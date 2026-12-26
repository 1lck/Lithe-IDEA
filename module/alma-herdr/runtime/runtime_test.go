package runtime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/prompt"
	"alma-herdr/pty"
	"alma-herdr/transcript"
)

func fixturePath(t *testing.T, rel string) string {
	t.Helper()
	p := filepath.Join("..", "transcript", "testdata", rel)
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("missing transcript fixture %s: %v", p, err)
	}
	return p
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLiveBackend_AllFiveAgentsEndToEnd(t *testing.T) {
	type agentCase struct {
		agent        core.AgentKind
		fixture      string
		promptScreen string
		answer       core.PromptAnswer
		wantKeys     [][]string
		wantWorking  string
		wantSugg     string
	}

	cases := []agentCase{
		{
			agent:   core.AgentClaude,
			fixture: "claude_session.jsonl",
			promptScreen: strings.Join([]string{
				"────────────────────────────────────────────────────────────",
				" Bash command                                       1 of 2",
				" │ go test -race ./...",
				"Do you want to proceed?",
				"❯ 1. Yes",
				"  2. No",
				"Esc to cancel",
			}, "\n"),
			answer:      core.PromptAnswer{OptionIndex: 0},
			wantKeys:    [][]string{{"1"}},
			wantWorking: "✶ Running tests (12s · 4.2k tokens · esc to interrupt)\n────────────────────────────\n❯ ",
			wantSugg:    "────────────────────────────\n❯ \x1b[2mship the release notes\x1b[0m\n────────────────────────────",
		},
		{
			agent:   core.AgentCodex,
			fixture: "codex_session.jsonl",
			promptScreen: strings.Join([]string{
				"$ git status && go vet ./...",
				"Would you like to run the following command?",
				"› 1. Yes, proceed",
				"  2. No",
				"Press enter to confirm or esc to cancel",
			}, "\n"),
			answer:      core.PromptAnswer{OptionIndex: 0},
			wantKeys:    [][]string{{"1"}},
			wantWorking: "• Applying patch (25s • esc to interrupt)\n› ",
		},
		{
			agent:   core.AgentAgy,
			fixture: filepath.Join("agy", "transcript.jsonl"),
			promptScreen: strings.Join([]string{
				"┃ self needs approval for Bash",
				"┃ ──────────────────────────────",
				"┃ ● Bash(rm -rf dist)",
				"┃ ctrl+k approve · alt+j manage",
				"──────────────────────────────────",
				"> ",
			}, "\n"),
			answer:      core.PromptAnswer{OptionIndex: 1},
			wantKeys:    [][]string{{"alt+j"}, {"2"}, {"esc"}},
			wantWorking: "⠋ Analyzing workspace (9s · esc to cancel)\n> ",
		},
		{
			agent:   core.AgentPi,
			fixture: "pi_session.jsonl",
			promptScreen: strings.Join([]string{
				"────────────────────────────────────────",
				"Allow tool write_file?",
				"❯ Allow once",
				"  Deny",
				"Enter to confirm · Esc to cancel",
			}, "\n"),
			answer:      core.PromptAnswer{OptionIndex: 1},
			wantKeys:    [][]string{{"down", "enter"}},
			wantWorking: "⠋ Thinking... (14s · esc to cancel)\n> ",
		},
		{
			agent:   core.AgentOmp,
			fixture: "omp_session.jsonl",
			promptScreen: strings.Join([]string{
				"╭─ Allow tool: bash ─────────────────────────────────────────╮",
				"│ Command: go test ./...                                     │",
				"│ ❯ Approve                                                  │",
				"│   Deny                                                     │",
				"├────────────────────────────────────────────────────────────┤",
				"│ ↑/↓ choose · ⏎ select · ⌃⏎/⌃Q approve · ⎋ deny             │",
				"╰────────────────────────────────────────────────────────────╯",
			}, "\n"),
			answer:      core.PromptAnswer{OptionIndex: 0},
			wantKeys:    [][]string{{"enter"}},
			wantWorking: "⎋ Refactoring backend\n π > ◕ high > …/alma-herdr > ⑂ main\n╰─ ",
		},
	}

	b := New(Config{KeyGroupPause: 0})
	defer func() { _ = b.Close() }()

	var evMu sync.Mutex
	var events []core.SnapshotEvent
	unsub := b.Subscribe(func(ev core.SnapshotEvent) {
		evMu.Lock()
		events = append(events, ev)
		evMu.Unlock()
	})
	defer unsub()

	ctx := context.Background()
	for _, tc := range cases {
		mock := pty.NewMockPTY(tc.agent, 100, 30)
		mock.SetScreen(tc.promptScreen)

		sess, err := b.AttachSession(core.Session{
			ID:    "sess-" + string(tc.agent),
			Agent: tc.agent,
			Cwd:   "/Users/dev/alma-herdr",
		}, mock, fixturePath(t, tc.fixture))
		if err != nil {
			t.Fatalf("AttachSession(%s): %v", tc.agent, err)
		}

		// Transcript loaded from fixture
		page := b.ChatPage(sess.ID, 50)
		if len(page.Items) == 0 {
			t.Fatalf("agent %s expected parsed transcript items, got 0", tc.agent)
		}

		// Prompt scraped -> session StatusBlocked
		if sess.Status != core.StatusBlocked || sess.PendingPrompt == nil {
			t.Fatalf("agent %s status=%q prompt=%+v, want blocked + prompt", tc.agent, sess.Status, sess.PendingPrompt)
		}

		// Safe confirm-before-send dispatches exact keys
		if err := b.AnswerPrompt(ctx, sess.ID, tc.answer); err != nil {
			t.Fatalf("agent %s AnswerPrompt: %v", tc.agent, err)
		}
		sent := mock.Sent()
		if len(sent) != len(tc.wantKeys) {
			t.Fatalf("agent %s sent %d batches, want %d: %+v", tc.agent, len(sent), len(tc.wantKeys), sent)
		}
		for i, want := range tc.wantKeys {
			if !slices.Equal(sent[i].Keys, want) {
				t.Fatalf("agent %s batch[%d] = %v, want %v", tc.agent, i, sent[i].Keys, want)
			}
		}

		// Transition screen to working -> StatusWorking + StatusLine
		mock.SetScreen(tc.wantWorking)
		b.PollOnce()
		got, _ := b.Session(sess.ID)
		if got.Status != core.StatusWorking || !got.StatusLine.Working || got.StatusLine.Text == "" {
			t.Fatalf("agent %s working state = %q statusLine=%+v", tc.agent, got.Status, got.StatusLine)
		}

		// Transition to idle suggestion (Claude) -> StatusDone + Suggestion
		if tc.wantSugg != "" {
			mock.SetScreen(tc.wantSugg)
			b.PollOnce()
			got, _ = b.Session(sess.ID)
			if got.Status != core.StatusDone || got.Suggestion != "ship the release notes" {
				t.Fatalf("claude done/suggestion = %q / %q", got.Status, got.Suggestion)
			}
		}

		// StopTurn sends Esc
		mock.ClearSent()
		if err := b.StopTurn(ctx, sess.ID); err != nil {
			t.Fatalf("agent %s StopTurn: %v", tc.agent, err)
		}
		if sent := mock.Sent(); len(sent) != 1 || sent[0].Kind != pty.MockInputStopTurn {
			t.Fatalf("agent %s StopTurn sent = %+v", tc.agent, sent)
		}
	}

	if len(b.Sessions()) != 5 {
		t.Fatalf("expected 5 sessions, got %d", len(b.Sessions()))
	}
	if len(b.Workspaces()) == 0 {
		t.Fatal("expected workspace grouping for /Users/dev/alma-herdr")
	}
	evMu.Lock()
	nEvents := len(events)
	evMu.Unlock()
	if nEvents == 0 {
		t.Fatal("expected SnapshotEvents to be emitted to subscribers")
	}
}

func TestLiveBackend_DiscoverWorkspacesAndIncrementalTail(t *testing.T) {
	tmpHome := t.TempDir()
	projDir := filepath.Join(tmpHome, "repo-alpha")
	if err := os.MkdirAll(filepath.Join(projDir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Place a Claude fixture in the standard discovery layout under tmpHome.
	claudeDir := filepath.Join(tmpHome, ".claude", "projects", "-tmp-repo-alpha")
	claudeFile := filepath.Join(claudeDir, "sess-alpha.jsonl")
	copyFile(t, fixturePath(t, "claude_session.jsonl"), claudeFile)

	// Place an agy fixture under tmpHome/.gemini/antigravity-cli/brain/<id>/.system_generated/logs/
	agyDir := filepath.Join(tmpHome, ".gemini", "antigravity-cli", "brain", "conv-agy-1", ".system_generated", "logs")
	copyFile(t, fixturePath(t, filepath.Join("agy", "transcript.jsonl")), filepath.Join(agyDir, "transcript.jsonl"))
	copyFile(t, fixturePath(t, filepath.Join("agy", "transcript_full.jsonl")), filepath.Join(agyDir, "transcript_full.jsonl"))

	b := New(Config{
		DiscoverOptions: transcript.DiscoverOptions{
			HomeDir:         tmpHome,
			ClaudeConfigDir: filepath.Join(tmpHome, ".claude"),
			AgyDataDir:      filepath.Join(tmpHome, ".gemini", "antigravity-cli"),
		},
		InitialPageLimit: 4,
	})
	defer func() { _ = b.Close() }()

	if err := b.DiscoverNow(); err != nil {
		t.Fatalf("DiscoverNow: %v", err)
	}
	sessions := b.Sessions()
	if len(sessions) < 2 {
		t.Fatalf("expected >=2 discovered sessions (claude + agy), got %d", len(sessions))
	}

	var claudeSessID string
	for _, s := range sessions {
		if s.Agent == core.AgentClaude {
			claudeSessID = s.ID
		}
	}
	if claudeSessID == "" {
		t.Fatal("expected discovered claude session")
	}

	// Verify LoadOlder paging when InitialPageLimit was small.
	firstPage := b.ChatPage(claudeSessID, 4)
	if len(firstPage.Items) == 0 {
		t.Fatal("expected items in first page")
	}
	if firstPage.HasOlder {
		older := b.LoadOlder(claudeSessID, firstPage.Start, 4)
		if len(older.Items) == 0 {
			t.Fatal("expected older items from LoadOlder")
		}
	}

	// Append a new user JSONL message to the transcript file and verify Tail picks it up.
	beforeTotal := b.ChatPage(claudeSessID, 100).Total
	f, err := os.OpenFile(claudeFile, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(`{"type":"user","uuid":"u-tail-1","timestamp":"2026-12-25T12:00:00Z","message":{"role":"user","content":"tail verification ping"}}` + "\n")
	_ = f.Close()
	if err != nil {
		t.Fatal(err)
	}

	b.PollOnce()
	afterPage := b.ChatPage(claudeSessID, 100)
	if afterPage.Total <= beforeTotal {
		t.Fatalf("expected tailed item to increase total (%d -> %d)", beforeTotal, afterPage.Total)
	}
	last := afterPage.Items[len(afterPage.Items)-1]
	if last.Kind != core.ItemUser || last.Text != "tail verification ping" {
		t.Fatalf("last tailed item = %+v", last)
	}
}

func TestLiveBackend_CreateSessionSendAndSafePromptRejection(t *testing.T) {
	const idleScreen = "────────────\n❯ \n────────────\n  ? for shortcuts"
	var createdMock *pty.MockPTY
	var lastSpec core.LaunchSpec
	b := New(Config{
		KeyGroupPause: 0,
		DriverFactory: func(_ context.Context, id string, spec core.LaunchSpec) (pty.Driver, error) {
			lastSpec = spec
			createdMock = pty.NewMockPTY(spec.Agent, spec.Cols, spec.Rows).WithID(id)
			return createdMock, nil
		},
	})
	defer func() { _ = b.Close() }()

	ctx := context.Background()
	sess, err := b.CreateSession(ctx, core.LaunchSpec{
		Agent:          core.AgentClaude,
		Cwd:            "/Users/dev/project-x",
		Title:          "Fix prompt guard",
		Model:          "claude-opus-4-6",
		PermissionMode: core.PermissionAsk,
		InitialPrompt:  "Please run go test",
	})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if createdMock == nil || sess.Status != core.StatusWorking {
		t.Fatalf("session = %+v mock=%v", sess, createdMock)
	}
	// The CLI shows nothing yet, so the message waits.
	if sent := createdMock.Sent(); len(sent) != 0 {
		t.Fatalf("typed into a CLI that is not up: %+v", sent)
	}
	if page := b.ChatPage(sess.ID, 0); len(page.Items) != 1 || !page.Items[0].Queued {
		t.Fatalf("waiting message not shown: %+v", page.Items)
	}
	// A trust dialog comes first: still nothing is typed.
	createdMock.SetScreen("Trust this folder?\n ❯ No, exit\n   Yes, I trust this folder\n enter to confirm · esc to cancel")
	b.PollOnce()
	if got, _ := b.Session(sess.ID); len(createdMock.Sent()) != 0 || got.PendingPrompt == nil {
		t.Fatalf("sent = %+v prompt = %+v, want none sent and the dialog shown", createdMock.Sent(), got.PendingPrompt)
	}
	createdMock.SetScreen(idleScreen)
	b.PollOnce()
	if sent := createdMock.Sent(); len(sent) != 2 || sent[0].Text != "Please run go test" || !slices.Equal(sent[1].Keys, []string{"enter"}) {
		t.Fatalf("initial prompt sent = %+v", sent)
	}
	if page := b.ChatPage(sess.ID, 0); len(page.Items) != 1 || page.Items[0].Queued {
		t.Fatalf("sent message still waiting: %+v", page.Items)
	}

	if err := b.ResizeTerminal(sess.ID, 140, 42); err != nil {
		t.Fatal(err)
	}
	if snap := b.Terminal(sess.ID); snap.Cols != 140 || snap.Rows != 42 {
		t.Fatalf("resized snapshot = %dx%d", snap.Cols, snap.Rows)
	}

	// The permission mode is a launch flag: not while it works, and then with a restart.
	if err := b.SetPermissionMode(ctx, sess.ID, core.PermissionBypass); !errors.Is(err, ErrTurnRunning) {
		t.Fatalf("SetPermissionMode while working = %v, want ErrTurnRunning", err)
	}
	createdMock.SetScreen("✶ Testing… (3s · esc to interrupt)\n" + idleScreen)
	b.PollOnce()
	createdMock.SetScreen(idleScreen)
	b.PollOnce()
	if got, _ := b.Session(sess.ID); got.Status != core.StatusDone || !got.Unread {
		t.Fatalf("after the turn: status %q unread %v, want done and unread", got.Status, got.Unread)
	}
	before := createdMock
	if err := b.SetPermissionMode(ctx, sess.ID, core.PermissionBypass); err != nil {
		t.Fatal(err)
	}
	if before.Alive() || createdMock == before || lastSpec.PermissionMode != core.PermissionBypass || lastSpec.Model != "claude-opus-4-6" {
		t.Fatalf("not restarted with the new mode: spec %+v", lastSpec)
	}
	// The model and the effort are commands of the CLI: it goes on running.
	createdMock.SetScreen(idleScreen)
	b.PollOnce()
	before = createdMock
	before.ClearSent()
	if err := b.SetModel(ctx, sess.ID, "sonnet", "high"); err != nil {
		t.Fatal(err)
	}
	got, _ := b.Session(sess.ID)
	if createdMock != before || !before.Alive() || got.PermissionMode != core.PermissionBypass ||
		got.Settings.Model != "sonnet" || got.Settings.Effort != "high" || got.Status == core.StatusWorking {
		t.Fatalf("session settings %+v, restarted %v", got, createdMock != before)
	}
	var typed []string
	for _, s := range before.Sent() {
		typed = append(typed, s.Text+strings.Join(s.Keys, "+"))
	}
	if want := []string{"/model sonnet", "enter", "/effort high", "enter"}; !slices.Equal(typed, want) {
		t.Fatalf("typed %q, want %q", typed, want)
	}
	if page := b.ChatPage(sess.ID, 0); len(page.Items) != 1 {
		t.Fatalf("a setting is shown as a message: %+v", page.Items)
	}
	if err := b.SetModel(ctx, sess.ID, "two words", ""); err == nil {
		t.Fatal("a model that is not one word was typed")
	}

	// Screen shows command A; poll surfaces it, then screen silently flips to command B
	// before user clicks Approve -> AnswerPrompt MUST return prompt.ErrPromptChanged!
	createdMock.ClearSent()
	createdMock.SetScreen(strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command                              1 of 2",
		" │ go test ./...",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n"))
	b.PollOnce()

	createdMock.SetScreen(strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command                              2 of 2",
		" │ rm -rf /tmp/danger",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n"))

	err = b.AnswerPrompt(ctx, sess.ID, core.PromptAnswer{OptionIndex: 0})
	if !errors.Is(err, prompt.ErrPromptChanged) {
		t.Fatalf("expected ErrPromptChanged when command flipped, got %v", err)
	}
	if len(createdMock.Sent()) != 0 {
		t.Fatalf("expected zero keys dispatched after mismatch, got %+v", createdMock.Sent())
	}

	// Closing the mock PTY transitions session to StatusDisconnected on next poll.
	_ = createdMock.Close()
	b.PollOnce()
	got, _ = b.Session(sess.ID)
	if got.Status != core.StatusDisconnected || got.BlockedKind != core.BlockedDisconnected {
		t.Fatalf("expected disconnected status after PTY exit, got %q / %q", got.Status, got.BlockedKind)
	}
}

func TestLiveBackend_BackgroundPollLoopCleanShutdown(t *testing.T) {
	tmpHome := t.TempDir()
	b := New(Config{
		PollInterval: 20 * time.Millisecond,
		DiscoverOptions: transcript.DiscoverOptions{
			HomeDir:         tmpHome,
			ClaudeConfigDir: filepath.Join(tmpHome, ".claude"),
			CodexHome:       filepath.Join(tmpHome, ".codex"),
			AgyDataDir:      filepath.Join(tmpHome, ".gemini", "antigravity-cli"),
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if err := b.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestLiveBackend_AlignPromptFromPendingTranscriptToolCall(t *testing.T) {
	tmpDir := t.TempDir()
	jsonl := filepath.Join(tmpDir, "claude_pending.jsonl")
	fullCmd := "cd ~/alma-herdr && go test -race -count=1 ./core/... ./prompt/... ./pty/... ./runtime/..."
	line := `{"type":"assistant","uuid":"a1","timestamp":"2026-12-25T12:00:00Z","message":{"role":"assistant","content":[{"type":"tool_use","id":"tu-1","name":"Bash","input":{"command":"` + fullCmd + `","description":"Run full test suite"}}]}}` + "\n"
	if err := os.WriteFile(jsonl, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}

	mock := pty.NewMockPTY(core.AgentClaude, 80, 24)
	mock.SetScreen(strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command",
		" │ cd ~/alma-herdr && go test -race -count=1 ./...",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n"))

	b := New(Config{KeyGroupPause: 0})
	defer func() { _ = b.Close() }()

	sess, err := b.AttachSession(core.Session{
		ID:    "align-1",
		Agent: core.AgentClaude,
		Cwd:   "/Users/dev/alma-herdr",
	}, mock, jsonl)
	if err != nil {
		t.Fatalf("AttachSession: %v", err)
	}
	if sess.PendingPrompt == nil || sess.PendingPrompt.Context == nil || sess.PendingPrompt.Context.Command == nil {
		t.Fatalf("expected aligned prompt context, got %+v", sess.PendingPrompt)
	}
	if *sess.PendingPrompt.Context.Command != fullCmd || !sess.PendingPrompt.Context.FromCall {
		t.Fatalf("expected full aligned command %q (FromCall=true), got %q (FromCall=%v)", fullCmd, *sess.PendingPrompt.Context.Command, sess.PendingPrompt.Context.FromCall)
	}

	// Confirm-before-send accepts the aligned prompt cleanly.
	if err := b.AnswerPrompt(context.Background(), sess.ID, core.PromptAnswer{OptionIndex: 0}); err != nil {
		t.Fatalf("AnswerPrompt on aligned prompt: %v", err)
	}
	if sent := mock.Sent(); len(sent) != 1 || !slices.Equal(sent[0].Keys, []string{"1"}) {
		t.Fatalf("sent = %+v, want [1]", sent)
	}
}
