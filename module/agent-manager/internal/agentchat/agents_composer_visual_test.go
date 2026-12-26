//go:build vivahead && lithevisual

package agentchat

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentstest"
	"github.com/vivaui/viva/gfx"
)

// Capture real Viva pixels after driven input, not a second rendering of the UI.
// Synthetic metadata supplies no plugin package or installed CLI dependency.
func TestVisualAgentComposer(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "en"}, {"dark", "zh-Hans"}, {"light", "en"}, {"light", "zh-Hans"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			fake := &composerCore{Core: agentstest.Core{Answers: map[string]string{"agents.prompt": `{"turn":1}`}}}
			h, session := newVisualHarness(t, windowOptions{core: fake, language: look.language, light: look.theme == "light", width: 1440, height: 900})
			h.open(t.TempDir())
			h.settleChain()
			projectFiles(t, h, "src/cart.go", "src/cart_test.go", "docs/cart-guide.md")
			h.openProjectFile("src/cart.go", "package shop\n")
			c := sampleAgentConversation()
			agentstest.Event(c.transcript, agents.Event{Kind: "configOptions", ConfigOptions: sessionSettingsWithMode("model-a", "medium", "ask")})
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{c.agent}, true
			v.conversations = []*Conversation{c}
			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			shot := func(scene string) {
				t.Helper()
				if err := h.driver.Move(600, 300); err != nil {
					t.Fatal(err)
				}
				h.redraw()
				h.settleChain()
				if err := session.Screenshot(filepath.Join(out, "composer-"+scene+"-"+look.theme+"-"+look.language+".png")); err != nil {
					t.Fatal(err)
				}
			}
			typeComposer(t, h, c, "/re")
			shot("commands")
			typeComposer(t, h, c, "¥")
			shot("resources")
			typeComposer(t, h, c, "@cart")
			h.await("workspace file candidates", func() bool { return !c.composer.files.loading && len(c.composer.files.results) > 1 })
			rows := c.composer.rows
			if len(rows) != len(c.composer.files.results) || !rows[0].openFile || rows[0].path != filepath.Join(h.app.project().Root, "src", "cart.go") {
				t.Fatalf("expected the open file followed by unique workspace results, got %+v", rows)
			}
			h.shownText("cart.go")
			h.shownText(i18n.SharedFormat(h.window.lang, "desktop.agents.dock2.fileSubState", map[string]string{
				"dir": "src", "state": i18n.Shared(h.window.lang, "desktop.agents.dock2.fileOpen"),
			}))
			shot("files")
			composerKey(t, h, gfx.KeyTab, 0)
			if err := h.driver.Type("¥"); err != nil {
				t.Fatal(err)
			}
			h.settleChain()
			h.await("resource after file mention", func() bool { return c.composer.open && !c.composer.loading })
			composerKey(t, h, gfx.KeyTab, 0)
			if c.prompt != "@cart.go $check-changes " || len(c.attachments) != 1 {
				t.Fatalf("selected=%q %q", c.prompt, c.attachments)
			}
			shot("selected")
			imagePath := filepath.Join(h.app.project().Root, "screen.png")
			if err := os.WriteFile(imagePath, attachmentPNG(t, 420, 260), 0600); err != nil {
				t.Fatal(err)
			}
			h.app.addAttachments(c, []string{imagePath})
			h.await("image thumbnail", func() bool {
				preview := h.app.agentsView.thumbs.byPath[imagePath]
				return preview != nil && preview.kind == agentThumbImage && preview.bitmap.Pix != nil
			})
			shot("mixed-attachments")
			h.clickNamed("Model A · Medium")
			shot("model-menu")
			// The search field keeps the keyboard; Down moves the highlight down the models.
			composerKey(t, h, gfx.KeyDown, 0)
			shot("model-keys")
			h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.session.searchModels"))
			if err := h.driver.Type("Model B"); err != nil {
				t.Fatal(err)
			}
			h.await("filtered models", func() bool { return !c.models.loading && len(c.models.indices) == 1 })
			shot("model-search")
			composerKey(t, h, gfx.KeyEscape, 0)
			h.clickNamed("Mode")
			shot("permission-menu")
			composerKey(t, h, gfx.KeyDown, 0)
			shot("permission-keys")
			composerKey(t, h, gfx.KeyEscape, 0)
			h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.send"))
			h.await("sent file link", func() bool { _, ok := h.findPageHit("@cart.go"); return ok && !c.busy })
			shot("sent-attachments")
			// Inputs sent during a turn wait in the queue panel above the prompt field.
			agentstest.Event(c.transcript, agents.Event{Kind: "interactionState", InteractionState: agents.InteractionState{
				ActiveTurn: 1, CanQueue: true, CanSteer: true, CanStop: true, Queue: []agents.QueuedInput{
					{ID: "input-1", Text: "Rename the cart helpers to match the checkout package"},
					{ID: "input-2", Text: "Add a test for an empty cart"},
					{ID: "input-3", Text: "Update docs/cart-guide.md"},
				},
			}})
			shot("queue")
			// Also capture the wider editor-tab layout, where popup width is capped.
			h.app.openAgentTab(h.app.project(), c)
			h.window.setToolOpen(!h.window.toolOpen)
			h.redraw()
			h.settleChain()
			typeComposer(t, h, c, "/re")
			shot("commands-wide")
		})
	}
}

func TestVisualAgentRecordComposerPopover(t *testing.T) {
	out := os.Getenv("LITHE_VISUAL_OUTPUT_DIR")
	if out == "" {
		t.Skip("set LITHE_VISUAL_OUTPUT_DIR")
	}
	if err := os.MkdirAll(out, 0755); err != nil {
		t.Fatal(err)
	}
	for _, look := range []struct{ theme, language string }{{"dark", "en"}, {"dark", "zh-Hans"}, {"light", "en"}, {"light", "zh-Hans"}} {
		t.Run(look.theme+"-"+look.language, func(t *testing.T) {
			root := filepath.Join(t.TempDir(), "shop")
			if err := os.MkdirAll(filepath.Join(root, "src"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, "src", "order.go"), []byte("package shop\n"), 0600); err != nil {
				t.Fatal(err)
			}
			fake := &composerCore{Core: agentstest.Core{Answers: agentstest.ResumeAnswers()}}
			h, session := newVisualHarness(t, windowOptions{core: fake, language: look.language, light: look.theme == "light", width: 1440, height: 900})
			h.open(root)
			h.settleChain()

			agent := sampleAgentConversation().agent
			agent.Modes, agent.ReadsSessions, agent.MayReadSessions = []string{"native"}, true, true
			v := &h.app.agentsView
			v.catalog, v.configured = []agents.CatalogAgent{agent}, true
			v.pumping = true
			h.window.tool = foundTool
			record := h.app.recordViewer(&agentRecord{
				agent: agent.Key(), pluginID: agent.PluginID, agentID: agent.AgentID, sessionID: "s1",
				title: "Order total rounding", path: "s1.jsonl", size: 4096, start: 4096, low: 4096, next: 4096, cwd: root,
				warmed: true,
			})
			now := time.Now().UnixMilli()
			recorded := agents.RecordPage{Start: 0, End: 4096,
				Messages: []agents.RecordedMessage{
					{ID: "u1", Role: "user", Text: "Why does the order total lose a cent on large carts?", AtMs: now - 600_000},
					{ID: "a1", Role: "assistant", Text: "Total adds prices as float64, so each addition can round. Summing integer cents keeps every cart exact.", AtMs: now - 590_000},
					{ID: "u2", Role: "user", Text: "Fix it and add a test.", AtMs: now - 500_000},
					{ID: "a2", Role: "assistant", Text: "Changed `Total` to sum cents and added a test with a 10,000-item cart.", AtMs: now - 420_000},
				},
			}
			projected := agents.NewClient(core.NewClient())
			id, err := projected.OpenRecordView(context.Background(), "", root)
			if err != nil {
				t.Fatal(err)
			}
			defer projected.ReleaseView(context.Background(), id)
			recorded, err = projected.InstallRecordPage(context.Background(), id, 1, recorded, true, false, 0)
			if err != nil {
				t.Fatal(err)
			}
			h.app.applyRecordPage(record, recorded, true, nil)
			v.history.record = record
			v.tab = agentsTabHistory

			h.window.setToolOpen(!h.window.toolOpen)
			h.settleChain()
			h.window.toolWidth = 640
			h.redraw()
			h.redraw()
			h.settleChain()

			typeComposer(t, h, record.conversation, "/re")
			if err := h.driver.Move(600, 300); err != nil {
				t.Fatal(err)
			}
			h.redraw()
			h.settleChain()
			if err := session.Screenshot(filepath.Join(out, "record-composer-wide-"+look.theme+"-"+look.language+".png")); err != nil {
				t.Fatal(err)
			}
		})
	}
}
