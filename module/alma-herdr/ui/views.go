package ui

import (
	"path/filepath"
	"slices"
	"strings"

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
	a.wake()
}

// ChatTitle names what the chat shows.
func (a *App) ChatTitle() string {
	if sess, ok := a.activeSession(); ok {
		return sess.DisplayTitle()
	}
	return a.opts.Title
}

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

// ChatConfig is a window of the editor that shows the chat in area.
func (a *App) ChatConfig(area Area) app.Config {
	return a.window(app.Config{Title: a.ChatTitle()}, true, within(area, a.chatView))
}

// HistoryConfig is a window of the editor that shows the conversations in area.
func (a *App) HistoryConfig(area Area) app.Config {
	return a.window(app.Config{Title: a.opts.Title}, false, within(area, func(float32) { a.historyView() }))
}

// within lays view out in area of the page.
func within(area Area, view func(width float32)) func() {
	return func() {
		page, r := ui.PageBounds(), area()
		ui.Column().
			Fill().
			PadSides(r.Y, page.Width-r.X-r.Width, page.Height-r.Y-r.Height, r.X).
			Children(func() { view(r.Width) })
	}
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
	if chat {
		base.OnKey, base.OnScroll = a.handleGlobalKey, a.handleGlobalScroll
	}
	page := ui.NewPage(ui.PageConfig{View: view, Theme: &a.vivaTheme, Invalidator: wakes})
	cfg := desktop.Configure(page, base)
	if !chat {
		return cfg
	}
	a.chatPage = page
	cfg.TextInput = a.composerInput(cfg.TextInput)
	pageOnKey := cfg.OnKey
	cfg.OnKey = func(ev gfx.KeyEvent) gfx.EventResult {
		if sess, ps, ok := a.openPrompt(); ok && ps.prompt.editingIndex < 0 && strings.TrimSpace(ps.draft) == "" {
			if res := a.handlePromptKey(sess, ps, ev); res.Handled {
				return res
			}
		}
		if pageOnKey != nil {
			return pageOnKey(ev)
		}
		return gfx.EventResult{}
	}
	return cfg
}

// openPrompt is the dialog the chat shows, if it does.
func (a *App) openPrompt() (core.Session, *paneState, bool) {
	sess, ok := a.activeSession()
	if !ok || sess.PendingPrompt == nil || a.viewMode != ViewChat {
		return core.Session{}, nil, false
	}
	return sess, a.pane(sess.ID), true
}

// handleGlobalKey answers the completion popup or dialog with a key that no field took.
func (a *App) handleGlobalKey(ev gfx.KeyEvent) gfx.EventResult {
	if a.viewMode == ViewChat {
		if sess, ok := a.activeSession(); ok {
			if res := a.handleCompletionKey(sess, a.pane(sess.ID), ev); res.Handled {
				return res
			}
		}
	}
	if sess, ps, ok := a.openPrompt(); ok {
		return a.handlePromptKey(sess, ps, ev)
	}
	return gfx.EventResult{}
}

// chatView declares the chat: its header, and the messages or the terminal.
func (a *App) chatView(width float32) {
	p := a.palette
	a.chatWidth = width
	sess, ok := a.activeSession()
	if ok && sess.Unread {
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
		case a.viewMode == ViewTerminal:
			a.renderTerminalView(p, sess)
		default:
			a.renderChatPane(p, sess)
		}
	})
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
