//go:build vivahead && lithevisual

package agentchat

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

const (
	agentDockOrderFile = "OrderCheckoutServiceTest.java"
	agentDockOrderRun  = `./gradlew :order-service:test --tests "com.acme.order.OrderCheckoutServiceTest"`
	agentDockOrderAsk  = "运行 Gradle 并发单元测试"
)

func agentDockPrototypeOptions(model, effort, mode string) []agents.ConfigOption {
	return []agents.ConfigOption{
		{ID: "mode", Category: "mode", CurrentValue: mode, Options: []agents.ConfigValue{
			{Value: "ask", Name: "每次询问 (Ask first)", Description: "写入文件与执行终端命令前均弹出授权卡片"},
			{Value: "edit", Name: "自动批准编辑 (Auto Edit)", Description: "工作区代码改动自动应用，仅终端命令需确认"},
			{Value: "auto", Name: "完全托管 (Auto)", Description: "当前受信任工作区内自主读写与运行测试命令"},
		}},
		{ID: "model", Category: "model", CurrentValue: model, Options: []agents.ConfigValue{
			{Value: "Sonnet 4.6", Name: "Sonnet 4.6", Description: "均衡响应速度与多文件重构质量"},
			{Value: "Opus 4.6", Name: "Opus 4.6", Description: "复杂架构设计、并发与疑难排查"},
			{Value: "GPT-5.3 Codex", Name: "GPT-5.3 Codex", Description: "深度代码推理与长链路调试"},
			{Value: "Gemini 3.1 Pro", Name: "Gemini 3.1 Pro", Description: "超大上下文窗口 · 跨模块阅读"},
		}},
		{ID: "effort", Category: "thoughtLevel", CurrentValue: effort, Options: []agents.ConfigValue{
			{Value: "Low", Name: "Low"}, {Value: "Medium", Name: "Medium"},
			{Value: "High", Name: "High"}, {Value: "Max", Name: "Max"},
		}},
	}
}

func agentDockOrderFixture(pp *protoParity, expandDiff bool) *Conversation {
	conv := protoConversation(pp.catalog[0], "conv-idem")
	conv.title = "重构订单幂等校验"
	tr := conv.transcript
	tr.AgentSessionID = "ses_01K9M7X2Q8B4"
	tr.Model = "Sonnet 4.6"
	tr.ConfigOptions = agentDockPrototypeOptions(tr.Model, "High", "ask")
	tr.CanPrompt = true
	usage := agents.Usage{ContextUsed: 76_400, ContextWindow: 200_000}
	tr.Usage = &usage
	agentDockAddRate(conv)
	tr.Plan = []agents.PlanEntry{
		{Content: "梳理 OrderCheckoutService 与现有锁调用链", Status: "completed"},
		{Content: "在 IdempotencyGuard 抽象租户组合键与结果缓存", Status: "completed"},
		{Content: "替换 createOrder 手写 setIfAbsent 并补齐并发单测", Status: "completed"},
		{Content: "运行 Gradle 单元测试验证并发幂等行为", Status: "inProgress"},
	}
	conv.prompt = "@OrderCheckoutService.java#L42-52 顺便检查锁超时后的重试退避逻辑"
	// The prototype associates this test change with the pending Gradle command.
	old := "class OrderCheckoutServiceTest {\n}\n"
	updated := "class OrderCheckoutServiceTest {\n" +
		"    @Test\n" +
		"    void concurrentDuplicateRequestsReturnFirstReceipt() throws Exception {\n" +
		"        assertThat(orderIds).hasSize(1);\n" +
		"        verify(paymentGateway, times(1)).authorize(any(), any());\n" +
		"    }\n}\n"
	agentstest.Event(tr, agents.Event{Kind: "toolCall", Turn: 2, ToolCallID: "gradle", Status: "pending",
		ToolKind: "execute", Title: agentDockOrderAsk, Command: agentDockOrderRun,
		Locations: []agents.ToolLocation{{Path: agentDockOrderFile}},
		Diff:      &agents.ToolDiff{Path: agentDockOrderFile, OldText: &old, NewText: updated}})
	conv.expandedDiff = map[uint64]bool{tr.Entries[len(tr.Entries)-1].Serial: expandDiff}
	agentstest.Event(tr, agents.Event{Kind: "permissionRequested", Turn: 2, Permission: "perm-gradle",
		Title: agentDockOrderAsk, ToolCallID: "gradle", Options: []agents.PermissionOption{
			{ID: "allow", Label: "✓ 允许", OptionKind: "allowOnce"},
			{ID: "always", Label: "始终允许", OptionKind: "allowAlways"},
			{ID: "deny", Label: "× 拒绝", OptionKind: "rejectOnce"},
		}})
	return conv
}

func agentDockDefaultFixture(pp *protoParity) *Conversation {
	return agentDockOrderFixture(pp, false)
}

// agentDockTrigger opens the same popup the real composer displays after Core has delivered its
// candidates. The prototype opens it over an existing draft without changing the caret or querying Core.
func agentDockTrigger(pp *protoParity, conv *Conversation, kind string) {
	st := &conv.composer
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.gen++
	st.open, st.loading, st.dismissed = true, false, false
	st.analysis = agents.ComposerAnalysis{Active: true, TriggerKind: &kind}
	switch kind {
	case "file":
		for _, relative := range []string{
			"order-service/src/main/java/order/OrderCheckoutService.java",
			"order-service/src/main/java/idempotency/IdempotencyGuard.java",
			"src/test/java/order/OrderCheckoutServiceTest.java",
			"order-service/src/main/java/report/ReportExportRepository.java",
		} {
			path := filepath.Join(pp.project, filepath.FromSlash(relative))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				pp.t.Fatal(err)
			}
			if err := os.WriteFile(path, nil, 0o600); err != nil {
				pp.t.Fatal(err)
			}
			st.files.results = append(st.files.results, path)
		}
	case "command":
		st.items = []agents.ComposerSuggestion{
			agentDockCandidate("command", "/review", "审查当前工作区 Git 变更与潜在并发风险", "/review "),
			agentDockCandidate("command", "/test", "为当前类生成 JUnit 5 并发与边界单测", "/test "),
			agentDockCandidate("command", "/explain", "结合 PSI 调用链解释选区代码", "/explain "),
			agentDockCandidate("command", "/compact", "压缩会话上下文以释放 Token 空间", "/compact"),
		}
	case "resource":
		st.items = []agents.ComposerSuggestion{
			agentDockCandidate("skill", "$check-changes", "检查改动范围、测试与命名规范", "$check-changes "),
			agentDockCandidate("skill", "$spring-tx-audit", "审计 @Transactional 传播与锁边界", "$spring-tx-audit "),
			agentDockCandidate("mcp", "$mcp:postgres", "只读查询本地数据库执行计划", "$mcp:postgres "),
			agentDockCandidate("mcp", "$mcp:github", "读取关联 PR 评论与 CI 状态", "$mcp:github "),
		}
	}
}

func agentDockCandidate(kind, name, description, insert string) agents.ComposerSuggestion {
	return agents.ComposerSuggestion{
		ComposerItem: agents.ComposerItem{Kind: kind, ID: name, Name: name, Description: description},
		InsertText:   insert,
	}
}

func agentDockSession(pp *protoParity, id, title, session, model, effort, mode string, used uint64) *Conversation {
	conv := protoConversation(pp.catalog[0], id)
	conv.title = title
	tr := conv.transcript
	tr.AgentSessionID = session
	tr.Model = model
	tr.ConfigOptions = agentDockPrototypeOptions(model, effort, mode)
	tr.CanPrompt = true
	tr.Usage = &agents.Usage{ContextUsed: used, ContextWindow: 200_000}
	agentDockAddRate(conv)
	return conv
}

func agentDockAddRate(conv *Conversation) {
	conv.transcript.RateLimits = []agents.RateWindow{{ID: "rolling", UsedPercent: 24, WindowMinutes: 300}}
}

func agentDockQuestionFixture(pp *protoParity) *Conversation {
	conv := agentDockSession(pp, "conv-hikari", "排查 HikariCP 连接池泄漏", "ses_01K9M2R8P1N3", "GPT-5.3 Codex", "High", "ask", 44_000)
	tr := conv.transcript
	tr.Plan = []agents.PlanEntry{
		{Content: "解析 HikariPool-1 泄漏告警堆栈", Status: "completed"},
		{Content: "与开发者确认导出事务策略", Status: "inProgress"},
		{Content: "落地修复并验证连接归还", Status: "pending"},
	}
	agentstest.Prompt(tr, "压测导出接口反复触发 `HikariPool-1 - Connection leak detection`，请检查 @ReportExportRepository.java 并给出改造建议。")
	agentstest.Accept(tr, 1)
	agentstest.Event(tr, agents.Event{Kind: "agentMessageChunk", Turn: 1, Text: "已定位根因：`ReportExportRepository.exportMonthlyCsv` 消费了 JPA `Stream<OrderRow>`，但缺少 `try-with-resources` 与事务边界，导致底层 JDBC 连接一直滞留直到 GC。\n\n在动手修改前，请在下方确认你偏好的修复策略："})
	tr.Interaction = &agents.InteractionState{Questions: []agents.QuestionRequest{{Turn: 1, Request: "q-hikari", Questions: []agents.Question{
		{ID: "strategy", Title: "1. 流式 CSV 导出建议采用哪种修复方案？", Options: []agents.QuestionOption{
			{ID: "tx-readonly", Label: "独立只读事务 + try-with-resources（推荐）", Description: "改动最小，添加 @Transactional(readOnly = true, timeout = 60) 并自动关闭 Stream"},
			{ID: "cursor-page", Label: "改为游标分页批处理（无长事务）", Description: "按主键分批拉取，彻底消除长连接占用，但需调整 Repository 查询签名"},
		}},
		{ID: "guards", Title: "2. 需要同步补充哪些防护措施？", Multiple: true, AllowText: true, Options: []agents.QuestionOption{
			{ID: "metric", Label: "保留 Hikari 泄漏告警阈值并加监控指标", Description: "设置 leak-detection-threshold: 15000"},
			{ID: "test", Label: "补充连接池耗尽回归集成测试", Description: "验证导出完成后 activeConnections 归零"},
		}},
	}}}}
	// The prototype question scene shows a pending request with the disabled Send control.
	tr.ActiveTurn = 0
	conv.questionDraft("q-hikari", "strategy").Options = []string{"tx-readonly"}
	conv.questionDraft("q-hikari", "guards").Options = []string{"metric"}
	return conv
}

func agentDockQueueFixture(pp *protoParity) *Conversation {
	conv := agentDockSession(pp, "conv-queue", "优化订单导出分页与索引", "ses_01K9M9W4V2K0", "Opus 4.6", "Max", "edit", 102_000)
	tr := conv.transcript
	tr.Plan = []agents.PlanEntry{
		{Content: "扫描 orders 表复合索引与慢查询计划", Status: "completed"},
		{Content: "将 OFFSET 分页改造为 Keyset 游标分页", Status: "inProgress"},
		{Content: "更新 API 文档与集成单测", Status: "pending"},
	}
	conv.planOpen = true
	agentstest.Prompt(tr, "分析慢查询并把订单导出从 `OFFSET` 改造成 `(created_at, id)` 游标分页 $mcp:postgres")
	agentstest.Accept(tr, 1)
	tr.Interaction = &agents.InteractionState{ActiveTurn: 1, CanStop: true, CanQueue: true, CanSteer: true, Queue: []agents.QueuedInput{
		{ID: "q1", Text: "改造完成后顺手把 OrderExportDto 补齐 OpenAPI 注解"},
		{ID: "q2", Text: "给空结果集和跨月边界补两个单元测试"},
	}}
	return conv
}

func agentDockEmptyFixture(pp *protoParity) *Conversation {
	conv := agentDockSession(pp, "conv-empty", "新对话", "ses_empty", "GPT-5.3 Codex", "High", "ask", 12_000)
	const label = "OrderCheckoutService.java#L42-52"
	conv.prompt = "@" + label + " "
	path := filepath.Join(pp.project, "OrderCheckoutService.java")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		pp.t.Fatal(err)
	}
	conv.attachments = []string{path}
	conv.composer.mentions = []agentFileMention{{path: path, label: label}}
	return conv
}

func agentDockDormantFixture(pp *protoParity) *Conversation {
	conv := agentDockSession(pp, "conv-hist-2", "升级 Spring Boot 3.4 与 JUnit 5.11 兼容性修复", "ses_01K9C4E9", "GPT-5.3 Codex", "High", "ask", 38_200)
	tr := conv.transcript
	agentstest.Prompt(tr, "升级到 Spring Boot 3.4 后 `MockBean` 标红弃用，帮我批量迁移到 `@MockitoBean`。")
	agentstest.Accept(tr, 1)
	agentstest.Event(tr, agents.Event{Kind: "agentMessageChunk", Turn: 1, Text: "已迁移 6 个测试类中的 `@MockBean` → `@MockitoBean`，并跑通 `:order-service:test`。"})
	agentstest.Event(tr, agents.Event{Kind: "turnEnded", Turn: 1})
	tr.Exit = &agents.Exit{}
	conv.history = &agentRecord{sessionID: tr.AgentSessionID, conversation: conv, viewer: true, read: true}
	return conv
}

func agentDockAttachImage(pp *protoParity, conv *Conversation) {
	path := filepath.Join(pp.project, "paste-1.png")
	file, err := os.Create(path)
	if err != nil {
		pp.t.Fatal(err)
	}
	picture := image.NewRGBA(image.Rect(0, 0, 32, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			picture.SetRGBA(x, y, color.RGBA{R: uint8(x * 5), G: uint8(y * 5), B: 160, A: 255})
		}
	}
	encodeErr := png.Encode(file, picture)
	closeErr := file.Close()
	if encodeErr != nil || closeErr != nil {
		pp.t.Fatalf("write image attachment: encode %v, close %v", encodeErr, closeErr)
	}
	// Prime the thumbnail using the production decoder so the shot does not race its worker.
	cache := &pp.h.app.agentsView.thumbs
	cache.serial++
	kind, bitmap := readAgentThumb(path, cache.serial)
	preview, _ := cache.preview(path)
	preview.kind, preview.bitmap = kind, bitmap
	conv.attachments = append(conv.attachments, path)
}
