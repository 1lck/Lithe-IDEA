//go:build vivahead && lithevisual

package agentchat

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

var agentStreamClock = time.Date(2026, 12, 10, 14, 26, 0, 0, time.UTC)

const (
	agentStreamService = "order-service/src/main/java/com/acme/order/OrderCheckoutService.java"
	agentStreamGuard   = "order-service/src/main/java/com/acme/order/idempotency/IdempotencyGuard.java"
	agentStreamTest    = "order-service/src/test/java/com/acme/order/OrderCheckoutServiceTest.java"
	agentStreamGradle  = `./gradlew :order-service:test --tests "com.acme.order.OrderCheckoutServiceTest"`
)

// agentStreamIdem projects the default conversation from prototype.html:2228. Both worked
// groups, including the folded first one, are in the transcript so a capture can move through it.
func agentStreamIdem(pp *protoParity, approved bool) *Conversation {
	conversation := protoConversation(pp.catalog[0], "conv-idem")
	conversation.title = "重构订单幂等校验"
	transcript := conversation.transcript
	transcript.AgentSessionID, transcript.Model = "ses_01K9M7X2Q8B4", "Sonnet 4.6"
	transcript.Usage = &agents.Usage{Model: transcript.Model, ContextUsed: 76_400, ContextWindow: 200_000}
	transcript.Plan = []agents.PlanEntry{
		{Content: "梳理 OrderCheckoutService 与现有锁调用链", Status: "completed"},
		{Content: "在 IdempotencyGuard 抽象租户组合键与结果缓存", Status: "completed"},
		{Content: "替换 createOrder 手写 setIfAbsent 并补齐并发单测", Status: "completed"},
		{Content: "运行 Gradle 单元测试验证并发幂等行为", Status: "inProgress"},
	}
	conversation.folded = map[uint64]bool{1: true}
	conversation.expanded = make(map[uint64]bool)
	conversation.diffs = make(map[uint64]*agentEntryDiff)
	conversation.turnTimes = make(map[uint64]agentTurnTime)

	agentStreamBegin(conversation, 1, 18, "为什么高并发重试下 `createOrder` 会把正常重复请求打成 500？")
	agentStreamMessage(transcript, 1, "thought", "检查 OrderCheckoutService.createOrder 与 RedisLockClient 的调用逻辑，确认异常抛出路径。")
	agentStreamStep(transcript, 1, "search", "DuplicateRequestException", agentStreamService, 45)
	agentStreamStep(transcript, 1, "read", "OrderCheckoutService.java", agentStreamService, 42)
	agentStreamMessage(transcript, 1, "assistant", "当前 `createOrder` 直接使用 `redisTemplate.setIfAbsent(\"order:\" + reqId, \"1\")`，一旦占位失败就立即抛 `DuplicateRequestException`（被全局异常处理器映射为 500），既没有按 `tenantId` 隔离，也没有复用首次执行结果。"+
		"\n\n```java\n// 建议改为：同一租户 + 请求号重入时等待并返回首次 OrderReceipt\nreturn idempotencyGuard.execute(tenantId, cmd.requestId(), Duration.ofMinutes(15), OrderReceipt.class, () -> ...);\n```")
	agentStreamEnd(conversation, 1, 19, 38*time.Second)
	conversation.turnTimes[1] = agentTurnTime{started: time.Date(2026, 12, 10, 14, 18, 0, 0, time.Local), ended: time.Date(2026, 12, 10, 14, 18, 38, 0, time.Local)}

	agentStreamBegin(conversation, 2, 22,
		"把 @OrderCheckoutService.java#L42-52 的手写幂等抽离到 @IdempotencyGuard.java ，支持按 `tenantId + requestId` 组合键校验，重入等待并返回首次结果，再补齐并发单测 $check-changes",
		filepath.Join(pp.project, agentStreamService), filepath.Join(pp.project, agentStreamGuard), filepath.Join(pp.project, "timeout-trace.png"))
	agentStreamMessage(transcript, 2, "thought", "1. 键空间改为 idem:order:{tenantId}:{requestId} 隔离多租户。\n2. 区分 IN_PROGRESS 与 COMPLETED 状态；主流程异常必须释放占位键，避免后续重试死锁。\n3. 派发 explorer 与 reviewer 子代理并行核对调用链与边界异常，再补齐 4 线程并发单测。")
	agentStreamStep(transcript, 2, "read", "OrderCheckoutService.java", agentStreamService, 42)
	agentStreamStep(transcript, 2, "read", "IdempotencyGuard.java", agentStreamGuard, 20)
	for _, edit := range agentStreamIdemEdits {
		agentStreamEdit(conversation, pp.project, 2, edit)
	}
	const reply = "已完成抽离改造并补齐并发测试。新实现把状态机收敛至 `IdempotencyGuard.execute(...)`，确保多租户键隔离、并发重入复用首次 `OrderReceipt`，以及异常回滚自动释放占位键。"
	if approved {
		// The command result is the settled state of approvePermission at prototype.html:3974.
		agentstest.Event(transcript, agents.Event{Kind: "toolCall", Turn: 2, ToolCallID: "gradle", ToolKind: "execute", Status: "completed",
			Title: "运行 Gradle 并发单元测试", Command: agentStreamGradle, Output: `> Task :order-service:test
✓ OrderCheckoutServiceTest > concurrentDuplicateRequestsReturnFirstReceipt() PASSED (390ms)
✓ OrderCheckoutServiceTest > isolatesSameRequestIdAcrossTenants() PASSED (74ms)
✓ OrderCheckoutServiceTest > releasesIdempotencyKeyOnGatewayFailure() PASSED (52ms)
BUILD SUCCESSFUL in 1s`})
		conversation.expanded[transcript.Entries[len(transcript.Entries)-1].Serial] = true
		transcript.Plan[3].Status = "completed"
		agentStreamMessage(transcript, 2, "assistant", reply+"\n\n全部 3 项并发与回滚单测已通过。可在上方卡片或检查器中审阅并接受变更。")
	} else {
		agentStreamMessage(transcript, 2, "assistant", reply)
		transcript.Pending = []agents.Permission{{Turn: 2, Permission: "perm-gradle", Title: "运行 Gradle 并发单元测试", Options: []agents.PermissionOption{
			{ID: "allow", OptionKind: "allowOnce", Label: "允许"},
			{ID: "always", OptionKind: "allowAlways", Label: "始终允许"},
			{ID: "reject", OptionKind: "rejectOnce", Label: "拒绝"},
		}}}
	}
	agentStreamEnd(conversation, 2, 24, 102*time.Second)
	return conversation
}

func agentStreamBegin(conversation *Conversation, turn uint64, minute int, prompt string, paths ...string) {
	t := conversation.transcript
	if conversation.turnTimes == nil {
		conversation.turnTimes = make(map[uint64]agentTurnTime)
	}
	agentstest.Prompt(t, prompt, paths...)
	agentstest.Accept(t, turn)
	at := time.Date(2026, 12, 10, 14, minute, 0, 0, time.UTC)
	t.Entries[len(t.Entries)-1].AtMs = at.UnixMilli()
	conversation.turnTimes[turn] = agentTurnTime{started: at}
}

func agentStreamEnd(conversation *Conversation, turn uint64, minute int, duration time.Duration) {
	agentstest.Event(conversation.transcript, agents.Event{Kind: "turnEnded", Turn: turn})
	ended := time.Date(2026, 12, 10, 14, minute, 0, 0, time.UTC)
	conversation.turnTimes[turn] = agentTurnTime{started: ended.Add(-duration), ended: ended}
}

func agentStreamMessage(t *agents.Transcript, turn uint64, role, text string) {
	agentstest.Event(t, agents.Event{Kind: "message", Turn: turn, Role: role, MessageID: role, Text: text})
}

func agentStreamStep(t *agents.Transcript, turn uint64, kind, title, file string, line uint64) {
	agentstest.Event(t, agents.Event{Kind: "toolCall", Turn: turn, ToolKind: kind, Title: title, Status: "completed",
		Locations: []agents.ToolLocation{{Path: file, Line: line}}})
}

type agentStreamDiffLine struct {
	kind     string
	old, new int
	code     string
}

type agentStreamDiff struct {
	id, file, hunk string
	added, removed int
	open           bool
	lines          []agentStreamDiffLine
}

// agentStreamEdit seeds a ready comparison because the kit's fake Core has no project history.
// It keeps the prototype's hunk numbers and whole-file counts, which need not match its excerpts.
func agentStreamEdit(conversation *Conversation, root string, turn uint64, edit agentStreamDiff) {
	file := core.GitDiffFile{Path: edit.file, Status: "modified", Additions: edit.added, Deletions: edit.removed}
	file.Lines = append(file.Lines, core.GitDiffLine{LineType: "header", Content: edit.hunk})
	var before, after strings.Builder
	for _, line := range edit.lines {
		entry := core.GitDiffLine{LineType: line.kind, Content: line.code}
		if line.old != 0 {
			old := line.old
			entry.OldLine = &old
			before.WriteString(line.code + "\n")
		}
		if line.new != 0 {
			newLine := line.new
			entry.NewLine = &newLine
			after.WriteString(line.code + "\n")
		}
		file.Lines = append(file.Lines, entry)
	}
	oldText := before.String()
	diff := &agents.ToolDiff{Path: filepath.Join(root, edit.file), OldText: &oldText, NewText: after.String()}
	if edit.removed == 0 && edit.file == agentStreamTest {
		file.Status, diff.OldText = "added", nil
	}
	t := conversation.transcript
	agentstest.Event(t, agents.Event{Kind: "toolCall", Turn: turn, ToolCallID: edit.id, ToolKind: "edit", Status: "completed",
		Title: filepath.Base(edit.file), Locations: []agents.ToolLocation{{Path: diff.Path}}, Diff: diff})
	serial := t.ToolCall(turn, edit.id).Serial
	preview, changed, truncated := agentDiffPreviewLines(file.Lines, agentDiffContextLines, agentDiffPreviewMax)
	conversation.diffs[serial] = &agentEntryDiff{source: diff, sig: agentDiffSignatureOf(diff), ready: true, file: file,
		preview: preview, previewChanged: changed, totalChanged: edit.added + edit.removed, previewTruncated: truncated}
	conversation.expanded[serial] = edit.open
}

// agentStreamIdemEdits preserves the three excerpts in prototype.html:2335.
var agentStreamIdemEdits = []agentStreamDiff{
	{id: "e-guard", file: agentStreamGuard, hunk: "@@ -20,8 +20,24 @@ public class IdempotencyGuard", added: 38, removed: 6, open: true,
		lines: []agentStreamDiffLine{
			{"context", 20, 20, "public class IdempotencyGuard {"},
			{"removed", 21, 0, "    public boolean tryLock(String key, Duration ttl) {"},
			{"removed", 22, 0, "        return Boolean.TRUE.equals(redis.setIfAbsent(key, \"1\", ttl));"},
			{"removed", 23, 0, "    }"},
			{"added", 0, 21, "    private static final String PREFIX = \"idem:order:\";"},
			{"added", 0, 25, "    public <T> T execute(String tenantId, String reqId, Duration ttl,"},
			{"added", 0, 26, "                         Class<T> type, Supplier<T> action) {"},
			{"added", 0, 27, "        String key = PREFIX + tenantId + \":\" + reqId;"},
			{"added", 0, 28, "        IdemRecord existing = redisClient.tryAcquireOrGet(key, ttl);"},
			{"added", 0, 29, "        if (existing != null) return existing.awaitCompleted(type, objectMapper);"},
			{"added", 0, 30, "        try {"},
			{"added", 0, 31, "            T result = action.get();"},
			{"added", 0, 32, "            redisClient.markCompleted(key, objectMapper.writeValueAsString(result), ttl);"},
			{"added", 0, 33, "            return result;"},
			{"added", 0, 34, "        } catch (RuntimeException ex) {"},
			{"added", 0, 35, "            redisClient.releaseOnFailure(key);"},
			{"added", 0, 36, "            throw ex;"},
			{"added", 0, 37, "        }"},
			{"added", 0, 38, "    }"},
		}},
	{id: "e-service", file: agentStreamService, hunk: "@@ -41,12 +41,10 @@ public OrderReceipt createOrder(...)", added: 12, removed: 18, open: false,
		lines: []agentStreamDiffLine{
			{"context", 41, 41, "    public OrderReceipt createOrder(String tenantId, CheckoutCmd cmd) {"},
			{"removed", 42, 0, "        if (!Boolean.TRUE.equals(redisTemplate.opsForValue().setIfAbsent(\"order:\" + cmd.requestId(), \"1\"))) {"},
			{"removed", 43, 0, "            throw new DuplicateRequestException(cmd.requestId());"},
			{"removed", 44, 0, "        }"},
			{"added", 0, 42, "        return idempotencyGuard.execute("},
			{"added", 0, 43, "            tenantId, cmd.requestId(), Duration.ofMinutes(15), OrderReceipt.class,"},
			{"added", 0, 44, "            () -> {"},
			{"context", 46, 45, "                OrderEntity order = orderRepository.save(OrderEntity.from(tenantId, cmd));"},
			{"context", 47, 46, "                PaymentToken token = paymentGateway.authorize(order.getId(), cmd.amount());"},
			{"context", 48, 47, "                return OrderReceipt.of(order.getId(), token.traceId());"},
			{"added", 0, 48, "            });"},
		}},
	{id: "e-test", file: agentStreamTest, hunk: "@@ -14,0 +15,12 @@ class OrderCheckoutServiceTest", added: 24, removed: 0, open: false,
		lines: []agentStreamDiffLine{
			{"added", 0, 15, "    @Test"},
			{"added", 0, 16, "    void concurrentDuplicateRequestsReturnFirstReceipt() throws Exception {"},
			{"added", 0, 27, "        assertThat(orderIds).hasSize(1);"},
			{"added", 0, 28, "        verify(paymentGateway, times(1)).authorize(any(), any());"},
			{"added", 0, 29, "    }"},
		}},
}

func agentStreamHikari(pp *protoParity) *Conversation {
	conversation := protoConversation(pp.catalog[0], "conv-hikari")
	conversation.title = "排查 HikariCP 连接池泄漏"
	transcript := conversation.transcript
	transcript.AgentSessionID, transcript.Model = "ses_01K9M2R8P1N3", "GPT-5.3 Codex"
	transcript.Plan = []agents.PlanEntry{
		{Content: "解析 HikariPool-1 泄漏告警堆栈", Status: "completed"},
		{Content: "与开发者确认导出事务策略", Status: "inProgress"},
		{Content: "落地修复并验证连接归还", Status: "pending"},
	}
	agentStreamBegin(conversation, 1, 11, "压测导出接口反复触发 `HikariPool-1 - Connection leak detection`，请检查 @ReportExportRepository.java 并给出改造建议。")
	agentStreamStep(transcript, 1, "read", "ReportExportRepository.java", filepath.Join(pp.project, "ReportExportRepository.java"), 24)
	agentStreamMessage(transcript, 1, "assistant", "已定位根因：`ReportExportRepository.exportMonthlyCsv` 消费了 JPA `Stream<OrderRow>`，但缺少 `try-with-resources` 与事务边界，导致底层 JDBC 连接一直滞留直到 GC。\n\n在动手修改前，请在下方确认你偏好的修复策略：")
	agentStreamEnd(conversation, 1, 12, 26*time.Second)
	transcript.Exit = nil
	return conversation
}

func agentStreamQueue(pp *protoParity) *Conversation {
	conversation := protoConversation(pp.catalog[0], "conv-queue")
	conversation.title = "优化订单导出 Keyset 分页"
	transcript := conversation.transcript
	transcript.AgentSessionID, transcript.Model = "ses_01K9M9W4V2K0", "GPT-5.3 Codex"
	transcript.ActiveTurn, transcript.CanPrompt = 1, false
	transcript.Plan = []agents.PlanEntry{
		{Content: "扫描 orders 表复合索引与慢查询计划", Status: "completed"},
		{Content: "将 OFFSET 分页改造为 Keyset 游标分页", Status: "inProgress"},
		{Content: "更新 API 文档与集成单测", Status: "pending"},
	}
	transcript.Interaction = &agents.InteractionState{CanSteer: true, CanQueue: true, Queue: []agents.QueuedInput{
		{ID: "q1", Text: "改造完成后顺手把 OrderExportDto 补齐 OpenAPI 注解"},
		{ID: "q2", Text: "给空结果集和跨月边界补两个单元测试"},
	}}
	agentStreamBegin(conversation, 1, 25, "分析慢查询并把订单导出从 `OFFSET` 改造成 `(created_at, id)` 游标分页 $mcp:postgres")
	agentStreamMessage(transcript, 1, "thought", "正在检查 EXPLAIN ANALYZE 结果与现有分页接口契约，确认兼容旧客户端游标参数。")
	agentStreamStep(transcript, 1, "read", "ReportExportRepository.java", filepath.Join(pp.project, "ReportExportRepository.java"), 22)
	agentStreamStep(transcript, 1, "search", "idx_orders_tenant_created", filepath.Join(pp.project, "ReportExportRepository.java"), 26)
	return conversation
}

func agentStreamEmpty(pp *protoParity) *Conversation {
	conversation := protoConversation(pp.catalog[0], "empty")
	conversation.title = "New conversation"
	conversation.transcript.CanPrompt = true
	return conversation
}

func agentStreamHistory(pp *protoParity) *Conversation {
	conversation := protoConversation(pp.catalog[0], "hist-2")
	conversation.title, conversation.resumed = "升级 Spring Boot 3.4 与 JUnit 5.11 兼容性修复", true
	transcript := conversation.transcript
	transcript.AgentSessionID, transcript.Model = "ses_01K9C4E9", "GPT-5.3 Codex"
	agentStreamBegin(conversation, 1, 19, "升级到 Spring Boot 3.4 后 `MockBean` 标红弃用，帮我批量迁移到 `@MockitoBean`。")
	agentStreamMessage(transcript, 1, "assistant", "已迁移 6 个测试类中的 `@MockBean` → `@MockitoBean`，并跑通 `:order-service:test`。")
	agentStreamEnd(conversation, 1, 19, 78*time.Second)
	transcript.Entries[0].Recorded, transcript.Entries[1].Recorded = true, true
	transcript.Exit = &agents.Exit{Reason: "recorded"}
	// The entire record is already folded, so rendering does not fetch another page.
	conversation.history = &agentRecord{conversation: conversation, viewer: true, read: true, size: 1, start: 1, next: 1}
	return conversation
}
