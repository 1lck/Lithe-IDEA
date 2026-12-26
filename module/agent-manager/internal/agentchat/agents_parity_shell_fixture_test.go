//go:build vivahead && lithevisual

package agentchat

import (
	"path/filepath"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

const (
	agentShellOrderDir   = "acme-order-platform/order-service"
	agentShellPaymentDir = "acme-order-platform/payment-gateway"
)

// agentShellHistory feeds the same session and cached-preview model as the existing visual tests.
func agentShellHistory(catalog []agents.CatalogAgent, now time.Time) agentHistory {
	// Native computes the age at paint time. Offset from one clock sample and place the
	// fixtures away from bucket boundaries so elapsed test time cannot change their labels.
	ago := func(duration time.Duration) int64 { return now.Add(-duration).UnixMilli() }
	const recordSize = 4096
	fixtures := []struct {
		agent, messages, subagents int
		id, cwd, title, model      string
		age                        time.Duration
		preview                    string
	}{
		{0, 18, 2, "ses_01K9H1A2", agentShellOrderDir, "支付回调签名防重放校验", "Sonnet 4.6", 2*time.Hour + 30*time.Minute,
			"发现回调仅校验了签名未校验 `X-Timestamp` 窗口。已增加 ±5 分钟时钟偏移校验和 10 分钟 Nonce 去重缓存。"},
		{1, 34, 1, "ses_01K9C4E9", agentShellOrderDir, "升级 Spring Boot 3.4 与 JUnit 5.11 兼容性修复", "GPT-5.3 Codex", 36 * time.Hour,
			"已迁移 6 个测试类中的 `@MockBean` → `@MockitoBean`，并跑通 `:order-service:test`。"},
		{0, 12, 0, "ses_01K8Y9M1", agentShellOrderDir, "梳理订单状态机与逆向退款流转图", "Opus 4.6", 84 * time.Hour,
			"已整理 7 个状态节点与 4 个 Kafka 领域事件触发器，确认部分退款支持多次重入累计。"},
		{1, 9, 0, "ses_01K8N2P7", agentShellPaymentDir, "渠道超时熔断降级参数调优", "GPT-5.3 Codex", 132 * time.Hour,
			"将 `minimumNumberOfCalls` 从 5 调至 20 并切换为基于时间的滑动窗口，抖动误熔断已消除。"},
	}
	history := agentHistory{loaded: true, scope: agentScopeWorkspace, refreshedAt: now,
		total: uint64(len(fixtures)), groupCounts: map[string]uint64{agentShellOrderDir: 3, agentShellPaymentDir: 1}}
	for _, f := range fixtures {
		agent := catalog[f.agent]
		session := agents.RecordedSession{Agent: agent.Key(), PluginID: agent.PluginID, AgentID: agent.AgentID,
			SessionID: f.id, Path: f.id + ".jsonl", Cwd: f.cwd, Title: f.title, Model: f.model,
			MessageCount: uint64(f.messages), SubagentCount: uint64(f.subagents), UpdatedAtMs: ago(f.age),
			ReadBytes: recordSize, LastMessageRange: &agents.ByteRange{Start: 4000, End: recordSize}}
		history.sessions = append(history.sessions, session)
		key, _ := history.previewKeyOf(session)
		history.previews.store(key, agentPreview{role: "assistant", text: f.preview})
	}
	history.rebuildRows()
	return history
}

// agentShellDefaultConversation supplies the title and the order-checkout data used by the shell.
func agentShellDefaultConversation(agent agents.CatalogAgent, root string) *Conversation {
	conv := protoConversation(agent, "conv-idem")
	conv.title = "重构订单幂等校验"
	agentstest.Event(conv.transcript, agents.Event{Kind: "session", AgentSessionID: "ses_01K9M7X2Q8B4", Model: "Sonnet 4.6"})
	agentstest.Prompt(conv.transcript, "为什么高并发重试下 `createOrder` 会把正常重复请求打成 500？")
	agentstest.Accept(conv.transcript, 1)
	agentstest.Event(conv.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "t1-reply",
		Text: "当前 `createOrder` 直接使用 `redisTemplate.setIfAbsent(\"order:\" + reqId, \"1\")`，一旦占位失败就立即抛 `DuplicateRequestException`（被全局异常处理器映射为 500），既没有按 `tenantId` 隔离，也没有复用首次执行结果。"})
	agentstest.Event(conv.transcript, agents.Event{Kind: "turnEnded", Turn: 1, Reason: "completed"})
	// The inspector reads the projected file set, usage and rate window even when the
	// transcript's diff bodies are outside the shell capture.
	for _, path := range []string{"IdempotencyGuard.java", "OrderCheckoutService.java", "OrderCheckoutServiceTest.java"} {
		agentstest.Event(conv.transcript, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: path, ToolKind: "edit", Status: "completed",
			Locations: []agents.ToolLocation{{Path: filepath.Join(root, path)}}})
	}
	conv.transcript.Usage = &agents.Usage{Model: "Sonnet 4.6", ContextUsed: 76_400, ContextWindow: 200_000}
	conv.transcript.RateLimits = []agents.RateWindow{{ID: "primary", UsedPercent: 24, WindowMinutes: 300}}
	agentstest.Event(conv.transcript, agents.Event{Kind: "plan", Entries: []agents.PlanEntry{
		{Content: "梳理 OrderCheckoutService 与现有锁调用链", Status: "completed"},
		{Content: "在 IdempotencyGuard 抽象租户组合键与结果缓存", Status: "completed"},
		{Content: "替换 createOrder 手写 setIfAbsent 并补齐并发单测", Status: "completed"},
		{Content: "运行 Gradle 单元测试验证并发幂等行为", Status: "inProgress"},
	}})
	return conv
}

func agentShellOtherConversations(catalog []agents.CatalogAgent) (*Conversation, *Conversation) {
	conv := protoConversation(catalog[1], "conv-hikari")
	conv.title = "排查 HikariCP 连接池泄漏"
	agentstest.Event(conv.transcript, agents.Event{Kind: "session", AgentSessionID: "ses_01K9M2R8P1N3", Model: "GPT-5.3 Codex"})
	conv.transcript.Interaction = &agents.InteractionState{Questions: []agents.QuestionRequest{{Request: "q-hikari",
		Questions: []agents.Question{{ID: "strategy", Title: "1. 流式 CSV 导出建议采用哪种修复方案？"}}}}}
	queue := protoConversation(catalog[0], "conv-queue")
	queue.title = "优化订单导出分页与索引"
	agentstest.Event(queue.transcript, agents.Event{Kind: "session", AgentSessionID: "ses_01K9M9W4V2K0", Model: "Opus 4.6"})
	agentstest.Event(queue.transcript, agents.Event{Kind: "turnStarted", Turn: 1})
	return conv, queue
}

func agentShellRecord(pp *protoParity, session agents.RecordedSession) *agentRecord {
	at := time.Date(2026, 12, 9, 19, 40, 0, 0, time.Local)
	page := agents.RecordPage{Start: 0, End: session.ReadBytes, Messages: []agents.RecordedMessage{
		{ID: "shell-user-1", Role: "user", Text: "升级到 Spring Boot 3.4 后 `MockBean` 标红弃用，帮我批量迁移到 `@MockitoBean`。", AtMs: at.UnixMilli()},
		{ID: "shell-assistant-1", Role: "assistant", Text: "已迁移 6 个测试类中的 `@MockBean` → `@MockitoBean`，并跑通 `:order-service:test`。", AtMs: at.UnixMilli()},
	}}
	record := newAgentRecord(session)
	record.start, record.low, record.next = page.End, page.End, page.End
	pp.h.app.recordViewer(record)
	pp.h.app.applyRecordPage(record, page, true, nil)
	return record
}

func agentShellWarmingRecord(pp *protoParity, session agents.RecordedSession) *agentRecord {
	record := agentShellRecord(pp, session)
	record.warming = true
	return record
}

func agentShellToast(pp *protoParity, _ *Conversation) {
	pp.h.window.alerts = AlertsToast
	pp.h.app.notifyAgentBackgroundAttention(pp.h.app.project())
}
