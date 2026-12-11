//go:build vivahead && lithevisual

package workbench

import (
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
)

func agentStreamCardsScene(pp *protoParity) *agentConversation {
	conversation := agentStreamIdem(pp, false)
	serial := conversation.transcript.ToolCall(2, "e-guard").Serial
	conversation.diffs[serial].file.Rows = []core.GitDiffRow{
		{Kind: "context", OldLine: agentStreamLinePtr(20), NewLine: agentStreamLinePtr(20), Left: "public class IdempotencyGuard {"},
		{Kind: "removal", OldLine: agentStreamLinePtr(21), Left: "    public boolean tryLock(String key, Duration ttl) {"},
		{Kind: "addition", NewLine: agentStreamLinePtr(21), Right: "    private static final String PREFIX = \"idem:order:\";"},
		{Kind: "context", OldLine: agentStreamLinePtr(22), NewLine: agentStreamLinePtr(22), Left: "    }"},
		{Kind: "context", OldLine: agentStreamLinePtr(23), NewLine: agentStreamLinePtr(23), Left: "}"},
	}
	diff := conversation.diffs[serial]
	diff.file.Lines = []core.GitDiffLine{
		{LineType: "header", Content: "@@ -20,8 +20,24 @@ public class IdempotencyGuard"},
		{LineType: "context", OldLine: agentStreamLinePtr(20), NewLine: agentStreamLinePtr(20), Content: "public class IdempotencyGuard {"},
		{LineType: "removed", OldLine: agentStreamLinePtr(21), Content: "    public boolean tryLock(String key, Duration ttl) {"},
		{LineType: "added", NewLine: agentStreamLinePtr(21), Content: "    private static final String PREFIX = \"idem:order:\";"},
		{LineType: "context", OldLine: agentStreamLinePtr(22), NewLine: agentStreamLinePtr(22), Content: "    }"},
		{LineType: "context", OldLine: agentStreamLinePtr(23), NewLine: agentStreamLinePtr(23), Content: "}"},
	}
	diff.preview, diff.totalChanged, diff.previewTruncated = agentDiffPreviewLines(diff.file.Lines, agentDiffContextLines, agentDiffPreviewMax)
	conversation.diffCollapsed = map[uint64]bool{
		conversation.transcript.ToolCall(2, "e-service").Serial: true,
		conversation.transcript.ToolCall(2, "e-test").Serial:    true,
	}
	conversation.expandedDiff = map[uint64]bool{}
	return conversation
}

func agentStreamLinePtr(n int) *int { return &n }

func TestAgentStreamCardsPrototypeFixture(t *testing.T) {
	protoParityLooks(t, func(pp *protoParity) { _ = agentStreamCardsScene(pp) })
}
