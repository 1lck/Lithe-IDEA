package workbench

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAgentFileMentionHasOneVisibleRepresentation(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	d := openAgentContextFile(t, h, "src/cart.go", "package shop\n")
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyTab, 0)
	h.await("file reference presentation", func() bool { return !c.composer.loading })
	if c.prompt != "@cart.go " || len(c.attachments) != 1 || c.attachments[0] != d.path {
		t.Fatalf("selected file = %q %q", c.prompt, c.attachments)
	}
	if _, ok := h.findPageHit("Remove @src/cart.go"); ok {
		t.Fatal("file is duplicated as an attachment chip above its inline mention")
	}
}

func TestAgentSentFilesAreLiteralInlineLinksAndImagesStayPreviews(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	paths := projectFiles(t, h, "src/cart.go", "screen.png")
	if err := os.WriteFile(paths[1], attachmentPNG(t, 300, 160), 0600); err != nil {
		t.Fatal(err)
	}
	value := "Read **this literally**\n@cart.go $check-changes"
	c.transcript.ShowPending(value, paths)
	h.redraw()
	h.await("inline link and image preview", func() bool {
		_, file := h.findPageHit("@cart.go")
		_, image := h.findPageHit("@screen.png")
		return file && image && h.app.agentsView.thumbs.byPath[paths[1]].kind == agentThumbImage
	})
	for _, hit := range h.driver.Snapshot().Hits {
		if !hit.IsLabel && hit.Label == "@cart.go" && hit.Role != gfx.RoleLink {
			t.Fatalf("sent file is not a link: %+v", hit)
		}
	}
	if _, ok := h.findPageHit(value); !ok {
		t.Fatal("user punctuation was parsed as Markdown")
	}
	md := c.markdown[c.transcript.Entries[0].Serial]
	if got := md.view.SelectedText(ui.TextRange{Focus: md.view.TextLen()}); got != value {
		t.Fatalf("copied literal user text = %q", got)
	}
	h.clickNamed("@cart.go")
	h.await("linked file opens", func() bool { return h.app.project.docs.byPath(paths[0]) != nil })
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	spans, err := agentUserAttachmentSpans(ctx, h.app.agentKernel, h.app.project, "prefix@cart.go @cart.go-more", paths[:1])
	if err != nil {
		t.Fatal(err)
	}
	links := 0
	for _, span := range spans {
		if span.Link != "" {
			links++
			if span.Text != "@cart.go" || span.Style != 0 {
				t.Fatalf("unexpected file link: %+v", span)
			}
		}
	}
	if links != 1 {
		t.Fatalf("links=%d; partial token must remain literal, with one appended attachment link", links)
	}
}

func TestAgentPickedFileLivesInPromptAndDeletionDetaches(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	paths := projectFiles(t, h, "docs/design notes.md")
	h.app.addAttachments(c, paths)
	h.redraw()
	h.await("picked file inline reference", func() bool { return strings.Contains(c.prompt, "@design%20notes.md") })
	if len(c.attachments) != 1 || !filepath.IsAbs(c.attachments[0]) {
		t.Fatalf("attachments = %q", c.attachments)
	}
	c.prompt = "Explain the design"
	h.redraw()
	h.await("deleted file reference detaches", func() bool { return len(c.attachments) == 0 })
}

func TestAgentPickedFilesWaitForIMEAndKeepPickerOrder(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	h.focusPrompt()
	if err := h.driver.Compose("说明"); err != nil {
		t.Fatal(err)
	}
	paths := projectFiles(t, h, "a.go", "b.go")
	h.app.addAttachments(c, paths)
	h.settleChain()
	if !c.composer.editor.CompositionActive() || strings.Contains(c.prompt, "@") || c.canSendPrompt() {
		t.Fatal("file classification interrupted composition or allowed an incomplete send")
	}
	if err := h.driver.Type("说明"); err != nil {
		t.Fatal(err)
	}
	h.await("committed composition with picked files", func() bool { return c.prompt == "说明 @a.go @b.go " && c.canSendPrompt() })
}

func TestAgentFileWithSeveralSelectionReferencesKeepsItsLastLink(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	paths := projectFiles(t, h, "src/cart.go")
	value := "Explain @src/cart.go#L4-6"
	ctx, cancel := context.WithTimeout(context.Background(), kernelCallTimeout)
	defer cancel()
	links, attached, _, err := reconcileAgentFileMentions(ctx, h.app.agentKernel, value, paths, []agentFileMention{{paths[0], "src/cart.go#L1-2"}, {paths[0], "src/cart.go#L4-6"}})
	if err != nil || len(links) != 1 || len(attached) != 1 {
		t.Fatalf("remaining selection link = %+v %q, %v", links, attached, err)
	}
	spans, err := agentUserAttachmentSpans(ctx, h.app.agentKernel, h.app.project, value, paths)
	if err != nil {
		t.Fatal(err)
	}
	var text, labels string
	for _, span := range spans {
		text += span.Text
		if span.Link != "" {
			labels += span.Text
		}
	}
	if text != value || labels != "@src/cart.go#L4-6" {
		t.Fatalf("selection link duplicated or lost its range: text=%q links=%q", text, labels)
	}
}

func TestAgentModelMenuSearchesAndKeepsSessionControls(t *testing.T) {
	c := sampleAgentConversation()
	fixtureEvent(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
	h, _ := showAgentConversationWith(t, c)
	h.clickNamed("Model A · Medium")
	if err := h.driver.Type("Model B"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("model search", func() bool {
		_, found := h.findPageHit("Model B")
		_, stale := h.findPageHit("Model A")
		return found && !stale
	})
	if _, ok := h.findPageHit("Reasoning effort"); !ok {
		t.Fatal("search hid the effort control")
	}
	composerKey(t, h, gfx.KeyEnter, 0)
	h.await("model picked with keyboard", func() bool { return !c.settingsOpen && c.picks["model"] == "model-b" })
	h.clickNamed("Mode")
	h.shownText("Auto")
	if hit := h.pageHit("Mode"); hit.Bounds.Width != agentPillHeight {
		t.Fatalf("permission entry width = %v", hit.Bounds.Width)
	}
}
