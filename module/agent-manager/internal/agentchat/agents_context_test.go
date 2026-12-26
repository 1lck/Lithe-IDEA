package agentchat

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
)

// Adding the same file and lines to the conversation twice attaches the file once and writes the
// reference once, after what is typed.
func TestAgentAddedContextIsWrittenOnce(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	p := h.app.project()
	path := h.openProjectFile("src/cart.go", "one\ntwo\nthree\nfour\n")
	for _, typed := range []string{"explain", "请解释"} {
		conversation.prompt, conversation.attachments = typed, nil
		h.app.AddContext(p, path, "@src/cart.go#L2-3")
		h.app.AddContext(p, path, "@src/cart.go#L2-3")
		if want := typed + " @src/cart.go#L2-3 "; conversation.prompt != want {
			t.Fatalf("prompt = %q, want %q", conversation.prompt, want)
		}
		if !slices.Equal(conversation.attachments, []string{path}) {
			t.Fatalf("attachments = %q, want the file once", conversation.attachments)
		}
	}

	// With no conversation to take it, the next one that starts does.
	other := liveConversation("agent-2")
	h.app.agentsView.pendingContextPath, h.app.agentsView.pendingContextRef = path, "@src/cart.go#L3"
	h.app.takePendingAgentContext(other)
	if !slices.Equal(other.attachments, []string{path}) || other.prompt != "@src/cart.go#L3 " {
		t.Fatalf("the started conversation took %q and %q", other.attachments, other.prompt)
	}
	if h.app.agentsView.pendingContextPath != "" || h.app.agentsView.pendingContextRef != "" {
		t.Fatal("the pending context was kept after a conversation took it")
	}
}

// Insert on a code block of a reply hands the code, without the reply's last line break, to the
// file open in the editor.
func TestAgentInsertCodeBlockIntoEditor(t *testing.T) {
	conversation := sampleAgentConversation()
	agentstest.Event(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1",
		Text: "Use this:\n\n```go\nreturn total\n```\n"})
	h := showAgentConversation(t, conversation)
	h.window.writable = true
	h.redraw()
	h.clickNamed(h.shared("desktop.agents.insertCode"))
	if !slices.Equal(h.window.inserted, []string{"return total"}) {
		t.Fatalf("inserted %q, want the block's code", h.window.inserted)
	}
}

// The @ popover replaces the standalone workspace-file button and keeps the
// existing open-file and cancellable workspace search behavior.
func TestAgentWorkspaceFilesAreAddedThroughTheAtPopover(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showComposer(t, conversation)
	p := h.app.project()
	projectFiles(t, h, "src/cart.go", "src/cart_test.go", "docs/guide.md")
	h.openProjectFile("README.md", "readme\n")
	if _, ok := h.findPageHit("Add workspace file"); ok {
		t.Fatal("standalone workspace-file button is still shown")
	}
	typeComposer(t, h, conversation, "@")
	h.shownText("README.md")
	openSub := i18n.SharedFormat(h.window.lang, "desktop.agents.dock2.fileSubState", map[string]string{
		"dir": "", "state": i18n.Shared(h.window.lang, "desktop.agents.dock2.fileOpen"),
	})
	h.shownText(openSub)
	rows := conversation.composer.rows
	openIndex := slices.IndexFunc(rows, func(row agentComposerRow) bool { return row.path == filepath.Join(p.Root, "README.md") })
	if openIndex != 0 {
		t.Fatalf("README.md open row index = %d, want first in %d rows", openIndex, len(rows))
	}
	openCount := len(h.window.OpenFiles(p))
	if len(rows) != openCount+len(conversation.composer.files.results) {
		t.Fatalf("flat composer rows = %d, open %d + workspace %d", len(rows), openCount, len(conversation.composer.files.results))
	}
	typeComposer(t, h, conversation, "@guide")
	typeComposer(t, h, conversation, "@cart")
	h.await("latest workspace search", func() bool {
		return !conversation.composer.files.loading && len(conversation.composer.files.results) > 0
	})
	for _, path := range conversation.composer.files.results {
		if strings.Contains(path, "guide") {
			t.Fatalf("superseded query returned %q", conversation.composer.files.results)
		}
	}
	h.clickNamed("cart.go")
	h.await("picked @ file", func() bool { return conversation.prompt == "@cart.go " && !conversation.composer.loading })
	if !slices.Equal(conversation.attachments, []string{filepath.Join(p.Root, "src", "cart.go")}) {
		t.Fatalf("attachments = %q", conversation.attachments)
	}
}
