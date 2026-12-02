package aiwindow

import (
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appicon"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowcontrols"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// WindowOptions configure the AI management window.
type WindowOptions struct {
	// Source is what the window reads and changes.
	Source Source
	// Language is the interface language the window paints; nil is English.
	Language func() i18n.Language
	// Dark says whether the window uses the dark palette; nil is light.
	Dark func() bool
	// Agents are the agents of the catalog now, with their names and icons; nil is none. It is
	// called on the window thread and must be safe there.
	Agents func() []Agent
	// Resume asks the main window to resume a recorded session; nil hides the Resume buttons.
	Resume func(Resume)
	// Clipboard puts text on the clipboard; nil is the system clipboard.
	Clipboard func(string) error
	// ChooseDirectory asks the user for a directory and returns "" when they cancel; nil is the
	// system's directory panel.
	ChooseDirectory func(title string) (string, error)
	// SaveFile asks the user where to save a CSV file, suggesting its name, and returns "" when
	// they cancel; nil is the system's save panel.
	SaveFile func(title, suggested string) (string, error)
	// Home is the user's home directory, which paths show as ~.
	Home string
	// Now is the time now; nil is the clock.
	Now func() time.Time
	// Failed reports a call to Core that failed, by the operation and the error's code alone.
	Failed func(operation, code string)
	// Record reports a change the user made by a fixed action id, such as
	// aiWindow.library.mcpServers.save.
	Record func(action string)
	// OnClosed runs on the window thread after the window has closed.
	OnClosed func()
	// Store keeps how the last window was left (layoutFile); nil forgets it.
	Store *store.Store
}

// Controller opens the AI management window and keeps at most one open: opening it again
// brings the open one to the front on the page asked for.
type Controller struct {
	opts WindowOptions

	// mu guards current and models: Open runs on the window thread of the window that asks,
	// and OnClosed on this window's.
	mu      sync.Mutex
	current *window
	models  []*Model
	// usage is what the Usage page read, which the next window opens with.
	usage *usageCache
}

// NewController returns a controller with no window open.
func NewController(opts WindowOptions) *Controller {
	return &Controller{opts: opts, usage: &usageCache{}}
}

// Open shows the window on page, opening it when none is open. It must run on a window thread
// of application, as app.Application.OpenWindow requires.
func (c *Controller) Open(application *app.Application, page Page) error {
	c.mu.Lock()
	if c.current != nil && c.current.win != nil && !c.current.win.Closed() {
		current := c.current
		c.mu.Unlock()
		if page != PageLast {
			current.model.post(func() { current.model.show(page) })
		}
		current.win.Show()
		return nil
	}
	c.mu.Unlock()

	w := &window{ctrl: c}
	opts := c.opts
	if opts.Clipboard == nil {
		opts.Clipboard = app.SetClipboardText
	}
	if opts.ChooseDirectory == nil {
		opts.ChooseDirectory = func(title string) (string, error) {
			dir, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
			if errors.Is(err, app.ErrCanceled) {
				return "", nil
			}
			return dir, err
		}
	}
	if opts.SaveFile == nil {
		opts.SaveFile = func(title, suggested string) (string, error) {
			path, err := app.SaveFile(app.SaveFileOptions{
				Title:            title,
				SuggestedName:    suggested,
				DefaultExtension: "csv",
				Filters:          []app.FileFilter{{Name: "CSV", Pattern: "*.csv"}},
			})
			if errors.Is(err, app.ErrCanceled) {
				return "", nil
			}
			return path, err
		}
	}
	w.model = newModel(opts, page, func() { w.inv.Invalidate() })
	w.model.cache = c.usage
	layout := w.model.loadLayout()
	w.model.restoreLayout(layout)
	w.placement = layout.Window
	win, err := application.OpenWindow(w.config(), nil)
	if err != nil {
		w.model.close()
		return err
	}
	c.mu.Lock()
	w.win = win
	c.current = w
	c.models = append(c.models, w.model)
	c.mu.Unlock()
	return nil
}

// Close closes the open window, if any. It is safe from any goroutine.
func (c *Controller) Close() {
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil && current.win != nil {
		current.win.Close()
	}
}

// Invalidate repaints an open window after shared application state changes: the language, the
// appearance or the catalog of agents.
func (c *Controller) Invalidate() {
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil {
		current.inv.Invalidate()
	}
}

// ForgetRecords drops what the window holds of the recorded sessions, after the user took back an
// agent's consent and Core forgot its records. What the Usage page kept would show the forgotten
// requests again at the next opening, and an open window still shows them. It is safe from any
// goroutine.
func (c *Controller) ForgetRecords() {
	c.usage.clear()
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current != nil && current.model != nil {
		current.model.post(current.model.recordsForgotten)
	}
}

// Wait waits for the background work of every window the controller opened. Call it after the
// windows have closed.
func (c *Controller) Wait() {
	c.mu.Lock()
	models := c.models
	c.mu.Unlock()
	for _, model := range models {
		model.wait()
	}
}

// The window's metrics, after the design.
const (
	windowWidth, windowHeight       = 1180, 760
	windowMinWidth, windowMinHeight = 900, 560
	// barHeight is the height of the sidebar's top and of the header, both of which move the
	// window.
	barHeight = 46
	// sidebarWidth is the width of the sidebar.
	sidebarWidth = 228
	// navRowHeight is the height of a page's row in the sidebar.
	navRowHeight = 34
	// navSubRowHeight is the height of a Library category's row under the Library's.
	navSubRowHeight = 30
	// contentMaxWidth is the widest the content of a page grows.
	contentMaxWidth = 1200
)

// window is one open AI management window. Everything in it runs on its window thread.
type window struct {
	ctrl  *Controller
	model *Model
	win   *app.Window
	inv   app.Invalidator
	page  *ui.Page
	pal   palette
	theme ui.Theme
	// background is the color the page fills the window with, which follows the palette.
	background ui.Color
	lang       i18n.Language
	// overview is the chart and the list of the Usage page's Overview, which keep their laid-out
	// series and the charts' hover state between paints.
	overview overviewView
	// controls are the date pickers and the open menu of the Usage page's filters.
	controls usageControls
	// placement is where the window is and its size, saved with the layout when it closes.
	placement windowplace.Placement
}

// config is the native window's configuration: the page paints it and takes its input.
func (w *window) config() app.Config {
	w.look()
	w.page = ui.NewPage(ui.PageConfig{
		View:        w.view,
		Theme:       &w.theme,
		Background:  &w.background,
		Invalidator: &w.inv,
		BarStyle:    uistyle.Bars,
		// Names, commands and paths cut short with an ellipsis show in full when the pointer
		// rests on them.
		EllipsisTooltips: true,
	})
	config := ui.Configure(w.page, app.Config{
		Title:          i18n.Shared(w.lang, "desktop.aiWindow.title"),
		Icon:           appicon.Window(),
		MinWidth:       windowMinWidth,
		MinHeight:      windowMinHeight,
		WindowMode:     app.WindowCustomTitlebar,
		TitlebarHeight: barHeight,
		WindowControls: func() app.WindowControlsStyle { return windowcontrols.Style(w.pal.fg, i18n.For(w.lang)) },
		Invalidator:    &w.inv,
		OnWake:         w.model.drain,
		OnClosed:       w.closed,
		OnFrameChange:  w.placement.Framed,
		OnMaximize:     func(maximized bool) { w.placement.Maximized = maximized },
	})
	w.placement.Apply(&config, windowWidth, windowHeight)
	// The language and the appearance can change between two paints: the palette and the theme
	// that follows it are chosen again before the page reads them.
	paint := config.Paint
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		w.look()
		paint(canvas, size)
	}
	return config
}

// look chooses the language, the palette and the theme the next paint uses.
func (w *window) look() {
	w.lang = w.model.lang()
	w.pal = lightPalette()
	if w.ctrl.opts.Dark != nil && w.ctrl.opts.Dark() {
		w.pal = darkPalette()
	}
	w.theme = windowTheme(w.pal)
	w.background = w.pal.bg
}

// closed stops the model once the native window is gone.
func (w *window) closed() {
	w.model.saveLayout(w.placement)
	w.model.close()
	c := w.ctrl
	c.mu.Lock()
	if c.current == w {
		c.current = nil
	}
	c.mu.Unlock()
	if c.opts.OnClosed != nil {
		c.opts.OnClosed()
	}
}

// view declares the window: the sidebar beside the header over the shown page.
func (w *window) view(c ui.C) {
	m := w.model
	if !m.started {
		m.start()
	}
	if ui.Shortcut(c, ui.Primary, "w") {
		w.win.Close()
	}
	if ui.Shortcut(c, ui.Primary, "r") {
		m.refresh()
	}
	// The primary key and a digit show the pages in the sidebar's order.
	for i, page := range sidebarPages {
		if ui.Shortcut(c, ui.Primary, string(rune('1'+i))) {
			m.show(page)
		}
	}
	ui.Row(c).Fill().Children(func() {
		w.sidebar(c)
		ui.Row(c).Width(0.5).FillHeight().Shrink(0).Background(w.pal.line)
		ui.Column(c).Grow(1).Shrink(1).FillHeight().MinWidth(0).Children(func() {
			w.header(c)
			w.content(c)
		})
	})
	w.overlays(c)
	// The toasts that say a change was written float over everything, at the bottom.
	ui.Toasts(c.Part("toasts"), &m.toaster)
}

// sidebarPages are the pages in the sidebar's order, which the shortcuts follow.
var sidebarPages = [...]Page{PageAgents, PageSessions, PageLibrary, PageProviders, PageUsage}

// pageGroup is the sidebar's group a page sits in, as the header's path names it.
func (w *window) pageGroup(page Page) string {
	switch page {
	case PageProviders:
		return i18n.Shared(w.lang, "desktop.aiWindow.groupModels")
	case PageUsage:
		return i18n.Shared(w.lang, "desktop.aiWindow.groupInsights")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.groupUse")
}

// pageName is the name of a page in the sidebar and the header's path.
func (w *window) pageName(page Page) string {
	switch page {
	case PageAgents:
		return i18n.Shared(w.lang, "desktop.aiWindow.agents")
	case PageLibrary:
		return i18n.Shared(w.lang, "desktop.aiWindow.library")
	case PageProviders:
		return i18n.Shared(w.lang, "desktop.aiWindow.providers")
	case PageUsage:
		return i18n.Shared(w.lang, "desktop.aiWindow.usage")
	}
	return i18n.Shared(w.lang, "desktop.aiWindow.sessions")
}

// sidebar is the column of pages: the window's name beside the system's window buttons, then
// the pages under their groups, the Library's categories indented under it.
func (w *window) sidebar(c ui.C) {
	p := &w.pal
	leading, _ := c.TitlebarInsets()
	ui.Column(c).Width(sidebarWidth).FillHeight().Shrink(0).Background(p.bg).Clip().Children(func() {
		ui.Row(c).FillWidth().Height(barHeight).Shrink(0).PadLeft(max(14, leading+6)).Items(ui.Center).MovesWindow().Children(func() {
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.title")).FontSize(13.5).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis()
		})
		ui.Scroll(c.Part("pages")).FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			ui.Column(c).FillWidth().PadSides(0, 10, 12, 10).Gap(2).Children(func() {
				w.navGroup(c, w.pageGroup(PageAgents))
				w.navRow(c, PageAgents, icons.SquareTerminal)
				w.navRow(c, PageSessions, icons.MessageSquare)
				w.navRow(c, PageLibrary, icons.BookOpen)
				w.librarySubItems(c.Part("library"))
				w.navGroup(c, w.pageGroup(PageProviders))
				w.navRow(c, PageProviders, icons.Cpu)
				w.navGroup(c, w.pageGroup(PageUsage))
				w.navRow(c, PageUsage, icons.ChartNoAxesColumn)
			})
		})
	})
}

// navGroup is the label over a group of pages.
func (w *window) navGroup(c ui.C, label string) {
	ui.Row(c).FillWidth().Shrink(0).PadSides(14, 8, 5, 10).Children(func() {
		ui.Text(c, label).FontSize(12).Weight(gfx.WeightMedium).Color(w.pal.muted).Ellipsis()
	})
}

// navRow is a page's row: the shown page sits raised on a white card, another lights up under
// the pointer, and a click shows it.
func (w *window) navRow(c ui.C, page Page, icon gfx.Icon) {
	p := &w.pal
	label := w.pageName(page)
	chosen := w.model.page == page
	row := ui.ButtonBase(c.KeyInt(int(page)), label).FillWidth().Height(navRowHeight).Shrink(0).PadX(10).Gap(11).Radius(9).Items(ui.Center).Justify(ui.Start).
		Focus(w.focusRing())
	if chosen {
		row = row.Background(p.card).Shadow(gfx.ShadowSM)
	} else {
		row = row.Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
	}
	row.Children(func() {
		color, weight := p.fg2, float32(0)
		if chosen {
			color, weight = p.fg, gfx.WeightMedium
		}
		ui.Icon(c, icon).Size(17, 17).Color(color).Shrink(0)
		ui.Text(c, label).FontSize(14.5).Weight(weight).Color(color).Ellipsis().Shrink(1).MinWidth(0)
	})
	if row.Clicked() && !chosen {
		c.After(func() { w.model.show(page) })
	}
}

// librarySubItems are the Library's categories under its row, indented beside a thin line, each
// with how many items the library holds once it is read: a click shows the Library on it. The
// shown one is lit gray while the Library is the shown page.
func (w *window) librarySubItems(c ui.C) {
	p := &w.pal
	l := &w.model.library
	type subItem struct {
		tab   libraryTab
		icon  gfx.Icon
		count int
	}
	items := [...]subItem{
		{libraryInstructions, icons.FileText, len(l.draft.sets)},
		{libraryServers, icons.Server, len(l.view.Library.MCPServers)},
		{librarySkills, icons.Sparkles, len(l.view.Skills)},
		{libraryHooks, icons.Webhook, len(l.view.Library.Hooks)},
	}
	ui.Row(c).FillWidth().Shrink(0).PadSides(2, 0, 4, 19).Children(func() {
		ui.Row(c).Width(1).FillHeight().Shrink(0).Background(p.line)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).PadLeft(8).Gap(1).Children(func() {
			for _, item := range items {
				tab := item.tab
				label := w.libraryTabName(tab)
				chosen := w.model.page == PageLibrary && l.tab == tab
				row := ui.ButtonBase(c.KeyInt(int(tab)), label).FillWidth().Height(navSubRowHeight).Shrink(0).PadX(9).Gap(9).Radius(7).
					Items(ui.Center).Justify(ui.Start).Focus(w.focusRing())
				if chosen {
					row = row.Background(p.pill)
				} else {
					row = row.Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.pillHover))
				}
				row.Children(func() {
					color, weight := p.fg2, float32(0)
					if chosen {
						color, weight = p.fg, gfx.WeightMedium
					}
					ui.Icon(c, item.icon).Size(15, 15).Color(color).Shrink(0)
					ui.Text(c, label).FontSize(13.5).Weight(weight).Color(color).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					if l.answered && item.count > 0 {
						ui.Text(c, strconv.Itoa(item.count)).FontSize(12).Color(p.muted).Shrink(0)
					}
				})
				if row.Clicked() && !chosen {
					c.After(func() {
						w.model.showLibraryTab(tab)
						w.model.show(PageLibrary)
					})
				}
			}
		})
	})
}

// crumbs are the header's path to what the page shows: the sidebar's group, the page, and the
// tab the page shows.
func (w *window) crumbs() []string {
	page := w.model.page
	path := []string{w.pageGroup(page)}
	switch page {
	case PageUsage:
		return append(path, w.usageCrumbs()...)
	case PageLibrary:
		return append(path, w.pageName(page), w.libraryTabName(w.model.library.tab))
	}
	return append(path, w.pageName(page))
}

// header is the bar over the page: the path to what it shows, and the button that reads it
// again. It keeps clear of the window buttons Windows and Linux draw at its trailing end.
func (w *window) header(c ui.C) {
	p := &w.pal
	_, trailing := c.TitlebarInsets()
	crumbs := w.crumbs()
	ui.Row(c).FillWidth().Height(barHeight).Shrink(0).PadSides(0, 10+trailing, 0, 14).Gap(6).Items(ui.Center).MovesWindow().Children(func() {
		for i, crumb := range crumbs {
			if i > 0 {
				ui.Text(c, "/").FontSize(13.5).Color(p.faint).Shrink(0)
			}
			text := ui.Text(c, crumb).FontSize(13.5).Ellipsis().Shrink(1).MinWidth(0)
			if i == len(crumbs)-1 {
				text.Weight(gfx.WeightSemibold).Color(p.fg)
			} else {
				text.Color(p.muted)
			}
		}
		ui.Spacer(c)
		if w.model.page == PageUsage {
			w.usageHeaderTools(c.Part("usage"))
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.refresh")
		if w.iconButton(c.Part("refresh"), icons.RefreshCw, label, w.model.busy()) {
			c.After(w.model.refresh)
		}
	})
}

// content is the shown page under the header, in a column that scrolls and grows no wider than
// the design's.
func (w *window) content(c ui.C) {
	key := int(w.model.page)
	if w.model.page == PageUsage {
		key = w.usageScrollKey()
	}
	// The Library page keeps room under its last row for the bar that saves its instructions.
	bottom := float32(40)
	if w.model.page == PageLibrary {
		bottom = 80
	}
	ui.Scroll(c.KeyInt(key)).Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Row(c).FillWidth().Justify(ui.Center).PadSides(4, 22, bottom, 22).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(contentMaxWidth).Gap(10).Children(func() {
				switch w.model.page {
				case PageUsage:
					w.usagePage(c)
				case PageLibrary:
					w.libraryPage(c)
				case PageAgents:
					w.agentsPage(c)
				case PageProviders:
					w.providersPage(c)
				default:
					w.sessionsPage(c)
				}
			})
		})
	})
	if w.model.page == PageLibrary {
		w.libraryBar(c)
	}
}

// overlays are the dialogs and menus over the page.
func (w *window) overlays(c ui.C) {
	switch w.model.page {
	case PageLibrary:
		w.libraryOverlays(c)
	case PageProviders, PageAgents:
		// The Agents page restores an agent's configuration as the Providers page does, behind the
		// same confirmation.
		w.providersOverlays(c)
	}
}

// busy says the shown page is loading.
func (m *Model) busy() bool {
	switch m.page {
	case PageUsage:
		return m.usage.busy()
	case PageLibrary:
		return m.library.loading
	case PageAgents:
		return m.agentsPage.loading || m.library.loading || m.providers.loading
	case PageProviders:
		return m.providers.loading || m.providers.usageLoading()
	}
	return m.sessions.loading
}
