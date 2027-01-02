package main

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/gfx"
)

func TestConversationsInEditorTabs(t *testing.T) {
	lithe, root, _ := startChat(t)
	window := lithe.conversations(root)
	keys := map[string]bool{}
	move := func(prompt string) *view {
		t.Helper()
		window.click("New Sample Agent conversation")
		window.prompt(prompt)
		window.click("✓ Allow")
		answer := "You asked: " + prompt + ". The tests pass."
		window.until(answer, func() bool { return window.shows(answer) })
		window.click(text("desktop.agents.openInEditor"))
		select {
		case request := <-lithe.window.tabs:
			if request.ViewID != conversationsWindow || request.Key == "" || keys[request.Key] || request.Title == "" {
				t.Fatalf("unexpected editor tab: %+v", request)
			}
			keys[request.Key] = true
			tab := lithe.open(conversationsFunction, pluginservice.ProcessViewSurface{ToolWindowID: request.ViewID, EditorTab: &pluginservice.ProcessViewTab{Key: request.Key}}, root, 720, 760)
			tab.until(answer, func() bool { return tab.shows(answer) })
			return tab
		case message := <-lithe.window.messages:
			t.Fatal(message)
		case <-lithe.ctx.Done():
			t.Fatalf("no tab for %q; tool window shows %q", prompt, window.labels())
		}
		return nil
	}
	first := move("alpha")
	window.until("sidebar after moving alpha", func() bool { return window.shows(text("desktop.agents.editorList.heading")) })
	second := move("beta")
	window.until("both conversations in tabs", func() bool {
		return window.shows(text("desktop.agents.editorList.heading")) && window.shows("beta") && !window.shows("You asked: beta")
	})
	window.capture("conversation-list")
	second.capture("conversation-tab")
	first.prompt("continue")
	first.until("continued first session", func() bool { return first.shows("You asked: continue") })
	if first.shows("You asked: beta") || second.shows("You asked: alpha") {
		t.Fatal("two tabs share a transcript")
	}
	second.body.Close()
	window.until("second conversation back in the tool window", func() bool { return window.shows("You asked: beta") })
}

// Without a choice of the user a new conversation opens in an editor tab, and starts out automatic.
func TestANewConversationOpensInAnEditorTab(t *testing.T) {
	lithe, root, _ := startAgentChat(t, sampleAgentManifest())
	window := lithe.conversations(root)
	window.click("New Sample Agent conversation")
	select {
	case request := <-lithe.window.tabs:
		tab := lithe.open(conversationsFunction, pluginservice.ProcessViewSurface{ToolWindowID: request.ViewID, EditorTab: &pluginservice.ProcessViewTab{Key: request.Key}}, root, 1100, 760)
		tab.prompt("alpha")
		tab.until("the question", func() bool { return tab.shows("✓ Allow") })
	case message := <-lithe.window.messages:
		t.Fatal(message)
	case <-lithe.ctx.Done():
		t.Fatalf("no tab; the tool window shows %q", window.labels())
	}
	if got := (&workspace{m: &module{}}).StartPermissions(); got != "auto" {
		t.Fatalf("new conversations start with %q", got)
	}
}

func TestConversationSurroundings(t *testing.T) {
	m := &module{run: "run"}
	w := &workspace{m: m, tabs: map[int]*chatTab{}}
	colors := map[string]string{"ui.panel": "#123456"}
	for i := range 16 {
		colors[fmt.Sprintf("terminal.ansi%d", i)] = "#112233"
	}
	data, err := json.Marshal(map[string]any{"type": "theme", "theme": map[string]any{"dark": true, "colors": colors}, "editorFont": map[string]string{"family": "Test Mono"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{1, 2} {
		c := &chatWindow{of: w, tab: id}
		w.tabs[id] = &chatTab{window: c}
		m.hear(data, &c.around)
		if look := c.dress(); !look.Colors.Dark || look.Colors.Panel != gfx.RGB24(0x123456) || look.Mono != gfx.MonoFamily("Test Mono") {
			t.Fatal("tab did not adopt the host palette and font")
		}
	}
	w.acting = w.tabs[1].window
	if w.SelectedTab(nil) != 1 || w.tabOf("old.1") != 0 {
		t.Fatal("last active tab or process identity lost")
	}
	m.hear([]byte(`{"type":"visibility","visible":false}`), &w.acting.around)
	if w.SelectedTab(nil) != 2 || w.TabSelected(nil, 1) {
		t.Fatal("hidden tab still selected")
	}
	m.hear([]byte(`{"type":"visibility","visible":true}`), &w.acting.around)
	if w.SelectedTab(nil) != 1 {
		t.Fatal("visible tab not restored")
	}
}
