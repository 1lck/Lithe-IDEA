package prompt

import (
	"slices"
	"strings"
	"testing"
	"time"

	"alma-herdr/core"
	"alma-herdr/pty"
)

func TestStripAnsiAndCellsOf(t *testing.T) {
	raw := "\x1b]2;Claude\x07\x1b[1;32m❯\x1b[0m \x1b[2mhello 世界\x1b[0m\r\n"
	got := StripAnsi(raw)
	if got != "❯ hello 世界\n" {
		t.Fatalf("StripAnsi = %q, want %q", got, "❯ hello 世界\n")
	}
	if w := CellsOf("hello 世界"); w != 10 {
		t.Fatalf("CellsOf = %d, want 10", w)
	}
}

func TestParsePrompt_ClaudePermissionAndQueue(t *testing.T) {
	screen := strings.Join([]string{
		"────────────────────────────────────────────────────────────",
		" Bash command                                       5 of 16",
		" Run the unit test suite",
		"╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌",
		" │ go test -race ./...",
		"╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌╌",
		" │ Runs tests across all packages",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. Yes, and don't ask again for go test commands",
		"  3. No",
		"Esc to cancel · Tab to amend",
	}, "\n")

	p := ParsePromptForAgent(core.AgentClaude, screen)
	if p == nil {
		t.Fatal("expected parsed Claude prompt, got nil")
	}
	if p.Agent != core.AgentClaude {
		t.Fatalf("agent = %q, want claude", p.Agent)
	}
	if p.Question == nil || *p.Question != "Do you want to proceed?" {
		t.Fatalf("question = %v", p.Question)
	}
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != "go test -race ./..." {
		t.Fatalf("context = %+v", p.Context)
	}
	if p.Context.Title != "Bash command" || p.Context.Queue != "5 of 16" || p.QueuePos() != 5 {
		t.Fatalf("title/queue = %q / %q (pos %d)", p.Context.Title, p.Context.Queue, p.QueuePos())
	}
	if len(p.Context.Detail) != 1 || p.Context.Detail[0] != "Run the unit test suite" {
		t.Fatalf("detail = %v", p.Context.Detail)
	}
	if len(p.Context.Notes) != 1 || p.Context.Notes[0] != "Runs tests across all packages" {
		t.Fatalf("notes = %v", p.Context.Notes)
	}
	if len(p.Options) != 3 || p.Cursor != 0 || !p.Cancel {
		t.Fatalf("options=%d cursor=%d cancel=%v", len(p.Options), p.Cursor, p.Cancel)
	}
	if !ScreenDialog(screen) {
		t.Fatal("ScreenDialog should be true")
	}
}

func TestParsePrompt_ClaudeAskUserQuestionMultiSelectAndFreeText(t *testing.T) {
	screen := strings.Join([]string{
		"Which packages should we enable?",
		"❯ 1. [x] Core",
		"  2. [ ] Prompt parser",
		"  3. [ ] Type something.",
		"  Submit",
		"Enter to select · Esc to cancel",
	}, "\n")

	p := ParsePrompt(screen)
	if p == nil {
		t.Fatal("expected AskUserQuestion prompt")
	}
	if !p.HasCheckboxes() || p.Submit == nil || p.Submit.Label != "Submit" || p.Submit.Row != 3 {
		t.Fatalf("checkbox/submit mismatch: has=%v submit=%+v", p.HasCheckboxes(), p.Submit)
	}
	if p.Options[0].Checked == nil || !*p.Options[0].Checked {
		t.Fatalf("option 0 should be checked")
	}
	if p.Options[1].Checked == nil || *p.Options[1].Checked {
		t.Fatalf("option 1 should be unchecked")
	}
	if !p.IsFreeText(2) {
		t.Fatalf("option 2 should be free-text")
	}
	if p.ToggleKey() != "enter" || p.SubmitsByEnter() {
		t.Fatalf("toggle=%q submitsByEnter=%v", p.ToggleKey(), p.SubmitsByEnter())
	}
}

func TestParsePrompt_ClaudeModelScrollAndMerge(t *testing.T) {
	win1 := strings.Join([]string{
		"Select model",
		"❯ 1. Claude Opus 4.6 ✓",
		"  2. Claude Sonnet 4.6",
		"  3. Claude Haiku 4.5",
		"  ↓ 4. GPT-5.4",
		"… +3 models",
		"Enter to select · Esc to cancel",
	}, "\n")
	win2 := strings.Join([]string{
		"Select model",
		"  ↑ 3. Claude Haiku 4.5",
		"❯ 4. GPT-5.4",
		"  5. Gemini 4 Neon",
		"  6. DeepSeek R2",
		"  7. Qwen 3.8 Max",
		"Enter to select · Esc to cancel",
	}, "\n")

	p1 := ParsePrompt(win1)
	p2 := ParsePrompt(win2)
	if p1 == nil || p2 == nil {
		t.Fatalf("failed to parse scrolled windows: p1=%v p2=%v", p1, p2)
	}
	if p1.MoreAbove != 0 || p1.MoreBelow != 3 {
		t.Fatalf("p1 scroll counts = (%d,%d), want (0,3)", p1.MoreAbove, p1.MoreBelow)
	}
	if p2.MoreAbove != 2 || p2.MoreBelow != 0 {
		t.Fatalf("p2 scroll counts = (%d,%d), want (2,0)", p2.MoreAbove, p2.MoreBelow)
	}
	if !SameScrolledList(p1, p2) {
		t.Fatal("expected SameScrolledList == true")
	}

	merged := MergeScrolled(p1, p2)
	if len(merged.Options) != 7 {
		t.Fatalf("merged options len = %d, want 7", len(merged.Options))
	}
	if merged.MoreAbove != 0 || merged.MoreBelow != 0 {
		t.Fatalf("merged more = (%d,%d), want (0,0)", merged.MoreAbove, merged.MoreBelow)
	}
	if merged.Cursor != 3 || merged.Options[3].Label != "GPT-5.4" {
		t.Fatalf("merged cursor=%d label=%q", merged.Cursor, merged.Options[3].Label)
	}
}

func TestParsePrompt_CodexCommandAndPatchApproval(t *testing.T) {
	cmdScreen := strings.Join([]string{
		"Workdir: /Users/dev/alma-herdr",
		"$ git status && go test ./...",
		"Reason: Verify clean working tree and tests",
		"",
		"Would you like to run the following command?",
		"› 1. Yes, proceed",
		"  2. Yes, and don't ask again for this command prefix",
		"  3. No, and tell Codex what to do differently",
		"Press enter to confirm or esc to cancel",
	}, "\n")

	p := ParsePromptForAgent(core.AgentCodex, cmdScreen)
	if p == nil {
		t.Fatal("expected Codex command approval prompt")
	}
	if p.Question == nil || *p.Question != "Would you like to run the following command?" {
		t.Fatalf("question = %v", p.Question)
	}
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != "git status && go test ./..." {
		t.Fatalf("codex command context = %+v", p.Context)
	}
	if len(p.Context.Notes) != 1 || p.Context.Notes[0] != "Verify clean working tree and tests" {
		t.Fatalf("codex notes = %v", p.Context.Notes)
	}
	if len(p.Options) != 3 || p.Cursor != 0 || !p.Cancel {
		t.Fatalf("codex options=%d cursor=%d cancel=%v", len(p.Options), p.Cursor, p.Cancel)
	}

	patchScreen := strings.Join([]string{
		"────────────────────────────────────────────────────",
		" Apply patch",
		" File: alma-herdr/prompt/status.go",
		" │ - return nil",
		" │ + return st",
		"Apply this patch?",
		"› 1. Yes, apply patch",
		"  2. No, reject patch",
		"Press enter to confirm or esc to cancel",
	}, "\n")
	pp := ParsePromptForAgent(core.AgentCodex, patchScreen)
	if pp == nil || pp.Question == nil || *pp.Question != "Apply this patch?" {
		t.Fatalf("codex patch prompt = %+v", pp)
	}
	if pp.Context == nil || pp.Context.Command == nil || !strings.Contains(*pp.Context.Command, "+ return st") {
		t.Fatalf("codex patch diff = %+v", pp.Context)
	}
}

func TestParsePrompt_AgyApprovalAndSpaceToggleMultiSelect(t *testing.T) {
	approvalScreen := strings.Join([]string{
		"┃ self needs approval for Bash",
		"┃ ──────────────────────────────",
		"┃",
		"┃ ● Bash(touch s5.txt)",
		"┃",
		"┃ ctrl+k approve · alt+j manage",
		"──────────────────────────────────",
		"> ",
	}, "\n")

	p := ParsePrompt(approvalScreen)
	if p == nil {
		t.Fatal("expected agy approval prompt")
	}
	if p.Agent != core.AgentAgy {
		t.Fatalf("agent = %q, want agy", p.Agent)
	}
	if p.Context == nil || p.Context.Title != "Bash" || p.Context.Command == nil || *p.Context.Command != "touch s5.txt" {
		t.Fatalf("agy context = %+v", p.Context)
	}
	if keys := OptionKeys(p, "1"); len(keys) != 1 || !slices.Equal(keys[0], []string{"ctrl+k"}) {
		t.Fatalf("approve keys = %v", keys)
	}
	if keys := OptionKeys(p, "2"); len(keys) != 3 || !slices.Equal(keys[0], []string{"alt+j"}) || !slices.Equal(keys[1], []string{"2"}) || !slices.Equal(keys[2], []string{"esc"}) {
		t.Fatalf("deny keys = %v", keys)
	}
	if !ScreenDialog(approvalScreen) || InputBoxShows(approvalScreen) {
		t.Fatalf("agy approval should count as dialog, not idle input box")
	}

	// agy Space-to-toggle + Enter-to-submit multi-select with wrapped CJK choice
	multiScreen := strings.Join([]string{
		"Question 1/2: Select target platforms",
		"❯ 1. [ ] macOS 桌面端原生",
		"界面适配",
		"  2. [x] Linux headless CLI",
		"  3. [ ] Windows terminal",
		"space Toggle · enter Submit · esc Cancel",
	}, "\n")
	mp := ParsePromptForAgent(core.AgentAgy, multiScreen)
	if mp == nil {
		t.Fatal("expected agy multi-select prompt")
	}
	if !mp.SpaceToggles || mp.ToggleKey() != "space" || !mp.SubmitsByEnter() {
		t.Fatalf("spaceToggles=%v toggle=%q submitsByEnter=%v", mp.SpaceToggles, mp.ToggleKey(), mp.SubmitsByEnter())
	}
	if mp.Options[0].Label != "macOS 桌面端原生界面适配" {
		t.Fatalf("wrapped CJK label = %q", mp.Options[0].Label)
	}

	// Idle agy input box with "esc to cancel" footer must NOT parse as a dialog
	idleAgy := strings.Join([]string{
		"Here are two suggestions:",
		"1. Run tests",
		"2. Check formatting",
		"──────────────────────────────────",
		"> ",
		"──────────────────────────────────",
		"esc to cancel · Gemini 4 Neon · high",
	}, "\n")
	if got := ParsePrompt(idleAgy); got != nil {
		t.Fatalf("idle agy screen falsely parsed as prompt: %+v", got)
	}
	if ScreenDialog(idleAgy) || !InputBoxShows(idleAgy) {
		t.Fatalf("idle agy ScreenDialog=%v InputBoxShows=%v", ScreenDialog(idleAgy), InputBoxShows(idleAgy))
	}
}

func TestParsePrompt_PiPickerAndConfirmation(t *testing.T) {
	pickerScreen := strings.Join([]string{
		"──────────────────────────────────────────────────────────",
		"Select model (Use /login to add",
		"providers.)",
		"> claude",
		"→ ✓ anthropic/claude-sonnet-4-6 (Sonnet 4.6) [anthropic]",
		"    openai/gpt-5.4-codex (Codex routing group) [openai] ·",
		"default",
		"    google/gemini-4-neon [google]",
		"Enter to select · Esc to cancel",
	}, "\n")

	p := ParsePromptForAgent(core.AgentPi, pickerScreen)
	if p == nil {
		t.Fatal("expected pi model picker")
	}
	if !p.Bare || p.Cursor != 0 || !p.Cancel {
		t.Fatalf("bare=%v cursor=%d cancel=%v", p.Bare, p.Cursor, p.Cancel)
	}
	if p.Question == nil || *p.Question != "Select model (Use /login to add providers.)" {
		t.Fatalf("pi question = %v", p.Question)
	}
	if len(p.Options) != 3 {
		t.Fatalf("pi options len = %d, want 3: %+v", len(p.Options), p.Options)
	}
	if !strings.HasSuffix(p.Options[0].Label, "✓") {
		t.Fatalf("option 0 should retain active mark ✓: %q", p.Options[0].Label)
	}
	if !strings.Contains(p.Options[1].Label, "default") {
		t.Fatalf("option 1 should join wrapped continuation line: %q", p.Options[1].Label)
	}

	confirmScreen := strings.Join([]string{
		"────────────────────────────────────────",
		"Allow tool write_file on README.md?",
		"❯ Allow once",
		"  Allow for session",
		"  Deny",
		"Enter to confirm · Esc to cancel",
	}, "\n")
	cp := ParsePromptForAgent(core.AgentPi, confirmScreen)
	if cp == nil || len(cp.Options) != 3 || cp.Options[0].Label != "Allow once" {
		t.Fatalf("pi confirm prompt = %+v", cp)
	}
}

func TestParsePrompt_OmpApprovalAndSwitchSheet(t *testing.T) {
	approvalScreen := strings.Join([]string{
		"╭─ Allow tool: bash ─────────────────────────────────────────╮",
		"│ Command: git log -n 15 --oneline; ls -la                   │",
		"│ Reason: Inspect recent commits                             │",
		"│ ❯ Approve                                                  │",
		"│   Approve bash for this session                            │",
		"│   Deny                                                     │",
		"├────────────────────────────────────────────────────────────┤",
		"│ ↑/↓ choose · ⏎ select · ⌃⏎/⌃Q approve · ⎋ deny · ⌃O details│",
		"╰────────────────────────────────────────────────────────────╯",
		" π > ◕ xhigh > …/alma-herdr > ⑂ main",
		"╰─ ",
	}, "\n")

	p := ParsePrompt(approvalScreen)
	if p == nil {
		t.Fatal("expected omp approval prompt")
	}
	if p.Agent != core.AgentOmp {
		t.Fatalf("agent = %q, want omp", p.Agent)
	}
	if p.Question == nil || *p.Question != "Allow tool: bash" {
		t.Fatalf("omp question = %v", p.Question)
	}
	if p.Context == nil || p.Context.Command == nil || *p.Context.Command != "git log -n 15 --oneline; ls -la" {
		t.Fatalf("omp command = %+v", p.Context)
	}
	if len(p.Context.Notes) != 1 || p.Context.Notes[0] != "Inspect recent commits" {
		t.Fatalf("omp notes = %v", p.Context.Notes)
	}
	if len(p.Options) != 3 || p.Cursor != 0 || !p.Bare {
		t.Fatalf("omp options=%d cursor=%d bare=%v", len(p.Options), p.Cursor, p.Bare)
	}

	// omp strict mode (no choose/select in hints -> direct ctrl+q / esc chords)
	strictScreen := strings.Join([]string{
		"+- Allow tool: bash ---------------------------------------+",
		"| Command: rm -rf tmp/                                     |",
		"| > Approve                                                |",
		"|   Deny                                                   |",
		"+----------------------------------------------------------+",
		"| Ctrl+Q approve · Esc deny                                |",
		"+----------------------------------------------------------+",
	}, "\n")
	sp := ParsePrompt(strictScreen)
	if sp == nil || len(sp.Options) != 2 {
		t.Fatalf("omp ASCII strict prompt = %+v", sp)
	}
	if keys := OptionKeys(sp, "1"); len(keys) != 1 || !slices.Equal(keys[0], []string{"ctrl+q"}) {
		t.Fatalf("omp strict approve keys = %v", keys)
	}
	if keys := OptionKeys(sp, "2"); len(keys) != 1 || !slices.Equal(keys[0], []string{"esc"}) {
		t.Fatalf("omp strict deny keys = %v", keys)
	}

	// omp /switch model picker sheet
	switchScreen := strings.Join([]string{
		"╭─ Switch Model ──────────────────────────────────────────╮",
		"│  Session-only switch — role models stay unchanged       │",
		"│  🔍 >                                                   │",
		"│                                                         │",
		"│ ❯ anthropic/claude-haiku-4-5     🧠 37  100k ◫  $0.1/0.5█ │",
		"│   openai/gpt-5.4                        272k ◫     $5/30│ │",
		"│   ───────────────────────────────────────────────────  │ │",
		"│   anthropic/claude-opus-4-6 ●    🧠 59    1m ◫     $4/20│ │",
		"│                                                         │",
		"│ ↑/↓ models · ⏎ use for this session · ⎋ close           │",
		"╰─────────────────────────────────────────────────────────╯",
	}, "\n")
	sw := ParsePrompt(switchScreen)
	if sw == nil {
		t.Fatal("expected omp /switch sheet")
	}
	if sw.Agent != core.AgentOmp || sw.Question == nil || *sw.Question != "Switch Model" {
		t.Fatalf("omp switch header = %+v", sw)
	}
	if len(sw.Options) != 3 || sw.Cursor != 0 {
		t.Fatalf("omp switch options = %+v cursor=%d", sw.Options, sw.Cursor)
	}
	if sw.Options[0].Label != "anthropic/claude-haiku-4-5" || sw.Options[2].Label != "anthropic/claude-opus-4-6 ✓" {
		t.Fatalf("omp switch labels = %q, %q", sw.Options[0].Label, sw.Options[2].Label)
	}
}

func TestAlignPrompt_CommandAndAskUserQuestion(t *testing.T) {
	// Screen shows truncated Bash command; transcript holds full command + description.
	screen := strings.Join([]string{
		"────────────────────────────────────────",
		" Bash command",
		" │ cd ~/repo && go test -race -count=1 ./...",
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
	}, "\n")
	parsed := ParsePrompt(screen)
	fullCmd := "cd ~/repo && go test -race -count=1 ./prompt/... ./pty/... -v"
	calls := PendingCalls([]core.ChatItem{
		{
			ID:   "t1",
			Kind: core.ItemTool,
			Tool: &core.ToolCall{
				ID:      "call_1",
				Name:    "Bash",
				Command: fullCmd,
				Input: map[string]any{
					"command":     fullCmd,
					"description": "Run prompt and PTY unit tests with race detector",
				},
				Done: false,
			},
		},
	})
	aligned := AlignPrompt(parsed, calls)
	if aligned.Context == nil || aligned.Context.Command == nil || *aligned.Context.Command != fullCmd || !aligned.Context.FromCall {
		t.Fatalf("aligned command = %+v", aligned.Context)
	}
	if len(aligned.Context.Detail) != 1 || aligned.Context.Detail[0] != "Run prompt and PTY unit tests with race detector" {
		t.Fatalf("aligned detail = %v", aligned.Context.Detail)
	}

	// AskUserQuestion alignment restores full labels, header, and option details.
	askScreen := strings.Join([]string{
		"Which storage backend?",
		"❯ 1. SQLite WAL   Preview panel text",
		"  2. In-memory    More preview text",
		"  3. Type something   Right side",
		"Enter to select · Esc to cancel",
	}, "\n")
	askParsed := ParsePrompt(askScreen)
	askCalls := []core.ToolCall{{
		ID:   "call_2",
		Name: "AskUserQuestion",
		Input: map[string]any{
			"questions": []any{
				map[string]any{
					"header":   "Storage",
					"question": "Which storage backend should we use for local state?",
					"options": []any{
						map[string]any{"label": "SQLite WAL", "description": "Durable ACID embedded database"},
						map[string]any{"label": "In-memory", "description": "Ephemeral state for headless tests"},
					},
				},
			},
		},
	}}
	askAligned := AlignPrompt(askParsed, askCalls)
	if askAligned.Header == nil || *askAligned.Header != "Storage" {
		t.Fatalf("header = %v", askAligned.Header)
	}
	if askAligned.Options[0].Label != "SQLite WAL" || askAligned.Options[0].Detail != "Durable ACID embedded database" {
		t.Fatalf("aligned option 0 = %+v", askAligned.Options[0])
	}
	if askAligned.Options[2].Label != "Type something" {
		t.Fatalf("aligned option 2 = %q, want side-panel debris stripped", askAligned.Options[2].Label)
	}

	// PromptFromCall fallback when screen could not be parsed cleanly.
	fallback := PromptFromCall(askCalls, "Which storage backend should we use for local state?")
	if fallback == nil || !fallback.FromCall || len(fallback.Options) != 4 {
		t.Fatalf("PromptFromCall = %+v", fallback)
	}
}

func TestParseStatusLineAndClaudeSuggestion(t *testing.T) {
	// Claude working status + elapsed + tokens
	claudeWorking := strings.Join([]string{
		"✶ Compiling packages (2m 15s · 14.2k tokens · esc to interrupt)",
		"────────────────────────────────────────────",
		"❯ ",
	}, "\n")
	st := ParseStatusLine(claudeWorking)
	if st == nil || !st.Working || st.Text != "Compiling packages" || st.Elapsed != 135*time.Second || st.Tokens != "14.2k" {
		t.Fatalf("claude status = %+v", st)
	}

	// Codex working status
	codexWorking := strings.Join([]string{
		"• Running go test (42s • esc to interrupt)",
		"› ",
	}, "\n")
	cst := ParseStatusLine(codexWorking)
	if cst == nil || !cst.Working || cst.Text != "Running go test" || cst.Elapsed != 42*time.Second {
		t.Fatalf("codex status = %+v", cst)
	}

	// pi spinner status
	piWorking := strings.Join([]string{
		"⠋ Thinking... (18s · esc to cancel)",
		"> ",
	}, "\n")
	pst := ParseStatusLine(piWorking)
	if pst == nil || !pst.Working || pst.Text != "Thinking..." || pst.Elapsed != 18*time.Second {
		t.Fatalf("pi status = %+v", pst)
	}

	// omp band composer status
	ompWorking := strings.Join([]string{
		"⎋ Editing parser.go",
		"└─ running go vet",
		" π > ◕ high > …/alma-herdr > ⑂ main",
		"╰─ ",
	}, "\n")
	ost := ParseStatusLine(ompWorking)
	if ost == nil || !ost.Working || ost.Text != "Editing parser.go" {
		t.Fatalf("omp status = %+v", ost)
	}

	// Claude idle suggestion via MockPTY VT100 screen (end-to-end dim SGR test)
	mock := pty.NewMockPTY(core.AgentClaude, 80, 10)
	mock.SetScreen("────────────────────────────────────────\n❯ \x1b[2mrun `go test -race ./...` next\x1b[0m\n────────────────────────────────────────")
	sugg := ParseSuggestion(mock.ANSIText())
	if sugg != "run go test -race ./... next" {
		t.Fatalf("ClaudeSuggestion via MockPTY = %q", sugg)
	}
}

func TestHcNotesDoNotTriggerFalsePrompts(t *testing.T) {
	screen := strings.Join([]string{
		`<hc from="worker-1">`,
		"Do you want to proceed?",
		"❯ 1. Yes",
		"  2. No",
		"Esc to cancel",
		"</hc>",
		"────────────────────────────────────",
		"❯ ",
		"────────────────────────────────────",
	}, "\n")
	if p := ParsePrompt(screen); p != nil {
		t.Fatalf("<hc> note should be blanked, got %+v", p)
	}
	if ScreenDialog(screen) {
		t.Fatal("<hc> note should not report ScreenDialog == true")
	}
}

func TestParsePrompt_AdditionalEdgeCases(t *testing.T) {
	// 1. agy quota dialog with detail pairs
	quota := strings.Join([]string{
		"──────────────────────────────────────────────────────────",
		"Antigravity CLI   quota limit reached",
		"Choose how to continue:",
		"> Add AI credits",
		"  Purchase top-up credits in your browser right now",
		"  Switch model",
		"  Continue with another available model using /model",
		"Keyboard: ↑/↓ Navigate  enter Select  esc Close",
	}, "\n")
	qp := ParsePromptForAgent(core.AgentAgy, quota)
	if qp == nil || len(qp.Options) != 2 || qp.Options[0].Label != "Add AI credits" || qp.Options[0].Detail == "" {
		t.Fatalf("agy quota detail pairs = %+v", qp)
	}

	// 2. Claude bare dialog with cycling field ‹ Mixed ›
	bareClaude := strings.Join([]string{
		"──────────────────────────────────────────────────────────",
		"Teach auto mode about your environment?",
		"❯ How you use Claude here   ‹ Mixed ›",
		"  Continue",
		"Enter to continue · Esc to cancel",
	}, "\n")
	bp := ParsePromptForAgent(core.AgentClaude, bareClaude)
	if bp == nil || len(bp.Options) != 2 || !bp.Options[0].Cycles || bp.Options[0].Value != "Mixed" {
		t.Fatalf("claude bare cycling = %+v", bp)
	}

	// 3. Codex exec_command alignment restores full command from ToolCall.Input["cmd"]
	codexScreen := strings.Join([]string{
		"$ go test -race -count=1 ./...",
		"Would you like to run the following command?",
		"› 1. Yes, proceed",
		"  2. No",
		"Press enter to confirm or esc to cancel",
	}, "\n")
	cp := ParsePromptForAgent(core.AgentCodex, codexScreen)
	fullCodexCmd := "go test -race -count=1 ./prompt/... ./pty/... ./core/..."
	aligned := AlignPrompt(cp, []core.ToolCall{{
		ID:    "c1",
		Name:  "exec_command",
		Input: map[string]any{"cmd": fullCodexCmd},
	}})
	if aligned.Context == nil || aligned.Context.Command == nil || *aligned.Context.Command != fullCodexCmd || !aligned.Context.FromCall {
		t.Fatalf("codex exec_command align = %+v", aligned.Context)
	}

	// 4. omp drafting-deny mode uses direct ctrl+q / enter chords
	ompDrafting := strings.Join([]string{
		"╭─ Allow tool: bash ─────────────────────────────────────────╮",
		"│ Command: git push origin main                              │",
		"│   Approve                                                  │",
		"│ ❯ Deny                                                     │",
		"├────────────────────────────────────────────────────────────┤",
		"│ ⏎ deny and send · ⌃Q approve · ⎋ cancel                    │",
		"╰────────────────────────────────────────────────────────────╯",
	}, "\n")
	dp := ParsePrompt(ompDrafting)
	if dp == nil || len(dp.Options) != 2 {
		t.Fatalf("omp drafting deny = %+v", dp)
	}
	if keys := OptionKeys(dp, "1"); len(keys) != 1 || !slices.Equal(keys[0], []string{"ctrl+q"}) {
		t.Fatalf("omp drafting approve keys = %v", keys)
	}
	if keys := OptionKeys(dp, "2"); len(keys) != 1 || !slices.Equal(keys[0], []string{"enter"}) {
		t.Fatalf("omp drafting deny keys = %v", keys)
	}
}
