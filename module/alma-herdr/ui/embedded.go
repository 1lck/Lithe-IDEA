package ui

import (
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// Embed binds to the existing workbench page without creating another window.
func (a *App) Embed(page *ui.Page, wake *app.Invalidator) {
	a.chatPage = page
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wakes = []*app.Invalidator{wake}
}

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

// Key handles keyboard navigation for the active @ / completion popup or
// pending prompt without stealing keys from other IDE panes.
func (a *App) Key(ev gfx.KeyEvent) gfx.EventResult {
	if ev.Release || a.viewMode != ViewChat {
		return gfx.EventResult{}
	}
	sess, ok := a.activeSession()
	if !ok {
		return gfx.EventResult{}
	}
	ps := a.pane(sess.ID)
	inComposer := a.OwnsComposer(ev.Target)
	if inComposer {
		if res := a.handleCompletionKey(sess, ps, ev); res.Handled {
			return res
		}
		if ps.draft != "" {
			return gfx.EventResult{}
		}
		if ev.Key == gfx.KeyEnter && sess.PendingPrompt != nil &&
			!(ps.prompt.promptSig == promptSignature(sess.PendingPrompt) && (ps.prompt.moved || folderChoice(sess.PendingPrompt))) {
			return gfx.EventResult{}
		}
		return a.handlePromptKey(sess, ps, ev)
	}
	if ev.Target.IsZero() && sess.PendingPrompt != nil {
		return a.handlePromptKey(sess, ps, ev)
	}
	return gfx.EventResult{}
}
