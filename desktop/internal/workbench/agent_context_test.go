package workbench

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/agentstest"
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
// prompt; a selection that ends at the start of a line does not take that line.
func TestAgentSendEditorContextAttachesFileAndSelectionRange(t *testing.T) {
	h := startAgentSession(t, agentstest.NewSession(agentstest.EndedView()))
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
	h.app.sendEditorContextToAgent(p, d, surfaceContextMenu)
	h.settleChain()
	if !h.shows("@src/cart.go#L2-3") {
		t.Fatal("the prompt does not refer to the selected lines")
	}

	// One line selected names that line alone.
	d.view.SetSelection(len("one\ntwo\n"), len("one\ntwo\nth"))
	if got := agentSelectionReference(p, d); got != "@src/cart.go#L3" {
		t.Fatalf("one-line reference = %q", got)
	}
}

// A code block's Insert button replaces the editor's selection with the code, as one edit that
// Undo takes back.
func TestAgentInsertCodeBlockIntoEditorReplacesSelectionAndIsUndoable(t *testing.T) {
	view := agentstest.EndedView()
	agentstest.Event(view, agents.Event{Kind: "message", Turn: 1, Role: "assistant", MessageID: "m1",
		Text: "Use this:\n\n```go\nreturn total\n```\n"})
	h := startAgentSession(t, agentstest.NewSession(view))
	chat, p := chatHost{h.app}, h.app.project
	original := "func sum() int {\n\tOLD\n}\n"
	d := openAgentContextFile(t, h, "sum.go", original)
	start := strings.Index(original, "OLD")
	d.view.SetSelection(start, start+len("OLD"))
	h.settle()

	if !chat.CanInsertCode(p.chatProject()) {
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
	if chat.CanInsertCode(p.chatProject()) {
		t.Fatal("a read-only file was offered for Insert")
	}
	h.app.insertAgentCodeIntoEditor(p, "ignored")
	if got := documentText(d); got != original {
		t.Fatalf("a read-only file was edited: %q", got)
	}
}

// The Agent actions are in the command palette, enabled as their buttons are.
func TestAgentCommandsRegisteredInCommandPalette(t *testing.T) {
	h := startAgentSession(t, agentstest.NewSession(agentstest.EndedView()))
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

	openAgentContextFile(t, h, "notes.txt", "notes\n")
	send := find("agents.sendToAgent")
	if !send.runnable() || send.title != i18n.Shared(h.app.language(), "desktop.agents.sendToAgent") {
		t.Fatalf("Add to Agent runnable=%v title=%q", send.runnable(), send.title)
	}
	h.app.startCommand(send, surfacePalette)
	h.settleChain()
	if !h.shows("@notes.txt") {
		t.Fatal("Add to Agent did not add the file to the prompt")
	}

	h.app.startCommand(find("agents.openHistory"), surfacePalette)
	h.settleChain()
	if search := i18n.Shared(h.app.language(), "desktop.agents.history.search"); !hasPageHitLabel(h.driver, search) {
		t.Fatal("Open Agent History did not show the History tab")
	}

	// An agent that cannot start a conversation leaves the start commands disabled.
	agent := agentstest.Agent()
	agent.MayRun = false
	h.app.chat.SetCatalog([]agents.CatalogAgent{agent}, true)
	if find("agents.new").runnable() || find("agents.newInEditor").runnable() {
		t.Fatal("the start commands are offered with no agent that can start")
	}
}
