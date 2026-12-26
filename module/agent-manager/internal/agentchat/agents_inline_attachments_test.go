package agentchat

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func TestAgentFileMentionHasOneVisibleRepresentation(t *testing.T) {
	c := sampleAgentConversation()
	h, _ := showComposer(t, c)
	file := h.openProjectFile("src/cart.go", "package shop\n")
	typeComposer(t, h, c, "@cart")
	composerKey(t, h, gfx.KeyTab, 0)
	h.await("file reference presentation", func() bool { return !c.composer.loading })
	if c.prompt != "@cart.go " || len(c.attachments) != 1 || c.attachments[0] != file {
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
	h.await("linked file opens", func() bool { return h.window.file(paths[0]) })
	ctx, cancel := context.WithTimeout(context.Background(), hostCallTimeout)
	defer cancel()
	spans, err := agentUserAttachmentSpans(ctx, h.app.agentKernel, h.app.project(), "prefix@cart.go @cart.go-more", paths[:1])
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
	ctx, cancel := context.WithTimeout(context.Background(), hostCallTimeout)
	defer cancel()
	links, attached, _, err := reconcileAgentFileMentions(ctx, h.app.agentKernel, value, paths, []agentFileMention{{paths[0], "src/cart.go#L1-2"}, {paths[0], "src/cart.go#L4-6"}})
	if err != nil || len(links) != 1 || len(attached) != 1 {
		t.Fatalf("remaining selection link = %+v %q, %v", links, attached, err)
	}
	spans, err := agentUserAttachmentSpans(ctx, h.app.agentKernel, h.app.project(), value, paths)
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
	agentstest.Event(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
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

func TestAgentModelPickerSearchFieldModifiedArrowsAndComposition(t *testing.T) {
	c := sampleAgentConversation()
	agentstest.Event(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
	h, _ := showAgentConversationWith(t, c)
	h.clickNamed("Model A · Medium")
	h.settle()
	st := &c.models
	if err := h.driver.Type("Model"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("matching models listed", func() bool {
		return !st.loading && len(st.indices) == 2 && st.searched == "Model"
	})
	composerKey(t, h, gfx.KeyDown, 0)
	if st.active != 1 {
		t.Fatalf("active after KeyDown = %d, want 1", st.active)
	}

	input := h.window.TextInput(st.fieldID)
	if input == nil || input.Editor == nil {
		t.Fatal("missing TextInput editor for agentModelPicker fieldID")
	}
	editor := input.Editor
	end := editor.RuneCount()
	primary := primaryModifier()
	moves := []gfx.Modifiers{primary, gfx.ModifierShift, primary | gfx.ModifierShift}
	if primary == gfx.ModifierMeta {
		moves = append(moves, gfx.ModifierAlt, gfx.ModifierAlt|gfx.ModifierShift)
	}
	for _, mods := range moves {
		for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
			editor.MoveTo(2, false)
			composerKey(t, h, key, mods)
			caret := 0
			if key == gfx.KeyDown {
				caret = end
			}
			anchor := caret
			if mods&gfx.ModifierShift != 0 {
				anchor = 2
			}
			if got := editor.Selection(); got.Start != min(anchor, caret) || got.End != max(anchor, caret) || editor.Caret() != caret {
				t.Fatalf("mods %v key %v: selection %v caret %d, want anchor %d caret %d", mods, key, got, editor.Caret(), anchor, caret)
			}
			if st.active != 1 || h.driver.Snapshot().Focused != st.fieldID || st.query != "Model" || !c.settingsOpen {
				t.Fatalf("modified arrow disturbed model picker state: active=%d focused=%v query=%q open=%v", st.active, h.driver.Snapshot().Focused, st.query, c.settingsOpen)
			}
		}
	}

	unsupported := gfx.ModifierControl
	if primary != gfx.ModifierMeta {
		unsupported = gfx.ModifierAlt
	}
	for _, key := range []gfx.Key{gfx.KeyUp, gfx.KeyDown} {
		editor.MoveTo(2, false)
		composerKey(t, h, key, unsupported)
		if got := editor.Selection(); got.Start != 2 || got.End != 2 || editor.Caret() != 2 {
			t.Fatalf("unsupported mods %v key %v moved caret: selection %v caret %d", unsupported, key, got, editor.Caret())
		}
		if st.active != 1 {
			t.Fatalf("unsupported mods %v key %v changed active to %d", unsupported, key, st.active)
		}
	}

	// Modified arrows still move caret/selection when no models match.
	editor.MoveTo(editor.RuneCount(), false)
	if err := h.driver.Type("zzz"); err != nil {
		t.Fatal(err)
	}
	h.settleChain()
	h.await("empty model matches", func() bool {
		return !st.loading && st.searched == "Modelzzz" && len(st.indices) == 0
	})
	emptyEnd := editor.RuneCount()
	editor.MoveTo(3, false)
	composerKey(t, h, gfx.KeyUp, gfx.ModifierShift)
	if got := editor.Selection(); got.Start != 0 || got.End != 3 || editor.Caret() != 0 {
		t.Fatalf("empty results Shift+Up: selection %v caret %d, want [0,3] caret 0", got, editor.Caret())
	}
	composerKey(t, h, gfx.KeyDown, primary)
	if got := editor.Selection(); got.Start != emptyEnd || got.End != emptyEnd || editor.Caret() != emptyEnd {
		t.Fatalf("empty results Primary+Down: selection %v caret %d, want [%d,%d]", got, editor.Caret(), emptyEnd, emptyEnd)
	}

	// Modified arrows still move caret/selection while search results are loading.
	h.window.post(func() { st.loading = true })
	h.redraw()
	editor.MoveTo(3, false)
	composerKey(t, h, gfx.KeyUp, gfx.ModifierShift)
	if got := editor.Selection(); got.Start != 0 || got.End != 3 || editor.Caret() != 0 {
		t.Fatalf("loading Shift+Up: selection %v caret %d, want [0,3] caret 0", got, editor.Caret())
	}
	composerKey(t, h, gfx.KeyDown, primary)
	if got := editor.Selection(); got.Start != emptyEnd || got.End != emptyEnd || editor.Caret() != emptyEnd {
		t.Fatalf("loading Primary+Down: selection %v caret %d, want [%d,%d]", got, editor.Caret(), emptyEnd, emptyEnd)
	}
	h.window.post(func() { st.loading = false })
	h.redraw()

	// IME composition keys are left to the input method even when matches are present.
	h.window.post(func() { st.query = "" })
	h.redraw()
	h.await("cleared model filter", func() bool {
		return !st.loading && st.searched == "" && len(st.indices) == 2
	})
	if err := h.driver.Compose("Model"); err != nil {
		t.Fatal(err)
	}
	h.await("composing query matched models", func() bool {
		return !st.loading && len(st.indices) == 2
	})
	for _, ev := range []gfx.KeyEvent{
		{Target: st.fieldID, Key: gfx.KeyUp},
		{Target: st.fieldID, Key: gfx.KeyDown},
		{Target: st.fieldID, Key: gfx.KeyEnter},
		{Target: st.fieldID, Key: gfx.KeyUp, Modifiers: gfx.ModifierShift},
	} {
		res := h.app.agentModelPickerKey(h.app.project(), c, ev)
		if res.Handled || !c.settingsOpen || !editor.CompositionActive() {
			t.Fatalf("composition key %+v intercepted: %+v open=%v active=%v", ev, res, c.settingsOpen, editor.CompositionActive())
		}
	}
	// Avoid leaving a dangling selection/composition before cleanup.
	if editor.CompositionActive() {
		editor.CancelComposition()
	}
	if !slices.Contains([]int{0, 1}, st.active) {
		t.Fatalf("active out of range: %d", st.active)
	}
}
