package ui

import (
	"slices"
	"strings"
	"testing"

	"github.com/vivaui/viva/headless"

	"alma-herdr/core"
	"alma-herdr/theme"
)

func openTestSession(t *testing.T, opts Options) (*App, *headless.Session) {
	t.Helper()
	if opts.Width == 0 {
		opts.Width = 1240
	}
	if opts.Height == 0 {
		opts.Height = 780
	}
	application := New(opts)
	t.Cleanup(application.Close)

	sess, err := headless.Open(application.Config(), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatalf("headless.Open: %v", err)
	}
	t.Cleanup(sess.Close)
	return application, sess
}

func TestRenderAcrossLightDarkAndSoftDarkThemes(t *testing.T) {
	for _, mode := range theme.AllModes() {
		t.Run(string(mode), func(t *testing.T) {
			app, sess := openTestSession(t, Options{Mode: mode})
			if app.Mode() != mode {
				t.Fatalf("mode = %q, want %q", app.Mode(), mode)
			}
			for _, want := range []string{
				"New chat",
				"Workspaces",
				"Needs you",
				"Working",
				"Yesterday",
				"Past chats",
				"Relay backoff",
				"Do you want to proceed?",
				"48k",
			} {
				if !sess.HasText(want) {
					t.Errorf("mode %s missing expected text %q", mode, want)
				}
			}
		})
	}
}

func TestTheThemeIsChosenInTheEditorsBar(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})
	for _, step := range []struct{ button, choice string }{{"Theme: Light", "Theme Dark"}, {"Theme: Dark", "Theme Soft Dark"}, {"Theme: Soft Dark", "Theme Light"}} {
		for _, label := range []string{step.button, step.choice} {
			if err := sess.ClickLabel(label); err != nil {
				t.Fatalf("click %q: %v", label, err)
			}
		}
		if got := "Theme " + app.Mode().Label(); got != step.choice {
			t.Fatalf("after choosing %q the theme is %q", step.choice, got)
		}
	}
}

func TestAllFiveAgentsPresentAndSelectable(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	cases := []struct {
		agent  core.AgentKind
		title  string
		expect string
	}{
		{core.AgentClaude, "Relay backoff", "relay-backoff"},
		{core.AgentAgy, "Hero images", "hero-pipeline"},
		{core.AgentCodex, "Settings store in Go", "feat/settings-go"},
		{core.AgentPi, "Faster snapshot diff", "perf/diff-alloc"},
		{core.AgentOmp, "Hosts list refactor", "refactor/hosts"},
	}

	for _, tc := range cases {
		// At its title: the middle of a row can be a mark with a tip of its own.
		row := rowBounds(t, sess, tc.title)
		if err := sess.Click(row.X+40, row.Y+row.Height/2); err != nil {
			t.Fatalf("select %s (%s): %v", tc.agent, tc.title, err)
		}
		got, ok := app.Backend().Session(app.ActiveSessionID())
		if !ok {
			t.Fatalf("active session missing after selecting %s", tc.title)
		}
		if got.Agent != tc.agent {
			t.Fatalf("selected %s: agent = %q, want %q", tc.title, got.Agent, tc.agent)
		}
		if fieldLabel := "Message " + tc.agent.DisplayName(); !hasHit(sess, fieldLabel) {
			t.Errorf("no %q for %s", fieldLabel, tc.title)
		}
		if !sess.HasText(tc.expect) {
			t.Errorf("branch %q not rendered for %s", tc.expect, tc.title)
		}
	}
}

func TestWorkspaceFilterChips(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	if err := sess.ClickLabel("website"); err != nil {
		t.Fatalf("click website chip: %v", err)
	}
	if app.SelectedWorkspace() != "ws-website" {
		t.Fatalf("selectedWorkspace = %q, want ws-website", app.SelectedWorkspace())
	}
	if !sess.HasText("Hero images") {
		t.Error("expected website session Hero images to remain visible")
	}
	if sess.HasText("Settings store in Go") {
		t.Error("expected herdr session to be filtered out when website chip is selected")
	}

	if err := sess.ClickLabel("All"); err != nil {
		t.Fatalf("click All chip: %v", err)
	}
	if app.SelectedWorkspace() != "" {
		t.Fatalf("selectedWorkspace = %q, want empty (All)", app.SelectedWorkspace())
	}
	if !sess.HasText("Settings store in Go") {
		t.Error("expected herdr session back after selecting All")
	}
}

func TestStepsGroupExpandAndFramelessDiffNoRawJSON(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	// Expand the "Edited 2 files" StepsGroup in Claude's Relay backoff session.
	if err := sess.ClickLabel("Edited 2 files"); err != nil {
		t.Fatalf("click Edited 2 files: %v", err)
	}
	if err := sess.Rest(); err != nil {
		t.Fatalf("Rest: %v", err)
	}
	if !sess.HasText("electron/relay/client.ts") {
		t.Fatal("expanded StepsGroup should reveal flat Edit tool row")
	}

	// Expand the Edit tool row to reveal line-numbered red/green diff.
	if err := sess.ClickLabel("Edit electron/relay/client.ts"); err != nil {
		t.Fatalf("click Edit tool row: %v", err)
	}
	// Scroll to bottom of chat stream so the full expanded diff is inside the viewport.
	ps := app.pane("s-claude-relay")
	ps.scrollToEnd = true
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame after diff expand: %v", err)
	}
	if !sess.HasText("scheduleReconnect") {
		t.Fatalf("expanded Edit tool should render diff lines containing scheduleReconnect; texts=%v", sess.Texts())
	}

	// Expand "Read 1 file, searched once" and click Read to verify key-value fields (never raw JSON).
	ps.scroller.Offset = 0
	ps.scrollToEnd = false
	app.ExpandStepGroup("s-claude-relay", "c1-th1", true)
	app.ExpandToolCall("s-claude-relay", "tc-c1-read", true)
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame: %v", err)
	}
	if !sess.HasText("file_path") || !sess.HasText("1–184") {
		t.Fatal("expanded Read tool should render human-readable key-value fields")
	}
	for _, txt := range sess.Texts() {
		if strings.Contains(txt, `{"file_path"`) {
			t.Fatalf("found raw JSON blob in UI: %q", txt)
		}
	}
}

func TestPromptBannerKeyboardAndConfirmFlow(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight, PromptGuard: -1})

	// Initial session is Claude Relay backoff with "Do you want to proceed?" prompt.
	if !sess.HasText("Do you want to proceed?") {
		t.Fatal("expected initial Claude permission PromptBanner")
	}

	click(t, sess, "Show terminal")
	if app.ViewMode() != ViewTerminal {
		t.Fatal("the banner must lead to the terminal")
	}
	app.SetViewMode(ViewChat)
	if err := sess.Frame(); err != nil {
		t.Fatal(err)
	}

	// Move highlight down with Down arrow, then back up with Up arrow, then press Enter to confirm option 1 ("Yes").
	if err := sess.Keys("down"); err != nil {
		t.Fatalf("key down: %v", err)
	}
	ps := app.pane("s-claude-relay")
	if ps.prompt.kbIndex != 1 {
		t.Fatalf("kbIndex after down = %d, want 1", ps.prompt.kbIndex)
	}
	if err := sess.Keys("up"); err != nil {
		t.Fatalf("key up: %v", err)
	}
	if ps.prompt.kbIndex != 0 {
		t.Fatalf("kbIndex after up = %d, want 0", ps.prompt.kbIndex)
	}
	if err := sess.Keys("enter"); err != nil {
		t.Fatalf("key enter: %v", err)
	}

	var got core.Session
	await(t, sess, "the dialog to close", func() bool {
		got, _ = app.Backend().Session("s-claude-relay")
		return got.PendingPrompt == nil
	})
	if got.Status != core.StatusDone {
		t.Fatalf("status after approval = %q, want done", got.Status)
	}
}

func TestPromptBannerMultiSelectAndCommandFold(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeLight})

	// Switch to Antigravity (agy) "Hero images" multi-select checkbox prompt.
	if err := sess.ClickLabel("Hero images"); err != nil {
		t.Fatalf("select Hero images: %v", err)
	}
	if !sess.HasText("Which image formats should the hero build script emit?") {
		t.Fatal("expected AGY AskUserQuestion PromptBanner")
	}
	checked := func() (n int) {
		for _, on := range app.pane("s-agy-hero").prompt.checks {
			if on {
				n++
			}
		}
		return n
	}
	if n := checked(); n != 2 {
		t.Fatalf("%d checkboxes are ticked at first, want 2", n)
	}

	// Toggle option 3 ("PNG fallback") checkbox on.
	if err := sess.ClickLabel("PNG fallback"); err != nil {
		t.Fatalf("toggle PNG fallback: %v", err)
	}
	if n := checked(); n != 3 {
		t.Fatalf("%d checkboxes are ticked, want 3", n)
	}

	// Submit multi-select selection.
	if err := sess.ClickLabel("Submit selection"); err != nil {
		t.Fatalf("click Submit selection: %v", err)
	}
	await(t, sess, "the dialog to close", func() bool {
		got, _ := app.Backend().Session("s-agy-hero")
		return got.PendingPrompt == nil
	})

	// Verify >12 line command folding directly on a synthetic prompt.
	var longCmd strings.Builder
	for i := 1; i <= 16; i++ {
		longCmd.WriteString("echo step\n")
	}
	cmdStr := longCmd.String()
	q := "Run long deploy script?"
	store := app.Backend().(*DemoStore)
	store.mu.Lock()
	store.sessions[0].Status = core.StatusBlocked
	store.sessions[0].PendingPrompt = &core.PendingPrompt{
		Agent:    core.AgentClaude,
		Question: &q,
		Context:  &core.PromptContext{Title: "Bash command", Command: &cmdStr},
		Options:  []core.PromptOption{{Number: "1", Label: "Approve", Selected: true}},
		Cancel:   true,
	}
	id := store.sessions[0].ID
	store.mu.Unlock()
	app.SelectSession(id)
	if err := sess.Frame(); err != nil {
		t.Fatalf("Frame: %v", err)
	}
	if !sess.HasText("Show all") {
		t.Fatal("command >12 lines should show 'Show all' fold toggle")
	}
	if err := sess.ClickLabel("Show all 17 lines"); err != nil {
		t.Fatalf("click Show all: %v", err)
	}
	if !sess.HasText("Show less") {
		t.Fatal("expanded command should switch toggle to 'Show less'")
	}
}

func TestWorkingCapsuleStopAndComposerSend(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeDark})

	// Select Codex working session -> Working Capsule with Stop button should render.
	if err := sess.ClickLabel("Settings store in Go"); err != nil {
		t.Fatalf("select Codex session: %v", err)
	}
	if !sess.HasText("Running go test -race ./internal/settings/...") {
		t.Fatal("expected Working Capsule status text for Codex session")
	}
	if err := sess.ClickLabel("Stop"); err != nil {
		t.Fatalf("click Stop: %v", err)
	}
	await(t, sess, "the turn to stop", func() bool {
		got, _ := app.Backend().Session("s-codex-settings")
		return got.Status == core.StatusIdle
	})

	// Type into unified composer and send.
	if err := sess.ClickLabel("Message Codex"); err != nil {
		t.Fatalf("focus composer: %v", err)
	}
	if err := sess.Type("Add a benchmark for Save"); err != nil {
		t.Fatalf("type draft: %v", err)
	}
	if err := sess.ClickLabel("Send"); err != nil {
		t.Fatalf("click Send: %v", err)
	}
	await(t, sess, "the message in the chat", func() bool {
		return slices.ContainsFunc(app.Backend().ChatPage("s-codex-settings", 20).Items, func(it core.ChatItem) bool {
			return it.Kind == core.ItemUser && strings.Contains(it.Text, "Add a benchmark for Save")
		})
	})
}

func hasHit(sess *headless.Session, label string) bool {
	_, ok := sess.Hit(label)
	return ok
}

func TestTerminalViewToggleAndNewSessionLauncherAll5CLIs(t *testing.T) {
	app, sess := openTestSession(t, Options{Mode: theme.ModeSoftDark})

	// Switch to Terminal view via header segmented toggle.
	if err := sess.ClickLabel("Terminal"); err != nil {
		t.Fatalf("click Terminal segment: %v", err)
	}
	if app.ViewMode() != ViewTerminal {
		t.Fatalf("viewMode = %v, want ViewTerminal", app.ViewMode())
	}
	if sess.HasText("PTY ·") {
		t.Fatal("terminal dimensions still visible")
	}
	for _, hit := range sess.Snapshot().Hits {
		switch hit.Label {
		case "Send Ctrl+C", "Send Esc", "Send Enter":
			t.Errorf("unexpected terminal footer button %q", hit.Label)
		}
	}

	// Switch back to Chat view.
	if err := sess.ClickLabel("Chat"); err != nil {
		t.Fatalf("click Chat segment: %v", err)
	}
	if app.ViewMode() != ViewChat {
		t.Fatalf("viewMode = %v, want ViewChat", app.ViewMode())
	}

	// Launch a new session for every supported CLI agent from the panel of New chat.
	for _, ag := range core.AllAgents() {
		if err := sess.ClickLabel("New chat"); err != nil {
			t.Fatalf("open launcher for %s: %v", ag, err)
		}
		if err := sess.ClickLabel("New " + ag.DisplayName() + " chat"); err != nil {
			t.Fatalf("launch %s: %v", ag, err)
		}
		cur, ok := app.Backend().Session(app.ActiveSessionID())
		if !ok || cur.Agent != ag {
			t.Fatalf("active session after launching %s: got %+v", ag, cur)
		}
	}
}

func TestDiffAndSyntaxHighlightHelpers(t *testing.T) {
	lines := computeLineDiff("a\nb\nc\n", "a\nb2\nc\nd\n")
	var dels, adds int
	for _, l := range lines {
		if l.op == '-' {
			dels++
		} else if l.op == '+' {
			adds++
		}
	}
	if dels != 1 || adds != 2 {
		t.Fatalf("diff counts = (%d del, %d add), want (1, 2)", dels, adds)
	}

	ulines := parseUnifiedDiff("--- a/x.go\n+++ b/x.go\n@@ -10,2 +10,2 @@\n-old\n+new\n ctx\n")
	if len(ulines) != 3 || ulines[0].oldLine != 10 || ulines[1].newLine != 10 {
		t.Fatalf("unexpected unified diff lines: %+v", ulines)
	}

	runs := highlightCodeLine("go", `func main() { x := "hi" // 42 }`, nil)
	if len(runs) < 3 {
		t.Fatalf("expected >= 3 highlighted runs, got %+v", runs)
	}
}
