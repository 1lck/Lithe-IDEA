//go:build dev && alma_herdr

package workbench

import (
	"context"
	"fmt"
	"time"

	"alma-herdr/assets"
	almacatalog "alma-herdr/catalog"
	"alma-herdr/hc"
	almai18n "alma-herdr/i18n"
	"alma-herdr/runtime"
	"alma-herdr/theme"
	herdr "alma-herdr/ui"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginicons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func herdrIcon() *gfx.Icon {
	icon, err := pluginicons.CompilePNG("icon.png", assets.Icon)
	if err != nil {
		panic(err) // Invalid embedded resource, not user input.
	}
	return &icon
}

var conversationItems = []item{
	{id: historySlot, zone: zoneLeftTop, panel: true, local: true, icon: herdrIcon(), label: historyTitle},
	{id: conversationSlot, zone: zoneRightTop, panel: true, local: true, label: func(*i18n.Messages) string { return "Alma" }},
}

func init() { newConversation = startHerdr }

// historyTitle is shown on the stripe before any conversation page sets the
// module's language.
func historyTitle(text *i18n.Messages) string {
	language := i18n.English
	if text == i18n.For(i18n.Chinese) {
		language = i18n.Chinese
	}
	almai18n.Use(almai18n.Parse(language.Code()))
	return herdr.HistoryTitle()
}

type herdrPage struct {
	a       *App
	p       *project
	view    *herdr.App
	backend *runtime.LiveBackend
	ready   chan error
	cancel  context.CancelFunc
	err     error
	visible bool
	colors  palette
	width   float32
}

func startHerdr(a *App, p *project) conversationPage {
	almai18n.Use(almai18n.Parse(a.language().Code()))
	ctx, cancel := context.WithCancel(context.Background())
	c := &herdrPage{a: a, p: p, cancel: cancel, ready: make(chan error, 1)}
	cfg := runtime.Config{Project: p.root, PollInterval: 350 * time.Millisecond, KeyGroupPause: -1, SettleDelay: -1}
	if path := hc.Find(); path != "" {
		cfg.Core = hc.Command(path, nil)
	}
	c.backend = runtime.New(cfg)
	wake := a.invalidator.invalidator
	go func() {
		c.ready <- c.backend.Start(ctx)
		wake.Invalidate()
	}()
	return c
}

func (c *herdrPage) close() {
	c.cancel()
	if c.view != nil {
		c.view.Close()
	}
	ready := c.ready
	go func() {
		if ready != nil {
			<-ready
		}
		_ = c.backend.Close()
	}()
}

func (c *herdrPage) tab() *pluginViewTab {
	for _, tab := range c.p.pluginViewTabs.list {
		if tab.pluginID == "" && tab.viewID == conversationSlot {
			return tab
		}
	}
	return nil
}

func (c *herdrPage) ShowChat(place herdr.Place) {
	// Change the editor tree after declaration, never halfway through a frame.
	ui.After(func() { c.move(place) })
}

func (c *herdrPage) move(place herdr.Place) {
	a, p := c.a, c.p
	if a.activeConversation() != c || c.view == nil {
		return
	}
	tab := c.tab()
	idx := catalogIndex[conversationSlot]
	if place == herdr.PlaceSidebar {
		if !a.chrome.isOpen(idx) {
			a.showEntry(idx, true)
		}
		if !a.chrome.isOpen(idx) {
			return
		}
		if tab != nil {
			a.closePluginViewTab(p, tab)
			if c.tab() != nil {
				a.reduceChrome(core.SetChromeOpen(conversationSlot, false))
				return
			}
		}
	} else {
		if tab == nil {
			set := &p.pluginViewTabs
			id := set.next + 1
			if _, ok := a.placeEditorMember(p, pluginViewMember(id)); !ok {
				return
			}
			tab = &pluginViewTab{id: id, viewID: conversationSlot}
			set.next, set.list = id, append(set.list, tab)
		}
		tab.title = c.view.ChatTitle()
		if a.chrome.isOpen(idx) {
			a.reduceChrome(core.SetChromeOpen(conversationSlot, false))
			if a.chrome.isOpen(idx) {
				a.closePluginViewTab(p, tab)
				return
			}
		}
		a.selectPluginViewTab(p, tab.id)
	}
	if c.view.Place() != place {
		c.width = 0
	}
	c.view.ChatAt(place)
	a.invalidator.Invalidate()
}

func (c *herdrPage) beginFrame() {
	c.visible = false
	almai18n.Use(almai18n.Parse(c.a.language().Code()))
}

func (c *herdrPage) owns(id gfx.ID) bool {
	return c.visible && c.view.OwnsComposer(id)
}
func (c *herdrPage) input(page app.TextInputProvider) app.TextInputProvider {
	return c.view.ComposerInput(page)
}
func (c *herdrPage) key(ev gfx.KeyEvent) gfx.EventResult {
	if c.visible {
		return c.view.Key(ev)
	}
	return gfx.EventResult{}
}
func (c *herdrPage) covers() bool { return c.visible && c.view.Viewing() }
func (c *herdrPage) scroll(ev gfx.ScrollEvent) gfx.EventResult {
	if c.visible {
		return c.view.Scroll(ev)
	}
	return gfx.EventResult{}
}

// window is what a picture opened large covers: all but the title bar, which
// keeps the buttons of the window.
func (c *herdrPage) window() gfx.Rect {
	bounds, top := ui.PageBounds(), c.a.chromeMetrics().titleHeight
	bounds.Y, bounds.Height = bounds.Y+top, max(0, bounds.Height-top)
	return bounds
}

func (c *herdrPage) draw(slot string) {
	if c.ready != nil {
		select {
		case c.err = <-c.ready:
			c.ready = nil
		default:
			ui.Spinner()
			return
		}
	}
	if c.err != nil {
		ui.Text(c.err.Error())
		if ui.Button(c.a.text.Logs.Retry).Clicked() {
			c.close()
			c.p.conversation = startHerdr(c.a, c.p)
		}
		return
	}
	if c.view == nil {
		c.view = herdr.New(herdr.Options{Host: c, Workspace: c.p.root, Backend: c.backend, Title: "Alma", DataDir: almacatalog.DefaultDataDir(), Window: c.window})
		c.view.Embed(c.a.root, c.a.invalidator.invalidator)
	}
	if c.colors != c.a.colors {
		c.colors = c.a.colors
		c.view.SetPalette(herdrPalette(c.colors))
	}
	if slot == historySlot {
		ui.Key(historySlot)
		ui.Column().Fill().MinHeight(0).Children(c.view.HistoryBody)
		return
	}
	if slot == conversationSlot && c.view.Place() != herdr.PlaceSidebar {
		c.ShowChat(herdr.PlaceSidebar)
		return
	}
	if c.visible || (slot == "" && c.view.Place() != herdr.PlaceEditor) {
		return
	}
	c.visible = true
	if tab := c.tab(); tab != nil {
		tab.title = c.view.ChatTitle()
	}
	ui.Key(conversationSlot)
	box := ui.Column().Fill().MinWidth(0).MinHeight(0).Clip()
	// Measure the actual pane on every paint, including resize and non-click frames.
	box.Draw(func(d *ui.DrawContext) {
		if width := d.Rect.Width; width > 0 && c.width != width {
			c.width = width
			d.Canvas.RequestFrame()
		}
	}).Children(func() { c.view.ConversationBody(c.width) })
}

func herdrPalette(p palette) theme.Palette {
	colors := map[string]string{}
	for key, value := range map[string]gfx.Color{
		"ui.background": p.Chrome, "ui.panel": p.Panel, "ui.editor": p.Ground,
		"ui.text": p.Text, "ui.subtle": p.Subtle, "ui.primary": p.Accent,
		"ui.hover": p.Hover, "ui.selection": p.Selection, "ui.line": p.Line,
		"ui.warning": p.Warning, "ui.success": p.Success, "ui.deleted": p.Deleted,
		"terminal.foreground": p.Text, "terminal.background": p.Ground,
	} {
		colors[key] = fmt.Sprintf("#%02x%02x%02x%02x", byte(value.Red*255+.5), byte(value.Green*255+.5), byte(value.Blue*255+.5), byte(value.Alpha*255+.5))
	}
	return theme.FromHost(theme.Host{Name: "Lithe", Dark: p.Dark, Colors: colors})
}
