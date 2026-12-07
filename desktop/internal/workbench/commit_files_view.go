package workbench

import (
	"path"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (a *App) drawCommitFiles(c ui.C, p *project) {
	f := &p.commit.files
	if f.data == nil || f.dirty {
		a.prepareCommitFiles(p)
	}
	if f.data == nil {
		a.gitEmpty(c, a.text.Git.Loading)
		return
	}
	f.collect(p)
	clickedRow := -1
	list := ui.List(c.Part("changes"), &f.list, len(f.visible), func(row ui.ListRow) {
		rowIndex := f.visible[row.Index]
		r := f.data.rows[rowIndex]
		if r.kind != commitReferenceNote {
			row.Element.Height(logItemHeight)
		}
		row.Element.Children(func() {
			if a.drawCommitFileRow(row.C, p, rowIndex) {
				clickedRow = row.Index
			}
		})
	}).Scrollbars().Grow(1).FillWidth().PadY(4)
	if clickedRow >= 0 {
		f.list.Select(clickedRow)
		c.Canvas().RequestFocus(f.list.RowID(clickedRow))
	}
	if f.list.Changed() {
		if sel := f.list.Selected(); sel >= 0 && sel < len(f.visible) {
			r := f.data.rows[f.visible[sel]]
			section := &f.data.sections[r.section]
			if r.kind == commitFileLeaf && (section.repo == nil || section.repo.Role == core.RepositoryWorkspace) {
				path := section.changes[r.file].Path
				p.lists.selected, p.lists.anchor = path, path
				p.lists.marked = map[string]bool{path: true}
			}
		}
	}
	submitted := -1
	if idx, ok := f.list.Submitted(); ok {
		submitted = idx
	} else if a.elementShortcut(list, shortcuts.OpenSelected) && f.list.Selected() >= 0 {
		submitted = f.list.Selected()
	}
	if submitted >= 0 && submitted < len(f.visible) {
		r := f.data.rows[f.visible[submitted]]
		section := &f.data.sections[r.section]
		switch r.kind {
		case commitFileLeaf:
			if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
				a.openChange(p, section.changes[r.file], surfaceShortcut)
				a.invalidator.Invalidate()
			}
		case commitFolder:
			key := f.data.folderKey(r)
			if f.closed == nil {
				f.closed = make(map[commitFolderKey]bool)
			}
			f.closed[key] = !f.closed[key]
			f.visible = nil
			a.invalidator.Invalidate()
		}
	}
}

func (a *App) drawCommitFileRow(c ui.C, p *project, rowIndex int) bool {
	f := &p.commit.files
	r := f.data.rows[rowIndex]
	section := &f.data.sections[r.section]
	t, lang := a.text.Commit, a.language()
	grouped := f.data.grouped
	var baseIndent float32
	switch {
	case section.repo != nil && grouped:
		// Under a repository header (which starts at 8 + level), grouped folders sit one level
		// deeper so their fold slot aligns under the repository's checkbox and their own checkbox
		// aligns with repositoryChangeIndent().
		baseIndent = 8 + 2*a.changeTreeLevel()
	case section.repo != nil:
		baseIndent = a.repositoryChangeIndent()
	case grouped:
		// In single-repository / ChangeList grouped mode, depth-0 folders start at 8 so their fold
		// sits in the leading slot and their checkbox aligns with depth-0 files (8 + changeTreeSlot).
		baseIndent = 8
	default:
		baseIndent = a.changeRowIndent()
	}
	indent := baseIndent + float32(r.depth)*a.changeTreeLevel()
	// Keep the fold and staging controls inside even a narrow tool window, while capping before
	// adding the empty fold slot of leaf rows so sibling folders and files remain column-aligned.
	if width := a.commitView.bodyRect.Width; width > 0 && r.depth > 0 {
		indent = min(indent, width/2)
	}
	leafIndent := indent
	if grouped {
		leafIndent += a.changeTreeSlot()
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
			return false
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
			PadSides(0, 8, 0, leafIndent)
	case commitFolder:
		key := f.data.folderKey(r)
		collapse := i18n.SharedFormat(lang, "git.log.collapse", map[string]string{"name": r.dir})
		expand := i18n.SharedFormat(lang, "git.log.expand", map[string]string{"name": r.dir})
		name, label := path.Base(r.dir), r.label
		if label == "" {
			label = name
		}
		changes := f.data.folderChanges(rowIndex)
		all := allStaged(changes)
		toggleable := hasToggleable(changes)
		checkLabel := t.StageFile(r.dir)
		if all {
			checkLabel = t.UnstageFile(r.dir)
		}
		busy := p.commit.busy || (section.list != nil && !p.listsReady())
		toggleFold := func() {
			if f.closed == nil {
				f.closed = make(map[commitFolderKey]bool)
			}
			f.closed[key] = !f.closed[key]
			f.visible = nil
		}
		rowC := c.Key(r.dir)
		row := ui.Row(rowC).Height(logItemHeight).FillWidth().Items(ui.Center).PadSides(0, 8, 0, indent).
			Hover(ui.Look{}.Background(a.colors.Hover)).
			HitWith(ui.ID(rowC), r.dir, gfx.HitOptions{Cursor: gfx.PointerCursorHand})
		var foldClicked, checkClicked bool
		row.Children(func() {
			foldClicked = a.drawChangeTreeFold(c, f.closed[key], collapse, expand)
			ui.Row(c).Grow(1).FillHeight().Items(ui.Center).Gap(changeTreeGap).Children(func() {
				checkClicked = a.treeCheckbox(c, &all, checkLabel).Disabled(busy || !toggleable).Clicked()
				ui.Icon(c, fileicons.ForDirectory(name, a.colors.Dark)).Size(14, 14).Color(a.colors.Subtle)
				ui.Text(c, label).Ellipsis().Shrink(1)
			})
		})
		if checkClicked {
			c.After(func() {
				if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
					a.stageChanges(p, changes, surfaceButton)
					return
				}
				if repo, ok := p.nested.repo(section.repo.ID); ok {
					a.stageNestedChanges(p, *repo, changes)
				}
			})
		} else if foldClicked || row.Clicked() {
			c.After(toggleFold)
			return true
		}
	case commitFileLeaf:
		change := section.changes[r.file]
		if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
			return a.drawCommitChange(c, p, change, leafIndent, !grouped)
		}
		toggled, _, _, _ := a.drawChangeRow(c, change, p.commit.busy, false, leafIndent, !grouped, func(ui.C) func(*ui.MenuItems) {
			return func(*ui.MenuItems) {}
		})
		if repo, ok := p.nested.repo(section.repo.ID); toggled && ok {
			target := *repo
			c.After(func() { a.stageNestedChange(p, target, change) })
		}
	}
	return false
}
