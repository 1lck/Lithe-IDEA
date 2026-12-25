package main

import (
	"encoding/json"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agentchat"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go/lithe"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// conversationsFunction is the function of the manifest's tool window conversationsWindow.
const (
	conversationsFunction = "conversations.open"
	conversationsWindow   = "io.github.lithe-idea.agent-manager.conversations"
)

// headerHeight is the height of the row with the conversations and their buttons.
const headerHeight = 40

// chatWindow is the tool window with the conversations of a workspace, for as long as one
// connection to Lithe lasts.
type chatWindow struct {
	of    *workspace
	shown *remote.Window
	page  *ui.Page
	wakes *app.Invalidator
	look  agentchat.Look
}

// openConversations connects the conversations of the workspace of call to the tool window Lithe
// shows them in.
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
		return w.show(application, window)
	})
	return nil, nil
}

// show opens the tool window shown, in place of the one there was.
func (w *workspace) show(application *app.Application, shown *remote.Window) error {
	window := &chatWindow{of: w, shown: shown, wakes: new(app.Invalidator)}
	if _, err := application.OpenWindow(window.config(), nil); err != nil {
		return err
	}
	w.window = window
	w.chat.ToolWindowOpened()
	w.readGit()
	return nil
}

func (c *chatWindow) config() app.Config {
	w := c.of
	var tree gfx.Tree
	c.dress()
	c.page = ui.NewPage(ui.PageConfig{
		View: c.view, Tree: &tree, Root: "conversations", Theme: &c.look.Theme, Background: &c.look.Colors.Panel,
		Invalidator: c.wakes, BarStyle: uistyle.Bars, EllipsisTooltips: true,
	})
	config := desktop.Configure(c.page, app.Config{
		Title: i18n.For(w.language).Tools.Agents, Tree: &tree, Invalidator: c.wakes,
		OnClosed: func() {
			// Lithe may show the conversations again before it has closed this window.
			if w.window == c {
				w.window = nil
			}
			w.m.settle()
		},
	})
	return w.chat.Attach(config, c.dress, func() { w.op = agentchat.Operation{} })
}

// dress gives the next paint the look of the system: Lithe tells a plugin no colors of its own yet.
func (c *chatWindow) dress() agentchat.Look {
	if dark := app.SystemAppearance() == app.AppearanceDark; c.look.ToolButton == 0 || dark != c.look.Colors.Dark {
		c.look = agentchat.OwnLook(dark)
	}
	return c.look
}

// view declares the conversations in the part of Lithe's window that is theirs.
func (c *chatWindow) view() {
	w := c.of
	chat, p := w.chat, w.project
	w.readEditor()
	page, region := ui.PageBounds(), c.shown.Region()
	ui.Column().Fill().PadSides(region.Y, page.Width-region.X-region.Width, page.Height-region.Y-region.Height, region.X).Children(func() {
		if chat.HeaderShown(p) {
			height := float32(headerHeight)
			if chat.WideHeader() {
				height = agentchat.TabHeaderHeight
			}
			ui.Part("header")
			ui.Row().FillWidth().Height(height).Shrink(0).Items(ui.Center).Gap(8).PadSides(0, 8, 0, 12).Children(func() {
				if chat.SwitcherShown(p) {
					ui.Part("switcher")
					chat.Switcher(p, chat.SidebarConversation())
				}
				ui.Spacer()
				chat.Actions(p)
			})
		}
		ui.Column().FillWidth().Grow(1).Shrink(1).MinHeight(0).Clip().EllipsisTooltipOn(ui.TooltipLeft).Children(func() { chat.Panel(p) })
	})
	chat.RemovalDialog(p)
}
