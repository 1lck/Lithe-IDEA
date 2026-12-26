package aiwindow

import (
	"errors"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/ai"
	"github.com/1lck/Lithe-IDEA/desktop/internal/appearance"
	"github.com/1lck/Lithe-IDEA/desktop/internal/appicon"
	"github.com/1lck/Lithe-IDEA/desktop/internal/credentials"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowcontrols"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// WindowOptions configure the AI management window.
type WindowOptions struct {
	Appearance func() *appearance.Snapshot
	// Source is what the window reads and changes.
	Source Source
	// GlobalProviders reads and updates Lithe's global custom AI provider list (aiProviders.*).
	GlobalProviders GlobalProviderSource
	// ProbeKernel plans and decodes four-protocol provider probes and model family grouping.
	ProbeKernel ai.ProbeKernel
	// ProviderKeys stores global AI provider API keys in Lithe's owner-only file or system keychain.
	ProviderKeys *credentials.ProviderKeyStore
	// ChooseImageFile opens a native file picker for custom provider icons; nil defaults to app.OpenFiles.
	ChooseImageFile func(title string) (string, error)
	// Region is the part of the window the pages fill when another process shows it, below the
	// title bar with the name and the window buttons; nil is the whole window, which draws both.
	Region func() gfx.Rect
	// Language is the interface language the window paints; nil is English.
	Language func() i18n.Language
	// Dark says whether the window uses the dark palette; nil is light.
	Dark func() bool
	// Agents are the agents of the catalog now, with their names and icons; nil is none. It is
	// called on the window thread and must be safe there.
	Agents func() []Agent
	// SyncRecords requests a sync of the consented session sources. The host calls
	// RecordsSynced when it finishes, including when there is nothing to read.
	SyncRecords func()
	// Resume asks the main window to resume a recorded session; nil hides the Resume buttons.
	Resume func(Resume)
	// View asks the main window to show a recorded session's conversation in an editor tab, at
	// the words a search found when the request names the hit; nil hides the View Session
	// button and leaves the sessions of other agents that a search found no longer clickable.
	View func(View)
	// OpenSessionSettings opens the settings page where the user allows an agent's plugin to read
	// its sessions; nil leaves the consent card with only its explanation.
	OpenSessionSettings func()
	// Clipboard puts text on the clipboard; nil is the system clipboard.
	Clipboard func(string) error
	// ChooseDirectory asks the user for a directory and returns "" when they cancel; nil is the
	// system's directory panel.
	ChooseDirectory func(title string) (string, error)
	// SaveFile asks the user where to save a file, suggesting its name, whose extension (.csv or
	// .md) the panel keeps, and returns "" when they cancel; nil is the system's save panel.
	SaveFile func(title, suggested string) (string, error)
	// Reveal shows a file or a directory in the system's file manager; nil is the system's. It can
	// wait for the file manager, so the window calls it away from its own thread.
	Reveal func(path string) error
	// OpenTerminal asks the main window to open the CLI of the agent of key in a terminal of the
	// project it shows; nil leaves "Open in terminal" out.
	OpenTerminal func(agent string)
	// CLIs finds the agents' CLIs, updates them and installs a missing one, for no project; nil
	// leaves the CLI versions, the update buttons and the install area out.
	CLIs             CLIHost
	cliRecovery      func(string) (agents.CLIRecovery, bool)
	clearCLIRecovery func(agents.CLIRecovery)
	// CheckLatest says whether the Agents page asks for the newest CLI versions when it opens, which
	// is the user's setting; nil asks. Called on the window thread.
	CheckLatest func() bool
	// ServerEnvironment is what a check of a library stdio server adds beneath the server's own
	// variables, such as the login shell's PATH, so the check finds the programs an agent started
	// from Lithe finds; nil adds nothing. Called away from the window thread.
	ServerEnvironment func() map[string]string
	// OpenURL opens an https address in the default browser, away from the window's thread; nil
	// leaves the release notes and install page links out.
	OpenURL func(address string) error
	// OpenMarketplace opens the plugin marketplace, where agents come from; nil leaves the button
	// of the empty Agents page out.
	OpenMarketplace func()
	// Home is the user's home directory, which paths show as ~.
	Home string
	// Now is the time now; nil is the clock.
	Now func() time.Time
	// Failed reports a call to Core that failed, by the operation and the error's code alone.
	Failed func(operation, code string)
	// Record reports a change the user made by a fixed action id, such as
	// aiWindow.library.mcpServers.save.
	Record func(action string)
	// OnActivate runs when the open AI management window regains focus.
	OnActivate func()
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
	mu         sync.Mutex
	current    *window
	models     []*Model
	recoveries map[string]agents.CLIRecovery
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
	opts.cliRecovery, opts.clearCLIRecovery = c.CLIRecovery, c.clearCLIRecovery
	if opts.Clipboard == nil {
		opts.Clipboard = app.SetClipboardText
	}
	if opts.Reveal == nil {
		opts.Reveal = app.RevealPath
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
			extension, filter := saveFilter(suggested)
			path, err := app.SaveFile(app.SaveFileOptions{
				Title:            title,
				SuggestedName:    suggested,
				DefaultExtension: extension,
				Filters:          []app.FileFilter{filter},
			})
			if errors.Is(err, app.ErrCanceled) {
				return "", nil
			}
			return path, err
		}
	}
	if opts.ChooseImageFile == nil {
		opts.ChooseImageFile = func(title string) (string, error) {
			paths, err := app.OpenFiles(app.OpenFileOptions{
				Title: title,
				Filters: []app.FileFilter{{
					Name:    "Images",
					Pattern: "*.png;*.jpg;*.jpeg;*.ico;*.webp;*.gif",
				}},
			})
			if errors.Is(err, app.ErrCanceled) || len(paths) == 0 {
				return "", nil
			}
			return paths[0], err
		}
	}
	w.model = newModel(opts, page, func() { w.inv.Invalidate() })
	w.model.cache = c.usage
	w.restore(w.model.loadLayout())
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

// IsOpen reports whether an AI management window is currently open. It is safe from any
// goroutine.
func (c *Controller) IsOpen() bool {
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	return current != nil && current.win != nil && !current.win.Closed()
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

// RecordsSynced invalidates history even if the window closed while a plugin ran.
// Only a manual refresh's own completion releases its button and reports errors.
func (c *Controller) RecordsSynced(requested, changed bool, err error) {
	if changed {
		c.usage.clear()
		c.usage.clearSnapshotAsync(c.opts)
	}
	c.mu.Lock()
	current := c.current
	c.mu.Unlock()
	if current == nil {
		return
	}
	m := current.model
	m.post(func() {
		if requested && m.syncing {
			m.syncing = false
			if err != nil {
				m.toaster.Show(i18n.Shared(m.lang(), "desktop.agents.history.refresh"), failureTextIn(m.lang(), errorCode(err)), ui.ToastError)
			}
		}
		if changed {
			m.recordsChanged()
		} else if requested {
			m.rereadHistory()
		}
	})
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
	// sidebarWidth is the width a window's sidebar opens with, until the user drags the divider
	// beside it between sidebarMinWidth and sidebarMaxWidth.
	sidebarWidth                     = 212
	sidebarMinWidth, sidebarMaxWidth = 168, 320
	// pageMinWidth is the least width the header and the page keep beside the sidebar.
	pageMinWidth = 480
	// toggleSize is the side of the button that shows and hides the sidebar.
	toggleSize = 26
	// headerInset is the header's leading padding beside the sidebar, where the path starts.
	headerInset = 20
	// navRowHeight is the height of a page's row in the sidebar.
	navRowHeight = 30
	// navSubRowHeight is the height of a Library category's row under the Library's.
	navSubRowHeight = 26
	// contentMaxWidth is the widest the content of a page grows.
	contentMaxWidth = 1200
)

// window is one open AI management window. Everything in it runs on its window thread.
type window struct {
	appearance *appearance.Snapshot
	ctrl       *Controller
	model      *Model
	win        *app.Window
	inv        app.Invalidator
	page       *ui.Page
	pal        palette
	theme      ui.Theme
	// background is the color the page fills the window with, which follows the palette.
	background ui.Color
	lang       i18n.Language
	// overview is the chart and the list of the Usage page's Overview, which keep their laid-out
	// series and the charts' hover state between paints.
	overview overviewView
	// allowance is the charts of the history dialog of the Usage page's allowance cards.
	allowance allowanceView
	// controls are the date pickers and the open menu of the Usage page's filters.
	controls usageControls
	// placement is where the window is and its size, saved with the layout when it closes.
	placement windowplace.Placement
	// side is how wide the sidebar is and whether it shows.
	side sidebarState
	// colDrag tracks an in-progress Usage table column divider drag locally on the window.
	colDrag usageColumnDrag
}

// sidebarState is the sidebar's width and whether it is folded away. It is the window's own
// presentation state: a drag changes it between paints and nothing is written until the window
// closes with the rest of the layout (layoutFile).
type sidebarState struct {
	// split is the divider between the sidebar and the page; its Pos is the sidebar's width, which
	// stays what the user chose while the sidebar is folded away, for when it comes back.
	split ui.SplitterState
	// hidden says the sidebar is folded away.
	hidden bool
	// labels are the button's two names, made once for the language they are in: the shortcut they
	// carry does not change, and a paint does not format them again.
	labels struct {
		language   i18n.Language
		made       bool
		hide, show string
	}
}

// sidebarChord is the shortcut that shows and hides the sidebar: Control-Command-S on macOS,
// Control-Shift-S elsewhere.
var sidebarChord = sync.OnceValue(func() keymap.Chord {
	modifiers := gfx.ModifierControl | gfx.ModifierShift
	if runtime.GOOS == "darwin" {
		modifiers = gfx.ModifierControl | gfx.ModifierMeta
	}
	chord, ok := keymap.Parse(modifiers, "s")
	if !ok {
		panic("aiwindow: the sidebar's chord is not a valid one")
	}
	return chord
})

// toggleSidebar folds the sidebar away, or brings it back at the width it had.
func (w *window) toggleSidebar() {
	w.side.hidden = !w.side.hidden
}

// sidebarToggleLabel names what the sidebar button does now, with the shortcut that does the same.
func (w *window) sidebarToggleLabel() string {
	labels := &w.side.labels
	if !labels.made || labels.language != w.lang {
		keys := shortcuts.Keycaps(sidebarChord())
		labels.language, labels.made = w.lang, true
		labels.hide = i18n.SharedFormat(w.lang, "desktop.aiWindow.sidebarHide", map[string]string{"shortcut": keys})
		labels.show = i18n.SharedFormat(w.lang, "desktop.aiWindow.sidebarShow", map[string]string{"shortcut": keys})
	}
	if w.side.hidden {
		return labels.show
	}
	return labels.hide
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
	settings := app.Config{
		Title:       i18n.Shared(w.lang, "desktop.aiWindow.title"),
		Icon:        appicon.Window(),
		MinWidth:    windowMinWidth,
		MinHeight:   windowMinHeight,
		Invalidator: &w.inv,
		OnWake:      w.model.drain,
		// The red button asks first when the instructions hold changes not saved. The ask runs on the
		// window thread, where the model lives.
		OnCloseRequest: func(allow func()) { w.model.post(func() { w.model.closeAsked(allow) }) },
		OnClosed:       w.closed,
		OnFrameChange:  w.placement.Framed,
		OnMaximize:     func(maximized bool) { w.placement.Maximized = maximized },
	}
	// The window buttons belong to the process that draws the title bar: Viva paints them over
	// everything on Windows and Linux, where a page shown by another process may not paint.
	if w.ctrl.opts.Region == nil {
		settings.WindowMode, settings.TitlebarHeight = app.WindowCustomTitlebar, barHeight
		settings.WindowControls = func() app.WindowControlsStyle { return windowcontrols.Style(w.pal.fg, i18n.For(w.lang)) }
	}
	config := desktop.Configure(w.page, settings)
	w.placement.Apply(&config, windowWidth, windowHeight)
	// The language and the appearance can change between two paints: the palette and the theme
	// that follows it are chosen again before the page reads them.
	paint := config.Paint
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		w.look()
		paint(canvas, size)
	}
	if onActivate := w.ctrl.opts.OnActivate; onActivate != nil {
		prev := config.OnActivate
		config.OnActivate = func() {
			if prev != nil {
				prev()
			}
			onActivate()
		}
	}
	return config
}

// look chooses the language, the palette and the theme the next paint uses.
func (w *window) look() {
	w.lang = w.model.lang()
	var snapshot *appearance.Snapshot
	if read := w.ctrl.opts.Appearance; read != nil {
		snapshot = read()
	}
	dark := w.ctrl.opts.Dark != nil && w.ctrl.opts.Dark()
	if snapshot != nil {
		dark = snapshot.Slot.Dark
	}
	if snapshot != nil && snapshot == w.appearance {
		return
	}
	w.appearance = snapshot
	w.pal = lightPalette()
	if dark {
		w.pal = darkPalette()
	}
	w.pal = themedPalette(w.pal, snapshot)
	w.theme = windowTheme(w.pal)
	w.background = w.pal.bg
}

// persistLayout writes the current window layout to layoutFile.
func (w *window) persistLayout() {
	layout := w.model.keptLayout(w.placement)
	w.side.keep(&layout)
	w.model.saveLayout(layout)
}

// closed stops the model once the native window is gone.
func (w *window) closed() {
	w.persistLayout()
	w.model.saveUsageSnapshotAsync()
	now := w.model.now()
	w.model.close()
	c := w.ctrl
	c.usage.evictStale(now)
	c.mu.Lock()
	if c.current == w {
		c.current = nil
	}
	c.mu.Unlock()
	go func(model *Model) {
		model.running.Wait()
		c.mu.Lock()
		for i, existing := range c.models {
			if existing == model {
				c.models = append(c.models[:i], c.models[i+1:]...)
				break
			}
		}
		c.mu.Unlock()
	}(w.model)
	if c.opts.OnClosed != nil {
		c.opts.OnClosed()
	}
}

// view declares the window: the sidebar beside the header over the shown page.
func (w *window) view() {
	m := w.model
	if !m.started {
		m.start()
	}
	if ui.Shortcut(ui.Primary, "w") {
		m.closeAsked(w.win.Close)
	}
	if ui.Shortcut(ui.Primary, "r") {
		m.refresh()
	}
	if chord := sidebarChord(); ui.Shortcut(chord.Modifiers, chord.Name()) {
		ui.After(w.toggleSidebar)
	}
	// The primary key and a digit show the pages in the sidebar's order.
	for i, page := range sidebarPages {
		if ui.Shortcut(ui.Primary, string(rune('1'+i))) {
			m.show(page)
		}
	}
	// A window nobody restored a width into opens the sidebar at the default one.
	if w.side.split.Pos == 0 {
		w.side.split.Pos = sidebarWidth
	}
	root := ui.Row().Fill()
	if region := w.ctrl.opts.Region; region != nil {
		page, region := ui.PageBounds(), region()
		root.PadSides(region.Y, page.Width-region.X-region.Width, page.Height-region.Y-region.Height, region.X)
	}
	root.Children(func() {
		if !w.side.hidden {
			w.sidebar()
			w.sidebarDivider()
		}
		ui.Column().Grow(1).Shrink(1).FillHeight().MinWidth(0).Children(func() {
			w.header()
			w.content()
		})
	})
	w.overlays()
	if m.providers.restoreReport.open {
		ui.Part("restoreReport")
		w.showRestoreReport()
	}
	// The toasts that say a change was written float over everything, at the bottom.
	ui.Part("toasts")
	ui.Toasts(&m.toaster)
}

// sidebarPages are the pages in the sidebar's order, which the shortcuts follow.
var sidebarPages = [...]Page{PageAgents, PageSessions, PageLibrary, PageProviders, PageUsage}

// titlebarInsets is the room the window buttons take at the ends of the bars over the pages.
func (w *window) titlebarInsets() (leading, trailing float32) {
	if w.ctrl.opts.Region != nil {
		return 0, 0
	}
	return ui.TitlebarInsets()
}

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

// sidebar is the column of pages: the button that folds it away and the window's name beside the
// system's window buttons, then the pages under their groups, the Library's categories indented
// under it. It is the pane the divider beside it measures.
func (w *window) sidebar() {
	p := &w.pal
	leading, _ := w.titlebarInsets()
	ui.Column().Width(w.side.split.Pos).FillHeight().Shrink(0).Background(p.bg).Clip().Children(func() {
		w.sidebarTop(max(14, leading+6))
		ui.Part("pages")
		ui.Scroll().Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			ui.Column().FillWidth().PadSides(0, 10, 10, 10).Gap(1).Children(func() {
				w.navGroup(w.pageGroup(PageAgents), true)
				w.navRow(PageAgents, icons.SquareTerminal)
				w.navRow(PageSessions, icons.MessageSquare)
				w.navRow(PageLibrary, icons.BookOpen)
				ui.Part("library")
				w.librarySubItems()
				w.navGroup(w.pageGroup(PageProviders), false)
				w.navRow(PageProviders, icons.Cpu)
				w.navGroup(w.pageGroup(PageUsage), false)
				w.navRow(PageUsage, icons.ChartNoAxesColumn)
			})
		})
	})
}

// sidebarTop is the bar over the pages, level with the header: the button that folds the sidebar
// away, then the window's name, which is left out when the sidebar is too narrow for all of it and
// when a title bar above shows it.
// The button is in the same place whether the sidebar shows or not (header puts it there when
// the sidebar is folded away).
func (w *window) sidebarTop(left float32) {
	p := &w.pal
	const right, gap, size = 18, 8, 13.5
	name := i18n.Shared(w.lang, "desktop.aiWindow.title")
	room := w.side.split.Pos - left - toggleSize - gap - right
	ui.Row().FillWidth().Height(barHeight).Shrink(0).PadSides(0, right, 0, left).Gap(gap).Items(ui.Center).MovesWindow().Children(func() {
		w.sidebarToggle()
		if w.ctrl.opts.Region == nil && ui.Canvas().TextWidthWeight(name, size, gfx.WeightSemibold) <= room {
			ui.Text(name).FontSize(size).Weight(gfx.WeightSemibold).Color(p.fg).Ellipsis()
		}
	})
}

// sidebarToggle is the button that folds the sidebar away or brings it back.
func (w *window) sidebarToggle() {
	ui.Part("sidebar-toggle")
	if w.iconButton(icons.PanelLeft, w.sidebarToggleLabel(), false) {
		ui.After(w.toggleSidebar)
	}
}

// sidebarDivider is the divider the user drags to change the sidebar's width. It is a hairline
// between the sidebar and the page with a wider strip to grab, and declared right after the
// sidebar, the pane it measures. Viva keeps the width inside the limits, whatever the window's
// width, and a width the window is too narrow for comes back when it grows.
func (w *window) sidebarDivider() {
	ui.Splitter(&w.side.split).SplitterThickness(0.5).Mins(sidebarMinWidth, pageMinWidth).Maxs(sidebarMaxWidth, 0).
		Label(i18n.Shared(w.lang, "desktop.aiWindow.sidebarResize"))
}

// navGroup is the label over a group of pages; the first group sits close under the bar.
func (w *window) navGroup(label string, first bool) {
	top := float32(14)
	if first {
		top = 2
	}
	ui.Row().FillWidth().Shrink(0).PadSides(top, 8, 4, 8).Children(func() {
		ui.Text(label).FontSize(11).Weight(gfx.WeightMedium).Color(w.pal.muted).Ellipsis()
	})
}

// navRow is a page's row: the shown page sits raised on a white card, another lights up under
// the pointer and darkens as it is pressed, and a click shows it.
func (w *window) navRow(page Page, icon gfx.Icon) {
	p := &w.pal
	label := w.pageName(page)
	chosen := w.model.page == page
	ui.KeyInt(int(page))
	row := ui.ButtonBase(label).FillWidth().Height(navRowHeight).Shrink(0).PadX(8).Gap(9).Radius(7).Items(ui.Center).Justify(ui.Start).
		Focus(w.focusRing())
	if chosen {
		row = row.Background(p.card).Shadow(gfx.ShadowSM)
	} else {
		row = row.Hover(ui.Look{}.Background(p.pill)).Pressed(ui.Look{}.Background(p.fg.WithAlpha(0.10)))
	}
	row.Children(func() {
		// The icon is quieter than the word until the row is the shown page.
		iconColor, color, weight := p.muted, p.fg2, float32(0)
		if chosen {
			iconColor, color, weight = p.fg, p.fg, gfx.WeightMedium
		}
		ui.Icon(icon).Size(16, 16).Color(iconColor).Shrink(0)
		text := ui.Text(label).FontSize(13).Weight(weight).Color(color).Ellipsis().Shrink(1).MinWidth(0)
		if !chosen {
			text.StateFrom(row).Hover(ui.Look{}.Color(p.fg))
		}
	})
	if row.Clicked() && !chosen {
		ui.After(func() { w.model.show(page) })
	}
}

// librarySubItems are the Library's categories under its row, indented beside a thin line, each
// with how many items the library holds once it is read: a click shows the Library on it. The
// shown one lies on a faint ground while the Library is the shown page; a row under the pointer
// only darkens its word, since the shown one is the only shape in the list.
func (w *window) librarySubItems() {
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
		{librarySubagents, icons.BotMessageSquare, len(l.view.Library.Subagents)},
		{libraryCommands, icons.SquareSlash, len(l.view.Library.Commands)},
		{libraryRules, icons.ScrollText, len(l.view.Library.Rules)},
		{libraryEnvironment, icons.Variable, len(l.view.Library.Environment)},
	}
	ui.Row().FillWidth().Shrink(0).PadSides(2, 0, 6, 16).Children(func() {
		ui.Row().Width(1).FillHeight().Shrink(0).MarginY(3).Background(p.line)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).PadLeft(7).Gap(1).Children(func() {
			for _, item := range items {
				tab := item.tab
				label := w.libraryTabName(tab)
				chosen := w.model.page == PageLibrary && l.tab == tab
				ui.KeyInt(int(tab))
				row := ui.ButtonBase(label).FillWidth().Height(navSubRowHeight).Shrink(0).PadSides(0, 10, 0, 8).Gap(6).Radius(6).
					Items(ui.Center).Justify(ui.Start).Focus(w.focusRing())
				if chosen {
					row = row.Background(p.fg.WithAlpha(0.065))
				}
				row.Children(func() {
					iconColor, color, weight := p.muted, p.ctlFg, float32(0)
					if chosen {
						iconColor, color, weight = p.fg, p.fg, gfx.WeightMedium
					}
					glyph := ui.Icon(item.icon).Size(14, 14).Color(iconColor).Shrink(0)
					text := ui.Text(label).FontSize(12.5).Weight(weight).Color(color).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
					if !chosen {
						glyph.StateFrom(row).Hover(ui.Look{}.Color(p.fg))
						text.StateFrom(row).Hover(ui.Look{}.Color(p.fg))
					}
					if l.answered && item.count > 0 {
						ui.Text(strconv.Itoa(item.count)).FontSize(11).Color(p.muted).Shrink(0)
					}
				})
				if row.Clicked() && !chosen {
					ui.After(func() {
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
// again. It keeps clear of the window buttons Windows and Linux draw at its trailing end. With
// the sidebar folded away it is the top of the window, so it keeps clear of the ones macOS draws
// at its leading end and holds the button that brings the sidebar back, where the sidebar's bar
// held it.
func (w *window) header() {
	p := &w.pal
	leading, trailing := w.titlebarInsets()
	left := float32(headerInset)
	if w.side.hidden {
		left = max(14, leading+6)
	}
	crumbs := w.crumbs()
	ui.Row().FillWidth().Height(barHeight).Shrink(0).PadSides(0, 10+trailing, 0, left).Gap(7).Items(ui.Center).MovesWindow().Children(func() {
		if w.side.hidden {
			w.sidebarToggle()
		}
		for i, crumb := range crumbs {
			if i > 0 {
				ui.Text("/").FontSize(13.5).Color(p.faint).Shrink(0)
			}
			text := ui.Text(crumb).FontSize(13.5).Ellipsis().Shrink(1).MinWidth(0)
			if i == len(crumbs)-1 {
				text.Weight(gfx.WeightSemibold).Color(p.fg)
			} else {
				text.Color(p.muted)
			}
		}
		ui.Spacer()
		switch w.model.page {
		case PageUsage:
			ui.Part("usage")
			w.usageHeaderTools()
		case PageLibrary:
			ui.Part("library")
			w.libraryHeaderTools()
		}
		label := i18n.Shared(w.lang, "desktop.aiWindow.refresh")
		ui.Part("refresh")
		if w.iconButton(icons.RefreshCw, label, w.model.busy()) {
			ui.After(w.model.refresh)
		}
	})
}

// content is the shown page under the header, in a column that scrolls and grows no wider than
// the design's.
func (w *window) content() {
	key := int(w.model.page)
	if w.model.page == PageUsage {
		key = w.usageScrollKey()
	}
	// The Library page keeps room under its last row for the bar that saves its instructions.
	bottom := float32(40)
	if w.model.page == PageLibrary {
		bottom = 80
	}
	if w.model.page == PageProviders && w.model.globalProviders.headShown(w.model) {
		ui.Part("providersHead")
		ui.Row().FillWidth().Shrink(0).Justify(ui.Center).PadSides(4, 22, 8, 22).Children(func() {
			ui.Column().FillWidth().MaxWidth(contentMaxWidth).Children(w.globalProvidersToolbar)
		})
	}
	ui.KeyInt(key)
	ui.Scroll().Scrollbars().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
		ui.Row().FillWidth().Justify(ui.Center).PadSides(4, 22, bottom, 22).Children(func() {
			ui.Column().FillWidth().MaxWidth(contentMaxWidth).Gap(10).Children(func() {
				switch w.model.page {
				case PageUsage:
					w.usagePage()
				case PageLibrary:
					w.libraryPage()
				case PageAgents:
					w.agentsPage()
				case PageProviders:
					w.globalProvidersPage()
				default:
					w.sessionsPage()
				}
			})
		})
	})
	switch w.model.page {
	case PageLibrary:
		w.libraryBar()
		w.libraryPickBar()
	}
}

// overlays are the dialogs and menus over the page.
func (w *window) overlays() {
	switch w.model.page {
	case PageLibrary:
		w.libraryOverlays()
	case PageProviders:
		w.globalProvidersOverlays()
	case PageAgents:
		w.providersOverlays()
		w.cliOverlays()
		if w.model.plans.apply.open {
			ui.Part("planApply")
			w.planApplyDialog()
		}
	}
}

// busy says the shown page is loading.
func (m *Model) busy() bool {
	switch m.page {
	case PageUsage:
		return m.syncing || m.usage.busy()
	case PageSessions:
		return m.syncing || m.sessions.loading
	case PageLibrary:
		return m.library.loading
	case PageAgents:
		return m.agentsPage.loading || m.library.loading || m.providers.loading
	case PageProviders:
		return m.globalProviders.loading || m.providers.loading
	}
	return m.sessions.loading
}

// saveFilter is the extension and the filter of the save panel for a file named name: a Markdown
// file for .md, a CSV file otherwise. The filter names are the formats' own names.
func saveFilter(name string) (string, app.FileFilter) {
	if strings.EqualFold(filepath.Ext(name), ".md") {
		return "md", app.FileFilter{Name: "Markdown", Pattern: "*.md"}
	}
	return "csv", app.FileFilter{Name: "CSV", Pattern: "*.csv"}
}
