package prompt

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"alma-herdr/core"
	"alma-herdr/pty"
)

func TestConfirmAndSend_SafeSubjectGuard(t *testing.T) {
	screenA := strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command                              5 of 16",
		" │ go test -race ./...",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n")
	screenAGrownQueue := strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command                              5 of 19",
		" │ go test -race ./...",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n")
	screenNextQueueItem := strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Bash command                              6 of 16",
		" │ rm -rf ./build",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n")

	seen := ParsePrompt(screenA)
	mock := pty.NewMockPTY(core.AgentClaude, 80, 24)

	// 1. Different queued command must be REJECTED without sending any keys!
	mock.SetScreen(screenNextQueueItem)
	_, err := ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{OptionIndex: 0}, 0)
	if !errors.Is(err, ErrPromptChanged) {
		t.Fatalf("expected ErrPromptChanged for different queued command, got %v", err)
	}
	if len(mock.Sent()) != 0 {
		t.Fatalf("no keys should be sent when prompt changed, got %+v", mock.Sent())
	}

	// 2. Same prompt with total queue growth (5 of 16 -> 5 of 19) is ACCEPTED!
	mock.SetScreen(screenAGrownQueue)
	plan, err := ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{OptionIndex: 0}, 0)
	if err != nil {
		t.Fatalf("expected same ask with queue growth to succeed, got %v", err)
	}
	if len(plan.KeyGroups) != 1 || !slices.Equal(plan.KeyGroups[0], []string{"1"}) {
		t.Fatalf("plan keys = %v, want [[1]]", plan.KeyGroups)
	}
	if sent := mock.Sent(); len(sent) != 1 || !slices.Equal(sent[0].Keys, []string{"1"}) {
		t.Fatalf("mock sent = %+v", sent)
	}
}

func TestConfirmAndSend_AgyMultiKeystrokeAndSpaceMultiSelect(t *testing.T) {
	// 1. agy inline approval denial uses 3 key groups: alt+j -> 2 -> esc
	mock := pty.NewMockPTY(core.AgentAgy, 80, 24)
	mock.SetScreen(strings.Join([]string{
		"┃ self needs approval for Bash",
		"┃ ──────────────────────────────",
		"┃ ● Bash(rm -rf tmp)",
		"┃ ctrl+k approve · alt+j manage",
		"──────────────────────────────────",
		"> ",
	}, "\n"))
	seen := ParsePrompt(mock.PlainText())
	_, err := ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{OptionIndex: 1}, 0)
	if err != nil {
		t.Fatalf("agy deny failed: %v", err)
	}
	sent := mock.Sent()
	if len(sent) != 3 ||
		!slices.Equal(sent[0].Keys, []string{"alt+j"}) ||
		!slices.Equal(sent[1].Keys, []string{"2"}) ||
		!slices.Equal(sent[2].Keys, []string{"esc"}) {
		t.Fatalf("agy deny sent = %+v", sent)
	}

	// 2. agy Space-to-toggle + Enter-to-submit multi-select
	mock.ClearSent()
	mock.SetScreen(strings.Join([]string{
		"Question 1/1: Pick checks",
		"❯ 1. [ ] Lint",
		"  2. [x] Unit tests",
		"  3. [ ] Race detector",
		"space Toggle · enter Submit · esc Cancel",
	}, "\n"))
	multiSeen := ParsePrompt(mock.PlainText())
	// Desired checked: [0, 2] -> toggle 0 (unchecked->checked), toggle 1 (checked->unchecked), toggle 2 (unchecked->checked), then Enter!
	plan, err := ConfirmAndSend(mock, multiSeen, mock.PlainText(), core.PromptAnswer{Checked: []int{0, 2}}, 0)
	if err != nil {
		t.Fatalf("agy multi-select failed: %v", err)
	}
	want := []string{"space", "down", "space", "down", "space", "enter"}
	if len(plan.KeyGroups) != 1 || !slices.Equal(plan.KeyGroups[0], want) {
		t.Fatalf("agy multi-select keys = %v, want %v", plan.KeyGroups, want)
	}
}

func TestConfirmAndSend_ClaudeMultiSelectSubmitAndFreeText(t *testing.T) {
	mock := pty.NewMockPTY(core.AgentClaude, 80, 24)
	mock.SetScreen(strings.Join([]string{
		"Which features?",
		"❯ 1. [ ] Streaming",
		"  2. [ ] Diffs",
		"  3. [ ] Type something.",
		"  Submit",
		"Enter to select · Esc to cancel",
	}, "\n"))
	seen := ParsePrompt(mock.PlainText())

	// Toggle option 1 and navigate to Submit row (row 3) + Enter
	plan, err := ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{Checked: []int{1}}, 0)
	if err != nil {
		t.Fatalf("claude multi-select failed: %v", err)
	}
	want := []string{"down", "enter", "down", "down", "enter"}
	if len(plan.KeyGroups) != 1 || !slices.Equal(plan.KeyGroups[0], want) {
		t.Fatalf("claude multi-select keys = %v, want %v", plan.KeyGroups, want)
	}

	// Free-text option on single-choice AskUserQuestion
	mock.ClearSent()
	mock.SetScreen(strings.Join([]string{
		"How should we proceed?",
		"❯ 1. Refactor now",
		"  2. Type something.",
		"Enter to select · Esc to cancel",
	}, "\n"))
	ftSeen := ParsePrompt(mock.PlainText())
	plan, err = ConfirmAndSend(mock, ftSeen, mock.PlainText(), core.PromptAnswer{
		OptionIndex: 1,
		FreeText:    "Only touch prompt/ and pty/",
	}, 0)
	if err != nil {
		t.Fatalf("free-text failed: %v", err)
	}
	if plan.Text != "Only touch prompt/ and pty/" {
		t.Fatalf("plan.Text = %q", plan.Text)
	}
	sent := mock.Sent()
	if len(sent) != 3 ||
		!slices.Equal(sent[0].Keys, []string{"2"}) ||
		sent[1].Text != "Only touch prompt/ and pty/" ||
		!slices.Equal(sent[2].Keys, []string{"enter"}) {
		t.Fatalf("free-text sent = %+v", sent)
	}
}

func TestConfirmAndSend_BareCursorNavigationAndCancel(t *testing.T) {
	mock := pty.NewMockPTY(core.AgentPi, 80, 24)
	mock.SetScreen(strings.Join([]string{
		"────────────────────────────────",
		"Select provider",
		"❯ Anthropic",
		"  OpenAI",
		"  Google",
		"Enter to select · Esc to cancel",
	}, "\n"))
	seen := ParsePrompt(mock.PlainText())

	// Select index 2 (Google) -> down, down, enter
	plan, err := ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{OptionIndex: 2}, 0)
	if err != nil {
		t.Fatalf("bare select failed: %v", err)
	}
	want := []string{"down", "down", "enter"}
	if len(plan.KeyGroups) != 1 || !slices.Equal(plan.KeyGroups[0], want) {
		t.Fatalf("bare select keys = %v, want %v", plan.KeyGroups, want)
	}

	// Cancel -> esc
	mock.ClearSent()
	plan, err = ConfirmAndSend(mock, seen, mock.PlainText(), core.PromptAnswer{Cancel: true}, 0)
	if err != nil {
		t.Fatalf("cancel failed: %v", err)
	}
	if len(plan.KeyGroups) != 1 || !slices.Equal(plan.KeyGroups[0], []string{"esc"}) {
		t.Fatalf("cancel keys = %v, want [[esc]]", plan.KeyGroups)
	}
}
