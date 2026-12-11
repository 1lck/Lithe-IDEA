package aiwindow

import (
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/agents"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// The metrics of the skill dialogs.
const (
	// skillEditorWidth is the width of the editor of a skill's SKILL.md, wider than the other
	// dialogs for lines of instructions.
	skillEditorWidth = 680
	// skillEditorHeight is the height of the editor's text.
	skillEditorHeight = 340
	// skillFilesShown is how many of a skill's other files the editor lists before it counts the
	// rest.
	skillFilesShown = 6
)

// skillsActions are the buttons over the skills: make a new skill, copy one in from a folder,
// and, when some skill came from a folder, check the folders again.
func (w *window) skillsActions(c ui.C) {
	l := &w.model.library
	if sourcesKey(l.view.Skills) != "" {
		label := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.checkSources")
		if l.sources.checking {
			label = i18n.Shared(w.lang, "desktop.aiWindow.library.skills.checkingSources")
		}
		if w.textButton(c.Part("checkSources"), label, icons.RefreshCw, buttonGhost, l.sources.checking) {
			c.After(w.model.recheckSkillSources)
		}
	}
	if w.textButton(c.Part("import"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.import"), icons.FolderInput, buttonAction, l.busy(skillsBusy)) {
		c.After(w.model.chooseSkill)
	}
	if w.textButton(c.Part("new"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.new"), icons.Plus, buttonAction, l.busy(skillsBusy)) {
		c.After(w.model.openNewSkill)
	}
}

// skillSourceTags are the tags of a skill copied from a folder: that it was, with the folder on
// hover, and what the check of the folder found.
func (w *window) skillSourceTags(c ui.C, skill agents.LibrarySkill) {
	if skill.Source == nil {
		return
	}
	l := &w.model.library
	path := w.homeText(skill.Source.Path)
	folder := c.Part("folder")
	w.rowTag(folder, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.fromFolder"), tagFaint).Hit(ui.ID(folder), path).Tooltip(path)
	check, ok := l.sources.checked[skill.Name]
	if !ok {
		return
	}
	switch check.State {
	case agents.SkillSourceChanged:
		w.rowTag(c.Part("state"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.sourceChanged"), tagWarn)
	case agents.SkillSourceUnavailable:
		tip, state := w.failureText(check.Reason), c.Part("state")
		w.rowTag(state, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.sourceUnavailable"), tagRed).Hit(ui.ID(state), tip).Tooltip(tip)
	}
	if check.Edited {
		w.rowTag(c.Part("edited"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.edited"), tagPlain)
	}
}

// newSkillDialog makes a library skill: its name, which is its folder's, its description and its
// instructions.
func (w *window) newSkillDialog(c ui.C) {
	p := &w.pal
	d := &w.model.library.newSkill
	open := true
	closed := ui.Modal(c, &open, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.newTitle"), ui.ModalSpec{Width: dialogWidth, NoClose: d.saving}, func() {
		ui.Column(c).FillWidth().Gap(12).Children(func() {
			nameLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.name")
			w.field(c, nameLabel, func() {
				ui.TextField(c.Part("name"), &d.name, nameLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.namePlaceholder")).Disabled(d.saving).FillWidth().Mono()
				ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.nameHint")).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			})
			descriptionLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.description")
			w.field(c, descriptionLabel, func() {
				ui.TextArea(c.Part("description"), &d.description, descriptionLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.descriptionPlaceholder")).Disabled(d.saving).FillWidth().Height(48).FontSize(12.5)
			})
			bodyLabel := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.body")
			w.field(c, bodyLabel, func() {
				ui.TextArea(c.Part("body"), &d.body, bodyLabel, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.bodyPlaceholder")).Disabled(d.saving).FillWidth().Height(160).FontSize(12.5)
			})
			if d.problem != "" {
				ui.Wrap(c, w.skillProblemText(d.problem)).FontSize(12).Color(p.red).LineHeight(17).FillWidth()
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.saving) {
			c.After(func() {
				if !d.saving {
					d.open = false
				}
			})
		}
		if w.textButton(c.Part("create"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.create"), gfx.Icon{}, buttonPrimary, d.saving) {
			c.After(w.model.createSkill)
		}
	})
	if closed && !d.saving {
		c.After(func() {
			if !d.saving {
				d.open = false
			}
		})
	}
}

// skillEditorDialog edits a library skill's SKILL.md whole, lists the skill's other files, which
// it leaves as they are, and says where a skill copied from a folder came from.
func (w *window) skillEditorDialog(c ui.C) {
	p := &w.pal
	m := w.model
	e := &m.library.skillEdit
	title := i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.editTitle", map[string]string{"name": e.name})
	open := true
	closed := ui.Modal(c, &open, title, ui.ModalSpec{Width: skillEditorWidth, NoClose: e.saving}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Wrap(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.editText")).FontSize(12).Color(p.muted).LineHeight(18).FillWidth()
			switch {
			case e.loading:
				ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.reading")).FontSize(12).Color(p.faint)
				return
			case e.err != "":
				w.errorBanner(c.Part("error"), e.err, m.readSkill)
				return
			}
			label := i18n.Shared(w.lang, "desktop.aiWindow.library.skills.file")
			ui.TextArea(c.Part("text"), &e.text, label, "").Disabled(e.saving).FillWidth().Height(skillEditorHeight).FontSize(12.5)
			if e.problem != "" {
				w.skillEditorProblem(c.Part("problem"), e.problem)
			}
			w.skillFiles(c.Part("files"), e.read)
			if source := w.skillSource(e.name); source != "" {
				ui.Wrap(c, source).FontSize(11.5).Color(p.faint).LineHeight(16).FillWidth()
			}
		})
	}, func() {
		if w.textButton(c.Part("cancel"), i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, e.saving) {
			c.After(m.closeSkill)
		}
		// A file changed since it was read is read again before a save; the edits stay in the field
		// until then, for the user to copy.
		stale := e.problem == "agentLibrary.revisionChanged"
		if w.textButton(c.Part("save"), i18n.Shared(w.lang, "desktop.aiWindow.save"), gfx.Icon{}, buttonPrimary, e.saving || !e.edited() || stale) {
			c.After(m.saveSkill)
		}
	})
	if closed && !e.saving {
		c.After(m.closeSkill)
	}
}

// skillEditorProblem says why the file was not saved. A file changed since it was read offers to
// read it again, which drops the edits.
func (w *window) skillEditorProblem(c ui.C, code string) {
	p := &w.pal
	ui.Row(c).FillWidth().PadSides(6, 6, 6, 12).Gap(8).Radius(10).Background(p.redSoft).Items(ui.Center).Children(func() {
		ui.Icon(c, icons.CircleAlert).Size(14, 14).Color(p.red).Shrink(0)
		ui.Wrap(c, w.skillProblemText(code)).FontSize(12).Color(p.fg).LineHeight(17).Grow(1).Shrink(1).MinWidth(0)
		if code == "agentLibrary.revisionChanged" {
			if w.textButton(c.Part("reread"), i18n.Shared(w.lang, "desktop.aiWindow.library.skills.reread"), icons.RefreshCw, buttonAction, w.model.library.skillEdit.saving) {
				c.After(w.model.readSkill)
			}
		}
	})
}

// skillProblemText says why a skill was not made or saved: a check of the dialog by its key, or
// Core's refusal by its code.
func (w *window) skillProblemText(problem string) string {
	switch problem {
	case "desktop.aiWindow.library.skills.problem.name":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.skills.problem.name")
	case "desktop.aiWindow.library.skills.problem.description":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.skills.problem.description")
	case "agentLibrary.revisionChanged":
		return i18n.Shared(w.lang, "desktop.aiWindow.library.skills.problem.changed")
	}
	return w.failureText(problem)
}

// skillFiles lists a skill's files other than SKILL.md, which the editor leaves as they are.
func (w *window) skillFiles(c ui.C, read agents.SkillText) {
	if len(read.Files) == 0 {
		return
	}
	p := &w.pal
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.otherFiles")).FontSize(11.5).Weight(gfx.WeightMedium).Color(p.fg2)
		for i, file := range read.Files {
			if i == skillFilesShown {
				break
			}
			ui.Row(c.KeyInt(i)).FillWidth().Gap(10).Items(ui.Center).Children(func() {
				ui.Text(c, file.Path).Mono().FontSize(11.5).Color(p.muted).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
				ui.Text(c, w.fileSize(file.Size)).FontSize(11).Color(p.faint).Shrink(0)
			})
		}
		more := len(read.Files) - skillFilesShown
		switch {
		case read.Truncated:
			ui.Text(c, i18n.Shared(w.lang, "desktop.aiWindow.library.skills.manyFiles")).FontSize(11).Color(p.faint)
		case more > 0:
			ui.Text(c, i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.moreFiles", map[string]string{"count": strconv.Itoa(more)})).FontSize(11).Color(p.faint)
		}
	})
}

// skillSource says where the skill of name was copied from and when, or nothing for a skill made
// in the library or copied from an agent.
func (w *window) skillSource(name string) string {
	for _, skill := range w.model.library.view.Skills {
		if skill.Name == name && skill.Source != nil {
			return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.copiedFrom", map[string]string{
				"path": w.homeText(skill.Source.Path), "time": w.relativeTime(skill.Source.InstalledAtMs),
			})
		}
	}
	return ""
}

// fileSize is a file's size in bytes, KiB or MiB.
func (w *window) fileSize(size uint64) string {
	switch {
	case size < 1024:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.sizeBytes", map[string]string{"count": strconv.FormatUint(size, 10)})
	case size < 1024*1024:
		return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.sizeKiB", map[string]string{"count": strconv.FormatFloat(float64(size)/1024, 'f', 1, 64)})
	}
	return i18n.SharedFormat(w.lang, "desktop.aiWindow.library.skills.sizeMiB", map[string]string{"count": strconv.FormatFloat(float64(size)/(1024*1024), 'f', 1, 64)})
}
