package workbench

import (
	"path"

	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// gitConflictDialog presents the two Core lists without merging index markers
// with unmerged entries. Its editor borrows the real document, never a text copy.
type gitConflictDialog struct {
	open      bool
	root      string
	staged    bool
	lists     [2]ui.ListState
	rowIDs    map[string]int
	selection *gitConflictSelection
	// resolving is set while the selected file is being staged as resolved.
	resolving bool
}

// Each selection is a distinct request identity, so a late open cannot replace a
// newer file or repopulate a closed/reopened dialog.
type gitConflictSelection struct {
	path     string
	document int
	loading  bool
	failed   bool
}

func (r *gitConflictDialog) rowID(path string) int {
	if r.rowIDs == nil {
		r.rowIDs = make(map[string]int)
	}
	id, found := r.rowIDs[path]
	if !found {
		id = len(r.rowIDs)
		r.rowIDs[path] = id
	}
	return id
}

func (a *App) showGitConflicts(p *project) {
	if a.project != p || p.remote != nil || p.gitHistory.operation.Kind == "" {
		return
	}
	a.performed("git.conflict.show", surfaceButton)
	p.gitHistory.conflicts = gitConflictDialog{open: true, root: p.historyOperationRoot(), staged: len(p.gitHistory.operation.ConflictedPaths) == 0}
}

func (a *App) selectGitConflict(p *project, relative string) {
	r := &p.gitHistory.conflicts
	if a.project != p || !r.open || r.root != p.historyOperationRoot() {
		return
	}
	r.selection = &gitConflictSelection{path: relative, loading: true}
	a.openGitConflict(p, r.root, relative, r.selection)
}

// The underlying editor skips this document while the modal paints it: one View
// has one geometry, input binding and focus owner per frame.
func (p *project) gitConflictDialogShows(d *document) bool {
	r := &p.gitHistory.conflicts
	return r.open && r.selection != nil && r.selection.document == d.id
}

func (a *App) drawGitConflictDialog(c ui.C, p *project) {
	r := &p.gitHistory.conflicts
	lang := a.language()
	closed := ui.Modal(c, &r.open, i18n.Shared(lang, "desktop.gitConflicts.title"), ui.ModalSpec{Width: 1060, Height: 640}, func() {
		ui.Column(c).Fill().Gap(8).Children(func() {
			paths := p.gitHistory.operation.ConflictedPaths
			list := &r.lists[0]
			description := i18n.Shared(lang, "desktop.gitConflicts.description")
			if r.staged {
				paths, description = p.gitHistory.markerPaths, i18n.Shared(lang, "desktop.gitConflicts.stagedDescription")
				list = &r.lists[1]
			}
			ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
				ui.Tabs(c.Part("source"), &r.staged, []bool{false, true}, func(staged bool) string {
					if staged {
						return i18n.Shared(lang, "desktop.gitConflicts.stagedTab")
					}
					return i18n.Shared(lang, "desktop.gitConflicts.unmergedTab")
				}).Grow(1).MinWidth(0)
				ui.Button(c.Part("help"), i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
					Tooltip(description).TooltipOn(ui.TooltipRight)
			})
			ui.Row(c).Fill().Gap(1).Radius(6).Background(a.colors.Line).Stroke(1, a.colors.Line).Children(func() {
				ui.Column(c).Width(260).MinWidth(160).Shrink(1).FillHeight().Background(a.colors.Panel).Children(func() {
					if len(paths) == 0 {
						a.gitEmpty(c, i18n.Shared(lang, "desktop.gitConflicts.empty"))
						return
					}
					list.Key = func(index int) int { return r.rowID(paths[index]) }
					list.Label = func(index int) string { return paths[index] }
					ui.List(c.Part("files"), list, len(paths), func(row ui.ListRow) {
						relative := paths[row.Index]
						box := row.Element.Height(treelist.RowHeight).Items(ui.Center).Gap(6).PadX(treelist.Gutter).Tooltip(relative)
						if list.Chosen(row.Index) {
							box = box.Background(a.colors.Selection)
						} else {
							box = box.Hover(ui.Look{}.Background(a.colors.Hover))
						}
						box.Children(func() {
							ui.Icon(row.C, fileicons.ForFile(path.Base(relative), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0)
							ui.Text(row.C, relative).FontSize(treeFontSize).Ellipsis().MinWidth(0).Grow(1)
						})
						if box.Clicked() {
							c.After(func() { a.selectGitConflict(p, relative) })
						}
					}).Scrollbars().Fill()
					if index, submitted := list.Submitted(); submitted && index >= 0 && index < len(paths) {
						relative := paths[index]
						c.After(func() { a.selectGitConflict(p, relative) })
					}
				})
				ui.Column(c).Fill().MinWidth(0).Background(a.colors.Editor).Children(func() {
					s := r.selection
					switch {
					case s == nil:
						a.gitEmpty(c, i18n.Shared(lang, "desktop.gitConflicts.selectFile"))
					case s.loading:
						a.gitEmpty(c, i18n.Shared(lang, "git.loadingDiff"))
					case s.failed:
						a.gitEmpty(c, i18n.Shared(lang, "desktop.gitConflicts.openFailed"))
					default:
						d := p.docs.find(s.document)
						if d == nil {
							a.gitEmpty(c, i18n.Shared(lang, "desktop.gitConflicts.selectFile"))
							return
						}
						ui.Row(c).FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadSides(7, 12, 7, 12).Background(a.colors.Panel).Children(func() {
							ui.Icon(c, fileicons.ForFile(path.Base(s.path), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0)
							ui.Text(c, s.path).Ellipsis().MinWidth(0).Grow(1).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium)
						})
						ui.Divider(c)
						if d.conflicted {
							a.documentConflict(c, d)
						}
						a.documentGitConflicts(c.Part("gitConflicts"), p, d)
						a.editorFindBar(c, p, d)
						a.documentView(c.Part("editor"), d.group, d)
					}
				})
			})
		})
	}, func() {
		if ui.Button(c, i18n.Shared(lang, "desktop.gitReview.close")).Outline().Clicked() {
			r.open = false
		}
		var d *document
		if r.selection != nil {
			d = p.docs.find(r.selection.document)
		}
		if ui.Button(c, i18n.Shared(lang, "desktop.gitConflicts.openEditor")).Outline().Disabled(d == nil).Clicked() {
			r.open = false
			c.After(func() { a.performed("git.conflict.openEditor", surfaceButton); a.selectDocument(p, d.id) })
		}
		if ui.Button(c, i18n.Shared(lang, "ui.save")).Disabled(d == nil || !d.dirty() || d.saving || d.view.IsComposing()).Clicked() {
			c.After(func() { a.performed("git.conflict.save", surfaceButton); a.saveDocument(p, d.id) })
		}
		if ui.Button(c, i18n.Shared(lang, "desktop.gitConflicts.markResolved")).Disabled(!a.gitConflictResolvable(p, d)).
			Tooltip(i18n.Shared(lang, "desktop.gitConflicts.markResolvedHint")).Clicked() {
			c.After(func() { a.markGitConflictResolved(p) })
		}
	})
	if closed || !r.open {
		c.After(func() { p.gitHistory.conflicts = gitConflictDialog{} })
	}
}
