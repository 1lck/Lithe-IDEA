package workbench

import (
	"path"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawCommitFiles(c ui.C, p *project) {
	f := &p.commit.files
	if f.data == nil {
		a.prepareCommitFiles(p)
	}
	if f.cancel != nil {
		a.gitEmpty(c, a.text.Git.Loading)
		return
	}
	if f.visible == nil || f.listFolded != p.nested.listFolded {
		f.collect(&p.nested)
	}
	ui.List(c.Part("changes"), &f.list, len(f.visible), func(row ui.ListRow) {
		r := f.data.rows[f.visible[row.Index]]
		if r.kind != commitReferenceNote {
			row.Element.Height(logItemHeight)
		}
		row.Element.Children(func() {
			a.drawCommitFileRow(row.C, p, r)
		})
	}).Scrollbars().Grow(1).FillWidth().PadY(4)
}

func (a *App) drawCommitFileRow(c ui.C, p *project, r commitFileRow) {
	f := &p.commit.files
	section := &f.data.sections[r.section]
	t, lang := a.text.Commit, a.language()
	indent := a.changeRowIndent()
	if section.repo != nil {
		indent = a.repositoryChangeIndent()
	}
	indent += float32(r.depth) * a.changeTreeLevel()
	// Keep the fold and staging controls inside even a narrow tool window.
	if width := a.commitView.bodyRect.Width; width > 0 && r.depth > 0 {
		indent = min(indent, width/2)
	}
	switch r.kind {
	case commitWorkspaceHeader:
		g := p.nested.groups
		a.drawChangeListHeader(c, t.ChangeList, t.Files(g.FileCount), g.AllStaged, g.StageAll != nil, p.commit.busy, &p.nested.listFolded, func() {
			if g.StageAll != nil {
				a.stageWorkspace(p, *g.StageAll)
			}
		})
	case commitSectionHeader:
		if section.repo != nil {
			a.drawRepositoryHeader(c.Key(section.key), p, *section.repo)
			return
		}
		title, busy := t.ChangeList, p.commit.busy
		toggle := func() { a.stageAll(p, surfaceButton) }
		changes := section.changes
		if list := section.list; list != nil {
			title = a.changeListName(*list)
			if list.ID == p.lists.activeID() {
				title += i18n.Shared(lang, "git.changelists.activeSuffix")
			}
			busy = busy || !p.listsReady()
			toggle = func() { a.stageChanges(p, changes, surfaceButton) }
		}
		a.drawChangeListHeader(c, title, t.Files(fileCount(changes)), allStaged(changes), hasToggleable(changes), busy, nil, toggle)
	case commitReferenceNote:
		ui.Paragraph(c, i18n.Shared(lang, "desktop.nested.refUnchanged"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).
			PadSides(0, 8, 0, indent)
	case commitFolder:
		key := f.data.folderKey(r)
		collapse := i18n.SharedFormat(lang, "git.log.collapse", map[string]string{"name": r.dir})
		expand := i18n.SharedFormat(lang, "git.log.expand", map[string]string{"name": r.dir})
		name := path.Base(r.dir)
		ui.Row(c.Key(r.dir)).FillWidth().Items(ui.Center).Gap(changeTreeGap).PadSides(0, 8, 0, indent).Children(func() {
			if a.drawChangeTreeFold(c, f.closed[key], collapse, expand) {
				c.After(func() {
					f.closed[key] = !f.closed[key]
					f.visible = nil
				})
			}
			ui.Icon(c, fileicons.ForDirectory(name, a.colors.Dark)).Size(14, 14).Color(a.colors.Subtle)
			ui.Text(c, name).Ellipsis().Shrink(1)
		})
	case commitFileLeaf:
		change := section.changes[r.file]
		if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
			a.drawCommitChange(c, p, change, indent, !f.data.grouped)
			return
		}
		toggled, _, _, _ := a.drawChangeRow(c, change, p.commit.busy, false, indent, !f.data.grouped, func(ui.C) func(*ui.MenuItems) {
			return func(*ui.MenuItems) {}
		})
		if repo, ok := p.nested.repo(section.repo.ID); toggled && ok {
			target := *repo
			c.After(func() { a.stageNestedChange(p, target, change) })
		}
	}
}
