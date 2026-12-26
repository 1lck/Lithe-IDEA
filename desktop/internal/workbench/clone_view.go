package workbench

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// cloneView declares the Clone Repository dialog while it is open.
func (a *App) cloneView() {
	cl := &a.clone
	if !cl.open {
		return
	}
	language := a.language()
	sourceLabel := i18n.Shared(language, "desktop.clone.source")
	parentLabel := i18n.Shared(language, "desktop.clone.parent")
	nameLabel := i18n.Shared(language, "desktop.clone.name")
	open := true
	submitted, cancelled, confirmed := false, false, false
	closed := ui.Modal(&open, i18n.Shared(language, "desktop.clone.title"), ui.ModalSpec{Width: 570, NoClose: cl.cancelling}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Text(sourceLabel)
			if ui.TextField(&cl.source, sourceLabel, i18n.Shared(language, "desktop.clone.sourcePlaceholder")).FillWidth().Disabled(cl.busy).Submitted() {
				submitted = true
			}
			ui.Text(parentLabel)
			ui.Row().FillWidth().Gap(8).Children(func() {
				ui.TextField(&cl.parent, parentLabel, "").Grow(1).Disabled(cl.busy)
				if ui.Button(i18n.Shared(language, "desktop.clone.choose")).Outline().Disabled(cl.busy).Clicked() && !cl.busy {
					ui.After(a.chooseCloneParent)
				}
			})
			ui.Text(nameLabel)
			if ui.TextField(&cl.name, nameLabel, i18n.Shared(language, "desktop.clone.namePlaceholder")).FillWidth().Disabled(cl.busy).Submitted() {
				submitted = true
			}
			if cl.err != "" {
				ui.Paragraph(cl.err, 3).Color(a.theme.Danger)
			}
		})
	}, func() {
		cancelled = ui.Button(i18n.Shared(language, "desktop.clone.cancel")).Outline().Disabled(cl.cancelling).Clicked()
		label := i18n.Shared(language, "desktop.clone.submit")
		if cl.busy {
			label = i18n.Shared(language, "desktop.clone.busy")
		}
		confirmed = ui.Button(label).Primary().Disabled(cl.busy || strings.TrimSpace(cl.source.Text()) == "" || cl.parent.Text() == "" || cl.name.Text() == "").Clicked()
	})
	switch {
	case (closed || cancelled) && !cl.cancelling:
		// Escape, the scrim and the close button end the dialog like Cancel: a
		// running clone is asked to stop first.
		ui.After(a.cancelClone)
	case (confirmed || submitted) && !cl.busy:
		ui.After(a.submitClone)
	}
}
