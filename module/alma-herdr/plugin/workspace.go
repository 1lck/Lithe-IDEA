package plugin

import (
	"context"
	"sync/atomic"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/remote"

	"alma-herdr/core"
	"alma-herdr/i18n"
	"alma-herdr/runtime"
	"alma-herdr/ui"
)

const (
	// titleBar is the height of the title bar of Lithe's window, which a picture
	// opened large leaves alone.
	titleBar = 40
	// hideButton is what Lithe's button over the header of a tool window takes.
	hideButton = 40
	// tabTitle is how long the title of a tab may be, in bytes.
	tabTitle = 256
)

// workspace is a folder open in Lithe, with one chat and one list of conversations
// that outlive the windows they show in. It belongs to the windows' thread.
type workspace struct {
	p    *plugin
	at   place
	live *runtime.LiveBackend
	view *ui.App
	end  context.CancelFunc
	ctx  context.Context

	state state
	err   error // of the last start

	history, chat *window // nil while there is none

	settling atomic.Bool // settle is queued
	unwatch  func()
	// told is what Lithe has of the workspace, telling that it is being told more.
	told    signs
	telling bool
	output  string // the channel that keeps the process, "" for none
}

type state uint8

const (
	idle state = iota
	starting
	started
	failed
)

// signs are what Lithe knows of a workspace beside its windows.
type signs struct {
	badge bool // a conversation waits for the user, who does not see the list
	hold  bool // the process has to stay although it has no window
}

func (p *plugin) newWorkspace(at place) *workspace {
	cfg := p.live
	cfg.Project = at.folder
	w := &workspace{p: p, at: at, live: runtime.New(cfg)}
	w.ctx, w.end = context.WithCancel(context.Background())
	w.view = ui.New(ui.Options{
		Host: w, Backend: w.live, Workspace: at.folder, DataDir: p.state, Title: "Alma",
		Window: w.stage, HeaderRoom: hideButton, Notice: w.notice,
	})
	w.view.SetPalette(p.look.palette())
	w.unwatch = w.live.Subscribe(func(core.SnapshotEvent) { w.changed() })
	return w
}

// start reads the conversations, once Lithe's user trusts the folder.
func (w *workspace) start() {
	if !w.at.trusted || w.state == starting || w.state == started {
		w.view.Refresh()
		return
	}
	w.state = starting
	w.view.Refresh()
	go func() {
		err := w.live.Start(w.ctx)
		w.p.guest.Post(func() {
			w.state, w.err = started, err
			if err != nil {
				w.state = failed
				w.p.failed("start", err)
			}
			w.view.Refresh()
			w.settle()
		})
	}()
}

// close ends the views; what it returns ends the CLIs.
func (w *workspace) close() func() {
	w.unwatch()
	w.end()
	w.view.Close()
	return func() { _ = w.live.Close() }
}

func (w *workspace) closeWindows() {
	for _, c := range []*window{w.history, w.chat} {
		if c != nil {
			c.shown.Close()
		}
	}
}

// notice says why there are no conversations to show.
func (w *workspace) notice() *ui.Notice {
	switch {
	case !w.at.trusted:
		return &ui.Notice{
			Text:   i18n.T("lithe.notice.untrusted", "Alma runs coding agents in this folder. Trust the workspace to go on."),
			Action: i18n.T("lithe.notice.trust", "Trust Workspace…"), Do: w.askTrust,
		}
	case w.state == started:
		return nil
	case w.state == failed:
		return &ui.Notice{
			Text:   i18n.T("lithe.notice.failed", "The conversations could not be read: {{reason}}", "reason", w.err.Error()),
			Action: i18n.T("common.retry", "Retry"), Do: w.start,
		}
	}
	return &ui.Notice{Busy: true, Text: i18n.T("lithe.notice.starting", "Reading the conversations…")}
}

// ask calls Lithe, which may take its time, and records what it refuses.
func (w *workspace) ask(what string, call func() error) {
	go func() { w.p.failed(what, call()) }()
}

// askTrust has Lithe ask its user. contextsChanged follows the answer.
func (w *workspace) askTrust() {
	at := w.at.reference
	w.ask("trust", func() error {
		_, err := w.p.host.Workspace().RequestTrust(at)
		return err
	})
}

// ShowChat asks Lithe for the window of the chat. Its connection then brings the
// chat there; one that is there already comes to the front.
func (w *workspace) ShowChat(at ui.Place) {
	reference, title := w.at.reference, w.view.ChatTitle()
	w.ask("show", func() error {
		if at == ui.PlaceSidebar {
			return w.p.host.Window().ShowView(ChatWindow, &reference)
		}
		_, err := w.p.host.Editor().OpenView(reference, map[string]any{"viewID": ChatWindow, "title": short(title)})
		return err
	})
}

// short is title as long as Lithe takes it.
func short(title string) string {
	if len(title) <= tabTitle {
		return title
	}
	end := tabTitle
	for !utf8.RuneStart(title[end]) {
		end--
	}
	return title[:end]
}

// stage is what a picture opened large covers: Lithe's window below its title bar.
func (w *workspace) stage() gfx.Rect {
	if w.chat == nil {
		return gfx.Rect{}
	}
	size := w.chat.shown.Size()
	top := min(w.chat.shown.Region().Y, titleBar)
	return gfx.Rect{Y: top, Width: size.Width, Height: size.Height - top}
}

// show opens a window Lithe connected. The chat leaves the place it was in.
func (w *workspace) show(application *app.Application, shown *remote.Window, chat, tab bool) error {
	c := &window{of: w, shown: shown, visible: true}
	shown.OnMessage(c.hear)
	config := w.view.HistoryConfig(shown.Region)
	if chat {
		config = w.view.ChatConfig(shown.Region)
	}
	if _, err := application.OpenWindow(c.config(config, chat), nil); err != nil {
		return err
	}
	if !chat {
		w.history = c
		w.settle()
		return nil
	}
	before, was := w.chat, w.view.Place()
	at := ui.PlaceSidebar
	if tab {
		at = ui.PlaceEditor
	}
	w.chat = c
	w.view.ChatAt(at)
	w.view.ChatInSight(true)
	// A window in the same place is one Lithe has closed itself, such as to change
	// its language.
	if before != nil && was != at {
		before.shown.Close()
	}
	w.settle()
	return nil
}

// changed settles soon. Any goroutine may call it.
func (w *workspace) changed() {
	if w.settling.CompareAndSwap(false, true) {
		w.p.guest.Post(func() {
			w.settling.Store(false)
			w.settle()
		})
	}
}

// settle tells Lithe what it does not know yet.
func (w *workspace) settle() {
	if w.telling || w.ctx.Err() != nil {
		return
	}
	var now signs
	if w.state == started {
		now.badge = (w.history == nil || !w.history.visible) && w.view.Waiting()
		now.hold = w.history == nil && w.chat == nil && w.live.Busy()
	}
	if now == w.told {
		return
	}
	w.telling = true
	told, at, output := w.told, w.at.reference, w.output
	go func() {
		if now.badge != told.badge {
			_, err := w.p.host.Window().SetViewBadge(at, map[string]any{"viewID": HistoryWindow, "target": "toolWindow", "visible": now.badge})
			w.p.failed("badge", err)
		}
		if now.hold != told.hold {
			var err error
			output, err = w.p.hold(at, output, now.hold)
			w.p.failed("hold", err)
		}
		w.p.guest.Post(func() {
			w.told, w.output, w.telling = now, output, false
			w.settle()
		})
	}()
}
