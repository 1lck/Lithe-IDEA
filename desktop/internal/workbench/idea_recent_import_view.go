package workbench

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// ideaRecentImportView declares the dialog that lists the IDEA installations found and
// how many projects each contributes. It is drawn over the welcome page and the
// workbench alike, like the earlier-Lithe import dialog.
func (a *App) ideaRecentImportView(c ui.C) {
	s := &a.ideaRecentImport
	if !s.open {
		return
	}
	language := a.language()
	confirmed, cancelled := false, false
	spec := ui.ModalSpec{Description: i18n.Shared(language, "desktop.ideaRecentImport.description"), Width: 480}
	closed := ui.Modal(c, &s.open, i18n.Shared(language, "desktop.ideaRecentImport.title"), spec, func() {
		ui.Column(c.Part("idea-recent-import")).FillWidth().Gap(6).Children(func() {
			for _, source := range s.found.Sources {
				ui.Row(c).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(c, source.Name).Grow(1).Shrink(1).MinWidth(0).Ellipsis()
					ui.Text(c, i18n.SharedFormat(language, "desktop.ideaRecentImport.sourceCount", map[string]string{"count": strconv.Itoa(len(source.Recent))})).
						FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
				})
			}
			if skipped := s.found.Skipped(); skipped > 0 {
				ui.Paragraph(c, i18n.SharedFormat(language, "desktop.ideaRecentImport.skipped", map[string]string{"count": strconv.Itoa(skipped)}), 3).
					FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			}
		})
	}, func() {
		cancelled = ui.Button(c, i18n.Shared(language, "desktop.git.cancel")).Outline().Clicked()
		confirmed = ui.Button(c, i18n.Shared(language, "desktop.ideaRecentImport.confirm")).AutoFocus().Clicked()
	})
	switch {
	case confirmed:
		c.After(a.applyIdeaRecentImport)
	case closed || cancelled:
		s.open = false
	}
}
