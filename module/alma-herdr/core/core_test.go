package core

import (
	"testing"
	"time"
)

func TestAgentKinds(t *testing.T) {
	all := AllAgents()
	if len(all) != 5 {
		t.Fatalf("expected 5 agents, got %d", len(all))
	}
	want := []AgentKind{AgentClaude, AgentCodex, AgentAgy, AgentPi, AgentOmp}
	for i, a := range want {
		if all[i] != a {
			t.Errorf("AllAgents()[%d] = %q, want %q", i, all[i], a)
		}
		if !a.Valid() || !a.HasChat() || !a.SupportsResume() {
			t.Errorf("agent %q should be valid, have chat, and support resume", a)
		}
		if a.DisplayName() == "" || a.ShortLabel() == "" || a.Command() == "" {
			t.Errorf("agent %q missing display/short/command", a)
		}
	}
	if !AgentClaude.SupportsPermissionMode() || AgentPi.SupportsPermissionMode() {
		t.Error("claude has permission tiers, pi has none")
	}

	cases := map[string]AgentKind{
		"claude":      AgentClaude,
		"Claude-Code": AgentClaude,
		"codex":       AgentCodex,
		"AGY":         AgentAgy,
		"antigravity": AgentAgy,
		"pi":          AgentPi,
		"oh-my-pi":    AgentOmp,
		"omp":         AgentOmp,
	}
	for in, exp := range cases {
		got, ok := ParseAgentKind(in)
		if !ok || got != exp {
			t.Errorf("ParseAgentKind(%q) = (%q, %v), want (%q, true)", in, got, ok, exp)
		}
	}
	if _, ok := ParseAgentKind("unknown-cli"); ok {
		t.Error("expected unknown-cli to fail ParseAgentKind")
	}
}

func TestStatusOrderingAndSessionHelpers(t *testing.T) {
	if CompareStatus(StatusBlocked, StatusDone) >= 0 {
		t.Error("blocked must sort before done")
	}
	if CompareStatus(StatusDone, StatusWorking) >= 0 {
		t.Error("done must sort before working")
	}
	if CompareStatus(StatusWorking, StatusIdle) >= 0 {
		t.Error("working must sort before idle")
	}
	if CompareStatus(StatusIdle, StatusDisconnected) >= 0 {
		t.Error("idle must sort before disconnected")
	}
	if !StatusBlocked.NeedsYou() || !StatusDone.NeedsYou() || StatusWorking.NeedsYou() {
		t.Error("unexpected NeedsYou results")
	}

	ws := Workspace{ID: "ws-1", Label: "alma-herdr"}
	if ws.Title() != "alma-herdr" {
		t.Errorf("ws.Title() = %q", ws.Title())
	}
	ws.Machine = "mac-studio"
	if ws.Title() != "alma-herdr · mac-studio" {
		t.Errorf("remote ws.Title() = %q", ws.Title())
	}

	s := Session{ID: "s1", Agent: AgentClaude, Status: StatusIdle, TurnTitle: "Fix PTY resize"}
	if s.DisplayTitle() != "Fix PTY resize" {
		t.Errorf("DisplayTitle() = %q", s.DisplayTitle())
	}
	// A mode nobody reported must not be shown as the careful one.
	for raw, want := range map[string]string{
		"": "", "default": PermissionAsk, "acceptEdits": PermissionAuto, "auto": PermissionAuto,
		"bypassPermissions": PermissionBypass, "plan": "plan",
	} {
		s.Settings.PermissionMode = raw
		if got := s.EffectivePermissionMode(); got != want {
			t.Errorf("EffectivePermissionMode(%q) = %q, want %q", raw, got, want)
		}
	}

	if ShortCwd("/Users/alice/dev/app") != "~/dev/app" {
		t.Errorf("ShortCwd = %q", ShortCwd("/Users/alice/dev/app"))
	}
	if CompactTokens(48200) != "48k" || CompactTokens(1200) != "1.2k" || CompactTokens(1260) != "1.3k" || CompactTokens(1500000) != "1.5M" {
		t.Errorf("CompactTokens unexpected: %s %s %s %s", CompactTokens(48200), CompactTokens(1200), CompactTokens(1260), CompactTokens(1500000))
	}
	if ModelDisplayName("claude-opus-4-6[1m]") != "Opus 4.6 (1M)" {
		t.Errorf("ModelDisplayName = %q", ModelDisplayName("claude-opus-4-6[1m]"))
	}
	if TruncateMiddle("abcdefghij", 6) != "ab…hij" {
		t.Errorf("TruncateMiddle = %q", TruncateMiddle("abcdefghij", 6))
	}
}

func TestStepSummarizationAndTodos(t *testing.T) {
	t0 := time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)
	items := []ChatItem{
		{ID: "1", Kind: ItemThinking, Text: "Inspecting layout", Time: t0},
		{ID: "2", Kind: ItemTool, Time: t0.Add(2 * time.Second), Tool: &ToolCall{ID: "tc1", Name: "Read", Done: true, StartedAt: t0.Add(2 * time.Second)}},
		{ID: "3", Kind: ItemTool, Time: t0.Add(5 * time.Second), Tool: &ToolCall{ID: "tc2", Name: "Grep", Done: true, FinishedAt: t0.Add(4 * time.Minute)}},
	}
	group := BuildStepGroup(items)
	if group.Summary != "Read 1 file, searched once" {
		t.Errorf("Summary = %q, want %q", group.Summary, "Read 1 file, searched once")
	}
	if FormatStepDuration(group.Duration) != "4m 00s" {
		t.Errorf("Duration = %q, want 4m 00s", FormatStepDuration(group.Duration))
	}
	if group.Running || group.HasError {
		t.Errorf("expected done non-error group, got running=%v err=%v", group.Running, group.HasError)
	}

	todoItem := ChatItem{
		ID:   "4",
		Kind: ItemTool,
		Tool: &ToolCall{
			ID:   "tc3",
			Name: "TodoWrite",
			Done: true,
			Input: map[string]any{
				"todos": []any{
					map[string]any{"content": "Build theme", "status": "completed"},
					map[string]any{"content": "Wire UI", "status": "in_progress", "activeForm": "Wiring UI"},
				},
			},
		},
	}
	todos, ok := ExtractTodosFromItems(append(items, todoItem))
	if !ok || len(todos) != 2 || todos[0].Status != "completed" || todos[1].ActiveForm != "Wiring UI" {
		t.Fatalf("ExtractTodosFromItems unexpected: ok=%v todos=%+v", ok, todos)
	}
}

func TestPromptAndTerminalHelpers(t *testing.T) {
	checked := true
	p := &PendingPrompt{
		Agent:        AgentAgy,
		Cursor:       1,
		SpaceToggles: true,
		Context:      &PromptContext{Queue: "2 of 5"},
		Options: []PromptOption{
			{Number: "1", Label: "Run tests", Checked: &checked},
			{Number: "2", Label: "Type something"},
		},
	}
	if p.ToggleKey() != "space" || !p.SubmitsByEnter() || !p.HasCheckboxes() {
		t.Error("unexpected multi-select prompt behavior")
	}
	if !p.IsFreeText(1) || p.IsFreeText(0) {
		t.Error("unexpected IsFreeText results")
	}
	if p.QueuePos() != 2 {
		t.Errorf("QueuePos() = %d, want 2", p.QueuePos())
	}
	steps, ok := p.StepsTo(0)
	if !ok || steps != -1 {
		t.Errorf("StepsTo(0) = (%d, %v), want (-1, true)", steps, ok)
	}

	rgb := EncodeCellRGB(0xbf, 0x92, 0x7c)
	r, g, b, ok := DecodeCellRGB(rgb)
	if !ok || r != 0xbf || g != 0x92 || b != 0x7c {
		t.Errorf("DecodeCellRGB = (%x,%x,%x,%v)", r, g, b, ok)
	}
	if _, _, _, ok := DecodeCellRGB(0); ok {
		t.Error("expected 0 to decode as default (ok=false)")
	}

	snap := TerminalSnapshot{
		Cols: 5, Rows: 2,
		Cells: [][]TerminalCell{
			{{Rune: 'h', Width: 1}, {Rune: 'i', Width: 1}, {Rune: ' ', Width: 1}},
			{{Rune: '>', Width: 1}},
		},
	}
	if snap.PlainText() != "hi\n>" {
		t.Errorf("PlainText() = %q, want %q", snap.PlainText(), "hi\n>")
	}
}
