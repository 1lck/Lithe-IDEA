package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// drawPushRejectedDialog declares the question before updating a branch whose push was
// rejected: the strategies Core offers, the preselected one as the primary button, and what
// happens to local changes and to commits another repository records.
func (a *App) drawPushRejectedDialog(p *project) {
	s := &p.log.sync.pushUpdate
	busy := a.pushUpdating(p, s.push)
	lang := a.language()
	size := a.theme.Metrics.FontSizeS
	prompt := i18n.SharedFormat(lang, "desktop.pushUpdate.prompt", map[string]string{"branch": s.push.branch, "upstream": s.push.upstream})
	var body func()
	if s.plan.AutoStash || len(s.plan.Strategies) == 1 {
		body = func() {
			ui.Column().FillWidth().Gap(6).Children(func() {
				if s.plan.AutoStash {
					ui.Paragraph(i18n.Shared(lang, "desktop.pushUpdate.autoStash"), 3).FontSize(size).Color(a.colors.Warning)
				}
				if len(s.plan.Strategies) == 1 {
					ui.Paragraph(i18n.Shared(lang, "desktop.pushUpdate.mergeOnly"), 3).FontSize(size).Color(a.colors.Subtle)
				}
			})
		}
	}
	a.syncDialogOf(p, i18n.Shared(lang, "desktop.pushUpdate.title"), prompt, body, func() {
		if ui.Button(a.text.Branch.Cancel).Outline().Clicked() {
			ui.After(func() { p.log.sync.closeDialog() })
		}
		for _, strategy := range s.plan.Strategies {
			label := i18n.Shared(lang, "desktop.pushUpdate.merge")
			if strategy == core.GitPullRebase {
				label = i18n.Shared(lang, "desktop.pushUpdate.rebase")
			}
			ui.Key(string(strategy))
			button := ui.Button(label)
			if strategy != s.plan.DefaultStrategy {
				button = button.Outline()
			} else {
				button = button.Primary()
			}
			if button.Disabled(busy).Clicked() && !busy {
				ui.After(func() { a.confirmPushUpdate(p, strategy) })
			}
		}
	})
}
