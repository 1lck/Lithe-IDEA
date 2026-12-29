//go:build vivahead && lithevisual

package agentchat

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
)

// TestAgentHistorySubagentsVisual captures the list with one session unfolded and a fork.
func TestAgentHistorySubagentsVisual(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) {
		conv := agentShellDefaultConversation(pp.catalog[0], pp.project)
		pp.show(conv, protoHostSidebar)
		root := pp.fit(conv, protoHostSidebar, gfx.Size{Width: 420, Height: 640})
		history := agentShellHistory(pp.catalog, pp.h.app.now())
		history.sessions[1].ParentSessionID = "ses_01K9H1A2"
		session := history.sessions[0]
		ago := func(minutes int64) int64 { return session.UpdatedAtMs - minutes*60_000 }
		first := subagentAt("t1", "", "查找回调验签的全部调用方", "/t1.jsonl")
		second := subagentAt("t2", "t1", "核对 Nonce 缓存的过期时间", "/t2.jsonl")
		first.Kind, second.Kind = "Explore", "Explore"
		first.UpdatedAtMs, second.UpdatedAtMs = ago(20), ago(12)
		history.subagents = map[string]*agentHistorySubagents{agentSessionKey(session.Agent, session.SessionID): {
			updatedAt: session.UpdatedAtMs, rows: agents.NestSubagents([]agents.Subagent{first, second}),
		}}
		history.toggleSubagents(session)
		pp.h.app.agentsView.tab = agentsTabHistory
		pp.h.app.agentsView.history = history
		agentShellCaptureAtRoot(pp, "history-subagents-forks", protoHostSidebar, root)
	})
}
