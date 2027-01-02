package main

import (
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/themeslot"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agentchat"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// conversationsFunction is the function of the manifest's tool window conversationsWindow, whose
// view Lithe also shows in editor tabs.
const (
	conversationsFunction = "conversations.open"
	conversationsWindow   = "dev.lithe.agent-manager.conversations"
)

// headerHeight is the height of the row with the conversations and their buttons.
const (
	headerHeight = 40
	// Leave the host's hide button (24pt), its right inset and a gap clear.
	headerTrailing = 24 + 8 + 8
)

// chatWindow shows conversations of a workspace for as long as one connection to Lithe lasts: in
// the tool window, or one conversation in an editor tab.
type chatWindow struct {
	of *workspace
	// tab is the number of the conversation's tab, zero in the tool window.
	tab    int
	shown  *remote.Window
	page   *ui.Page
	wakes  *app.Invalidator
	around surroundings
	look   agentchat.Look
	// dressed is the theme look has, nil for the one of its own.
	dressed *themeslot.Snapshot
	title   string
}

// chatTab is an editor tab a conversation moved to.
type chatTab struct {
	// window shows the conversation, nil until Lithe connects it and while it changes the
	// language, for which it connects anew.
	window *chatWindow
	// badge is the last visibility requested for this tab, not for its temporary connection.
	badge bool
	// left ends the wait for a window to come back.
	left *time.Timer
}

const (
	// tabReturns is how long a tab whose window closed may take to connect again. Lithe does not say
	// whether the user closed the tab.
	tabReturns = 300 * time.Millisecond
	// tabTitleLimit is the longest title Lithe takes, in bytes.
	tabTitleLimit = 256
)

func tabTitle(title string) string {
	if len(title) > tabTitleLimit {
		return strings.ToValidUTF8(title[:tabTitleLimit], "")
	}
	return title
}

// tabKey names the tab with number id to Lithe. The numbers start anew with every process of the
// module, which a tab can outlive.
func (w *workspace) tabKey(id int) string { return w.m.run + "." + strconv.Itoa(id) }

// tabOf is the number of the tab key names, zero when it has no conversation any more.
func (w *workspace) tabOf(key string) int {
	for id := range w.tabs {
		if w.tabKey(id) == key {
			return id
		}
	}
	return 0
}

// leaveTab takes the conversation out of a tab that is gone.
func (w *workspace) leaveTab(id int, tab *chatTab) {
	if w.tabs[id] != tab {
		return
	}
	delete(w.tabs, id)
	w.chat.CloseTab(w.project, w.chat.TabConversation(id))
	w.Invalidate()
	w.m.settle()
}

// openConversations connects the conversations of the workspace of call to the tool window or the
// editor tab Lithe shows them in.
func (m *module) openConversations(params json.RawMessage, call *lithe.Context) (any, error) {
	opened, err := readOpening(params)
	if opened == nil || err != nil {
		return nil, err
	}
	reference := call.WorkspaceContext()
	if reference == nil {
		return nil, lithe.NewPluginError("workspace.missing", "The conversations need a workspace.")
	}
	if err := m.configure(false); err != nil {
		return nil, err
	}
	closed := lithe.NewPluginError("workspace.closed", "The workspace is closed.")
	if err := m.withPlaces(func(places map[string]*place) error {
		place := places[reference.ID()]
		if place == nil {
			return closed
		}
		m.guest.Post(func() { m.keep(place) })
		return nil
	}); err != nil {
		return nil, err
	}
	conn, err := opened.dial()
	if err != nil {
		return nil, err
	}
	m.guest.Show(conn, func(application *app.Application, window *remote.Window) error {
		w := m.workspaces[reference.ID()]
		if w == nil {
			return closed
		}
		w.language = opened.language
		id := 0
		if opened.tab != nil {
			if id = w.tabOf(*opened.tab); id == 0 {
				// The conversation left the tab meanwhile, or ended with an earlier process.
				_, err := application.OpenWindow(app.Config{Paint: func(*gfx.Canvas, gfx.Size) {}}, nil)
				window.Close()
				return err
			}
		}
		return w.show(application, window, id)
	})
	return nil, nil
}

// show opens the window shown, for the tab with number id or, when that is zero, the tool window,
// in place of the one there was.
func (w *workspace) show(application *app.Application, shown *remote.Window, id int) error {
	c := &chatWindow{of: w, tab: id, shown: shown, wakes: new(app.Invalidator)}
	shown.OnMessage(c.hear)
	if _, err := application.OpenWindow(c.config(), nil); err != nil {
		return err
	}
	if tab := w.tabs[id]; id != 0 {
		tab.window = c
		if tab.left != nil {
			tab.left.Stop()
		}
	} else {
		w.window = c
		w.chat.ToolWindowOpened()
	}
	w.syncBadges()
	w.readGit()
	return nil
}

// closed runs once the window has ended.
func (c *chatWindow) closed() {
	w := c.of
	if w.acting == c {
		w.acting = nil
	}
	// Lithe may show the conversations again before it has closed this window.
	if w.window == c {
		w.window = nil
	}
	if tab := w.tabs[c.tab]; tab != nil && tab.window == c {
		tab.window = nil
		tab.left = time.AfterFunc(tabReturns, func() {
			w.m.guest.Post(func() {
				if tab.window == nil {
					w.leaveTab(c.tab, tab)
				}
			})
		})
	}
	w.m.settle()
}

// hear takes over what Lithe tells the window.
func (c *chatWindow) hear(data []byte) {
	hidden := c.around.hidden
	c.of.m.hear(data, &c.around)
	if hidden && !c.around.hidden {
		if c.tab == 0 {
			c.of.chat.ToolWindowOpened()
		}
		c.of.readGit()
	}
	if hidden != c.around.hidden {
		c.of.syncBadges()
	}
	c.wakes.Invalidate()
}

func (c *chatWindow) config() app.Config {
	w := c.of
	var tree gfx.Tree
	c.dress()
	view, root := c.toolView, "conversations"
	c.title = i18n.For(w.language).Tools.Agents
	if c.tab != 0 {
		view, root = c.tabView, "conversation-"+strconv.Itoa(c.tab)
		c.title = w.chat.TabConversation(c.tab).Title()
	}
	c.page = ui.NewPage(ui.PageConfig{
		View: view, Tree: &tree, Root: root, Theme: &c.look.Theme, Background: &c.look.Colors.Panel,
		Invalidator: c.wakes, BarStyle: uistyle.Bars, EllipsisTooltips: true,
	})
	config := desktop.Configure(c.page, app.Config{Title: c.title, Tree: &tree, Invalidator: c.wakes, OnClosed: c.closed})
	pointer, key := config.OnPointer, config.OnKey
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		if event.Kind == gfx.PointerDown {
			w.acting = c
		}
		if event.Kind == gfx.PointerUp {
			defer w.syncBadges()
		}
		return pointer(event)
	}
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		w.acting = c
		defer w.syncBadges()
		return key(event)
	}
	return w.chat.Attach(config, c.dress, func() { w.op = agentchat.Operation{} })
}

// dress gives the next paint the look of Lithe, or one of its own while Lithe told none.
func (c *chatWindow) dress() agentchat.Look {
	switch theme := c.around.theme; {
	case theme == nil:
		if dark := c.around.dark(); c.look.ToolButton == 0 || dark != c.look.Colors.Dark {
			c.look = agentchat.OwnLook(dark)
		}
	case theme != c.dressed:
		c.look, c.dressed = themedLook(theme), theme
	}
	c.look.Mono = c.around.mono
	return c.look
}

// inRegion declares contents in the part of Lithe's window that is this one's.
func (c *chatWindow) inRegion(contents func()) {
	c.of.readEditor()
	page, region := ui.PageBounds(), c.shown.Region()
	ui.Column().Fill().PadSides(region.Y, page.Width-region.X-region.Width, page.Height-region.Y-region.Height, region.X).Children(contents)
	// The question about a recorded session belongs to the window the user asked in.
	if c.of.acting == nil || c.of.acting == c {
		c.of.chat.RemovalDialog(c.of.project)
	}
}

// tabView declares the conversation of an editor tab, which goes by its title.
func (c *chatWindow) tabView() {
	conversation := c.of.chat.TabConversation(c.tab)
	if conversation == nil {
		return
	}
	if title := conversation.Title(); title != c.title {
		c.title = title
		// It only queues the title for the next frame.
		_ = c.shown.SetTitle(title)
	}
	c.inRegion(func() { c.of.chat.Body(c.of.project, conversation, true) })
}

// toolView declares the conversations of the tool window.
func (c *chatWindow) toolView() {
	chat, p := c.of.chat, c.of.project
	if chat.HeaderShown(p) && ui.Shortcut(ui.Primary, "w") {
		if chat.CloseSidebarTabShortcut(p) {
			c.wakes.Invalidate()
		}
	}
	c.inRegion(func() {
		height := float32(headerHeight)
		if chat.WideHeader() {
			height = agentchat.TabHeaderHeight
		}
		ui.Part("header")
		ui.Row().FillWidth().Height(height).Shrink(0).Items(ui.Center).Gap(6).PadSides(0, headerTrailing, 0, 10).Children(func() {
			if chat.SwitcherShown(p) {
				ui.Part("switcher")
				chat.Switcher(p, chat.SidebarConversation())
			} else {
				ui.Text(c.title).Color(c.look.Colors.Text).Weight(gfx.WeightBold).Ellipsis()
				ui.Spacer()
			}
			if chat.HeaderShown(p) {
				chat.Actions(p)
			}
		})
		ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Clip().EllipsisTooltipOn(ui.TooltipLeft).Children(func() { chat.Panel(p) })
	})
}
