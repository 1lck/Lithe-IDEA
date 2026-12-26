package agentchat

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
)

// TestAgentPermissionCardLongCommandKeepsOptionsVisible is the regression for #3167: a long
// command in the shared permission card scrolls inside a bounded viewport, keeps the whole
// command available, and leaves every answer button clickable in narrow sidebars, short windows
// and editor tabs.
func TestAgentPermissionCardLongCommandKeepsOptionsVisible(t *testing.T) {
	multiline := "first-line-of-command\n" + strings.Repeat("continued-command-line with many arguments\n", 35) + "END_OF_LONG_COMMAND"
	cases := []struct {
		name       string
		width      int
		height     int
		editorTab  bool
		command    string
		answer     string
		optionID   string
		optionKind string
	}{
		{
			name: "narrow_sidebar_long_single_line", width: 420, height: 560,
			command: strings.Repeat("argument-for-a-very-long-command ", 45) + "END_OF_LONG_COMMAND",
			answer:  "✓ Allow", optionID: "allow-long", optionKind: "allowOnce",
		},
		{
			name: "short_window_multiline_command", width: 420, height: 420,
			command: multiline,
			answer:  "× Deny", optionID: "reject-long", optionKind: "rejectOnce",
		},
		{
			name: "short_window_multiline_allow", width: 420, height: 420,
			command: multiline,
			answer:  "✓ Allow", optionID: "allow-long", optionKind: "allowOnce",
		},
		{
			name: "editor_tab_long_command", width: 640, height: 560, editorTab: true,
			command: strings.Repeat("editor-tab-command-argument ", 45) + "END_OF_LONG_COMMAND",
			answer:  "✓ Allow", optionID: "allow-long", optionKind: "allowOnce",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conversation := liveConversation("agent-permission-long")
			conversation.agent = agents.CatalogAgent{
				PluginID: "dev.lithe.test.agent", AgentID: "sample", DisplayName: "Sample Agent",
			}
			agentstest.Prompt(conversation.transcript, "Run the command")
			agentstest.Accept(conversation.transcript, 1)
			agentstest.Event(conversation.transcript, agents.Event{
				Kind: "toolCall", Turn: 1, ToolCallID: "long-call", ToolKind: "execute",
				Status: "inProgress", Title: "Run long command", Command: tc.command,
			})
			agentstest.Event(conversation.transcript, agents.Event{
				Kind: "permissionRequested", Turn: 1, Permission: "perm-long", ToolCallID: "long-call",
				Title: "Run long command",
				Options: []agents.PermissionOption{
					{ID: "allow-long", Label: "Allow", OptionKind: "allowOnce"},
					{ID: "reject-long", Label: "Deny", OptionKind: "rejectOnce"},
				},
			})
			h, kernel := showAgentConversationWith(t, conversation)
			if err := h.driver.Resize(tc.width, tc.height); err != nil {
				t.Fatal(err)
			}
			if tc.editorTab {
				h.window.post(func() { h.app.openAgentTab(h.app.project(), conversation) })
			}
			h.redraw()
			h.settle()

			state := conversation.permissionCommand
			if state == nil || strings.Join(state.lines, "\n") != "$ "+tc.command {
				t.Fatal("the permission command viewport dropped part of the command")
			}
			requireVisibleAnswer := func(label string) gfx.Rect {
				t.Helper()
				hit, ok := h.findPageHit(label)
				if !ok || hit.Offscreen || hit.Disabled || hit.Bounds.Width <= 0 || hit.Bounds.Height < agentButtonHeight {
					t.Fatalf("answer %q is not visible: ok=%v hit=%+v", label, ok, hit)
				}
				if hit.Bounds.X < 0 || hit.Bounds.Y < 0 || hit.Bounds.Right() > float32(tc.width) || hit.Bounds.Bottom() > float32(tc.height) {
					t.Fatalf("answer %q lies outside the %vx%v window: %+v", label, tc.width, tc.height, hit.Bounds)
				}
				return hit.Bounds
			}
			allow := requireVisibleAnswer("✓ Allow")
			reject := requireVisibleAnswer("× Deny")
			if allow.Bottom() > float32(tc.height) || reject.Bottom() > float32(tc.height) {
				t.Fatalf("answer buttons were pushed out of view: allow=%+v deny=%+v", allow, reject)
			}

			if _, ok := state.view.RowRect(0); !ok {
				t.Fatal("the permission command did not start at the first row")
			}
			t.Logf("before scroll: allow=%+v deny=%+v", allow, reject)
			if h.shows("END_OF_LONG_COMMAND") {
				t.Fatal("the long command's tail is visible before scrolling")
			}
			point, ok := commandPoint(h, tc.command)
			if !ok {
				t.Fatal("could not find the permission command viewport")
			}
			scroll := func(delta float32) {
				t.Helper()
				if err := h.driver.Scroll(gfx.ScrollEvent{X: point.X, Y: point.Y, DeltaY: delta, Precise: true}); err != nil {
					t.Fatal(err)
				}
				h.settle()
				if requireVisibleAnswer("✓ Allow") != allow || requireVisibleAnswer("× Deny") != reject {
					t.Fatal("scrolling the command moved the answer buttons")
				}
			}
			scroll(10000)
			if !h.shows("END_OF_LONG_COMMAND") {
				t.Fatal("scrolling the permission command did not reveal its end")
			}
			scroll(-10000)
			if _, ok := commandPoint(h, tc.command); !ok || h.shows("END_OF_LONG_COMMAND") {
				t.Fatal("scrolling back did not restore the command's beginning")
			}
			scroll(10000)
			if !h.shows("END_OF_LONG_COMMAND") {
				t.Fatal("the command's end was not visible before answering")
			}

			answerRect := requireVisibleAnswer(tc.answer)
			h.click(center(answerRect))
			h.await("the permission answer", func() bool {
				return kernel.Count("agents.respondPermission") == 1
			})
			sent := kernel.Sent("agents.respondPermission")
			if len(sent) != 1 {
				t.Fatalf("agents.respondPermission sent %d times, want once", len(sent))
			}
			var payload struct {
				Permission string `json:"permission"`
				Option     string `json:"option"`
			}
			if err := json.Unmarshal(sent[0], &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Permission != "perm-long" || payload.Option != tc.optionID {
				t.Fatalf("answered permission=%q option=%q, want perm-long/%q", payload.Permission, payload.Option, tc.optionID)
			}
			if tc.optionKind == "allowOnce" && tc.answer != "✓ Allow" || tc.optionKind == "rejectOnce" && tc.answer != "× Deny" {
				t.Fatalf("inconsistent test case answer %q for %q", tc.answer, tc.optionKind)
			}
		})
	}
}

func commandPoint(h *harness, command string) (gfx.Point, bool) {
	firstLine := strings.SplitN(command, "\n", 2)[0]
	if len(firstLine) > 12 {
		firstLine = firstLine[:12]
	}
	for _, label := range h.driver.Snapshot().Labels {
		if strings.Contains(label.Value, firstLine) && label.Bounds.Width > 0 && label.Bounds.Height > 0 {
			return center(label.Bounds), true
		}
	}
	return gfx.Point{}, false
}
