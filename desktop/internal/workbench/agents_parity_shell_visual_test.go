//go:build vivahead && lithevisual

package workbench

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/vivaui/viva/gfx"
)

func TestAgentProtoParityShell(t *testing.T) {
	scenes := []struct {
		name string
		host protoHost
		size gfx.Size
		set  func(*protoParity, *agentConversation)
	}{
		{name: "01-sidebar-default", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}},
		{name: "03-tab-host", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}},
		{name: "04-tab-inspector", host: protoHostTab, size: gfx.Size{Width: 1314, Height: 860}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.inspectorOpen = true
		}},
		{name: "05-sidebar-inspector", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(_ *protoParity, conv *agentConversation) {
			conv.drawer = agentDrawerInspector
		}},
		{name: "06-switcher-popover", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuSwitch
		}},
		{name: "07-agent-picker", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuNew
		}},
		{name: "08-more-popover", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.menu = agentsMenuMore
		}},
		{name: "09-history-view", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
		}},
		{name: "10-history-filter", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, _ *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
			pp.h.app.agentsView.history.popup = agentPopupFilter
		}},
		{name: "20-attn-toast", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			agentShellToast(pp, conv)
		}},
		{name: "21-new-empty-conv", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			conv.title = "新对话"
			conv.transcript = agents.NewTranscript("ses_shell_empty", pp.catalog[0].PluginID, pp.catalog[0].AgentID)
		}},
		{name: "22-dormant-record", host: protoHostSidebar, size: gfx.Size{Width: 420, Height: 896}, set: func(pp *protoParity, conv *agentConversation) {
			pp.h.app.agentsView.tab = agentsTabHistory
			pp.h.app.agentsView.history = agentShellHistory(pp.catalog, pp.h.app.now())
			record := agentShellRecord(pp, pp.h.app.agentsView.history.sessions[1])
			conv.title = "升级 Spring Boot 3.4 与 JUnit 5.11 兼容性修复"
			conv.transcript = record.conversation.transcript
			conv.history = record
			record.conversation = conv
			pp.h.app.agentsView.history.record = record
			pp.h.app.agentsView.tab = agentsTabChat
		}},
	}
	for _, scene := range scenes {
		scene := scene
		t.Run(scene.name, func(t *testing.T) {
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				if scene.name == "20-attn-toast" {
					question, _ := agentShellOtherConversations(pp.catalog)
					pp.h.app.agentsView.conversations = []*agentConversation{conv, question}
					pp.h.app.agentsView.current = 0
					pp.agentsWindow(true)
				} else {
					pp.show(conv, scene.host)
				}
				root := pp.fit(conv, scene.host, scene.size)
				if scene.set != nil {
					scene.set(pp, conv)
				}
				pp.frame()
				if scene.name == "09-history-view" || scene.name == "10-history-filter" || scene.name == "22-dormant-record" {
					agentShellCaptureAtRoot(pp, "shell-"+scene.name, scene.host, root)
				} else {
					pp.capture("shell-"+scene.name, conv, scene.host)
				}
			})
		})
	}
	for _, width := range []int{340, 420, 600, 880, 1180} {
		width := width
		t.Run("30-standalone-"+itoaShell(width), func(t *testing.T) {
			name := "30-standalone-" + itoaShell(width)
			protoParityLooks(t, func(pp *protoParity) {
				conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
				pp.show(conv, protoHostSidebar)
				pp.fit(conv, protoHostSidebar, gfx.Size{Width: float32(width - 2), Height: 886})
				pp.capture("shell-"+name, conv, protoHostSidebar)
			})
		})
	}
}

func itoaShell(value int) string { return strconv.Itoa(value) }

// agentShellCaptureAtRoot handles views that replace the conversation frame, such as History.
func agentShellCaptureAtRoot(pp *protoParity, scene string, host protoHost, root gfx.Rect) {
	pp.t.Helper()
	pp.frame()
	base := filepath.Join(pp.out, scene+"-"+pp.look.theme+"-"+pp.look.language)
	if err := pp.session.Screenshot(base + ".png"); err != nil {
		pp.t.Fatal(err)
	}
	dump := protoDumpOf(pp.h.driver.Snapshot(), root)
	dump.Scene, dump.Host, dump.Theme, dump.Language = scene, string(host), pp.look.theme, pp.look.language
	data, err := json.MarshalIndent(dump, "", "  ")
	if err != nil {
		pp.t.Fatal(err)
	}
	if err := os.WriteFile(base+".json", data, 0o644); err != nil {
		pp.t.Fatal(err)
	}
}
