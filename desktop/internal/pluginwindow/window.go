// Package pluginwindow shows the windows of the application that plugins declare under ui.windows
// (plan API-13). Lithe gives such a window its frame, its title bar, its place on screen and its
// look; the plugin's backend draws the body (pluginview.Process). The window belongs to no
// project: one project tab's plugin service reaches the backend, and another tab's takes over when
// that project closes.
package pluginwindow

import (
	"context"
	"io"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/appicon"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/1lck/Lithe-IDEA/desktop/internal/store"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowcontrols"
	"github.com/1lck/Lithe-IDEA/desktop/internal/windowplace"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

// Look is how the windows are painted. A Look is not changed once it was handed out: another
// appearance is another Look.
type Look struct {
	Theme   ui.Theme
	Palette pluginview.Palette
	// Background is the ground of the body and TitleBar that of the strip above it.
	Background, TitleBar gfx.Color
	// Plugin is what the plugins' processes are told of the look.
	Plugin pluginview.ProcessTheme
}

// Backend reaches the plugins' backends of one project tab. Values are compared with ==.
type Backend interface {
	OpenProcessView(context.Context, pluginservice.ProcessViewRequest) (io.ReadWriteCloser, error)
	// Restart ends the plugin's backend, for a window that hangs. It runs on a worker.
	Restart(pluginID string)
}

// Options configure the windows. The functions are safe from any goroutine.
type Options struct {
	Language func() i18n.Language
	Look     func() *Look
	// ViewFailed records why a body could not open or ended, which the window shows; Failed
	// records what the user does not see, under its operation.
	ViewFailed func(ctx context.Context, err error)
	Failed     func(operation string, err error)
	// Store keeps the places of the windows; nil forgets them.
	Store *store.Store
}

const (
	// titleHeight is the height of the title bar above the body.
	titleHeight = 28
	// The size of a body whose plugin declares none, and the least it may be given.
	defaultWidth, defaultHeight = 960, 640
	minimumWidth, minimumHeight = 320, 240
	// placesFile keeps, in the client's store, where the user left each window.
	placesFile = "plugin-windows.json"
)

// Operations failures are logged under.
const (
	opTitle      = "plugin_window_title"
	opPlacesLoad = "plugin_window_places_load"
	opPlacesSave = "plugin_window_places_save"
)

// Controller opens the windows and keeps at most one of each declaration open.
type Controller struct {
	opts Options

	// mu guards what follows: every window has a thread of its own.
	mu   sync.Mutex
	open map[string]*window
	// places are the windows' places by key, nil until the first window opens.
	places map[string]windowplace.Placement
	work   sync.WaitGroup
}

// NewController returns a controller with no window open.
func NewController(opts Options) *Controller {
	return &Controller{opts: opts, open: map[string]*window{}}
}

// windowKey names a declared window among those of every plugin.
func windowKey(declared pluginservice.ApplicationWindow) string {
	return declared.PluginID + "/" + declared.ID
}

// Open shows the declared window: the open one comes to the front, and otherwise it opens with a
// body drawn by the plugin's backend in the tab backend belongs to. It must run on a window thread
// of application, as app.Application.OpenWindow requires.
func (c *Controller) Open(application *app.Application, declared pluginservice.ApplicationWindow, backend Backend) error {
	key := windowKey(declared)
	c.mu.Lock()
	current := c.open[key]
	c.mu.Unlock()
	if current != nil && !current.win.Closed() {
		if current.declared == declared {
			current.win.Show()
			return nil
		}
		current.win.Close()
	}
	w := newWindow(c, declared, backend)
	win, err := application.OpenWindow(w.config(), nil)
	if err != nil {
		w.end()
		return err
	}
	c.mu.Lock()
	w.win = win
	c.open[key] = w
	c.mu.Unlock()
	return nil
}

// each calls do with every open window; a nil controller has none.
func (c *Controller) each(do func(*window)) {
	if c == nil {
		return
	}
	c.mu.Lock()
	windows := make([]*window, 0, len(c.open))
	for _, w := range c.open {
		windows = append(windows, w)
	}
	c.mu.Unlock()
	for _, w := range windows {
		do(w)
	}
}

// Retain closes the windows that declared no longer holds as they were opened: their plugin was
// disabled, removed or updated.
func (c *Controller) Retain(declared []pluginservice.ApplicationWindow) {
	c.each(func(w *window) {
		for index := range declared {
			if declared[index] == w.declared {
				return
			}
		}
		w.win.Close()
	})
}

// Move reconnects the windows whose backend ran in the tab of from, which ended it, through to.
func (c *Controller) Move(from, to Backend) {
	c.each(func(w *window) {
		w.post(func() {
			if w.backend == from {
				w.backend = to
				w.connect()
			}
		})
	})
}

// Close closes every window.
func (c *Controller) Close() { c.each(func(w *window) { w.win.Close() }) }

// Invalidate repaints the windows after the language or the look changed.
func (c *Controller) Invalidate() { c.each(func(w *window) { w.inv.Invalidate() }) }

// Wait waits for the background work of every window. Call it after the windows have closed.
func (c *Controller) Wait() {
	if c != nil {
		c.work.Wait()
	}
}

// place is where the user left the window of key.
func (c *Controller) place(key string) windowplace.Placement {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.places == nil {
		c.places = map[string]windowplace.Placement{}
		if c.opts.Store != nil {
			found, err := c.opts.Store.Load(placesFile, &c.places)
			if err == nil && found {
				err = c.opts.Store.Unread(placesFile)
			}
			if err != nil {
				c.opts.Failed(opPlacesLoad, err)
			}
			if c.places == nil {
				c.places = map[string]windowplace.Placement{}
			}
		}
	}
	place := c.places[key]
	place.Sanitize()
	return place
}

// closed forgets w and keeps where it was.
func (c *Controller) closed(w *window) {
	c.mu.Lock()
	defer c.mu.Unlock()
	key := windowKey(w.declared)
	if c.open[key] == w {
		delete(c.open, key)
	}
	c.places[key] = w.place
	if c.opts.Store == nil {
		return
	}
	if err := c.opts.Store.Save(placesFile, c.places); err != nil {
		c.opts.Failed(opPlacesSave, err)
	}
}

// window is one open window. Everything but win, inv and the queue belongs to its window thread.
type window struct {
	ctrl     *Controller
	declared pluginservice.ApplicationWindow
	backend  Backend
	win      *app.Window
	inv      app.Invalidator
	page     *ui.Page
	place    windowplace.Placement
	// ctx ends with the window.
	ctx  context.Context
	stop context.CancelFunc

	body *pluginview.Process
	// language is the one the body was opened in.
	language i18n.Language
	look     *Look
	theme    ui.Theme
	// title is what the system shows as the window's title.
	title string

	mu      sync.Mutex
	pending []func()
}

func newWindow(c *Controller, declared pluginservice.ApplicationWindow, backend Backend) *window {
	w := &window{ctrl: c, declared: declared, backend: backend, place: c.place(windowKey(declared)), title: declared.Title}
	w.ctx, w.stop = context.WithCancel(context.Background())
	w.look = c.opts.Look()
	w.connect()
	return w
}

// connect gives the window a body, in place of the one it has.
func (w *window) connect() {
	w.body.Close()
	backend, declared, language := w.backend, w.declared, w.ctrl.opts.Language()
	w.language = language
	w.body = pluginview.NewProcess(pluginview.ProcessOptions{
		Title: declared.Title, Protocol: declared.ProcessView.Protocol, Language: language, Context: w.ctx,
		Open: func(ctx context.Context) (io.ReadWriteCloser, error) {
			return backend.OpenProcessView(ctx, pluginservice.ProcessViewRequest{
				PluginID: declared.PluginID, Function: declared.ProcessView.Function,
				Surface: pluginservice.ProcessViewSurface{WindowID: declared.ID}, Language: language.Code(),
			})
		},
		Restart: func() { backend.Restart(declared.PluginID) },
		Wake:    w.inv.Invalidate, Post: w.post,
		Go:        func(work func()) { w.ctrl.work.Go(work) },
		Dark:      func() bool { return w.look.Palette.Dark },
		Theme:     func() pluginview.ProcessTheme { return w.look.Plugin },
		Failed:    func(err error) { w.ctrl.opts.ViewFailed(w.ctx, err) },
		Closed:    func() { w.win.Close() },
		Autofocus: true,
	})
	w.inv.Invalidate()
}

// end ends the body.
func (w *window) end() {
	w.stop()
	w.body.Close()
}

// post runs fn on the window's thread before its next paint.
func (w *window) post(fn func()) {
	w.mu.Lock()
	w.pending = append(w.pending, fn)
	w.mu.Unlock()
	w.inv.Invalidate()
}

func (w *window) drain() {
	w.mu.Lock()
	pending := w.pending
	w.pending = nil
	w.mu.Unlock()
	for _, fn := range pending {
		fn()
	}
}

// config is the native window's configuration.
func (w *window) config() app.Config {
	w.theme = w.look.Theme
	background := w.look.Background
	w.page = ui.NewPage(ui.PageConfig{
		View: w.view, Theme: &w.theme, Background: &background, Invalidator: &w.inv,
		BarStyle: uistyle.Bars, EllipsisTooltips: true,
	})
	minimum := w.declared.MinimumSize
	config := app.Config{
		Title: w.title, Icon: appicon.Window(),
		MinWidth: max(minimum.Width, minimumWidth), MinHeight: max(minimum.Height, minimumHeight) + titleHeight,
		WindowMode: app.WindowCustomTitlebar, TitlebarHeight: titleHeight,
		WindowControls: func() app.WindowControlsStyle {
			return windowcontrols.Style(w.look.Palette.Text, i18n.For(w.language))
		},
		Invalidator: &w.inv, OnWake: w.drain,
		OnFrameChange:  w.place.Framed,
		OnMaximize:     func(maximized bool) { w.place.Maximized = maximized },
		OnCloseRequest: w.askClose,
		OnClosed: func() {
			w.end()
			w.ctrl.closed(w)
		},
		OnFileDrop: func(event gfx.FileDropEvent) gfx.EventResult { return gfx.EventResult{Handled: w.body.Drop(event)} },
		OnAccess: func(request app.AccessRequest) gfx.EventResult {
			return gfx.EventResult{Handled: w.body.Access(request)}
		},
	}
	width, height := defaultWidth, defaultHeight
	if size := w.declared.Size; size.Width > 0 && size.Height > 0 {
		width, height = size.Width, size.Height
	}
	w.place.Apply(&config, width, height+titleHeight)
	config = desktop.Configure(w.page, config)
	// The plugin answers first whether a chord is its own.
	shortcut := config.OnShortcut
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		if !event.Release && w.body.Shortcut(event) {
			return gfx.EventResult{Handled: true}
		}
		return shortcut(event)
	}
	// The language and the look can change between two paints, before the page reads them.
	paint := config.Paint
	config.Paint = func(canvas *gfx.Canvas, size gfx.Size) {
		if look := w.ctrl.opts.Look(); look != w.look {
			w.look, w.theme, background = look, look.Theme, look.Background
		}
		if w.ctrl.opts.Language() != w.language {
			w.connect()
		}
		paint(canvas, size)
	}
	return config
}

// askClose has the plugin close the window, which can ask about unsaved changes first, or closes it
// when the plugin does not answer.
func (w *window) askClose(closeNow func()) {
	if !w.body.RequestClose() {
		closeNow()
	}
}

func (w *window) view() {
	if ui.Shortcut(ui.Primary, "w") {
		w.askClose(w.win.Close)
	}
	title := w.body.Title()
	if title == "" {
		title = w.declared.Title
	}
	w.retitle(title)
	bounds := ui.PageBounds()
	ui.Column().Fill().Children(func() {
		leading, trailing := ui.TitlebarInsets()
		ui.Row().FillWidth().Height(titleHeight).Shrink(0).Background(w.look.TitleBar).MovesWindow().
			PadSides(0, max(60, trailing+10), 0, max(80, leading+10)).Center().Children(func() {
			ui.Text(title).FontSize(13).Weight(gfx.WeightSemibold).Color(w.look.Palette.Text).Ellipsis()
		})
		ui.Column().FillWidth().Grow(1).MinHeight(0).Children(func() {
			w.body.Draw(w.look.Palette, gfx.Size{Width: bounds.Width, Height: bounds.Height})
		})
	})
}

// retitle has the system show the title the plugin gave its window.
func (w *window) retitle(title string) {
	if title == w.title || w.win == nil {
		return
	}
	w.title = title
	if err := w.win.SetTitle(title); err != nil {
		w.ctrl.opts.Failed(opTitle, err)
	}
}
