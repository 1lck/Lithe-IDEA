package workbench

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
)

// agentTurnWith is conversation's first turn, in progress, with events applied.
func agentTurnWith(conversation *agentConversation, events ...agents.Event) {
	t := conversation.transcript
	fixturePrompt(t, "Fix the cart total")
	fixtureAccepted(t, 1)
	for _, event := range events {
		fixtureEvent(t, event)
	}
}

// awaitAgentDiff paints the conversation again until Core has compared the change of the tool
// call with id, and paints the comparison.
func awaitAgentDiff(h *harness, conversation *agentConversation, id string) *agentEntryDiff {
	h.t.Helper()
	h.redraw()
	call := conversation.transcript.ToolCall(1, id)
	if call == nil {
		h.t.Fatalf("no tool call %q", id)
	}
	serial := call.Serial
	h.await("the change compared", func() bool {
		d := conversation.diffs[serial]
		return d != nil && (d.ready || d.failed)
	})
	d := conversation.diffs[serial]
	if !d.ready {
		h.t.Fatal("Core could not compare the change")
	}
	h.redraw()
	return d
}

// A permission request for a call that changes a file shows Core's comparison of the change
// before the user answers, and the call's step opens into the same preview once it ran.
func TestAgentToolDiffPreviewAndPermissionCardShowComputedDiff(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	path := filepath.Join(h.app.project.root, "cart.go")
	old := "package cart\n\nfunc Total() int {\n\treturn 1\n}\n"
	diff := &agents.ToolDiff{Path: path, OldText: &old, NewText: "package cart\n\nfunc Total() int {\n\treturn 2\n}\n"}
	agentTurnWith(conversation,
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "pending", Title: "Edit cart.go", Diff: diff},
		agents.Event{Kind: "permissionRequested", Turn: 1, Permission: "p1", Title: "Edit cart.go", ToolCallID: "t1",
			Options: []agents.PermissionOption{{ID: "allow", Label: "Allow", OptionKind: "allowOnce"}}},
	)

	d := awaitAgentDiff(h, conversation, "t1")
	if d.file.Additions != 1 || d.file.Deletions != 1 || d.file.Status != "M" || d.file.Path != "cart.go" {
		t.Fatalf("comparison = %+v, want cart.go modified, one line added and one deleted", d.file)
	}
	// A change this small shows at once in the permission card.
	for _, want := range []string{"Hide diff", "+1", "-1", "return 1", "return 2"} {
		if !h.shows(want) {
			t.Fatalf("the permission card does not show %q", want)
		}
	}
	h.clickNamed("Hide diff")
	h.settle()
	if h.shows("return 2") || !h.shows("Show diff") {
		t.Fatal("Hide diff left the change shown")
	}

	fixtureEvent(conversation.transcript, agents.Event{Kind: "permissionDecided", Turn: 1, Permission: "p1", Option: "allow"})
	fixtureEvent(conversation.transcript, agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "completed", Title: "Edit cart.go", Diff: diff})
	conversation.toggleExpanded(conversation.transcript.ToolCall(1, "t1").Serial)
	h.redraw()
	if !h.showsControl(i18n.Shared(h.app.language(), "desktop.agents.stream2.diffToggle")) {
		t.Fatal("the opened step has no diff toggle")
	}
	for _, want := range []string{"return 1", "return 2"} {
		if !h.shows(want) {
			t.Fatalf("the opened step does not show %q", want)
		}
	}
}

// A changed file Git lists opens the working tree's change; one it does not opens Core's
// comparison of the last change the conversation made to it, read only, stepping through the
// files the conversation changed.
func TestAgentChangedFileOpensWorkingDiffOrSavedDiffTab(t *testing.T) {
	conversation := sampleAgentConversation()
	h, _ := showAgentConversationWith(t, conversation)
	p := h.app.project
	root := p.root
	cart, util := filepath.Join(root, "cart.go"), filepath.Join(root, "util.go")
	cartOld, utilOld := "package cart\n", "a\n"
	agentTurnWith(conversation,
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "edit", Status: "completed", Title: "Edit cart.go",
			Diff: &agents.ToolDiff{Path: cart, OldText: &cartOld, NewText: "package cart\n\nconst Cents = 100\n"}},
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t2", ToolKind: "edit", Status: "completed", Title: "Write util.go",
			Diff: &agents.ToolDiff{Path: util, NewText: "a\n"}},
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t3", ToolKind: "edit", Status: "completed", Title: "Edit util.go",
			Diff: &agents.ToolDiff{Path: util, OldText: &utilOld, NewText: "a\nb\nc\n"}},
	)
	files := conversation.transcript.Files.Session
	if !slices.Equal(files, []string{cart, util}) {
		t.Fatalf("changed files = %v, want cart.go then util.go", files)
	}

	status := core.GitStatus{RepositoryRoot: root, Changes: []core.GitChange{{Path: "cart.go", Status: "M", Worktree: true}}}
	h.app.kernel.(*testKernel).status = status
	p.git.status = status
	if !h.app.openAgentChangedFileDiff(p, conversation, cart, files) {
		t.Fatal("the file Git lists did not open a Diff tab")
	}
	h.settle()
	working := p.diffs.showing(root, "", "cart.go")
	if working == nil || working.saved != nil {
		t.Fatalf("diff tabs = %d, want the working tree's change to cart.go", len(p.diffs.list))
	}

	if !h.app.openAgentChangedFileDiff(p, conversation, util, files) {
		t.Fatal("the file Git does not list did not open the agent's change")
	}
	h.await("the agent's changes compared", func() bool { return p.diffs.showing(root, "agent:agent-1", "util.go") != nil })
	saved := p.diffs.showing(root, "agent:agent-1", "util.go")
	if saved.saved == nil || len(saved.saved.files) != 2 {
		t.Fatalf("saved diff = %+v, want the two changed files", saved.saved)
	}
	var paths []string
	for _, change := range saved.files {
		paths = append(paths, change.Path)
	}
	if !slices.Equal(paths, []string{"cart.go", "util.go"}) {
		t.Fatalf("the tab steps through %v, want cart.go then util.go", paths)
	}
	last := saved.saved.files[1]
	if last.Path != "util.go" || last.Status != "M" || last.Additions != 2 || last.Deletions != 0 {
		t.Fatalf("util.go = %+v, want the last change: modified, two lines added", last)
	}
}

// A tool call's long output shows its last lines with a button that shows all of it and one
// that collapses it again; Copy output copies the whole output.
func TestAgentToolOutputProgressiveExpandAndCopy(t *testing.T) {
	conversation := sampleAgentConversation()
	lines := make([]string, 12)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %02d", i+1)
	}
	output := strings.Join(lines, "\n")
	agentTurnWith(conversation,
		agents.Event{Kind: "toolCall", Turn: 1, ToolCallID: "t1", ToolKind: "other", Status: "completed", Title: "Collect the log", Output: output},
	)
	serial := conversation.transcript.ToolCall(1, "t1").Serial
	conversation.toggleExpanded(serial)
	h, _ := showAgentConversationWith(t, conversation)

	if !h.shows("line 12") || h.shows("line 06") || !h.shows("Show full output (12 lines)") {
		t.Fatal("the folded output does not show its last six lines and the button that shows all")
	}
	h.clickNamed("Show full output (12 lines)")
	h.settle()
	if !conversation.expandedOutput[serial] || !h.shows("line 01") || !h.shows("Collapse output") {
		t.Fatal("Show full output did not show the whole output")
	}
	h.clickNamed("Collapse output")
	h.settle()
	if conversation.expandedOutput[serial] || h.shows("line 06") {
		t.Fatal("Collapse output did not fold the output again")
	}
	h.clickNamed("Copy output")
	h.settle()
	if got := h.driver.Clipboard(); got != output {
		t.Fatalf("Copy output copied %q, want the whole output", got)
	}
}
