package agentchat

import (
	"fmt"
	"slices"
	"testing"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func closeButtonInside(t *testing.T, h *harness, container gfx.Rect) gfx.Hit {
	t.Helper()
	label := i18n.Shared(h.window.lang, "desktop.agents.closeTab")
	for _, hit := range h.driver.Snapshot().Hits {
		if hit.Label != label || hit.IsLabel || hit.Offscreen {
			continue
		}
		c := center(hit.Bounds)
		if c.X >= container.X && c.X <= container.Right() && c.Y >= container.Y && c.Y <= container.Bottom() {
			return hit
		}
	}
	t.Fatalf("no %q button inside %+v", label, container)
	return gfx.Hit{}
}

// Inline sidebar tabs switch on click, close directly via their × button, select the adjacent
// sidebar tab even when editor tabs are interleaved, and keep a fresh empty draft when the last
// sidebar tab is closed.
func TestAgentSidebarInlineTabsSwitchAndCloseToAdjacent(t *testing.T) {
	first := sampleAgentConversation()
	first.transcript.Session = "side-1"
	first.firstLine = "Alpha task"
	second := sampleAgentConversation()
	second.transcript.Session = "side-2"
	second.firstLine = "Beta task"
	third := sampleAgentConversation()
	third.transcript.Session = "side-3"
	third.firstLine = "Gamma task"
	editor := sampleAgentConversation()
	editor.transcript.Session = "ed-1"
	editor.firstLine = "Editor task"

	h, fake := showAgentConversationWith(t, first)
	h.window.toolWidth = 560
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent()}
	v.conversations = []*Conversation{first, second, third, editor}
	h.app.openAgentTab(h.app.project(), editor)
	h.app.selectConversation(first)
	h.redraw()
	h.settle()

	// Clicking an inactive inline tab switches to it directly.
	h.click(center(h.pageHit("Gamma task").Bounds))
	h.settle()
	if got := h.app.SidebarConversation(); got != third {
		t.Fatalf("active sidebar conversation = %v, want Gamma task", got)
	}

	// Closing the last sidebar tab when an editor tab follows in v.conversations selects the
	// adjacent sidebar tab (Beta task), not Alpha task.
	gammaTab := h.pageHit("Gamma task")
	h.click(center(closeButtonInside(t, h, gammaTab.Bounds).Bounds))
	h.settleUntil("Gamma closed", func() bool { return fake.Count("agents.close") == 1 })
	if got := h.app.SidebarConversation(); got != second {
		t.Fatalf("after closing Gamma, active sidebar conversation = %q, want Beta task", got.Title())
	}

	// Hovering and closing an inactive tab (Alpha) keeps Beta active.
	alphaTab := h.pageHit("Alpha task")
	if err := h.driver.Move(center(alphaTab.Bounds).X, center(alphaTab.Bounds).Y); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	h.click(center(closeButtonInside(t, h, alphaTab.Bounds).Bounds))
	h.settleUntil("Alpha closed", func() bool { return fake.Count("agents.close") == 2 })
	if got := h.app.SidebarConversation(); got != second {
		t.Fatalf("after closing inactive Alpha, active sidebar conversation = %q, want Beta task", got.Title())
	}

	// Closing the final used sidebar tab ends its session and immediately leaves a fresh empty
	// sidebar draft ready instead of leaving the sidebar empty or kicking to the editor overview.
	betaTab := h.pageHit("Beta task")
	h.click(center(closeButtonInside(t, h, betaTab.Bounds).Bounds))
	h.settleUntil("Beta closed", func() bool { return fake.Count("agents.close") == 3 })
	fresh := h.app.SidebarConversation()
	if fresh == nil || !fresh.draft || !h.app.isEmptyDraft(fresh) {
		t.Fatalf("after closing final sidebar tab: sidebar = %+v, want fresh empty draft", fresh)
	}
	if !slices.Contains(v.conversations, editor) || editor.tab == 0 {
		t.Fatal("closing sidebar tabs disturbed the open editor tab")
	}

	// A lone untouched empty sidebar draft does not show a dead × close button, while adding a
	// second sidebar draft via + makes both tabs closable.
	h.redraw()
	closeLabel := i18n.Shared(h.window.lang, "desktop.agents.closeTab")
	if _, found := h.findPageHit(closeLabel); found {
		t.Fatal("sole untouched empty draft should not show a dead close button")
	}
	h.clickNamed(i18n.SharedFormat(h.window.lang, "desktop.agents.newSession", map[string]string{"agent": startableAgent().DisplayName}))
	h.settle()
	if len(h.app.sidebarConversations()) != 2 {
		t.Fatalf("sidebar conversations after + = %d, want 2", len(h.app.sidebarConversations()))
	}
	if _, found := h.findPageHit(closeLabel); !found {
		t.Fatal("two empty sidebar drafts should expose tab close buttons")
	}
}

// Closing a row inside the all-sessions popover closes that conversation directly without
// dismissing the popover, and Close Other Tabs keeps only the chosen sidebar tab and editor tabs.
func TestAgentSwitcherPopoverCloseRowAndCloseOtherSidebarTabs(t *testing.T) {
	first := sampleAgentConversation()
	first.transcript.Session = "pop-1"
	first.firstLine = "First tab"
	second := sampleAgentConversation()
	second.transcript.Session = "pop-2"
	second.firstLine = "Second tab"
	third := sampleAgentConversation()
	third.transcript.Session = "pop-3"
	third.firstLine = "Third tab"
	editor := sampleAgentConversation()
	editor.transcript.Session = "pop-ed"
	editor.firstLine = "Editor tab"

	h, fake := showAgentConversationWith(t, first)
	h.window.toolWidth = 560
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent()}
	v.conversations = []*Conversation{first, second, third, editor}
	h.app.openAgentTab(h.app.project(), editor)
	h.app.selectConversation(first)
	h.redraw()
	h.settle()

	trigger := h.pageHit(i18n.Shared(h.window.lang, "desktop.agents.sessions"))
	h.click(center(trigger.Bounds))
	h.settle()
	if v.menu != agentsMenuSwitch {
		t.Fatalf("menu = %v, want agentsMenuSwitch", v.menu)
	}
	secondRow, ok := findPopoverHitBelow(h, "Second tab", trigger.Bounds.Bottom())
	if !ok {
		t.Fatal("Second tab row missing in popover")
	}
	h.click(center(closeButtonInside(t, h, secondRow.Bounds).Bounds))
	h.settleUntil("Second tab closed from popover", func() bool { return fake.Count("agents.close") == 1 })
	if slices.Contains(v.conversations, second) {
		t.Fatal("Second tab remained open after clicking its popover close button")
	}
	if v.menu != agentsMenuSwitch {
		t.Fatalf("popover closed after closing a row, menu = %v", v.menu)
	}
	if h.app.SidebarConversation() != first {
		t.Fatalf("active sidebar conversation changed to %v, want First tab", h.app.SidebarConversation())
	}

	// Close Other Tabs closes every other sidebar tab while leaving editor tabs untouched.
	h.app.closeOtherSidebarConversations(h.app.project(), first)
	h.settleUntil("Third tab closed", func() bool { return fake.Count("agents.close") == 2 })
	if got := h.app.sidebarConversations(); len(got) != 1 || got[0] != first {
		t.Fatalf("sidebar tabs after closeOther = %v, want only First tab", got)
	}
	if !slices.Contains(v.conversations, editor) || editor.tab == 0 {
		t.Fatal("closeOtherSidebarConversations closed an editor tab")
	}
}

// Many sidebar tabs squeeze down to their minimum width, reveal the active tab into view, and
// scroll horizontally with the wheel without spilling past the header actions.
func TestAgentSidebarTabStripOverflowRevealAndWheel(t *testing.T) {
	convs := make([]*Conversation, 6)
	for i := range convs {
		c := sampleAgentConversation()
		c.transcript.Session = fmt.Sprintf("ov-%d", i+1)
		c.firstLine = fmt.Sprintf("Session %02d", i+1)
		convs[i] = c
	}
	h, _ := showAgentConversationWith(t, convs[0])
	v := &h.app.agentsView
	v.conversations = convs
	h.app.selectConversation(convs[5])
	h.redraw()
	h.redraw()
	h.settle()

	if v.tabStrip.content <= v.tabStrip.view.Width {
		t.Fatalf("expected overflowing tab strip: content=%v view=%v", v.tabStrip.content, v.tabStrip.view.Width)
	}
	if v.tabStrip.offset <= 0 {
		t.Fatalf("expected active last tab to be revealed with offset > 0, got %v", v.tabStrip.offset)
	}
	before := v.tabStrip.offset
	at := center(v.tabStrip.view)
	if err := h.driver.Scroll(gfx.ScrollEvent{X: at.X, Y: at.Y, DeltaY: -120}); err != nil {
		t.Fatal(err)
	}
	h.redraw()
	if v.tabStrip.offset >= before {
		t.Fatalf("wheel scroll did not move tab strip left: before=%v after=%v", before, v.tabStrip.offset)
	}
}

// Pressing Command+W while focused inside the Agent sidebar (including its prompt composer)
// closes the active sidebar tab, switches to the adjacent tab, and leaves a fresh empty draft
// after closing the last used tab.
func TestAgentSidebarCommandWClosesActiveTab(t *testing.T) {
	first := sampleAgentConversation()
	first.transcript.Session = "cmdw-1"
	first.firstLine = "First tab"
	second := sampleAgentConversation()
	second.transcript.Session = "cmdw-2"
	second.firstLine = "Second tab"

	h, fake := showAgentConversationWith(t, first)
	v := &h.app.agentsView
	v.catalog = []agents.CatalogAgent{startableAgent()}
	v.conversations = []*Conversation{first, second}
	h.app.selectConversation(second)
	h.redraw()
	h.settle()

	// Focus the prompt composer inside the sidebar tool window.
	h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.promptLabel"))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'w'); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("Second tab closed via primary+W", func() bool { return fake.Count("agents.close") == 1 })
	if got := h.app.SidebarConversation(); got != first {
		t.Fatalf("after first primary+W: sidebar = %q, want First tab", got.Title())
	}

	// Focus the remaining tab's prompt and press primary+W again -> closes it and leaves a fresh draft.
	h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.promptLabel"))
	if _, err := h.driver.ShortcutChord(ui.Primary, 'w'); err != nil {
		t.Fatal(err)
	}
	h.settleUntil("First tab closed via primary+W", func() bool { return fake.Count("agents.close") == 2 })
	fresh := h.app.SidebarConversation()
	if fresh == nil || !h.app.isEmptyDraft(fresh) {
		t.Fatalf("after closing last sidebar tab via primary+W: sidebar = %+v, want fresh empty draft", fresh)
	}

	// Pressing primary+W on the lone untouched empty draft is consumed safely without removing it.
	h.clickNamed(i18n.Shared(h.window.lang, "desktop.agents.promptLabel"))
	handled, err := h.driver.ShortcutChord(ui.Primary, 'w')
	if err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !handled {
		t.Fatal("primary+W on lone empty draft was not consumed by the Agent sidebar")
	}
	if h.app.SidebarConversation() != fresh {
		t.Fatal("primary+W on lone empty draft replaced or removed it unexpectedly")
	}
}
