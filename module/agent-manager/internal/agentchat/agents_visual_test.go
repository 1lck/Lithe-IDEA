//go:build vivahead && lithevisual

package agentchat

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/ui"
)

// TestVisualAgents captures the Agent tool window of a synthetic agent plugin: a conversation
// waiting for a permission answer, with its plan, a tool call and the usage line, and the
// History tab listing recorded sessions. Every name, path and text is made up for the capture.
func TestVisualAgents(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "zh-Hans"}, {"dark", "en"}, {"light", "zh-Hans"}, {"light", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "shop")
			if err := os.MkdirAll(filepath.Join(root, "src"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "src", "order.go"), []byte("package shop\n"), 0600); err != nil {
				t.Fatal(err)
			}
			// A picture in the project the finished conversation's prompt carries, and one pasted
			// into the prompt field, saved where the window keeps pasted pictures.
			if err := os.WriteFile(filepath.Join(root, "cart-total.png"), attachmentPNG(t, 240, 160), 0600); err != nil {
				t.Fatal(err)
			}
			pasted := t.TempDir()
			if err := os.WriteFile(filepath.Join(pasted, "paste-1.png"), attachmentPNG(t, 200, 200), 0600); err != nil {
				t.Fatal(err)
			}
			h, session := newVisualHarness(t, windowOptions{core: &agentstest.Core{}, language: look.language, light: look.theme == "light", width: 1440, height: 900})
			h.app.pasteDirectory = func() (string, error) { return pasted, nil }
			h.open(root)
			h.settleChain()

			v := &h.app.agentsView
			v.catalog = []agents.CatalogAgent{
				{PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample Agent", Tool: "sample-cli",
					Modes: []string{"native"}, Forms: []string{"conversation", "terminal"}, ReadsSessions: true, MayRun: true,
					MayReadSessions: true, Update: &agents.Update{Arguments: []string{"update"}}},
				{PluginID: "dev.lithe.test.other", AgentID: "other", DisplayName: "Other Agent", Tool: "other-cli",
					Modes: []string{"native"}, Forms: []string{"conversation"}, ReadsSessions: true, MayRun: true, MayReadSessions: true},
			}
			v.configured = true
			v.conversations = []*Conversation{sampleConversation(v.catalog[0])}
			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			// The pointer leaves the stripe button, so its tooltip does not show over the scenes.
			if err := h.driver.Move(720, 450); err != nil {
				t.Fatal(err)
			}

			// The scenes change the window's state directly, so each one asks for a frame first.
			shot := func(scene string) {
				t.Helper()
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "agents-"+scene+"-"+look.theme+"-"+look.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			// Add a ToolDiff to the pending edit call so the chat capture also exercises the
			// pre-approval inline diff preview.
			h.redraw()
			h.settleChain()
			shot("chat")

			// A finished conversation: earlier prompts, a turn whose steps fold under its reply,
			// the files it changed, and the model and reasoning effort it runs with.
			done := sampleFinishedConversation(v.catalog[0], root)
			v.conversations = append(v.conversations, done)
			h.app.selectConversation(done)
			shot("chat-done")
			failed := &Conversation{
				agent: v.catalog[0], cliPath: "/example/bin/sample-cli", cliUpdateNotice: 2,
				transcript: agents.NewTranscript("cli-update-example", v.catalog[0].PluginID, v.catalog[0].AgentID),
			}
			failed.transcript.AgentVersion = "1.4.0"
			failed.transcript.Model = "sample-model"
			failed.transcript.Entries = []agents.Entry{
				{Kind: agents.EntryUser, Serial: 1, Turn: 1, Text: "Summarize the project."},
				{Kind: agents.EntryNotice, Serial: 2, Turn: 1, Level: "warning", Code: agents.CLIUpdateRequired},
			}
			h.app.aiWindow.ReportCLIRecovery(agents.CLIRecovery{
				Agent: failed.agent.Key(), Workspace: root, Path: failed.cliPath, Version: "1.4.0", Model: "sample-model",
			})
			v.conversations = append(v.conversations, failed)
			h.app.selectConversation(failed)
			shot("cli-recovery")
			v.conversations = v.conversations[:len(v.conversations)-1]
			h.app.selectConversation(done)
			done.settingsOpen = true
			shot("chat-settings")
			done.settingsPage = "approval"
			shot("chat-settings-mode")
			done.settingsPage = ""
			done.settingsOpen = false
			done.contextOpen = true
			shot("chat-context")
			done.contextOpen = false
			done.navCard = 1
			shot("chat-prompts")
			done.navCard = 0
			// The steps of the last turn, shown as a completed turn shows them: its thought, the
			// file it read, the command it ran opened to its output, the files it edited.
			for _, entry := range done.transcript.Entries {
				if entry.Turn == 3 && entry.ToolKind == "execute" {
					done.toggleExpanded(entry.Serial)
				}
			}
			done.layRows()
			// The list scrolls to the line heading the turn by the heights it knows, so the scroll
			// is asked again once the rows on the way were measured.
			worked := slices.IndexFunc(done.rows, func(row agentRow) bool { return row.kind == agentRowWorked && row.turn == 3 })
			for range 3 {
				done.list.ScrollTo(worked, ui.ListStart)
				h.redraw()
				h.settleChain()
			}
			shot("chat-steps")
			h.app.openAgentTab(h.app.project(), done)
			shot("chat-tab")
			// With the tool window closed the tab is wide: the rail of conversations, the
			// overview card, then the plan and changes docked on the right.
			agentsWindow := func(open bool) {
				if h.window.toolOpen != open {
					h.window.setToolOpen(!h.window.toolOpen)
				}
			}
			agentsWindow(false)
			shot("chat-tab-wide")
			done.inspector.open = true
			shot("chat-tab-inspector")
			done.inspector.open = false
			history := sampleAgentHistory(root, time.Now())
			done.historyPanel = &history
			done.historyOpen = true
			shot("chat-tab-history")
			agentsWindow(true)
			// The tab's History is its own: the tool window beside it keeps its conversation.
			shot("chat-tab-history-beside-sidebar")
			done.historyOpen = false
			// The tab's plan and changes are its own: the tool window beside it keeps showing its
			// conversation without them.
			done.inspector.open = true
			shot("chat-tab-inspector-beside-sidebar")
			done.inspector.open = false
			// The next prompt with a pasted picture and a project file attached.
			done.prompt = "Round the invoice the same way"
			done.attachments = []string{filepath.Join(pasted, "paste-1.png"), filepath.Join(root, "src", "order.go")}
			shot("chat-attachments")
			done.prompt, done.attachments = "", nil
			// Move the remaining conversation into an editor tab too so the sidebar shows the
			// all-in-editor overview with waiting status and jump/dock controls.
			h.app.openAgentTab(h.app.project(), v.conversations[0])
			shot("sidebar-all-in-editor")
			h.app.dockAgentTab(h.app.project(), v.conversations[0])
			h.app.dockAgentTab(h.app.project(), done)
			h.app.selectConversation(v.conversations[0])

			now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC).UnixMilli()
			v.tab = agentsTabHistory
			v.history = sampleAgentHistory(root, time.Now())
			shot("history")

			at := center(h.shownText(v.history.sessions[0].Title))
			if err := h.driver.Move(at.X, at.Y); err != nil {
				t.Fatal(err)
			}
			shot("history-actions")
			h.hitLabeled(h.shared("desktop.agents.history.archive"))
			h.hitLabeled(h.shared("desktop.agents.history.delete"))
			v.history.archived = true
			for i := range v.history.sessions {
				v.history.sessions[i].Archived = true
			}
			shot("history-archived")
			h.hitLabeled(h.shared("desktop.agents.history.unarchive"))
			if err := h.driver.Move(720, 450); err != nil {
				t.Fatal(err)
			}
			target := v.history.sessions[0]
			target.FileCount = 4
			v.history.removal = &agentHistoryRemoval{session: target, files: make([]agents.SessionFile, target.FileCount)}
			shot("history-delete")
			h.hitLabeled(h.shared("desktop.files.moveToTrash"))
			v.history = sampleAgentHistory(root, time.Now())

			v.history.query, v.history.searched = "discount", "discount"
			v.history.hits = map[string]agents.SearchHit{agentSessionKey("dev.lithe.test.other/other", "s2"): {
				Agent: "dev.lithe.test.other/other", PluginID: "dev.lithe.test.other", AgentID: "other", SessionID: "s2",
				Path: "s2.jsonl", Range: agents.ByteRange{Start: 100, End: 180}, AtMs: time.Now().Add(-90 * time.Minute).UnixMilli(),
			}}
			v.history.previews.store(agentPreviewKey{agent: "dev.lithe.test.other/other", path: "s2.jsonl", start: 100, end: 180},
				agentPreview{role: "user", text: "Add a discount rule that takes 10% off carts over 100 and never stacks with a coupon"})
			v.history.sessions = v.history.sessions[1:2]
			v.history.total = 1
			v.history.rebuildRows()
			shot("history-search")

			v.history = sampleAgentHistory(root, time.Now())
			v.history.scope = agentScopeAll
			v.history.hidden = map[string]bool{"dev.lithe.test.other/other": true}
			v.history.popup = agentPopupFilter
			shot("history-filter")

			v.history = sampleAgentHistory(root, time.Now())
			v.history.syncs[1].failure = "permission denied"
			shot("history-refresh-failed")

			record := h.app.recordViewer(&agentRecord{
				agent: "dev.lithe.test.agent/sample", pluginID: "dev.lithe.test.agent", agentID: "sample", sessionID: "s1",
				title: "Order total rounding", path: "s1.jsonl", size: 4096, start: 4096, low: 4096, next: 4096, cwd: root,
			})
			v.history.record = record
			recorded := agents.RecordPage{Start: 0, End: 4096,
				Messages: []agents.RecordedMessage{
					{ID: "u1", Role: "user", Text: "Why does the order total lose a cent on large carts?", AtMs: now - 600_000},
					{ID: "t1", Role: "tool", ToolCallID: "call-1", ToolName: "Read", Title: "Read src/order.go", ToolKind: "read", Status: "pending", AtMs: now - 598_000},
					{ID: "t1r", Role: "tool", ToolCallID: "call-1", Status: "completed", Text: "func Total(items []Item) float64 {", AtMs: now - 597_000},
					{ID: "a1", Role: "assistant", Text: "Total adds prices as float64, so each addition can round. Summing integer cents keeps every cart exact.", AtMs: now - 590_000},
					{ID: "u2", Role: "user", Text: "Fix it and add a test.", AtMs: now - 500_000},
					{ID: "t2", Role: "tool", ToolCallID: "call-2", Title: "Edit src/order.go", ToolKind: "edit", Status: "completed", AtMs: now - 450_000},
					{ID: "a2", Role: "assistant", Text: "Changed `Total` to sum cents and added a test with a 10,000-item cart.", AtMs: now - 420_000},
				},
			}
			projected := agents.NewClient(core.NewClient())
			id, err := projected.OpenRecordView(context.Background(), "", root)
			if err != nil {
				t.Fatal(err)
			}
			defer projected.ReleaseView(context.Background(), id)
			recorded, err = projected.InstallRecordPage(context.Background(), id, 1, recorded, true, false, 0)
			if err != nil {
				t.Fatal(err)
			}
			h.app.applyRecordPage(record, recorded, true, nil)
			shot("record")
			// The viewer is a conversation to go on with: a message typed under it resumes the
			// session and is sent once the CLI takes it.
			record.conversation.prompt = "Also check the discount calculation"
			shot("record-typed")
			record.continuing = true
			shot("record-continuing")
			record.continuing = false
			// Focusing the field resumed the session in the background: its settings show
			// under the field, to change before the message is sent.
			warm := sampleFinishedConversation(v.catalog[0], root)
			warm.resumeID = "s1"
			v.conversations = append(v.conversations, warm)
			record.warmed = true
			shot("record-settings")
			v.conversations = v.conversations[:len(v.conversations)-1]
			record.warmed, record.conversation.prompt = false, ""
			resumed := &Conversation{agent: v.catalog[0], transcript: agents.NewTranscript("restored-1", v.catalog[0].PluginID, v.catalog[0].AgentID),
				resumed: true, resumeID: "s1"}
			h.app.applyResumeHistory(resumed, &agentResumeHistory{session: agents.RecordedSession{
				Agent: record.agent, PluginID: record.pluginID, AgentID: record.agentID, SessionID: "s1", Path: "s1.jsonl", ReadBytes: 4096, Title: record.title,
			}, page: recorded})
			agentstest.Prompt(resumed.transcript, "Continue by checking the discount calculation")
			v.conversations = append(v.conversations, resumed)
			v.history.record = nil
			h.app.selectConversation(resumed)
			v.tab = agentsTabChat
			shot("chat-resumed")
			h.app.selectConversation(v.conversations[0])

			v.history.record = nil
			v.tab = agentsTabChat
			h.app.notifyAgentToolMissing(v.catalog[1])
			shot("cli-missing")
		})
	}
}

// sampleAgentHistory is a History tab listing made-up sessions of the two synthetic agents in
// root and a sibling directory, with their previews read and a refresh just done.
func sampleAgentHistory(root string, now time.Time) agentHistory {
	other := filepath.Join(filepath.Dir(root), "shop-admin")
	ago := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	span := func(start uint64) *agents.ByteRange { return &agents.ByteRange{Start: start, End: start + 80} }
	sessions := []agents.RecordedSession{
		{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s1", Path: "s1.jsonl", Cwd: root,
			Title: "Order total rounding", StartedAtMs: ago(26 * time.Hour), UpdatedAtMs: ago(90 * time.Second), AgentVersion: "2.4.1",
			MessageCount: 1284, SubagentCount: 3, Model: "sample-large-2", LastMessageRange: span(0)},
		{Agent: "dev.lithe.test.other/other", PluginID: "dev.lithe.test.other", AgentID: "other", SessionID: "s2", Path: "s2.jsonl", Cwd: root,
			Title: "Add a discount rule", StartedAtMs: ago(5 * time.Hour), UpdatedAtMs: ago(90 * time.Minute),
			MessageCount: 312, Model: "other-fast-1", LastMessageRange: span(0)},
		{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s3", Path: "s3.jsonl", Cwd: root,
			Title: "Explain the checkout flow", StartedAtMs: ago(50 * time.Hour), UpdatedAtMs: ago(49 * time.Hour),
			MessageCount: 46, SubagentCount: 1, Model: "sample-large-2", LastMessageRange: span(0)},
		{Agent: "dev.lithe.test.agent/sample", PluginID: "dev.lithe.test.agent", AgentID: "sample", SessionID: "s4", Path: "s4.jsonl", Cwd: other,
			Title: "Admin login rate limit", StartedAtMs: ago(80 * time.Hour), UpdatedAtMs: ago(75 * time.Hour),
			MessageCount: 1, Model: "sample-large-2", LastMessageRange: span(0)},
	}
	history := agentHistory{loaded: true, sessions: sessions, total: uint64(len(sessions)),
		groupCounts: map[string]uint64{root: 3, other: 1}, refreshedAt: now.Add(-20 * time.Second),
		syncs: []agentSyncResult{
			{agent: "Sample Agent"},
			{agent: "Other Agent"},
		}}
	previews := []agentPreview{
		{role: "assistant", text: "Total now sums integer cents, so a 10,000-item cart keeps every cent; the new test covers carts over the float64 limit and the refund path."},
		{role: "user", text: "Add a discount rule that takes 10% off carts over 100 and never stacks with a coupon"},
		{role: "assistant", text: "Checkout validates the cart, reserves stock, charges the card and then writes the order, rolling back the reservation if the charge fails."},
		{role: "tool", toolName: "Bash", text: "go test ./admin/... ok 0.8s"},
	}
	for i, session := range sessions {
		key, _ := history.previewKeyOf(session)
		history.previews.store(key, previews[i])
	}
	history.rebuildRows()
	return history
}

// sampleConversation is a conversation with agent in the middle of a turn: the prompt, a
// thought, a reply, a finished tool call, a plan, a permission request and the usage so far.
func sampleConversation(agent agents.CatalogAgent) *Conversation {
	t := agents.NewTranscript("agent-1", agent.PluginID, agent.AgentID)
	agentstest.Event(t, agents.Event{Kind: "session", AgentSessionID: "sample-session", Model: "sample-model"})
	agentstest.Prompt(t, "Why does the order total lose a cent on large carts?")
	agentstest.Accept(t, 1)
	agentstest.Event(t, agents.Event{Kind: "message", Turn: 1, Role: "thought", MessageID: "t1", Text: "The total is summed in float64 before rounding."})
	agentstest.Event(t, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "c1", Status: "completed", ToolKind: "read", Title: "Read src/order.go",
		Locations: []agents.ToolLocation{{Path: "src/order.go", Line: 42}}, Output: "func Total(items []Item) float64 {\n\tsum := 0.0\n\tfor _, item := range items {\n\t\tsum += item.Price\n\t}\n\treturn math.Round(sum*100) / 100\n}"})
	agentstest.Event(t, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1", Text: "Total adds prices as float64, so each addition can round. Summing integer cents keeps every cart exact."})
	agentstest.Event(t, agents.Event{Kind: "plan", Entries: []agents.PlanEntry{
		{Content: "Store prices as integer cents", Status: "completed"},
		{Content: "Change Total to sum cents", Status: "inProgress"},
		{Content: "Add a test with a large cart", Status: "pending"},
	}})
	oldOrder := "func Total(items []Item) float64 {\n\tsum := 0.0\n\tfor _, item := range items {\n\t\tsum += item.Price\n\t}\n\treturn math.Round(sum*100) / 100\n}\n"
	newOrder := "func Total(items []Item) float64 {\n\tvar cents int64\n\tfor _, item := range items {\n\t\tcents += item.Cents\n\t}\n\treturn float64(cents) / 100\n}\n"
	agentstest.Event(t, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "c2", Status: "pending", ToolKind: "edit", Title: "Edit src/order.go",
		Locations: []agents.ToolLocation{{Path: "src/order.go", Line: 42}},
		Diff:      &agents.ToolDiff{Path: "src/order.go", OldText: &oldOrder, NewText: newOrder}})
	agentstest.Event(t, agents.Event{Kind: "permissionRequested", Turn: 1, Permission: "p1", Title: "Edit src/order.go", ToolCallID: "c2", Options: []agents.PermissionOption{
		{ID: "allow", Label: "Allow", OptionKind: "allowOnce"},
		{ID: "allowSession", Label: "Allow for this session", OptionKind: "allowAlways"},
		{ID: "reject", Label: "Reject", OptionKind: "rejectOnce"},
	}})
	cost := 0.42
	agentstest.Event(t, agents.Event{Kind: "usage", ContextUsed: 18_400, ContextWindow: 200_000, Tokens: agents.Tokens{Input: 12_000, Output: 1_800, CacheRead: 4_600}, CostUSD: &cost})
	return &Conversation{agent: agent, transcript: t, seen: 1}
}

// sampleFinishedConversation is a conversation with agent whose third turn has ended: two short
// turns before it, then one asked with root's cart-total.png attached that read, ran and changed
// files in root for 17 minutes, with the session's settings, the context used and the account's
// usage limits.
func sampleFinishedConversation(agent agents.CatalogAgent, root string) *Conversation {
	t := agents.NewTranscript("agent-2", agent.PluginID, agent.AgentID)
	conversation := &Conversation{agent: agent, transcript: t, seen: 1}
	start := time.Now().Add(-40 * time.Minute)
	conversation.sentAt = start
	agentstest.Event(t, agents.Event{Kind: "session", AgentSessionID: "sample-session-2", Model: "sample-large-2"})
	agentstest.Event(t, agents.Event{Kind: "configOptions", ConfigOptions: []agents.ConfigOption{
		{ID: "model", Name: "Model", Category: "model", CurrentValue: "sample-large-2", Options: []agents.ConfigValue{
			{Value: "sample-large-2", Name: "Sample Large 2", Description: "Deep reasoning for large changes"},
			{Value: "sample-fast-2", Name: "Sample Fast 2", Description: "Quick answers and small edits"},
			{Value: "sample-mini", Name: "Sample Mini"},
		}},
		{ID: "effort", Name: "Effort", Category: "thoughtLevel", CurrentValue: "high", Options: []agents.ConfigValue{
			{Value: "low", Name: "Low"}, {Value: "medium", Name: "Medium"}, {Value: "high", Name: "High"}, {Value: "max", Name: "Max"},
		}},
		// The agent names its modes and the setting itself; the host shows them as given.
		{ID: "approval", Name: "Approval mode", Category: "mode", CurrentValue: "ask", Options: []agents.ConfigValue{
			{Value: "ask", Name: "Ask first", Description: "Ask before edits and commands"},
			{Value: "edits", Name: "Edit freely", Description: "Edit files without asking"},
			{Value: "plan", Name: "Plan only", Description: "Plan without editing files or running commands"},
			{Value: "auto", Name: "Auto", Description: "A safety check approves routine actions and asks about risky ones"},
		}},
	}})
	turn := func(n uint64, at time.Time, prompt string, events []agents.Event, took time.Duration, attachments ...string) {
		agentstest.Prompt(t, prompt, attachments...)
		agentstest.Accept(t, n)
		conversation.timeTurns(at)
		for _, event := range events {
			event.Turn = n
			agentstest.Event(t, event)
		}
		agentstest.Event(t, agents.Event{Kind: "turnEnded", Turn: n, Reason: "completed"})
		conversation.timeTurns(at.Add(took))
	}
	turn(1, start, "Where is the order total computed?", []agents.Event{
		{Kind: "toolCall", ToolCallID: "a1", ToolKind: "search", Status: "completed", Title: "Search Total("},
		{Kind: "message", Role: "assistant", MessageID: "r1", Text: "`Total` in `src/order.go` sums the item prices; checkout and the invoice both call it."},
	}, 40*time.Second)
	turn(2, start.Add(5*time.Minute), "Why does it lose a cent on large carts?", []agents.Event{
		{Kind: "message", Role: "assistant", MessageID: "r2", Text: "It adds `float64` prices, so each addition may round. Over thousands of items the errors add up to a cent."},
	}, 25*time.Second)
	order := filepath.Join(root, "src", "order.go")
	oldCode := "func Total(items []Item) float64 {\n\tsum := 0.0\n\tfor _, item := range items {\n\t\tsum += item.Price\n\t}\n\treturn math.Round(sum*100) / 100\n}\n"
	newCode := "func Total(items []Item) float64 {\n\tvar cents int64\n\tfor _, item := range items {\n\t\tcents += item.Cents\n\t}\n\treturn float64(cents) / 100\n}\n"
	turn(3, start.Add(10*time.Minute), "Fix it and add a test with a large cart\nKeep the public signature of Total.", []agents.Event{
		{Kind: "message", Role: "thought", MessageID: "t3", Text: "Sum integer cents, convert once at the end."},
		{Kind: "toolCall", ToolCallID: "c1", ToolKind: "read", Status: "completed", Title: "Read src/order.go", Locations: []agents.ToolLocation{{Path: order, Line: 12}}},
		{Kind: "toolCall", ToolCallID: "c2", ToolKind: "execute", Status: "completed", Title: "Run the order total tests",
			Command: "go test ./src -run TestTotal",
			Output:  "=== RUN   TestTotalEmpty\n--- PASS: TestTotalEmpty (0.00s)\n=== RUN   TestTotalSingle\n--- PASS: TestTotalSingle (0.00s)\n=== RUN   TestTotalLargeCart\n--- FAIL: TestTotalLargeCart (0.00s)\n    order_test.go:14: Total = 999.99, want 1000.00\nFAIL\nexit status 1"},
		{Kind: "toolCall", ToolCallID: "c3", ToolKind: "edit", Status: "completed", Title: "Edit src/order.go", Locations: []agents.ToolLocation{{Path: order}},
			Diff: &agents.ToolDiff{Path: order, OldText: &oldCode, NewText: newCode}},
		{Kind: "toolCall", ToolCallID: "c4", ToolKind: "edit", Status: "completed", Title: "Edit src/order_test.go", Locations: []agents.ToolLocation{{Path: filepath.Join(root, "src", "order_test.go")}}},
		{Kind: "toolCall", ToolCallID: "c5", ToolKind: "execute", Status: "completed", Title: "go test ./..."},
		{Kind: "message", Role: "assistant", MessageID: "r3", Text: "## Fixed\n\n`Total` now sums **integer cents** and converts once:\n\n" +
			"- prices are read as cents, so no addition rounds\n- the signature stays `func Total(items []Item) float64`\n\n" +
			"```go\ncents := int64(0)\nfor _, item := range items {\n\tcents += item.Cents\n}\nreturn float64(cents) / 100\n```\n\n" +
			"`TestTotalLargeCart` adds 10,000 items at 0.10 and expects exactly 1000.00."},
	}, 17*time.Minute+7*time.Second, filepath.Join(root, "cart-total.png"))
	agentstest.Event(t, agents.Event{Kind: "usage", ContextUsed: 58_400, ContextWindow: 200_000, Tokens: agents.Tokens{Input: 41_000, Output: 6_200, CacheRead: 11_200}})
	agentstest.Event(t, agents.Event{Kind: "rateLimits", Windows: []agents.RateWindow{
		{ID: "primary", UsedPercent: 32, WindowMinutes: 300, ResetsAtMs: time.Now().Add(2 * time.Hour).UnixMilli()},
		{ID: "secondary", UsedPercent: 61, WindowMinutes: 7 * 24 * 60, ResetsAtMs: time.Now().Add(3 * 24 * time.Hour).UnixMilli()},
	}})
	return conversation
}

// TestVisualAgentsEmpty captures the empty Agents tool window with its Marketplace and AI
// Management action buttons across themes and languages.
func TestVisualAgentsEmpty(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{
		{"dark", "zh-Hans"}, {"dark", "en"}, {"light", "zh-Hans"}, {"light", "en"},
	} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			h, session := newVisualHarness(t, windowOptions{core: &agentstest.Core{}, language: look.language, light: look.theme == "light", width: 420, height: 640})
			h.open(t.TempDir())
			h.window.post(func() {
				h.app.SetCatalog(nil, true)
				h.window.setToolOpen(true)
			})
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "agents-empty-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
