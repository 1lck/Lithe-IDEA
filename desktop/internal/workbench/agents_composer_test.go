package workbench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/aiwindow"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
)

// Canned display metadata exercises the view without a real CLI. All token
// boundaries and reference reconciliation still run in the linked Rust Core.
type composerCore struct {
	agentCore
	suggestions []agents.ComposerSuggestion
}

func composerCandidates(kind string) []agents.ComposerSuggestion {
	if kind == "command" {
		return []agents.ComposerSuggestion{
			{ComposerItem: agents.ComposerItem{Kind: "command", ID: "review-id", Name: "review", ArgumentHint: "<path>", Description: "Review changes before committing", Source: "CLI"}, MatchSpans: [][2]int{{0, 2}}, InsertText: "/review "},
			{ComposerItem: agents.ComposerItem{Kind: "command", ID: "test-id", Name: "test", Description: "Run the selected test suite", Source: "Project"}, InsertText: "/test "},
		}
	}
	if kind == "resource" {
		return []agents.ComposerSuggestion{
			{ComposerItem: agents.ComposerItem{Kind: "skill", ID: "check-id", Name: "check-changes", Description: "Check the diff and explain the risks", Source: "User"}, MatchSpans: [][2]int{{0, 2}}, InsertText: "$check-changes "},
			{ComposerItem: agents.ComposerItem{Kind: "mcp", ID: "db-id", Name: "database", Description: "Inspect the development database", Source: "MCP"}, InsertText: "$database "},
		}
	}
	return []agents.ComposerSuggestion{}
}

func (f *composerCore) Execute(ctx context.Context, command string, payload, result any) error {
	switch command {
	case "agents.composerAnalyze", "agents.composerReconcile":
		f.mu.Lock()
		failure := f.failures[command]
		f.mu.Unlock()
		if failure != nil {
			return failure
		}
		return core.NewClient().Execute(ctx, command, payload, result)
	case "agents.composerSuggest":
		request := payload.(agents.ComposerSuggestRequest)
		analysis, err := agents.NewClient(core.NewClient()).ComposerAnalyze(ctx, request.Text, request.Cursor)
		if err != nil {
			return err
		}
		answer := agents.ComposerSuggestResult{Analysis: analysis, Source: "session", Items: []agents.ComposerSuggestion{}}
		if analysis.TriggerKind != nil {
			answer.Items = composerCandidates(*analysis.TriggerKind)
			if f.suggestions != nil {
				answer.Items = f.suggestions
			}
		}
		encoded, err := json.Marshal(answer)
		if err != nil {
			return err
		}
		return json.Unmarshal(encoded, result)
	}
	return f.agentCore.Execute(ctx, command, payload, result)
}

func showComposer(t *testing.T, c *agentConversation) (*harness, *composerCore) {
	t.Helper()
	h := showAgentConversation(t, c)
	fake := &composerCore{agentCore: agentCore{answers: map[string]string{"agents.prompt": `{"turn":1}`}}}
	h.app.agentKernel = agents.NewClient(fake)
	return h, fake
}

func typeComposer(t *testing.T, h *harness, c *agentConversation, value string) {
	t.Helper()
	h.clickNamed(i18n.Shared(h.app.language(), "desktop.agents.promptLabel"))
	if err := h.driver.SelectText(0, len([]rune(c.prompt))); err != nil {
		t.Fatal(err)
	}
	if err := h.driver.Type(value); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("composer candidates for "+value, func() bool { return c.composer.open && !c.composer.loading && len(c.composer.rows) > 0 })
}

func composerKey(t *testing.T, h *harness, key gfx.Key, modifiers gfx.Modifiers) {
	t.Helper()
	if err := h.driver.Key(key, modifiers); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
}

func TestAgentComposerKeyboardInsertionAndDismiss(t *testing.T) {
	c := sampleAgentConversation()
	h, fake := showComposer(t, c)
	typeComposer(t, h, c, "/re")
	composerKey(t, h, gfx.KeyUp, 0)
	if c.composer.active != 1 {
		t.Fatalf("Up did not wrap: %d", c.composer.active)
	}
	composerKey(t, h, gfx.KeyDown, 0)
	composerKey(t, h, gfx.KeyTab, 0)
	if c.prompt != "/review " || len(c.references) != 1 || c.references[0].ID != "review-id" {
		t.Fatalf("command = %q %+v", c.prompt, c.references)
	}
	if fake.count("agents.prompt") != 0 {
		t.Fatal("Tab sent the prompt")
	}
	for _, marker := range []string{"$", "¥"} {
		typeComposer(t, h, c, marker)
		composerKey(t, h, gfx.KeyEnter, 0)
		if c.prompt != "$check-changes " || len(c.references) != 1 || c.references[0].Kind != "skill" {
			t.Fatalf("%s insertion = %q %+v", marker, c.prompt, c.references)
		}
	}
	typeComposer(t, h, c, "$ch")
	composerKey(t, h, gfx.KeyEscape, 0)
	composerKey(t, h, gfx.KeyLeft, 0)
	composerKey(t, h, gfx.KeyRight, 0)
	h.redraw()
	h.settleChain()
	if c.composer.open {
		t.Fatal("dismissed token reopened on paint or caret movement inside it")
	}
	if err := h.driver.Type("c"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("edited token reopens", func() bool { return c.composer.open })
	composerKey(t, h, gfx.KeyDown, 0)
	composerKey(t, h, gfx.KeyTab, 0)
	if c.prompt != "$database " || c.references[0].Kind != "mcp" {
		t.Fatalf("MCP = %q %+v", c.prompt, c.references)
	}
}

func TestAgentComposerIMEKeepsCompositionAndCommit(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	typeComposer(t, h, c, "¥")
	if err := h.driver.Compose("检"); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	h.settleChain()
	if len(c.references) != 0 || !c.composer.editor.CompositionActive() {
		t.Fatal("candidate acceptance interrupted IME")
	}
	if err := h.driver.Type("检查"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("committed composition reopens", func() bool { return c.composer.open && !c.composer.loading })
	composerKey(t, h, gfx.KeyEnter, 0)
	if c.prompt != "$check-changes " {
		t.Fatalf("committed insertion=%q", c.prompt)
	}
}

func TestAgentComposerKeyboardRevealsRowsOutsideViewport(t *testing.T) {
	c := sampleAgentConversation()
	h, fake := showComposer(t, c)
	for i := range 30 {
		name := fmt.Sprintf("command-%02d", i)
		fake.suggestions = append(fake.suggestions, agents.ComposerSuggestion{
			ComposerItem: agents.ComposerItem{Kind: "command", ID: name, Name: name}, InsertText: "/" + name + " ",
		})
	}
	typeComposer(t, h, c, "/")
	_, last := c.composer.list.Visible()
	if last >= 29 {
		t.Fatal("fixture did not overflow its viewport")
	}
	composerKey(t, h, gfx.KeyUp, 0)
	first, last := c.composer.list.Visible()
	if c.composer.active != 29 || first == 0 || last != 29 {
		t.Fatalf("wrapped selection is outside viewport: active=%d visible=%d..%d", c.composer.active, first, last)
	}
	composerKey(t, h, gfx.KeyDown, 0)
	first, _ = c.composer.list.Visible()
	if c.composer.active != 0 || first != 0 {
		t.Fatalf("wrapped first selection is outside viewport: active=%d first=%d", c.composer.active, first)
	}
	for range 15 {
		composerKey(t, h, gfx.KeyDown, 0)
	}
	composerKey(t, h, gfx.KeyTab, 0)
	if c.prompt != "/command-15 " || len(c.references) != 1 || c.references[0].ID != "command-15" {
		t.Fatalf("scrolled selection = %q %+v", c.prompt, c.references)
	}
}

func TestAgentComposerFileMentionAttachmentSync(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	d := openAgentContextFile(t, h, "src/cart.go", "package shop\n")
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyTab, 0)
	if c.prompt != "@cart.go " || !slices.Equal(c.attachments, []string{d.path}) {
		t.Fatalf("file=%q %q", c.prompt, c.attachments)
	}
	// The actual attachment chip callback removes its path; the draft follows.
	h.clickNamed(i18n.SharedFormat(h.app.language(), "desktop.agents.removeAttachment", map[string]string{"name": "@src/cart.go"}))
	h.redraw()
	h.settleChain()
	if strings.Contains(c.prompt, "@cart.go") || len(c.composer.mentions) != 0 {
		t.Fatalf("chip removal=%q %+v", c.prompt, c.composer.mentions)
	}
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyEnter, 0)
	c.prompt = "Explain this"
	h.redraw()
	h.settleChain()
	if len(c.attachments) != 0 {
		t.Fatalf("deleted mention retained attachment %q", c.attachments)
	}
	// A mention of a file already added via + does not acquire ownership.
	h.app.addAttachments(c, []string{d.path})
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyTab, 0)
	c.prompt = "Keep the attachment"
	h.redraw()
	h.settleChain()
	if !slices.Equal(c.attachments, []string{d.path}) {
		t.Fatal("deleting a mention removed a + attachment")
	}
	other := filepath.Join(h.app.project.root, "other", "cart.go")
	if err := os.MkdirAll(filepath.Dir(other), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(other, []byte("package other\n"), 0600); err != nil {
		t.Fatal(err)
	}
	links, paths, draft, err := reconcileAgentFileMentions(context.Background(), h.app.agentKernel, "prefix@cart.go @cart.go-more", []string{d.path, other}, []agentFileMention{{d.path, "cart.go", true}})
	if err != nil || len(links) != 0 || !slices.Equal(paths, []string{other}) || draft != "prefix@cart.go @cart.go-more" {
		t.Fatalf("Core token boundary: %+v %q %q %v", links, paths, draft, err)
	}
}

func TestAgentComposerFileLabelsDisambiguateAndKeepExternalOwnership(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	first := openAgentContextFile(t, h, "src/cart.go", "package one\n")
	second := openAgentContextFile(t, h, "tests/cart.go", "package two\n")
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyTab, 0)
	if err := h.driver.Type("@tests/cart"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("second path", func() bool { return c.composer.open && !c.composer.loading && len(c.composer.rows) > 1 })
	composerKey(t, h, gfx.KeyTab, 0)
	if c.prompt != "@cart.go @tests/cart.go " || !slices.Equal(c.attachments, []string{first.path, second.path}) {
		t.Fatalf("collisions = %q %q", c.prompt, c.attachments)
	}
	h.app.addAttachments(c, []string{first.path}) // explicitly keeping it through +
	c.prompt = "explain"
	h.redraw()
	h.settleChain()
	if !slices.Equal(c.attachments, []string{first.path}) {
		t.Fatalf("external ownership = %q", c.attachments)
	}
}

func TestAgentComposerPrimaryEnterSendsInsteadOfAccepting(t *testing.T) {
	c := sampleAgentConversation()
	h, fake := showComposer(t, c)
	typeComposer(t, h, c, "/re")
	composerKey(t, h, gfx.KeyEnter, agentSendChord.Modifiers)
	sent := fake.sent("agents.prompt")
	var payload struct {
		Text       string
		References []agents.ComposerReference
	}
	if len(sent) != 1 || json.Unmarshal(sent[0], &payload) != nil || payload.Text != "/re" || len(payload.References) != 0 {
		t.Fatalf("primary enter = %s", sent)
	}
}

func TestAgentComposerDormantContinuesWithReferences(t *testing.T) {
	c := sampleAgentConversation()
	c.agent.Modes, c.agent.ReadsSessions, c.agent.MayReadSessions = []string{"native"}, true, true
	c.transcript.AgentSessionID = "recorded-1"
	c.transcript.Exit = &agents.Exit{Reason: "closed"}
	h, fake := showComposer(t, c)
	fake.answers = resumeHistoryAnswers()
	h.app.toolchainResolve = func(context.Context, string, string, string, string) (core.ToolchainSelection, error) {
		return core.ToolchainSelection{Executable: "/usr/bin/true"}, nil
	}
	h.app.agentsView.pumping = true
	typeComposer(t, h, c, "¥")
	composerKey(t, h, gfx.KeyTab, 0)
	composerKey(t, h, gfx.KeyEnter, agentSendChord.Modifiers)
	h.await("dormant continuation", func() bool { return fake.count("agents.prompt") == 1 })
	var payload struct {
		Text       string
		References []agents.ComposerReference
	}
	sent := fake.sent("agents.prompt")
	if json.Unmarshal(sent[0], &payload) != nil || payload.Text != "$check-changes" || len(payload.References) != 1 {
		t.Fatalf("continue = %s", sent)
	}
	// Handoffs into a different project carry selections through the same Resume
	// object as the draft, then the receiving tab installs them before sending.
	other := sampleAgentConversation()
	other.agent = c.agent
	other.prompt = "existing"
	ref := agents.ComposerReference{Kind: "skill", ID: "check-id", Name: "check-changes"}
	resume := aiwindow.Resume{PluginID: c.agent.PluginID, AgentID: c.agent.AgentID, SessionID: "other", Prompt: "$check-changes", References: []agents.ComposerReference{ref}, Attachments: []string{"/synthetic/notes.md"}}
	h.app.queueResumePrompt(resume)
	h.app.takeResumePrompt(h.app.project, other, "other")
	if len(other.references) != 1 || len(other.attachments) != 1 || other.prompt != "$check-changes\n\nexisting" {
		t.Fatalf("handoff = %q %+v %q", other.prompt, other.references, other.attachments)
	}
}

type delayedComposerCore struct {
	composerCore
	started, release, finished chan struct{}
}

func (f *delayedComposerCore) Execute(ctx context.Context, command string, payload, result any) error {
	if command == "agents.composerSuggest" && payload.(agents.ComposerSuggestRequest).Text == "/old" {
		close(f.started)
		defer close(f.finished)
		deadline, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		select {
		case <-f.release:
			// Deliberately ignore request cancellation to exercise stale-result isolation.
			return f.composerCore.Execute(context.Background(), command, payload, result)
		case <-deadline.Done():
			return deadline.Err()
		}
	}
	return f.composerCore.Execute(ctx, command, payload, result)
}

func TestAgentComposerDismissCancelsPendingSuggestions(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	fake := &delayedComposerCore{started: make(chan struct{}), release: make(chan struct{}), finished: make(chan struct{})}
	h.app.agentKernel = agents.NewClient(fake)
	h.clickNamed("Prompt")
	if err := h.driver.Type("/old"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		select {
		case <-fake.finished:
		case <-cleanup.Done():
			t.Error("composer request did not terminate")
		}
	})
	select {
	case <-fake.started:
	case <-ctx.Done():
		t.Fatal("composer request did not start")
	}
	h.app.dismissAgentComposer(c)
	close(fake.release)
	h.settleChain()
	if c.composer.open || c.composer.loading {
		t.Fatal("late suggestions reopened dismissed token")
	}
}

func TestAgentComposerSendsReconciledReferencesAndRestoresFailure(t *testing.T) {
	for _, mode := range []string{"send", "steer", "queue"} {
		t.Run(mode, func(t *testing.T) {
			c := sampleAgentConversation()
			h, fake := showComposer(t, c)
			if mode != "send" {
				c.transcript.Interaction = &agents.InteractionState{ActiveTurn: 3, CanSteer: true, CanQueue: true}
				c.transcript.ActiveTurn = 3
				c.transcript.CanPrompt = false
			}
			c.prompt = "$check-changes /deleted"
			c.references = []agents.ComposerReference{{Kind: "skill", ID: "check-id", Name: "check-changes"}, {Kind: "command", ID: "deleted", Name: "gone"}}
			h.app.submitInput(h.app.project, c, "agents.prompt", surfaceButton, c.prompt, nil, true, mode)
			h.settleChain()
			var payload struct {
				References []agents.ComposerReference
				Mode       string
			}
			sent := fake.sent("agents.prompt")
			if len(sent) != 1 || json.Unmarshal(sent[0], &payload) != nil || len(payload.References) != 1 || payload.References[0].ID != "check-id" {
				t.Fatalf("sent=%s", sent)
			}
		})
	}
	c := sampleAgentConversation()
	h, fake := showComposer(t, c)
	fake.failures = map[string]error{"agents.composerReconcile": errors.New("synthetic reconcile failure")}
	c.prompt = "$check-changes"
	c.references = []agents.ComposerReference{{Kind: "skill", ID: "check-id", Name: "check-changes"}}
	h.app.sendPrompt(h.app.project, c, surfaceButton)
	h.settleChain()
	if c.prompt != "$check-changes" || len(c.references) != 1 || fake.count("agents.prompt") != 0 {
		t.Fatalf("restored=%q %+v", c.prompt, c.references)
	}
}
