package pluginview

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginservice"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/remoteview"
)

// ProcessOptions are what a window gives the body its plugin draws in a process of its own
// (processView, plan API-13).
type ProcessOptions struct {
	// Title names the window in the texts drawn in place of the plugin's picture, and to
	// assistive technology.
	Title string
	// Protocol is the picture protocol the plugin declares.
	Protocol uint32
	Language i18n.Language
	Context  context.Context
	// Open has the plugin connect, on a worker; it starts the backend when it is not running.
	Open func(ctx context.Context) (io.ReadWriteCloser, error)
	// Restart ends the plugin's backend, on a worker, before a view that hangs opens again.
	Restart func()
	// Wake asks for a repaint, from any goroutine.
	Wake func()
	// Post runs fn on the window's thread outside a paint.
	Post func(fn func())
	Go   func(func())
	// Dark says whether the window paints with a dark palette.
	Dark func() bool
	// Theme is what the plugin is told of the look around its picture; asked with each paint.
	// Without it, or while it has no colors, the plugin only learns whether the look is dark.
	Theme func() ProcessTheme
	// Failed records why a view could not open or ended, on any goroutine.
	Failed func(error)
	// Closed runs on the window's thread after the plugin closed the window itself. The owner then
	// puts the window away with this showing: another one opens it again.
	Closed func()
	// Autofocus gives the plugin the keyboard when it first shows.
	Autofocus bool
}

// ProcessFont is a fixed-pitch font as a plugin's process is told of it. An empty family is the
// system's: a font Lithe brings along is no use to another process.
type ProcessFont struct {
	Family string  `json:"family,omitempty"`
	Size   float32 `json:"size"`
}

// ProcessInterfaceFont is the font this process draws text without a font of its own in, the text
// of a plugin's picture included. The plugin measures that text, so it needs the same font.
type ProcessInterfaceFont struct {
	// Family is empty for the system's font. Files are those of a family that is not installed.
	Family string   `json:"family,omitempty"`
	Files  []string `json:"files,omitempty"`
	// Weight and BoldWeight are what main and bold text is drawn at, zero for the font's own.
	Weight     int `json:"weight,omitempty"`
	BoldWeight int `json:"boldWeight,omitempty"`
}

// ProcessTheme is the look a plugin's process is told of. Two of them are the same look when they
// are equal, so what Colors and InterfaceFont point to does not change.
type ProcessTheme struct {
	Colors     *core.ThemeSlot
	EditorFont ProcessFont
	// InterfaceFont is nil for the system's font at its own weights.
	InterfaceFont *ProcessInterfaceFont
}

// The messages a window sends its plugin beside the picture protocol, as the plugin contract has
// them ("Process views").
type (
	processThemeMessage struct {
		Type          string                `json:"type"`
		Theme         processThemeColors    `json:"theme"`
		EditorFont    ProcessFont           `json:"editorFont"`
		InterfaceFont *ProcessInterfaceFont `json:"interfaceFont,omitempty"`
	}
	processThemeColors struct {
		Name     string                     `json:"name"`
		Dark     bool                       `json:"dark"`
		Colors   map[string]string          `json:"colors"`
		Origins  map[string]string          `json:"origins"`
		Tokens   map[string]core.ThemeStyle `json:"tokens"`
		Semantic map[string]core.ThemeStyle `json:"semantic"`
	}
	processVisibilityMessage struct {
		Type    string `json:"type"`
		Visible bool   `json:"visible"`
	}
	processFindMessage struct {
		Type    string `json:"type"`
		Replace bool   `json:"replace,omitempty"`
	}
)

// Process is one showing of a window body that the plugin draws in its own process. Only the
// window's thread uses it. It opens with the first Draw and shows, in place of the plugin's
// picture, that it is starting, why it could not, or that it stopped; it never starts again by
// itself.
type Process struct {
	opts   ProcessOptions
	load   *processLoad
	view   *remoteview.View
	err    error
	closed bool
	// told is what the plugin's window was told last.
	told processTold
	// tell is tellLook, made once for every paint.
	tell func(*ui.DrawContext)
	// stalled says a view leaves input unanswered; a test answers for it.
	stalled func(*remoteview.View) bool
}

// processTold is what the plugin was told on the open connection.
type processTold struct {
	// configured says the window has its size, which has to be the first thing it is told.
	configured, hidden bool
	theme              ProcessTheme
}

// processLoad is one opening. The worker leaves its result here, or drops it when the opening was
// given up meanwhile.
type processLoad struct {
	cancel context.CancelFunc

	mu        sync.Mutex
	abandoned bool
	ready     bool
	conn      io.ReadWriteCloser
	err       error
}

// errProcessEnded is a view whose process went away.
var errProcessEnded = errors.New("the plugin's window ended")

// NewProcess makes a showing; nothing starts before its first Draw.
func NewProcess(opts ProcessOptions) *Process {
	if opts.Context == nil {
		opts.Context = context.Background()
	}
	if opts.Go == nil {
		opts.Go = func(work func()) { go work() }
	}
	if opts.Failed == nil {
		opts.Failed = func(error) {}
	}
	v := &Process{opts: opts, stalled: (*remoteview.View).Stalled}
	v.tell = v.tellLook
	return v
}

// Close ends the showing, which closes the plugin's window.
func (v *Process) Close() {
	if v != nil && !v.closed {
		v.closed = true
		v.retire()
	}
}

// retire ends what is open or opening.
func (v *Process) retire() {
	if load := v.load; load != nil {
		load.cancel()
		load.mu.Lock()
		load.abandoned = true
		conn := load.conn
		load.conn = nil
		load.mu.Unlock()
		if conn != nil {
			if err := conn.Close(); err != nil {
				v.opts.Failed(err)
			}
		}
		v.load = nil
	}
	if v.view != nil {
		v.view.Close()
		v.view = nil
	}
}

// open starts an opening; before runs first on the same worker.
func (v *Process) open(before func()) {
	v.retire()
	v.err = nil
	ctx, cancel := context.WithCancel(v.opts.Context)
	load := &processLoad{cancel: cancel}
	v.load = load
	opts := v.opts
	opts.Go(func() {
		defer cancel()
		if before != nil {
			before()
		}
		conn, err := opts.Open(ctx)
		load.mu.Lock()
		abandoned := load.abandoned
		if !abandoned {
			load.ready, load.conn, load.err = true, conn, err
		}
		load.mu.Unlock()
		if abandoned {
			if conn != nil {
				if err := conn.Close(); err != nil {
					opts.Failed(err)
				}
			}
			return
		}
		if err != nil {
			opts.Failed(err)
		}
		opts.Wake()
	})
}

// take shows the connection a finished opening left, or keeps why there is none.
func (v *Process) take() {
	load := v.load
	load.mu.Lock()
	ready, conn, err := load.ready, load.conn, load.err
	load.conn = nil
	load.mu.Unlock()
	if !ready {
		return
	}
	v.load, v.err = nil, err
	if err != nil {
		return
	}
	opts := v.opts
	v.told = processTold{}
	v.view = remoteview.New(conn, opts.Title, remoteview.Options{
		Invalidate: opts.Wake, Post: opts.Post, Autofocus: opts.Autofocus,
		Appearance: func() app.Appearance {
			if opts.Dark() {
				return app.AppearanceDark
			}
			return app.AppearanceLight
		},
		Ended: v.ended(),
	})
}

// ended returns what the view just made calls when the plugin's side of it is gone, on a
// goroutine of the view.
func (v *Process) ended() func(error) {
	opts := v.opts
	return func(reason error) {
		if reason != nil {
			opts.Failed(reason)
		}
		opts.Post(func() {
			// A view the window gave up does not get here, so the one that ended is v.view, unless
			// it was closed or replaced since.
			if v.closed || v.view == nil || !v.view.Ended() {
				return
			}
			v.view.Close()
			v.view, v.err = nil, errProcessEnded
			var mismatch *remote.ProtocolError
			if errors.As(reason, &mismatch) {
				v.err = reason
			}
			if reason == nil && opts.Closed != nil {
				opts.Closed()
			}
			opts.Wake()
		})
	}
}

// Draw declares the body in a window of the given size, opening it the first time.
func (v *Process) Draw(p Palette, window gfx.Size) {
	if v.closed {
		return
	}
	lang, title := v.opts.Language, v.opts.Title
	if v.opts.Protocol != remote.Protocol {
		v.message(p, i18n.SharedFormat(lang, "desktop.processView.version", map[string]string{"title": title}), "")
		return
	}
	if v.load == nil && v.view == nil && v.err == nil {
		v.open(nil)
	}
	if v.load != nil {
		v.take()
	}
	var mismatch *remote.ProtocolError
	switch {
	case v.view != nil:
		v.drawView(p, window)
	case v.err == nil:
		v.message(p, i18n.SharedFormat(lang, "desktop.processView.starting", map[string]string{"title": title}), "")
	case errors.As(v.err, &mismatch):
		v.message(p, i18n.SharedFormat(lang, "desktop.processView.version", map[string]string{"title": title}), "")
	case errors.Is(v.err, errProcessEnded):
		v.message(p, i18n.SharedFormat(lang, "desktop.processView.stopped", map[string]string{"title": title}), i18n.Shared(lang, "desktop.processView.startAgain"))
	default:
		v.message(p, i18n.SharedFormat(lang, "desktop.processView.failed", map[string]string{"title": title, "reason": ProcessReason(v.err)}), i18n.Shared(lang, "desktop.processView.tryAgain"))
	}
}

// drawView declares the plugin's picture, under a notice while the plugin leaves input unanswered.
func (v *Process) drawView(p Palette, window gfx.Size) {
	v.view.SetWindow(window)
	ui.Column().Fill().Children(func() {
		if v.stalled(v.view) {
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).PadX(10).PadY(6).Background(p.Warning.WithAlpha(0.12)).Children(func() {
				ui.Icon(icons.CircleAlert).Size(15, 15).Shrink(0).Color(p.Warning)
				ui.Wrap(i18n.SharedFormat(v.opts.Language, "desktop.processView.stalled", map[string]string{"title": v.opts.Title})).Color(p.Text).Grow(1).Shrink(1).MinWidth(0)
				if ui.Button(i18n.Shared(v.opts.Language, "desktop.processView.restart")).Outline().Clicked() {
					ui.After(func() { v.open(v.opts.Restart) })
				}
			})
		}
		ui.Key("process-view")
		// The view tells the plugin its size as it draws; the look follows on that.
		v.view.Box().FillWidth().Grow(1).MinHeight(0).DrawOver(v.tell)
	})
}

// tellLook tells the plugin what it does not know yet of the look the window paints with.
func (v *Process) tellLook(*ui.DrawContext) {
	if v.view == nil {
		return
	}
	v.told.configured = true
	if v.opts.Theme == nil {
		return
	}
	theme := v.opts.Theme()
	if theme.Colors == nil || theme == v.told.theme {
		return
	}
	v.told.theme = theme
	v.send(processThemeMessage{
		Type: "theme", EditorFont: theme.EditorFont, InterfaceFont: theme.InterfaceFont,
		Theme: processThemeColors{
			Name: theme.Colors.Name, Dark: theme.Colors.Dark, Colors: theme.Colors.Colors,
			Origins: theme.Colors.Origins, Tokens: theme.Colors.Tokens, Semantic: theme.Colors.Semantic,
		},
	})
}

// SetVisible tells the plugin when its window goes out of sight and when it comes back. A window
// is in sight as it opens.
func (v *Process) SetVisible(visible bool) {
	if v.view == nil || !v.told.configured || v.told.hidden != visible {
		return
	}
	v.told.hidden = !visible
	v.send(processVisibilityMessage{Type: "visibility", Visible: visible})
}

// OpenFind asks the plugin's view to open its find (or find-and-replace) bar.
func (v *Process) OpenFind(replace bool) {
	if v == nil || v.view == nil || !v.told.configured {
		return
	}
	v.send(processFindMessage{Type: "find", Replace: replace})
}

func (v *Process) send(message any) {
	data, err := json.Marshal(message)
	if err != nil {
		v.opts.Failed(err)
		return
	}
	v.view.Send(data)
}

// Focus gives the plugin the keyboard with the next paint.
func (v *Process) Focus() {
	if v.view != nil {
		v.view.Focus()
	}
}

// message declares the text drawn in place of the picture, with a button labeled action that opens
// the view again. There is no button when action is empty.
func (v *Process) message(p Palette, text, action string) {
	ui.Column().Fill().Center().Gap(10).Pad(24).Children(func() {
		ui.Paragraph(text, 6).TextCenter().Color(p.TextSecondary)
		if action != "" && ui.Button(action).Outline().Clicked() {
			ui.After(func() {
				v.open(nil)
				v.opts.Wake()
			})
		}
	})
}

// ProcessReason is why a view could not open: the plugin's own words when its function gave any.
func ProcessReason(err error) string {
	var function *pluginservice.FunctionError
	if errors.As(err, &function) && strings.TrimSpace(function.Message) != "" {
		return strings.TrimSpace(function.Message)
	}
	return err.Error()
}

// Title is the title the plugin gave its window; empty while it shows none.
func (v *Process) Title() string {
	if v.view == nil {
		return ""
	}
	return v.view.Title()
}

// RequestClose asks the plugin to close its window, which may have it ask the user first, and
// reports whether it did. Nobody can be asked while no view is open or the plugin leaves input
// unanswered.
func (v *Process) RequestClose() bool {
	if v.view == nil || v.view.Ended() || v.stalled(v.view) {
		return false
	}
	v.view.RequestClose()
	return true
}

// Shortcut offers a chord to the plugin while it has the keyboard, and reports whether it took it.
// The window's own shortcuts come after it.
func (v *Process) Shortcut(event gfx.KeyEvent) bool { return v.view != nil && v.view.Shortcut(event) }

// Drop offers files dragged over the window, and reports whether the plugin takes them.
func (v *Process) Drop(event gfx.FileDropEvent) bool { return v.view != nil && v.view.Drop(event) }

// Access offers a request of assistive technology, and reports whether it named one of the
// plugin's controls.
func (v *Process) Access(request app.AccessRequest) bool {
	return v.view != nil && v.view.Access(request)
}
