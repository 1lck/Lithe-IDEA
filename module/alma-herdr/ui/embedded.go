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
