package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

// Only a development build supplies a conversation provider. The page belongs
// to the project, never to either of the two places where it can be shown.
const (
	historySlot      = "conversation-history"
	conversationSlot = "conversation-page"
)

type conversationPage interface {
	beginFrame()
	draw(string)
	owns(gfx.ID) bool
	input(app.TextInputProvider) app.TextInputProvider
	key(gfx.KeyEvent) gfx.EventResult
	scroll(gfx.ScrollEvent) gfx.EventResult
	// covers says that the page shows something over the whole window, which has
	// the wheel before any scroll area under it.
	covers() bool
	close()
}

var newConversation func(*App, *project) conversationPage

func (a *App) activeConversation() conversationPage {
	if p := a.project; p != nil && !p.safeMode() && p.remote == nil && !p.standalone {
		return p.conversation
	}
	return nil
}

func (a *App) drawConversation(p *project, slot string) {
	if newConversation == nil || p == nil || p != a.project || p.remote != nil || p.standalone {
		return
	}
	if p.safeMode() {
		a.safeModePanel(p, i18n.Shared(a.language(), "desktop.trust.launchSafeMode"))
		return
	}
	if p.conversation == nil {
		p.conversation = newConversation(a, p)
	}
	p.conversation.draw(slot)
}
