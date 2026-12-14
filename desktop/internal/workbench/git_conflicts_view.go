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
	applying bool
	merge    gitMergeState
	// mergeGaps are the input of the gap by the ours side and the gap by the theirs side.
	mergeGaps [2]gitMergeGapState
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

// release lets go of the selection: its merge stops reading layouts and closes its side editors,
// and the document loses the tints of the conflict blocks. The debugger's paused line, which
// shares those tints, is handed to the view again on its next paint.
func (r *gitConflictDialog) release(p *project) {
	s := r.selection
	if s == nil {
		return
	}
	s.merge.dispose()
	if d := p.docs.find(s.document); d != nil && s.merge.highlighted != nil {
		d.view.SetLineHighlights(nil)
		d.debugGutter.executionSet = false
	}
	s.merge.highlighted = nil
	r.selection = nil
}

// reset closes the dialog and forgets it.
func (r *gitConflictDialog) reset(p *project) {
	r.release(p)
	*r = gitConflictDialog{}
}

func (a *App) showGitConflicts(p *project) {
	if a.project != p || p.remote != nil || p.gitHistory.operation.Kind == "" {
		return
	}
	a.performed("git.conflict.show", surfaceButton)
	p.gitHistory.conflicts.reset(p)
	p.gitHistory.conflicts = gitConflictDialog{open: true, root: p.historyOperationRoot(), staged: len(p.gitHistory.operation.ConflictedPaths) == 0}
}

func (a *App) selectGitConflict(p *project, relative string) {
	r := &p.gitHistory.conflicts
	if a.project != p || !r.open || r.root != p.historyOperationRoot() {
		return
	}
	r.release(p)
	r.selection = &gitConflictSelection{path: relative, loading: true}
	a.openGitConflict(p, r.root, relative, r.selection)
}

// The underlying editor skips this document while the modal paints it: one View
// has one geometry, input binding and focus owner per frame.
func (p *project) gitConflictDialogShows(d *document) bool {
	r := &p.gitHistory.conflicts
	return r.open && r.selection != nil && r.selection.document == d.id
}

func (a *App) drawGitConflictDialog(p *project) {
	r := &p.gitHistory.conflicts
	lang := a.language()
	closed := ui.Modal(&r.open, i18n.Shared(lang, "desktop.gitConflicts.title"), ui.ModalSpec{Width: 1260, Height: 640}, func() {
		ui.Column().Fill().Gap(8).Children(func() {
			paths := p.gitHistory.operation.ConflictedPaths
			list := &r.lists[0]
			description := i18n.Shared(lang, "desktop.gitConflicts.description")
			if r.staged {
				paths, description = p.gitHistory.markerPaths, i18n.Shared(lang, "desktop.gitConflicts.stagedDescription")
				list = &r.lists[1]
			}
			ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(8).Children(func() {
				ui.Part("source")
				ui.Tabs(&r.staged, []bool{false, true}, func(staged bool) string {
					if staged {
						return i18n.Shared(lang, "desktop.gitConflicts.stagedTab")
					}
					return i18n.Shared(lang, "desktop.gitConflicts.unmergedTab")
				}).Grow(1).MinWidth(0)
				ui.Part("help")
				ui.Button(i18n.Shared(lang, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().Size(18, 18).
					Tooltip(description).TooltipOn(ui.TooltipRight)
			})
			ui.Row().Fill().Gap(1).Radius(6).Background(a.colors.Line).Stroke(1, a.colors.Line).Children(func() {
				ui.Column().Width(204).MinWidth(138).Shrink(1).FillHeight().Background(a.colors.Panel).Children(func() {
					if len(paths) == 0 {
						a.gitEmpty(i18n.Shared(lang, "desktop.gitConflicts.empty"))
						return
					}
					list.Key = func(index int) int { return r.rowID(paths[index]) }
					list.Label = func(index int) string { return paths[index] }
					ui.Part("files")
					ui.List(list, len(paths), func(row ui.ListRow) {
						relative := paths[row.Index]
						box := row.Element.Height(treelist.RowHeight).Items(ui.Center).Gap(6).PadX(treelist.Gutter).Tooltip(relative)
						if list.Chosen(row.Index) {
							box = box.Background(a.colors.Selection)
						} else {
							box = box.Hover(ui.Look{}.Background(a.colors.Hover))
						}
						box.Children(func() {
							ui.Icon(fileicons.ForFile(path.Base(relative), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0)
							ui.Text(relative).FontSize(treeFontSize).Ellipsis().MinWidth(0).Grow(1)
						})
						if box.Clicked() {
							ui.After(func() { a.selectGitConflict(p, relative) })
						}
					}).Scrollbars().Fill()
					if index, submitted := list.Submitted(); submitted && index >= 0 && index < len(paths) {
						relative := paths[index]
						ui.After(func() { a.selectGitConflict(p, relative) })
					}
				})
				ui.Column().Fill().MinWidth(0).Background(a.colors.Editor).Children(func() {
					s := r.selection
					switch {
					case s == nil:
						a.gitEmpty(i18n.Shared(lang, "desktop.gitConflicts.selectFile"))
					case s.loading:
						a.gitEmpty(i18n.Shared(lang, "git.loadingDiff"))
					case s.failed:
						a.gitEmpty(i18n.Shared(lang, "desktop.gitConflicts.openFailed"))
					default:
						d := p.docs.find(s.document)
						if d == nil {
							a.gitEmpty(i18n.Shared(lang, "desktop.gitConflicts.selectFile"))
							return
						}
						ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(6).PadSides(7, 12, 7, 12).Background(a.colors.Panel).Children(func() {
							ui.Icon(fileicons.ForFile(path.Base(s.path), a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0)
							ui.Text(s.path).Ellipsis().MinWidth(0).Grow(1).FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium)
						})
						ui.Divider()
						if d.conflicted {
							a.documentConflict(d)
						}
						ui.Part("gitConflicts")
						if s.merge.cleanActive() {
							a.documentGitMergeConflicts(s)
						} else {
							a.documentGitConflicts(p, d)
						}
						if !s.merge.cleanActive() {
							a.editorFindBar(p, d)
						}
						a.gitMergeView(p, d, s)
					}
				})
			})
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.close")).Outline().Clicked() {
			r.open = false
		}
		var d *document
		if r.selection != nil {
			d = p.docs.find(r.selection.document)
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitConflicts.openEditor")).Outline().Disabled(d == nil).Clicked() {
			sel := r.selection
			doc := d
			if sel != nil && sel.merge.cleanActive() {
				sel.merge.syncGitMergeCleanState()
				if sel.merge.cleanDirty && doc.conflicted {
					ui.After(func() { a.operationRejected("git_conflict_open_editor", "document_conflicted") })
				} else {
					r.open = false
					ui.After(func() {
						if sel.merge.cleanDirty {
							a.applyGitMergeToDocument(doc, sel)
						}
						a.performed("git.conflict.openEditor", surfaceButton)
						a.selectDocument(p, doc.id)
					})
				}
			} else {
				r.open = false
				ui.After(func() { a.performed("git.conflict.openEditor", surfaceButton); a.selectDocument(p, doc.id) })
			}
		}
		saveDisabled := d == nil || d.saving || d.conflicted || d.view.IsComposing()
		if r.selection != nil && r.selection.merge.cleanActive() {
			r.selection.merge.syncGitMergeCleanState()
			saveDisabled = d == nil || d.saving || d.conflicted || r.selection.merge.clean.view.IsComposing() || (!r.selection.merge.cleanDirty && !d.dirty())
		} else if d != nil {
			saveDisabled = saveDisabled || !d.dirty()
		}
		if ui.Button(i18n.Shared(lang, "ui.save")).Primary().Disabled(saveDisabled).Clicked() {
			sel := r.selection
			ui.After(func() {
				if sel != nil && sel.merge.cleanActive() {
					a.applyAndSaveGitMerge(p, d, sel)
					return
				}
				a.performed("git.conflict.save", surfaceButton)
				a.saveDocument(p, d.id)
			})
		}
		if ui.Button(i18n.Shared(lang, "desktop.gitConflicts.markResolved")).Primary().Disabled(!a.gitConflictResolvable(p, d)).
			Tooltip(i18n.Shared(lang, "desktop.gitConflicts.markResolvedHint")).Clicked() {
			ui.After(func() { a.markGitConflictResolved(p) })
		}
	})
	if closed || !r.open {
		ui.After(func() { p.gitHistory.conflicts.reset(p) })
	}
}
