package ui

import (
	"path/filepath"
	"slices"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"

	"alma-herdr/core"
	"alma-herdr/theme"
)

// Place is where the chat shows. There is one chat, so it is in one place at a
// time: moving it takes it away from where it was.
type Place uint8

const (
	PlaceEditor  Place = iota // a page among the editor's tabs
	PlaceSidebar              // a panel beside the editor
)

// Host is the editor around the views.
type Host interface {
	// ShowChat brings the chat to the front at place, and takes it away from the
	// other place if it was there.
	ShowChat(place Place)
}

// Area is the part of a window that a view may lay itself out in.
type Area func() gfx.Rect

// narrowBelow is the width under which the chat leaves out what it can.
const narrowBelow float32 = 560

func (a *App) narrow() bool { return a.chatWidth < narrowBelow }

// Place is where the chat is, or was when it was last open.
func (a *App) Place() Place { return a.place }

// ChatAt records that the chat now shows at place.
func (a *App) ChatAt(place Place) {
	a.place = place
	a.prefs.setPlace(place)
	a.wake()
}

// ChatInSight records whether the user can see the window with the chat. What
// arrives while it is out of sight stays unread.
func (a *App) ChatInSight(yes bool) {
	a.chatAway = !yes
	a.wake()
}

// ChatTitle names what the chat shows.
func (a *App) ChatTitle() string {
	// The title is requested even while the view shows a notice. Choosing
	// from a partial list would pin the first session before discovery ends.
	if a.notice() != nil {
		return a.opts.Title
	}
	if sess, ok := a.activeSession(); ok {
		return sess.DisplayTitle()
	}
	return a.opts.Title
}

// Waiting reports whether a conversation in the list waits for the user.
func (a *App) Waiting() bool {
	now := time.Now()
	return slices.ContainsFunc(a.listedSessions(), func(s core.Session) bool {
		return s.NeedsAttention() && a.prefs.putOffUntil(prefsKey(s), now).IsZero()
	})
}

// Refresh paints the views again, such as for another Notice.
func (a *App) Refresh() { a.wake() }

// openSession shows a conversation in the chat, wherever that is.
func (a *App) openSession(id string) {
	a.SelectSession(id)
	a.host.ShowChat(a.place)
}

// moveChat puts the chat in the other place. The draft, the scroll position and
// the running CLI are not part of the place, so they stay as they are.
func (a *App) moveChat() {
	if a.place == PlaceEditor {
		a.host.ShowChat(PlaceSidebar)
	} else {
		a.host.ShowChat(PlaceEditor)
	}
}

// Config is the app's own window, for running without an editor.
func (a *App) Config() app.Config {
	return a.window(app.Config{
		Title: a.opts.Title, Width: a.opts.Width, Height: a.opts.Height, MinWidth: 840, MinHeight: 560,
	}, true, a.shell.view)
}

// ChatConfig is a window of the editor that shows the chat in area, and takes it
// from the window that had it.
func (a *App) ChatConfig(area Area) app.Config {
	return a.window(app.Config{Title: a.ChatTitle()}, true, a.within(area, a.chatView))
}

// HistoryConfig is a window of the editor that shows the conversations in area.
func (a *App) HistoryConfig(area Area) app.Config {
	return a.window(app.Config{Title: a.opts.Title}, false, a.within(area, func(float32) { a.historyView() }))
}

// within lays view out in area of the page.
func (a *App) within(area Area, view func(width float32)) func() {
	return func() {
		page, r := ui.PageBounds(), area()
		ui.Column().
			Fill().
			PadSides(r.Y, page.Width-r.X-r.Width, page.Height-r.Y-r.Height, r.X).
			Children(func() {
				if n := a.notice(); n != nil {
					a.settle()
					n.view(a.palette)
					return
				}
				view(r.Width)
			})
	}
}

// Notice is what the views say while they have no conversations to show.
type Notice struct {
	Busy   bool // this is over by itself
	Text   string
	Action string // of a button that calls Do; "" for none
	Do     func()
}

func (a *App) notice() *Notice {
	if a.opts.Notice == nil {
		return nil
	}
	return a.opts.Notice()
}

func (n *Notice) view(p theme.Palette) {
	ui.Column().Fill().Center().Gap(12).Pad(20).Background(p.Canvas).Children(func() {
		if n.Busy {
			ui.Spinner().Size(16, 16).Color(p.MutedForeground)
		}
		ui.Paragraph(n.Text, 8).FontSize(theme.FontBody).Color(p.MutedForeground).TextCenter()
		if n.Action == "" {
			return
		}
		b := ui.ButtonBase(n.Action).Height(28).PadX(12).Center().Radius(theme.RadiusControl).Border(1, p.Border).Hover(ui.Look{}.Background(p.Hover)).Shrink(0)
		b.Children(func() { ui.Text(n.Action).FontSize(theme.FontControl).Weight(gfx.WeightMedium).Color(p.Foreground) })
		if b.Clicked() {
			ui.After(n.Do)
		}
	})
}

// window is a window with view in it. chat says that the chat may be in it, which
// then gets the keys, the wheel and the typing.
func (a *App) window(base app.Config, chat bool, view func()) app.Config {
	wakes := new(app.Invalidator)
	a.mu.Lock()
	a.wakes = append(a.wakes, wakes)
	a.mu.Unlock()
	base.Invalidator = wakes
	base.OnClosed = func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.wakes = slices.DeleteFunc(a.wakes, func(w *app.Invalidator) bool { return w == wakes })
	}
	if !chat {
		return desktop.Configure(ui.NewPage(ui.PageConfig{View: view, Theme: &a.vivaTheme, Invalidator: wakes}), base)
	}
	var page *ui.Page
	// The chat moves to the window opened last; the one it left has nothing in it
	// until it closes.
	has := func() bool { return a.chatPage == page && a.notice() == nil }
	base.OnScroll = func(ev gfx.ScrollEvent) gfx.EventResult {
		if !has() {
			return gfx.EventResult{}
		}
		return a.handleGlobalScroll(ev)
	}
	page = ui.NewPage(ui.PageConfig{Theme: &a.vivaTheme, Invalidator: wakes, View: func() {
		if a.chatPage == page {
			view()
		}
	}})
	a.chatPage, a.fieldID = page, gfx.ID{}
	cfg := desktop.Configure(page, base)
	cfg.TextInput = a.composerInput(cfg.TextInput)
	first := func(next func(gfx.KeyEvent) gfx.EventResult) func(gfx.KeyEvent) gfx.EventResult {
		return func(ev gfx.KeyEvent) gfx.EventResult {
			if has() {
				if res := a.key(ev); res.Handled {
					return res
				}
			}
			if next == nil {
				return gfx.EventResult{}
			}
			return next(ev)
		}
	}
	cfg.OnKey, cfg.OnShortcut = first(cfg.OnKey), first(cfg.OnShortcut)
	scroll := cfg.OnScroll
	cfg.OnScroll = func(ev gfx.ScrollEvent) gfx.EventResult {
		if has() && a.Viewing() {
			return a.handleGlobalScroll(ev)
		}
		return scroll(ev)
	}
	return cfg
}

// key takes the keys of the message box that are not typing, and those of the
// dialog. The other parts of the window keep theirs. The window asks it before
// its page, and for its shortcuts too: that is how Command+Enter arrives.
func (a *App) key(ev gfx.KeyEvent) gfx.EventResult {
	if a.viewer != nil && !ev.Release {
		return a.viewerKey(ev)
	}
	if ev.Release || a.viewMode != ViewChat {
		return gfx.EventResult{}
	}
	sess, ok := a.activeSession()
	if !ok {
		return gfx.EventResult{}
	}
	ps := a.pane(sess.ID)
	if a.ownsComposer(ev.Target) {
		return a.composerKey(sess, ps, ev)
	}
	if ev.Target.IsZero() && sess.PendingPrompt != nil && ev.Modifiers == 0 {
		return a.handlePromptKey(sess, ps, ev)
	}
	return gfx.EventResult{}
}

func (a *App) ownsComposer(id gfx.ID) bool { return !id.IsZero() && a.fieldID == id }

// chatView declares the chat: its header, and the messages or the terminal.
func (a *App) chatView(width float32) {
	a.settle()
	p := a.palette
	a.chatWidth = width
	sess, ok := a.activeSession()
	if ok {
		a.prefs.setLastOpen(a.opts.Workspace, prefsKey(sess))
	}
	if ok && sess.Unread && !a.chatAway {
		if m, ok := a.backend.(interface{ MarkRead(string) }); ok {
			m.MarkRead(sess.ID)
		}
		sess.Unread = false
	}
	ui.Column().FillWidth().Grow(1).MinHeight(0).Background(p.Canvas).Clip().Children(func() {
		a.renderHeader(p, sess, ok)
		ui.Container().FillWidth().Height(1).Background(p.LineSoft).Shrink(0)
		switch {
		case !ok:
			a.renderEmptyMain(p)
		case a.viewMode == ViewTerminal && !sess.Archived:
			a.renderTerminalView(p, sess)
		default:
			a.renderChatPane(p, sess)
		}
	})
	a.renderViewer(p)
}

// workspaceAdder is a backend that can list a folder before it has conversations.
type workspaceAdder interface {
	AddWorkspace(folder string) (id string)
}

// selectWorkspaceFolder lists the conversations of folder.
func (a *App) selectWorkspaceFolder(folder string) {
	if folder == "" {
		return
	}
	if b, ok := a.backend.(workspaceAdder); ok {
		a.selectedWorkspace = b.AddWorkspace(folder)
		return
	}
	for _, ws := range a.backend.Workspaces() {
		if filepath.Clean(ws.Folder) == filepath.Clean(folder) {
			a.selectedWorkspace = ws.ID
		}
	}
}

// listedSessions are the sessions of the selected workspace.
func (a *App) listedSessions() []core.Session {
	return slices.DeleteFunc(slices.Clone(a.backend.Sessions()), func(s core.Session) bool {
		return a.selectedWorkspace != "" && s.WorkspaceID != a.selectedWorkspace
	})
}

func hairline(p theme.Palette) {
	ui.Container().Width(1).FillHeight().Background(p.SidebarBorder).Shrink(0)
}
