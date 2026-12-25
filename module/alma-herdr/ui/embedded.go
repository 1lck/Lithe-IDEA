package ui

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"alma-herdr/i18n"
)

// Embed binds to the existing workbench page without creating another window.
func (a *App) Embed(page *ui.Page, wake *app.Invalidator) {
	a.chatPage = page
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wakes = []*app.Invalidator{wake}
}

// HistoryTitle names the list of conversations.
func HistoryTitle() string { return i18n.T("lithe.history.title", "Alma · History") }

func (a *App) HistoryBody() { a.historyView() }

func (a *App) ConversationBody(width float32) {
	a.fieldID = gfx.ID{}
	a.chatView(width)
}

func (a *App) OwnsComposer(id gfx.ID) bool { return !id.IsZero() && a.fieldID == id }

func (a *App) ComposerInput(page app.TextInputProvider) app.TextInputProvider {
	return a.composerInput(page)
}

func (a *App) Scroll(ev gfx.ScrollEvent) gfx.EventResult { return a.handleGlobalScroll(ev) }

// Key takes the keys of the message box that are not typing, and those of the
// dialog. The other parts of the window keep theirs. The window asks it before
// its page, and for its shortcuts too: that is how Command+Enter arrives.
func (a *App) Key(ev gfx.KeyEvent) gfx.EventResult {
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
	if a.OwnsComposer(ev.Target) {
		return a.composerKey(sess, ps, ev)
	}
	if ev.Target.IsZero() && sess.PendingPrompt != nil && ev.Modifiers == 0 {
		return a.handlePromptKey(sess, ps, ev)
	}
	return gfx.EventResult{}
}
