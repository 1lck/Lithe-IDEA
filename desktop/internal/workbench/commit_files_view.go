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

func (a *App) drawCommitFiles(p *project) {
	f := &p.commit.files
	if f.data == nil || f.dirty {
		a.prepareCommitFiles(p)
	}
	if f.data == nil {
		a.gitEmpty(a.text.Git.Loading)
		return
	}
	previous := f.nestedSelection
	f.collect(p)
	clickedRow := -1
	ui.Part("changes")
	list := ui.List(&f.list, len(f.visible), func(row ui.ListRow) {
		rowIndex := f.visible[row.Index]
		r := f.data.rows[rowIndex]
		if r.kind != commitReferenceNote {
			row.Element.Height(logItemHeight)
		}
		row.Element.Children(func() {
			if a.drawCommitFileRow(p, rowIndex, row.ID) {
				clickedRow = row.Index
			}
		})
	}).Scrollbars().Grow(1).FillWidth().PadY(4)
	if clickedRow >= 0 {
		f.list.Select(clickedRow)
		ui.Canvas().RequestFocus(f.list.RowID(clickedRow))
	}
	if clickedRow >= 0 || f.list.Changed() {
		f.nestedSelection = nestedCommitFile{}
		if sel := f.list.Selected(); sel >= 0 && sel < len(f.visible) {
			r := f.data.rows[f.visible[sel]]
			section := &f.data.sections[r.section]
			if r.kind == commitFileLeaf && section.repo != nil && section.repo.Role != core.RepositoryWorkspace {
				p.lists.clearSelection()
				f.nestedSelection = nestedCommitFile{section.repo.ID, section.changes[r.file].Path}
				f.nestedRow = sel
			} else if r.kind == commitFileLeaf && f.list.Changed() {
				path := section.changes[r.file].Path
				p.lists.selected, p.lists.anchor = path, path
				p.lists.marked = map[string]bool{path: true}
			}
		}
	} else if f.nestedSelection.repoID != "" && f.list.Selected() != f.nestedRow {
		// Select after List has received the new row count. A refresh may
		// move this file beyond the previous end of the list.
		f.list.Select(f.nestedRow)
	}
	// The toolbar was drawn before a fold, refresh or key press changed the selection.
	if previous != f.nestedSelection {
		a.invalidator.Invalidate()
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
			} else {
				a.openNestedChange(p, section.repo.ID, section.changes[r.file], surfaceShortcut)
			}
			a.invalidator.Invalidate()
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

func (a *App) drawCommitFileRow(p *project, rowIndex int, listRow gfx.ID) bool {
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
		stageable := false
		if g.StageAll != nil {
			for _, repo := range g.StageAll.Repositories {
				if len(repo.Paths) > 0 && !p.nestedRepoUnavailable(repo.ID) {
					stageable = true
					break
				}
			}
		}
		a.drawChangeListHeader(listRow, t.ChangeList, t.Files(g.FileCount), g.AllStaged, stageable, p.commit.busy, &p.nested.listFolded, func() {
			if g.StageAll != nil {
				a.stageWorkspace(p, *g.StageAll)
			}
		})
	case commitSectionHeader:
		if section.repo != nil {
			ui.Key(section.key)
			a.drawRepositoryHeader(p, *section.repo, listRow)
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
		a.drawChangeListHeader(listRow, title, t.Files(fileCount(changes)), allStaged(changes), hasToggleable(changes), busy, nil, toggle)
	case commitReferenceNote:
		ui.Paragraph(i18n.Shared(lang, "desktop.nested.refUnchanged"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).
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
		repoUnavailable := section.repo != nil && section.repo.Role != core.RepositoryWorkspace && p.nestedRepoUnavailable(section.repo.ID)
		busy := p.commit.busy || repoUnavailable || (section.list != nil && !p.listsReady())
		toggleFold := func() {
			if f.closed == nil {
				f.closed = make(map[commitFolderKey]bool)
			}
			f.closed[key] = !f.closed[key]
			f.visible = nil
		}
		ui.Key(r.dir)
		rowID := ui.ID()
		row := ui.Row().Height(logItemHeight).FillWidth().Items(ui.Center).PadSides(0, 8, 0, indent).
			Hover(ui.Look{}.Background(a.colors.Hover)).
			HitWith(rowID, r.dir, gfx.HitOptions{Cursor: gfx.PointerCursorHand})
		var foldClicked, checkClicked bool
		row.Children(func() {
			foldClicked = a.drawChangeTreeFold(f.closed[key], collapse, expand)
			ui.Row().Grow(1).Shrink(1).MinWidth(0).FillHeight().Items(ui.Center).Gap(changeTreeGap).Children(func() {
				checkClicked = a.treeCheckbox(&all, checkLabel).Disabled(busy || !toggleable).Clicked()
				ui.Icon(fileicons.ForDirectory(name, a.colors.Dark)).Size(14, 14).Color(a.colors.Subtle)
				dir := a.sidebarName(rowID, false)
				dir.Style.Size = a.theme.Metrics.FontSizeM
				sidebarNameSlot().Children(func() { dir.Label(label) })
			})
		})
		if checkClicked {
			ui.After(func() {
				if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
					a.stageChanges(p, changes, surfaceButton)
					return
				}
				if repo, ok := p.nested.repo(section.repo.ID); ok {
					a.stageNestedChanges(p, *repo, changes)
				}
			})
		} else if foldClicked || row.Clicked() {
			ui.After(toggleFold)
			return true
		}
	case commitFileLeaf:
		change := section.changes[r.file]
		if section.repo == nil || section.repo.Role == core.RepositoryWorkspace {
			return a.drawCommitChange(p, change, leafIndent, !grouped)
		}
		id := section.repo.ID
		selected := f.nestedSelection == (nestedCommitFile{id, change.Path})
		// A refresh can replace this list slot with the same path in another repository.
		ui.Key(id + "\x00" + change.Path)
		toggled, opened, clicked, _ := a.drawChangeRow(change, p.commit.busy || p.nestedRepoUnavailable(id), selected, leafIndent, !grouped, func() func(*ui.MenuItems) {
			return a.nestedChangeMenuItems(p, id, change)
		})
		if toggled {
			if repo, ok := p.nested.repo(id); ok {
				target := *repo
				ui.After(func() { a.stageNestedChange(p, target, change) })
			}
			return false
		}
		if opened {
			ui.After(func() { a.openNestedChange(p, id, change, surfaceButton) })
		}
		return clicked
	}
	return false
}
