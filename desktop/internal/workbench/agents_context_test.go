package workbench

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// openAgentContextFile writes text to name under the project and opens it in the editor.
func openAgentContextFile(t *testing.T, h *harness, name, text string) *document {
	t.Helper()
	p := h.app.project
	path := filepath.Join(p.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	h.app.openFile(p, path)
	h.settleUntil("the file opens", func() bool { return p.docs.byPath(path) != nil })
	return p.docs.byPath(path)
}

// documentText is the text the editor holds for d.
func documentText(d *document) string {
	text, _ := d.view.Text()
	return string(text)
}

// "Add Selection to Agent" attaches the file and writes the selected lines' reference into the
// prompt once; a selection that ends at the start of a line does not take that line.
func TestAgentSendEditorContextAttachesFileAndSelectionRange(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	p := h.app.project
	d := openAgentContextFile(t, h, "src/cart.go", "one\ntwo\nthree\nfour\n")
	lang := h.app.language()

	if got := h.app.sendToAgentLabel(d); got != i18n.Shared(lang, "desktop.agents.sendToAgent") {
		t.Fatalf("label without a selection = %q", got)
	}
	// Lines 2 and 3, ending at the start of line 4.
	if !d.view.SetSelection(len("one\n"), len("one\ntwo\nthree\n")) {
		t.Fatal("could not select")
	}
	if got := h.app.sendToAgentLabel(d); got != i18n.Shared(lang, "desktop.agents.sendSelectionToAgent") {
		t.Fatalf("label with a selection = %q", got)
	}
	if !h.app.canSendEditorContextToAgent(p, d) {
		t.Fatal("a project file cannot be added to the conversation")
	}
	conversation.prompt = "explain"
	h.app.sendEditorContextToAgent(p, d, surfaceContextMenu)
	h.app.sendEditorContextToAgent(p, d, surfaceContextMenu)
	h.settle()

	if !slices.Equal(conversation.attachments, []string{d.path}) {
		t.Fatalf("attachments = %q, want the file once", conversation.attachments)
	}
	if want := "explain @src/cart.go#L2-3 "; conversation.prompt != want {
		t.Fatalf("prompt = %q, want %q", conversation.prompt, want)
	}
	conversation.prompt = "请解释"
	h.app.appendAgentContext(conversation, d.path, "@src/cart.go#L2-3")
	if want := "请解释 @src/cart.go#L2-3 "; conversation.prompt != want {
		t.Fatalf("utf-8 prompt = %q, want %q", conversation.prompt, want)
	}

	// One line selected names that line alone.
	d.view.SetSelection(len("one\ntwo\n"), len("one\ntwo\nth"))
	if got := agentSelectionReference(p, d); got != "@src/cart.go#L3" {
		t.Fatalf("one-line reference = %q", got)
	}
	// With no conversation to take it, the next conversation that starts does.
	other := liveConversation("agent-2")
	h.app.agentsView.pendingContextPath, h.app.agentsView.pendingContextRef = d.path, "@src/cart.go#L3"
	h.app.takePendingAgentContext(other)
	if !slices.Equal(other.attachments, []string{d.path}) || other.prompt != "@src/cart.go#L3 " {
		t.Fatalf("the started conversation took %q and %q", other.attachments, other.prompt)
	}
	if h.app.agentsView.pendingContextPath != "" || h.app.agentsView.pendingContextRef != "" {
		t.Fatal("the pending context was kept after a conversation took it")
	}
}

// A code block's Insert button replaces the editor's selection with the code, as one edit that
// Undo takes back.
func TestAgentInsertCodeBlockIntoEditorReplacesSelectionAndIsUndoable(t *testing.T) {
	conversation := sampleAgentConversation()
	fixtureEvent(conversation.transcript, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1",
		Text: "Use this:\n\n```go\nreturn total\n```\n"})
	h := showAgentConversation(t, conversation)
	p := h.app.project
	original := "func sum() int {\n\tOLD\n}\n"
	d := openAgentContextFile(t, h, "sum.go", original)
	start := strings.Index(original, "OLD")
	d.view.SetSelection(start, start+len("OLD"))
	h.settle()

	if !h.app.canInsertAgentCode(p) {
		t.Fatal("an open writable file cannot take code")
	}
	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.insertCode"))
	h.settle()

	want := "func sum() int {\n\treturn total\n}\n"
	if got := documentText(d); got != want {
		t.Fatalf("text after Insert = %q, want %q", got, want)
	}
	if !d.view.Undo() {
		t.Fatal("Undo took nothing back")
	}
	if got := documentText(d); got != original {
		t.Fatalf("text after Undo = %q, want %q", got, original)
	}

	// With no writable file, Insert is refused and changes nothing.
	d.view.SetReadOnly(true)
	if h.app.canInsertAgentCode(p) {
		t.Fatal("a read-only file was offered for Insert")
	}
	h.app.insertAgentCodeIntoEditor(p, "ignored")
	if got := documentText(d); got != original {
		t.Fatalf("a read-only file was edited: %q", got)
	}
}

// The workspace file picker lists the open files and the files Core finds by name, attaches the
// one clicked, drops a superseded search's answer and closes on Escape.
func TestAgentWorkspaceFilePickerListsOpenAndCoreFiles(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	p := h.app.project
	projectFiles(t, h, "src/cart.go", "src/cart_test.go", "docs/guide.md")
	readme := openAgentContextFile(t, h, "README.md", "readme\n")
	lang := h.app.language()
	st := &conversation.contextPicker

	h.clickNamed(i18n.Shared(lang, "desktop.agents.context.button"))
	h.settle()
	if !st.open {
		t.Fatal("the button did not open the picker")
	}
	h.shownText(i18n.Shared(lang, "desktop.agents.context.openFiles"))
	h.shownText("README.md")

	// A search superseded before it answers is dropped; the later one fills the list.
	st.query = "guide"
	h.app.triggerAgentContextSearch(p, conversation)
	st.query = "cart"
	h.app.triggerAgentContextSearch(p, conversation)
	h.settleUntil("the workspace search", func() bool { return !st.loading })
	if st.err != "" {
		t.Fatalf("the search failed: %s", st.err)
	}
	cart := filepath.Join(p.root, "src", "cart.go")
	if !slices.Contains(st.results, cart) {
		t.Fatalf("results = %q, want %q among them", st.results, cart)
	}
	for _, path := range st.results {
		if strings.Contains(path, "guide") || path == readme.path {
			t.Fatalf("results = %q, holding a file the search does not match", st.results)
		}
	}
	h.settle()
	h.shownText(i18n.Shared(lang, "desktop.agents.context.workspaceFiles"))

	h.clickNamed("cart.go")
	h.settle()
	if !slices.Equal(conversation.attachments, []string{cart}) {
		t.Fatalf("attachments = %q, want %q", conversation.attachments, cart)
	}
	if st.open {
		t.Fatal("picking a file left the picker open")
	}

	h.clickNamed(i18n.Shared(lang, "desktop.agents.context.button"))
	h.settle()
	if !st.open {
		t.Fatal("the picker did not open again")
	}
	if !h.app.closeAgentDrawerOnEscape() || st.open {
		t.Fatal("Escape did not close the picker")
	}
}

// The Agent actions are in the command palette, enabled as their buttons are.
func TestAgentCommandsRegisteredInCommandPalette(t *testing.T) {
	conversation := sampleAgentConversation()
	conversation.agent.Modes = []string{"native"}
	h := showAgentConversation(t, conversation)
	h.app.agentsView.catalog = []agents.CatalogAgent{conversation.agent}
	find := func(id string) command {
		t.Helper()
		for _, each := range h.app.commands() {
			if each.id == id {
				return each
			}
		}
		t.Fatalf("missing command %s", id)
		return command{}
	}
	group := h.app.text.Tools.Agents
	for _, id := range []string{"agents.new", "agents.newInEditor", "agents.openHistory"} {
		if c := find(id); !c.runnable() || c.group != group {
			t.Fatalf("%s runnable=%v group=%q, want runnable in %q", id, c.runnable(), c.group, group)
		}
	}
	if find("agents.sendToAgent").runnable() {
		t.Fatal("Add to Agent is offered with no file open")
	}

	d := openAgentContextFile(t, h, "notes.txt", "notes\n")
	send := find("agents.sendToAgent")
	if !send.runnable() || send.title != i18n.Shared(h.app.language(), "desktop.agents.sendToAgent") {
		t.Fatalf("Add to Agent runnable=%v title=%q", send.runnable(), send.title)
	}
	h.app.startCommand(send, surfacePalette)
	if !slices.Equal(conversation.attachments, []string{d.path}) {
		t.Fatalf("attachments = %q after Add to Agent", conversation.attachments)
	}

	h.app.startCommand(find("agents.openHistory"), surfacePalette)
	if h.app.agentsView.tab != agentsTabHistory {
		t.Fatal("Open Agent History did not show the History tab")
	}

	// An agent that cannot start a conversation leaves the start commands disabled.
	h.app.agentsView.catalog[0].MayRun = false
	if find("agents.new").runnable() || find("agents.newInEditor").runnable() {
		t.Fatal("the start commands are offered with no agent that can start")
	}
}

// Typing into the workspace file picker's search field triggers a Core search without needing a click pass.
func TestAgentWorkspaceFilePickerTypingTriggersSearch(t *testing.T) {
	conversation := sampleAgentConversation()
	h := showAgentConversation(t, conversation)
	p := h.app.project
	projectFiles(t, h, "src/cart.go", "docs/guide.md")
	lang := h.app.language()
	st := &conversation.contextPicker

	h.clickNamed(i18n.Shared(lang, "desktop.agents.context.button"))
	h.settle()
	if !st.open {
		t.Fatal("the button did not open the picker")
	}
	h.clickNamed(i18n.Shared(lang, "desktop.agents.context.searchPlaceholder"))
	if err := h.driver.Type("cart"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if st.lastQuery != "cart" {
		t.Fatalf("lastQuery = %q, want %q (typing did not trigger search)", st.lastQuery, "cart")
	}
	h.settleUntil("the workspace search", func() bool { return !st.loading })
	cart := filepath.Join(p.root, "src", "cart.go")
	if !slices.Contains(st.results, cart) {
		t.Fatalf("results = %q, want %q", st.results, cart)
	}
}
