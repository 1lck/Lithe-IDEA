package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// drawPushRejectedDialog declares the question before updating a branch whose push was
// rejected: the strategies Core offers, the preselected one as the primary button, and what
// happens to local changes and to commits another repository records.
func (a *App) drawPushRejectedDialog(c ui.C, p *project) {
	s := &p.log.sync.pushUpdate
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	prompt := i18n.SharedFormat(lang, "desktop.pushUpdate.prompt", map[string]string{"branch": s.push.branch, "upstream": s.push.upstream})
	var body func()
	if s.plan.AutoStash || len(s.plan.Strategies) == 1 {
		body = func() {
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				if s.plan.AutoStash {
					ui.Paragraph(c, i18n.Shared(lang, "desktop.pushUpdate.autoStash"), 3).FontSize(size).Color(a.colors.Warning)
				}
				if len(s.plan.Strategies) == 1 {
					ui.Paragraph(c, i18n.Shared(lang, "desktop.pushUpdate.mergeOnly"), 3).FontSize(size).Color(a.colors.Subtle)
				}
			})
		}
	}
	a.syncDialogOf(c, p, i18n.Shared(lang, "desktop.pushUpdate.title"), prompt, body, func() {
		if ui.Button(c, a.text.Branch.Cancel).Outline().Clicked() {
			c.After(func() { p.log.sync.dialog = syncDialogNone })
		}
		for _, strategy := range s.plan.Strategies {
			label := i18n.Shared(lang, "desktop.pushUpdate.merge")
			if strategy == core.GitPullRebase {
				label = i18n.Shared(lang, "desktop.pushUpdate.rebase")
			}
			button := ui.Button(c.Key(string(strategy)), label)
			if strategy != s.plan.DefaultStrategy {
				button = button.Outline()
			}
			if button.Clicked() {
				c.After(func() { a.confirmPushUpdate(p, strategy) })
			}
		}
	})
}
