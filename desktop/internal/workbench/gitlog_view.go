package workbench

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the log tab of the Git tool window as a Page, laid out as the macOS log
// is: the action stripe of the reference pane, the reference pane, the commit list with its
// filter bar, and the details pane. What the list rows show is painted by gitgraph.go into
// the rows declared here; the details are in gitlog_details_view.go and the popovers in
// gitlog_popover_view.go.

// logPageView declares the body of the log tab.
func (a *App) logPageView() {
	v := &a.logView
	if v.bodyDraw == nil {
		v.bodyDraw = func(d *ui.DrawContext) { v.bodyRect = d.Rect }
		v.graphHoverDraw = a.paintLogGraphHover
		v.barDraw = func(d *ui.DrawContext) { measureLogBar(&v.barWidth, d) }
		v.filtersDraw = func(d *ui.DrawContext) { measureLogBar(&v.filtersWidth, d) }
		v.refs.Node, v.refLabel = v.refNode, v.refRowLabel
		v.commits.Label = a.logCommitLabel
	}
	// What the splitter was dragged to in the last paint is the details' width now.
	v.capture()
	a.chosenSize(layoutGitLogDetails, &v.detailWidth, v.detailSplit.Dragging())
	v.hasBody, v.details = false, false
	p := a.project
	if p == nil {
		return
	}
	l := &p.log
	if !l.started {
		a.loadLog(p)
	}
	a.syncLogFilters(p)
	v.syncLogRefMarks(p)
	ui.Row().Fill().Background(a.colors.Editor).Children(func() {
		if l.branchesHidden {
			a.drawLogHiddenStripe(p)
		} else {
			a.drawLogStripe(p)
			ui.Divider()
			a.split(layoutGitLogRefs, &v.refSplit, logRefsWidth)
			a.drawLogReferences(p).Width(v.refSplit.Pos).Shrink(0)
			ui.Splitter(&v.refSplit).Mins(logRefsMin, logCommitsMin).Label(a.text.Panel.Resize)
		}
		ui.Row().Grow(1).Draw(v.bodyDraw).Children(func() {
			v.details = l.showDetails
			if !l.showDetails {
				a.drawLogCommits(p).Grow(1)
				return
			}
			if v.bodyWidth > 0 && !v.detailSplit.Dragging() {
				v.derived = max(v.bodyWidth-shellSplitter-v.detailWidth, logCommitsMin)
				v.detailSplit.Pos = v.derived
			}
			a.drawLogCommits(p).Grow(1)
			ui.Splitter(&v.detailSplit).Mins(logCommitsMin, logDetailsMin).Label(a.text.Panel.Resize)
			a.drawLogDetails(p).Width(v.detailWidth).Shrink(0)
		})
		v.hasBody = true
	})
	if !v.focus.IsZero() {
		ui.Canvas().RequestFocus(v.focus)
		v.focus = gfx.ID{}
	}
}

// syncLogFilters applies the text typed into the filter field once the typing stops.
func (a *App) syncLogFilters(p *project) {
	l := &p.log
	if text := strings.TrimSpace(a.logView.search.Text()); text != l.text {
		l.text = text
		if !l.loading {
			a.reproject(p, a.delays.filter)
		}
	}
}

// drawLogStripe declares the action stripe of the reference pane.
func (a *App) drawLogStripe(p *project) {
	l := &p.log
	g := a.text.Git
	selected, hasSelected := l.findReference(l.refSelected)
	// With several rows marked the button deletes the branches among them, else the selected one.
	batch, skipped, several := a.logChosenBranches(p)
	deletable := several && len(batch) > 0 || !several && hasSelected && deletableBranch(selected)
	base, compareTarget, comparable := l.primaryComparison()
	compare := g.CompareWorkingTree
	if compareTarget != nil {
		compare = g.CompareWithCurrent
	}
	// The branch selected, or the checked out one without a selection, is what the
	// buttons act on.
	target := selected
	if !hasSelected || selected.Kind != "local" {
		target = l.currentReference()
	}
	updatable := target.Kind == "local" && (target.IsCurrent || target.UpstreamShortName != "")
	ui.Column().Width(logStripeWidth).Shrink(0).FillHeight().Items(ui.Center).PadY(6).Gap(4).Background(a.colors.Panel).Children(func() {
		if a.gitIconButton(g.HideBranches, icons.ChevronLeft, false, false) {
			ui.After(func() { l.branchesHidden = true })
		}
		ui.Divider().Width(20)
		if a.gitIconButton(g.NewBranch, icons.Plus, false, false) {
			from := l.currentReference()
			if hasSelected {
				from = selected
			}
			ui.After(func() {
				a.branch.refs = l.refs
				a.branch.repo = p.logBranchRepo()
				a.beginCreate(p, from)
			})
		}
		if a.gitIconButton(g.UpdateBranch, icons.ArrowDownLeft, false, !updatable || a.syncUpdating(p, p.logRepositoryRoot(), target.ShortName)) {
			ui.After(func() { a.updateBranch(p, target, surfaceButton) })
		}
		if a.gitIconButton(g.DeleteBranch, icons.Trash2, false, a.branch.busy || !deletable) {
			ui.After(func() {
				a.adoptLogBranches(p)
				if several {
					a.beginDeleteBranches(batch, skipped)
				} else {
					a.beginDelete(selected)
				}
			})
		}
		if a.gitIconButton(compare, icons.ArrowLeftRight, false, !comparable || l.comparing) {
			ui.After(func() { a.compareReferences(p, base, compareTarget) })
		}
		if a.gitIconButton(g.FindBranch, icons.Search, false, false) {
			a.logView.focus = logRefSearchID
		}
		if a.gitIconButton(g.Fetch, icons.CloudDownload, false, p.fetching()) {
			ui.After(func() { a.fetchAll(p, surfaceButton) })
		}
		if a.gitIconButton(g.LocateBranch, icons.Locate, false, !hasSelected && l.current == "") {
			short := l.current
			if hasSelected {
				short = selected.ShortName
			}
			ui.After(func() { a.locateReference(p, short) })
		}
		ui.Divider().Width(20)
		settings, clicked := a.gitToolButton(g.BranchSettings, icons.Settings, l.popover == logPopoverBranchSettings, false)
		if clicked {
			ui.After(func() { a.toggleLogPopover(p, logPopoverBranchSettings) })
		}
		a.drawBranchSettingsMenu(p, settings)
		a.drawGitReviewMenu(p)
		if a.gitIconButton(g.ExpandAll, icons.ChevronsUpDown, false, false) {
			ui.After(func() { a.expandLogRefs(p) })
		}
		if a.gitIconButton(g.CollapseAll, icons.ChevronsDownUp, false, false) {
			ui.After(func() { a.collapseLogRefs(p) })
		}
	})
}

func (a *App) expandLogRefs(p *project) {
	clear(p.log.collapsed)
	a.logView.invalidateRefRows()
}

// collapseLogRefs closes every section of the reference pane, and every repository's node in a
// folder with several.
func (a *App) collapseLogRefs(p *project) {
	a.logView.invalidateRefRows()
	l := &p.log
	if p.workspaceMode() {
		for _, repo := range p.workspaceRepositories() {
			l.collapsed[logRepoRefKey(repo.id)] = true
		}
		return
	}
	for _, s := range l.sections {
		l.collapsed["s"+s.kind] = true
	}
}

// drawLogHiddenStripe is the stripe that stands for the reference pane while it is hidden.
func (a *App) drawLogHiddenStripe(p *project) {
	ui.Column().Width(logStripeWidth).Shrink(0).FillHeight().Items(ui.Center).PadY(6).Gap(4).Background(a.colors.Panel).Children(func() {
		if a.gitIconButton(a.text.Git.ShowBranches, icons.GitBranch, false, false) {
			ui.After(func() { p.log.branchesHidden = false })
		}
	})
	ui.Divider()
}

// drawLogReferences declares the reference pane: its search field over HEAD and the
// sections of local branches, remote branches and tags.
func (a *App) drawLogReferences(p *project) ui.Box {
	l, v, g := &p.log, &a.logView, a.text.Git
	query := strings.ToLower(strings.TrimSpace(v.refSearch.Text()))
	shown := a.buildLogRefRows(p, query)
	v.refSel = l.refSelected
	return ui.Column().FillHeight().Background(a.colors.Panel).Clip().Children(func() {
		ui.Row().Height(logToolbarHeight).Shrink(0).Items(ui.Center).PadX(6).Children(func() {
			ui.TextField(&v.refSearch, g.BranchSearch, g.BranchSearch, ui.WithID(logRefSearchID)).Grow(1)
		})
		ui.Divider()
		// A level starts an icon and a gap right of its parent, so a row's arrow or icon is under
		// its parent's name, as in IDEA's branch tree.
		v.refs.Indent = logRefRowIcon + ui.PageTheme().Metrics.GapItem
		ui.Tree(&v.refs, len(v.refItems), v.refLabel, func(i int) {
			a.drawLogRefContent(p, v.refs.RowID(i), v.refItems[i], v.refNode(i).Selected)
		}).Scrollbars().Grow(1).PadY(4)
		if i, ok := v.refs.Toggled(); ok {
			ui.After(func() { a.toggleLogRef(p, v.refItems[i], query) })
		}
		// A click with Cmd, Ctrl or Shift held marks references instead; Enter is a choice with no
		// click behind it.
		info, clicked := ui.Canvas().ClickInfo()
		if i, ok := v.refs.Chosen(); ok {
			r, mods := v.refItems[i], gfx.Modifiers(0)
			if clicked {
				mods = info.Modifiers
			}
			ui.After(func() { a.chooseLogRef(p, r, query, clicked, mods) })
		}
		if shown == 0 {
			switch {
			case query != "":
				ui.Text(g.NoMatchingReferences).Muted().TextCenter().FillWidth().PadY(16)
			case l.favoritesOnly:
				ui.Text(i18n.Shared(a.language(), "desktop.branch.noFavorites")).Muted().TextCenter().FillWidth().PadY(16)
			}
		}
	})
}

// buildLogRefRows lists the rows the reference pane shows for query: HEAD, then each section
// with the folders and references of its tree, or only the matching references while the
// filter has text. A folder with several repositories lists a node per repository instead, each
// with its own sections (appendRepositoryLogRows). It returns how many references the pane lists.
func (a *App) buildLogRefRows(p *project, query string) (shown int) {
	l, v := &p.log, &a.logView
	v.refsDrawn = true
	key := a.logRefRowsKey(p, query)
	if key == v.refKey {
		return v.refShown
	}
	// A narrower query must not retain pointers to the previous projection.
	clear(v.refItems)
	rows := v.refItems[:0]
	if query == "" && !l.favoritesOnly {
		rows = append(rows, logRefRow{kind: logRefHead, label: a.text.Git.HeadRow, key: "HEAD", short: "HEAD"})
	}
	if p.workspaceMode() {
		rows, shown = a.appendRepositoryLogRows(rows, p, query)
	} else {
		rows, shown = a.appendLogSections(rows, p, "", "", p.logRepositoryRoot(), &l.sections, 0, query)
	}
	v.refKey, v.refItems, v.refShown = key, rows, shown
	return shown
}

// appendLogSections appends the sections of one repository's references at depth, keyed under
// prefix. foreign is the Core ID of a repository other than the one whose references the log reads
// with its history, whose references then walk it on a click; empty for that one. It returns how
// many references the sections list.
func (a *App) appendLogSections(rows []logRefRow, p *project, prefix, foreign, repoRoot string, sections *[3]logSection, depth int, query string) ([]logRefRow, int) {
	labels := [3]string{a.text.Git.LocalGroup, a.text.Git.RemoteGroup, a.text.Git.TagGroup}
	kind := logRefReference
	if foreign != "" {
		kind = logRefForeign
	}
	org := a.branchOrganization(p, repoRoot)
	favOnly := p.log.favoritesOnly
	shown := 0
	for i := range sections {
		s := &sections[i]
		if len(s.refs) == 0 {
			continue
		}
		section := logRefRow{kind: logRefSection, depth: depth, label: labels[i], key: prefix + "s" + s.kind, repo: foreign, open: true}
		if query != "" || !org.groupByPrefix {
			matches := slices.Clone(collectFlatSectionRefs(s))
			if favOnly {
				matches = slices.DeleteFunc(matches, func(r core.GitReference) bool {
					return !org.favorites[r.FullName]
				})
			}
			if query != "" {
				matches = slices.DeleteFunc(matches, func(r core.GitReference) bool {
					return !strings.Contains(strings.ToLower(r.ShortName), query)
				})
			}
			if len(matches) == 0 {
				continue
			}
			shown += len(matches)
			if query == "" {
				section.open = !p.log.collapsed[section.key]
			}
			rows = append(rows, section)
			if section.open {
				for j := range matches {
					rows = append(rows, logRefRow{kind: kind, depth: depth + 1, label: matches[j].ShortName, key: matches[j].FullName, short: matches[j].ShortName, ref: &matches[j], repo: foreign})
				}
			}
			continue
		}
		sectionCount := len(s.refs)
		if favOnly {
			sectionCount = len(filterFavoriteReferences(s.refs, org.favorites))
			if sectionCount == 0 {
				continue
			}
		}
		shown += sectionCount
		section.open = !p.log.collapsed[section.key]
		rows = append(rows, section)
		if section.open {
			rows = a.appendLogNodes(rows, p, prefix, foreign, s, s.nodes, depth+1, org.favorites, favOnly)
		}
	}
	return rows, shown
}

// appendLogNodes appends the folders and references of a section's tree, the folders that are
// open with what is in them.
func (a *App) appendLogNodes(rows []logRefRow, p *project, prefix, foreign string, s *logSection, nodes []core.ReferenceTreeNode, depth int, favorites map[string]bool, favoritesOnly bool) []logRefRow {
	kind := logRefReference
	if foreign != "" {
		kind = logRefForeign
	}
	for i := range nodes {
		node := &nodes[i]
		if favoritesOnly && !nodeHasFavorite(s, node, favorites) {
			continue
		}
		if node.Reference != nil {
			if r := *node.Reference; r >= 0 && r < len(s.refs) {
				ref := &s.refs[r]
				if !favoritesOnly || favorites[ref.FullName] {
					rows = append(rows, logRefRow{kind: kind, depth: depth, label: node.Name, key: ref.FullName, short: ref.ShortName, ref: ref, repo: foreign})
				}
			}
			continue
		}
		key := prefix + "f" + s.kind + "/" + node.Path
		open := !p.log.collapsed[key]
		rows = append(rows, logRefRow{kind: logRefFolder, depth: depth, label: node.Name, key: key, open: open})
		if open {
			rows = a.appendLogNodes(rows, p, prefix, foreign, s, node.Children, depth+1, favorites, favoritesOnly)
		}
	}
	return rows
}

// refNode describes row i of the reference pane to its tree. HEAD and the references of the
// walked repository show as selected when the log walks them or they are marked; the other rows
// only fold or switch repository.
func (v *logView) refNode(i int) ui.TreeNode {
	r := v.refItems[i]
	selected := v.refMarks[r.key]
	if len(v.refMarks) == 0 && v.refAnchor == "" {
		selected = v.refSel == r.key
	}
	selected = selected && (r.kind == logRefHead || r.kind == logRefReference)
	return ui.TreeNode{Depth: r.depth, Branch: r.kind == logRefSection || r.kind == logRefFolder || r.kind == logRefRepository, Expanded: r.open, Selected: selected}
}

// logRefScope is what the marks of the reference pane belong to: the project, the repository the
// log walks and the reference it selects.
type logRefScope struct {
	p              *project
	repo, selected string
}

// syncLogRefMarks drops the marks of the reference pane when they no longer belong to what the
// log walks: when it walks another repository, or selects another reference than a click in the
// pane left selected (a menu, the popover, a deletion). It also drops the marks of references
// the log no longer lists, so that a branch created again under a deleted name is not marked.
// Marks of rows the pane does not show, folded or filtered out, stay, as Core keeps them.
func (v *logView) syncLogRefMarks(p *project) {
	scope := logRefScope{p: p, repo: p.logRepoID(), selected: p.log.refSelected}
	if scope != v.refScope {
		v.refScope = scope
		v.forgetLogRefMarks()
		return
	}
	for key := range v.refMarks {
		if _, ok := p.log.findReference(key); !ok && key != "HEAD" {
			delete(v.refMarks, key)
		}
	}
}

// forgetLogRefMarks drops the marks of the reference pane and its anchor.
func (v *logView) forgetLogRefMarks() { v.refMarks, v.refAnchor = nil, "" }

// markedLogRefs are the references of the walked repository marked in the reference pane, in the
// order the log lists them, and whether HEAD is marked. Marks the pane has not synced to p yet
// count for nothing.
func (v *logView) markedLogRefs(p *project) (refs []core.GitReference, head bool) {
	l := &p.log
	if len(v.refMarks) == 0 || v.refScope != (logRefScope{p: p, repo: p.logRepoID(), selected: l.refSelected}) {
		return nil, false
	}
	index := l.referenceIndex()
	ordinals := make([]int, 0, len(v.refMarks))
	for key, marked := range v.refMarks {
		if ordinal, ok := index.byName[key]; marked && ok {
			ordinals = append(ordinals, ordinal)
		}
	}
	if len(ordinals) == 0 {
		return nil, v.refMarks["HEAD"]
	}
	slices.Sort(ordinals)
	refs = make([]core.GitReference, len(ordinals))
	for i, ordinal := range ordinals {
		refs[i] = l.referenceAt(ordinal)
	}
	return refs, v.refMarks["HEAD"]
}

// reduceLogRefMarks applies a click on HEAD or a reference of the pane to its marks, with Core's
// workspace.rowSelection over HEAD and the references the pane shows, top to bottom. It reports
// whether the click applied; Core rejects a row that went away since the paint that showed it.
func (a *App) reduceLogRefMarks(p *project, action core.RowAction) bool {
	v, l := &a.logView, &p.log
	rows := make([]string, 0, len(v.refItems))
	for i := range v.refItems {
		if r := &v.refItems[i]; r.kind == logRefHead || r.kind == logRefReference {
			rows = append(rows, r.key)
		}
	}
	selection := core.RowSelection{Anchor: v.refAnchor}
	if l.refSelected != "" {
		selection.Selected = new(l.refSelected)
	}
	for key := range v.refMarks {
		selection.Marked = append(selection.Marked, key)
	}
	ctx, cancel := context.WithTimeout(a.operationContext(context.Background()), kernelCallTimeout)
	defer cancel()
	result, err := a.kernel.ReduceRowSelection(ctx, rows, selection, action)
	if err != nil {
		a.operationFailed("git_log_ref_selection", err)
		a.notifyError(a.text.Errors.Core(err.Error()))
		return false
	}
	if result.Rejection != "" {
		return false
	}
	v.refMarks = nil
	if len(result.Selection.Marked) > 0 {
		v.refMarks = make(map[string]bool, len(result.Selection.Marked))
		for _, key := range result.Selection.Marked {
			v.refMarks[key] = true
		}
	}
	v.refAnchor = result.Selection.Anchor
	return true
}

// refRowLabel is the accessible name of row i of the reference pane.
func (v *logView) refRowLabel(i int) string { return v.refItems[i].label }

// logRefRowIcon is the size of the icon of a row of the reference pane.
const logRefRowIcon = 14

// drawLogRefContent declares what row of the reference pane shows after its arrow. Viva's Tree
// starts a row without an arrow (HEAD, a reference) where the arrow of a row with one is, so such
// a row keeps the arrow's room empty, and its icon lines up with the name of a section or the
// icon of a folder beside it.
func (a *App) drawLogRefContent(p *project, row gfx.ID, r logRefRow, selected bool) {
	name := a.sidebarName(row, selected)
	name.Style.Size = a.theme.Metrics.FontSizeM
	switch r.kind {
	case logRefHead, logRefReference, logRefForeign:
		ui.Row().Grow(1).Shrink(1).MinWidth(0).Items(ui.Center).Gap(ui.PageTheme().Metrics.GapItem).PadLeft(treeChevron).Children(func() {
			trailing := ""
			if r.kind == logRefHead {
				ui.Icon(icons.Tag).Size(logRefRowIcon, logRefRowIcon).Color(referenceColor("head", a.colors.Dark))
			} else {
				ref := r.ref
				kind := map[string]string{"local": "branch", "remote": "remote", "tag": "tag"}[ref.Kind]
				icon := icons.GitBranch
				switch {
				case ref.Kind == "tag":
					icon = icons.Tag
				case ref.IsCurrent:
					kind, icon = "head", icons.Tag
				}
				if ref.Ahead > 0 {
					trailing = "↑" + strconv.Itoa(ref.Ahead)
				}
				if ref.Behind > 0 {
					trailing = strings.TrimSpace(trailing + " ↓" + strconv.Itoa(ref.Behind))
				}
				ui.Icon(icon).Size(logRefRowIcon, logRefRowIcon).Color(referenceColor(kind, a.colors.Dark))
			}
			sidebarNameSlot().Grow(1).Children(func() {
				label := name.Label(r.label)
				var target ui.Box
				hasTarget := false
				if r.kind == logRefReference || (r.kind == logRefForeign && r.ref != nil && r.ref.Kind == "tag") {
					target = label.LabelFor(row)
					hasTarget = true
				}
				if hasTarget && r.ref != nil && r.ref.Kind == "tag" {
					if tag, ok := p.logTagForRow(r); ok {
						target.Tooltip(a.tagTooltip(tag))
					}
				}
				if hasTarget && r.kind == logRefReference {
					a.drawLogRefMenu(target, p, *r.ref)
				}
			})
			if r.kind != logRefHead && r.ref != nil {
				rowRoot := p.logRepositoryRoot()
				if r.kind == logRefForeign && r.repo != "" {
					if root := p.rootOf(r.repo); root != "" {
						rowRoot = root
					}
				}
				if a.branchFavorite(p, rowRoot, r.ref.FullName) {
					ui.Icon(icons.Pin).Size(12, 12).Shrink(0).Color(a.colors.Accent)
				}
			}
			if trailing != "" {
				ui.Text(trailing).Muted().FontSize(a.theme.Metrics.FontSizeS).Shrink(0)
			}
		})
		return
	case logRefSection:
		name.Style.Weight = gfx.WeightMedium
	case logRefRepository:
		ui.Icon(icons.Folder).Size(logRefRowIcon, logRefRowIcon).Color(r.tint)
		name.Style.Weight, name.Style.Color = gfx.WeightMedium, r.tint
	case logRefFolder:
		ui.Icon(icons.Folder).Size(logRefRowIcon, logRefRowIcon).Color(a.colors.Subtle)
	}
	sidebarNameSlot().Grow(1).Children(func() { name.Label(r.label) })
	if r.kind == logRefRepository && p.logChosen(r.repo) {
		ui.Icon(icons.Check).Size(12, 12).Shrink(0).Color(a.colors.Subtle)
	}
}

// toggleLogRef opens or closes the section or folder of a row; while the filter has text the
// sections show every match and do not fold.
func (a *App) toggleLogRef(p *project, r logRefRow, query string) {
	if (r.kind == logRefSection || r.kind == logRefFolder || r.kind == logRefRepository) && query == "" {
		p.log.collapsed[r.key] = r.open
		a.logView.invalidateRefRows()
	}
}

// chooseLogRef acts on a choice of row r of the reference pane: a repository's node, a section or
// a folder folds, a reference of another repository walks that reference in its repository, and
// HEAD or a reference of the walked repository becomes the one the log walks. A click on HEAD or
// a reference also goes to the pane's marks, as reduceLogRefMarks says: a plain click drops them,
// a Cmd or Ctrl click marks or unmarks the row and a Shift click marks the rows from the anchor.
// Enter, a choice with no click behind it, leaves the marks.
func (a *App) chooseLogRef(p *project, r logRefRow, query string, clicked bool, mods gfx.Modifiers) {
	l, v := &p.log, &a.logView
	switch r.kind {
	case logRefSection, logRefFolder, logRefRepository:
		a.toggleLogRef(p, r, query)
	case logRefForeign:
		a.setLogRepo(p, r.repo, r.ref.FullName, r.ref.ShortName)
	default:
		if clicked {
			action := core.ChooseRow(r.key)
			switch {
			case mods&ui.Primary != 0:
				action = core.ToggleRow(r.key)
			case mods&gfx.ModifierShift != 0:
				action = core.ExtendRow(r.key)
			}
			if !a.reduceLogRefMarks(p, action) {
				return
			}
		}
		l.refSelected = r.key
		a.setLogReference(p, r.key, r.short)
		// The marks belong to what the click left the log walking.
		v.refScope = logRefScope{p: p, repo: p.logRepoID(), selected: l.refSelected}
	}
}

// drawLogCommits declares the commit pane: the filter bar over the list.
func (a *App) drawLogCommits(p *project) ui.Box {
	return ui.Column().FillHeight().MinWidth(logCommitsMin).Clip().Children(func() {
		a.drawLogToolbar(p)
		ui.Divider()
		a.drawSyncStatus(p)
		a.drawLogList(p)
	})
}

// drawGitActions declares the button of the Git actions menu in the Git tool window's header,
// beside the hide button, with the menu under it. It shows on every tab: fetching, updating
// the branch and refreshing the log act on the repository, not on the tab. The button keeps
// its width while the tabs give theirs up, so a narrow pane cuts the tab labels, not it.
func (a *App) drawGitActions(p *project) {
	l := &p.log
	menu, clicked := a.gitToolButton(a.text.Git.Actions, icons.EllipsisVertical, l.popover == logPopoverMenu, false)
	menu.Shrink(0)
	if clicked {
		ui.After(func() { a.toggleLogPopover(p, logPopoverMenu) })
	}
	a.drawLogMenu(p, menu)
}

// drawLogToolbar declares the filter bar: the text filter, the filters (the filter chips, the
// repository the log walks and the button that shows every reference again), and the view
// buttons, as IDEA's log toolbar lays them out. The filters keep their width; a bar short of room
// moves the view buttons, the last first, into its overflow menu, then narrows the text filter to
// logSearchFloor, and only a bar too narrow for that cuts the filters' end. The menu of the Git
// actions is in the tool window's header (drawGitActions).
func (a *App) drawLogToolbar(p *project) {
	l, v, g := &p.log, &a.logView, a.text.Git
	shown := logViewFit(v.barWidth, v.filtersWidth, logViewCount)
	if shown == logViewCount && l.popover == logPopoverViewMore {
		l.popover = logPopoverNone // the bar has room for every button again
	}
	searchMin := float32(logSearchMin)
	if shown == 0 {
		searchMin = logSearchWidth(v.barWidth, v.filtersWidth)
	}
	ui.Row().Height(logToolbarHeight).FillWidth().Shrink(0).Items(ui.Center).Gap(logBarGap).PadX(logBarPad).Draw(v.barDraw).Children(func() {
		ui.TextField(&v.search, g.TextOrHash, g.TextOrHash, ui.WithID(logSearchID)).MinWidth(searchMin).Grow(1).MaxWidth(320)
		ui.Row().Shrink(1).MinWidth(0).Clip().Items(ui.Center).Children(func() {
			ui.Row().Shrink(0).Items(ui.Center).Gap(logBarGap).Draw(v.filtersDraw).Children(func() {
				a.drawLogFilters(p)
			})
		})
		ui.Spacer()
		ui.Row().Shrink(0).Items(ui.Center).Gap(logBarGap).Children(func() {
			for i := range shown {
				b := a.logViewButton(p, i)
				if a.gitIconButton(b.label, b.icon, b.lit, b.disabled) {
					ui.After(func() { a.runLogView(p, i) })
				}
			}
			if shown < logViewCount {
				a.drawLogViewMore(p, shown)
			}
		})
	})
}

// drawLogFilters declares the filters of the filter bar: the filter chips with their popovers, the
// repository the log walks, and, while the log walks one reference, the button that shows every
// reference again.
func (a *App) drawLogFilters(p *project) {
	l, g := &p.log, a.text.Git
	dates := [logDateCount]string{g.AnyTime, g.Today, g.Yesterday, g.Last7Days, g.Last30Days}
	chips := [logChipCount]struct {
		label, value string
		popover      logPopover
	}{
		{g.FilterBranch, l.referenceLabel, logPopoverBranch},
		{g.FilterUser, l.user, logPopoverUser},
		{g.FilterDate, "", logPopoverDate},
		{g.FilterPaths, l.path, logPopoverPath},
	}
	if l.date != logAnyTime {
		chips[logChipDate].value = dates[l.date]
	}
	for i, chip := range chips {
		box := a.drawLogChip(i, chip.label, chip.value, l.popover == chip.popover)
		if box.Clicked() {
			ui.After(func() { a.toggleLogPopover(p, chip.popover) })
		}
		a.drawLogPopover(p, chip.popover, box)
	}
	a.drawLogRepoLabel(p)
	if l.reference != "" {
		if a.gitIconButton(g.ShowAll, icons.Plus, false, false) {
			ui.After(func() {
				l.refSelected = ""
				a.setLogReference(p, "", "")
			})
		}
	}
}

// The view buttons at the end of the filter bar, in the order the bar shows them. A bar short of
// room moves the last ones into its overflow menu first.
const (
	logViewCompare = iota
	logViewDetails
	logViewRefresh
	logViewDecorations
	logViewFind
	logViewEdges
	logViewCount
)

// logViewButtonSpec is what a view button of the filter bar shows: its label and icon, whether it
// is drawn pressed (lit) and whether it is disabled. toggle says it switches a setting, on or off
// as state says, which the overflow menu shows as a check mark.
type logViewButtonSpec struct {
	label         string
	icon          gfx.Icon
	lit, disabled bool
	toggle, state bool
}

// logViewButton is what view button i of the filter bar shows.
func (a *App) logViewButton(p *project, i int) logViewButtonSpec {
	l, g := &p.log, a.text.Git
	switch i {
	case logViewCompare:
		return logViewButtonSpec{label: g.CompareBranch, icon: icons.ArrowLeftRight, disabled: l.comparing}
	case logViewDetails:
		return logViewButtonSpec{label: g.ShowDetails, icon: icons.PanelRight, lit: l.showDetails, toggle: true, state: l.showDetails}
	case logViewRefresh:
		return logViewButtonSpec{label: g.RefreshLog, icon: icons.RefreshCw}
	case logViewDecorations:
		icon := icons.EyeOff
		if l.decorations {
			icon = icons.Eye
		}
		return logViewButtonSpec{label: g.Decorations, icon: icon, toggle: true, state: l.decorations}
	case logViewFind:
		return logViewButtonSpec{label: g.FindInLog, icon: icons.Search}
	default:
		icon := icons.ArrowDownToLine
		if l.expanded {
			icon = icons.ArrowUpDown
		}
		return logViewButtonSpec{label: g.LongEdges, icon: icon, lit: l.expanded, toggle: true, state: l.expanded}
	}
}

// runLogView does what view button i of the filter bar does, pressed in the bar or chosen in its
// overflow menu.
func (a *App) runLogView(p *project, i int) {
	l := &p.log
	switch i {
	case logViewCompare:
		a.compareReferences(p, l.currentReference(), nil)
	case logViewDetails:
		l.showDetails = !l.showDetails
	case logViewRefresh:
		a.refreshLog(p)
	case logViewDecorations:
		l.decorations = !l.decorations
	case logViewFind:
		a.logView.focus = logSearchID
	case logViewEdges:
		l.expanded = !l.expanded
		if !l.loading {
			a.reproject(p, 0)
		}
	}
}

// logViewFit is how many of count view buttons the filter bar shows: all of them when they fit in
// a bar barWidth wide beside the text filter at its least width and filters filtersWidth wide,
// otherwise as many as fit with the button of the overflow menu after them. A bar not laid out
// yet shows them all.
func logViewFit(barWidth, filtersWidth float32, count int) int {
	if barWidth <= 0 {
		return count
	}
	// The text filter, the filters, the spacer and the buttons stand logBarGap apart.
	room := barWidth - 2*logBarPad - logSearchMin - filtersWidth - 3*logBarGap
	fits := int((room + logBarGap) / (shellHideSize + logBarGap))
	if fits >= count {
		return count
	}
	return max(fits-1, 0)
}

// logSearchWidth is the least width of the text filter of a bar barWidth wide that has moved every
// view button into its overflow menu: the room the filters filtersWidth wide and the menu's button
// leave it, no more than logSearchMin and no less than logSearchFloor.
func logSearchWidth(barWidth, filtersWidth float32) float32 {
	room := barWidth - 2*logBarPad - filtersWidth - shellHideSize - 3*logBarGap
	return min(max(room, logSearchFloor), logSearchMin)
}

// measureLogBar records in width the width d laid its box out at and, when it changed, asks for
// one more paint: which view buttons the filter bar shows is worked out from it.
func measureLogBar(width *float32, d *ui.DrawContext) {
	if d.Rect.Width != *width {
		*width = d.Rect.Width
		d.Canvas.RequestFrame()
	}
}

// drawLogViewMore declares the button of the filter bar's overflow menu and, while it is open, the
// menu: the view buttons from first on, which the bar has no room for, each with its icon, and a
// setting one switches checked when it is on.
func (a *App) drawLogViewMore(p *project, first int) {
	l := &p.log
	label := i18n.Shared(a.language(), "git.log.toolbar.moreActions")
	button, clicked := a.gitToolButton(label, icons.Ellipsis, l.popover == logPopoverViewMore, false)
	if clicked {
		ui.After(func() { a.toggleLogPopover(p, logPopoverViewMore) })
	}
	if l.popover != logPopoverViewMore {
		return
	}
	open := true
	ui.Menu(button, &open, func(menu *ui.MenuItems) {
		for i := first; i < logViewCount; i++ {
			b := a.logViewButton(p, i)
			item := menu.Item(b.label).Icon(b.icon).Disabled(b.disabled)
			if b.toggle {
				item = item.Checked(b.state)
			}
			if item.Clicked() {
				ui.After(func() { a.runLogView(p, i) })
			}
		}
	})
	if !open {
		l.popover = logPopoverNone
	}
}

// drawLogRepoLabel declares, after the filter chips, the name of the repository the log walks in
// its color, or the colors and the count of the repositories it walks together. A click lists the
// repositories of the folder to walk (drawLogRoots). While the log walks a nested repository alone
// a button leads back to the project's own.
func (a *App) drawLogRepoLabel(p *project) {
	l := &p.log
	if !p.workspaceMode() && p.nested.logRepo == "" {
		return
	}
	g := a.text.Git.Repositories
	id := p.logRepoID()
	name, tint := p.repositoryName(id), a.repositoryTint(p, id)
	several := p.walksSeveral()
	if several {
		name, tint = g.Several(len(p.nested.chosen)), a.colors.Text
	}
	tip := g.Current(name)
	if p.workspaceMode() {
		tip = g.Choose
	}
	ui.Part("repo")
	open := l.popover == logPopoverRoots
	label := ui.Row().Height(logButtonSize).Shrink(0).Items(ui.Center).Gap(4).PadX(6).
		Radius(a.theme.Metrics.RadiusItem())
	if p.workspaceMode() {
		label = label.HitWith(ui.ID(), tip, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand})
		if open {
			label = label.Background(a.colors.Active)
		} else {
			label = label.Hover(ui.Look{}.Background(a.colors.Hover))
		}
	} else {
		label = label.HitWith(ui.ID(), tip, gfx.HitOptions{Role: gfx.RoleStatus})
	}
	label = label.Tooltip(tip)
	label.Children(func() {
		if several {
			for _, chosen := range p.nested.chosen {
				a.drawRepositorySwatch(p, chosen)
			}
		} else {
			ui.Icon(icons.Folder).Size(14, 14).Shrink(0).Color(tint)
		}
		ui.Text(name).Weight(gfx.WeightMedium).Color(tint).Ellipsis().MaxWidth(160)
		if p.workspaceMode() {
			ui.Icon(icons.ChevronDown).Size(12, 12).Shrink(0).Color(a.colors.Subtle)
		}
	})
	if p.workspaceMode() {
		if label.Clicked() {
			ui.After(func() { a.toggleLogPopover(p, logPopoverRoots) })
		}
		a.drawLogPopover(p, logPopoverRoots, label)
	}
	if !several && p.nested.logRepo != "" && p.git.isRepository() {
		own := p.ownID()
		ui.Part("repo-back")
		if ui.Button(g.Back(p.repositoryName(own))).Ghost().Shrink(0).Clicked() {
			ui.After(func() { a.setLogRepo(p, own, "", "") })
		}
	}
}

// drawLogChip declares a filter chip: its name, or the filter it applies, and a chevron.
func (a *App) drawLogChip(i int, label, value string, open bool) ui.Box {
	text := label
	if value != "" {
		text = a.text.Git.FilterValue(label, value)
	}
	ui.KeyInt(i)
	chip := ui.Row().Height(logButtonSize).Shrink(0).Items(ui.Center).Gap(4).PadX(8).
		Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), text, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand})
	switch {
	case open:
		chip = chip.Background(a.colors.Active)
	case value != "":
		chip = chip.Background(a.colors.Hover)
	default:
		chip = chip.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	chip.Children(func() {
		color := a.colors.Subtle
		if value != "" {
			color = a.colors.Text
		}
		ui.Text(text).Color(color).MaxWidth(180).Ellipsis()
		ui.Icon(icons.ChevronDown).Size(12, 12).Color(a.colors.Subtle)
	})
	return chip
}

const (
	logScrollLookahead = 180 * time.Millisecond
	logScrollMaxGap    = 50 * time.Millisecond
	logScrollMaxMargin = 1440
)

// logScrollSample belongs to one published list. Only actual downward motion
// earns extra lead; a repaint at the same offset must not request another page.
type logScrollSample struct {
	rows   logSliceKey[core.GraphRow]
	at     time.Time
	offset float32
	lead   float32
}

func (s *logScrollSample) margin(now time.Time, offset float32) float32 {
	dt, dy := now.Sub(s.at), offset-s.offset
	if dy == 0 && dt >= 0 && dt < logScrollMaxGap {
		// Multiple Viva passes can observe the same position within one tick.
		// Don't shorten the interval used to measure the next movement.
		return logLoadMoreMargin
	}
	s.at, s.offset = now, offset
	if dy <= 0 || dt <= 0 || dt >= logScrollMaxGap {
		s.lead = 0
		return logLoadMoreMargin
	}
	// Use the slower of two consecutive movements so a jump or a single
	// unusually short frame cannot open the fast window. At 7200 px/s this
	// leaves about 1300 px for the history read and graph projection.
	previous := s.lead
	s.lead = min(logScrollMaxMargin, dy*float32(logScrollLookahead)/float32(dt))
	return max(logLoadMoreMargin, min(previous, s.lead))
}

// drawLogList declares the commit list, or what stands in for it. Only the rows in view are
// declared, so a long history costs what fits; the row after the last stands for the next
// page while there is one.
func (a *App) drawLogList(p *project) {
	l, v, g := &p.log, &a.logView, a.text.Git
	// A new projection (including a page append) or explicit navigation is
	// not a continuation of the user's scroll, even at the same list length.
	if rows := logSliceOf(l.graph.Rows); v.prefetch.rows != rows || l.reveal != logRevealNone {
		v.prefetch = logScrollSample{rows: rows}
	}
	switch {
	case p.git.safeMode:
		a.safeModePanel(p, i18n.Shared(a.language(), "desktop.trust.gitSafeMode"))
		return
	case p.git.remoteAbove:
		a.gitEmpty(i18n.Shared(a.language(), "desktop.remote.workspace.gitAbove"))
		return
	case !p.git.loaded || l.loading && len(l.commits) == 0:
		a.gitEmpty(g.Loading)
		return
	case p.git.err != nil && !p.logHasRepository():
		ui.Column().Fill().Center().Gap(8).PadX(shellContentPad).Children(func() {
			ui.Paragraph(g.Failed(p.git.err.Error()), 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if ui.Button(g.Retry).Ghost().Clicked() {
				ui.After(func() { a.refreshChanges(p) })
			}
		})
		return
	case !p.hasRepository():
		a.gitEmpty(g.NotRepository)
		return
	case !p.git.isRepository() && p.logRepo() == nil:
		// The folder is no repository; the log walks a nested one once Core picked it.
		a.gitEmpty(g.Loading)
		return
	case l.err != nil:
		a.gitEmpty(g.Failed(l.err.Error()))
		return
	case len(l.commits) == 0:
		a.gitEmpty(g.NoCommits)
		return
	case len(l.graph.Rows) == 0 && l.fileHistoryRoot != "" && l.projStop != nil:
		a.gitEmpty(g.Loading)
		return
	case len(l.graph.Rows) == 0 && l.filtered():
		ui.Column().Fill().Center().PadX(shellContentPad).Children(func() {
			ui.Paragraph(g.NoMatches, 3).FillWidth().TextCenter().Color(a.colors.Subtle)
			if l.hasMore || l.loadingMore || l.limitReached || l.projStop != nil || l.projFailed {
				ui.Part("empty-footer")
				a.drawLogFooter(p, ui.Row())
			}
		})
		return
	}
	rows := l.graph.Rows
	n := len(rows)
	if v.commits.Selection == nil {
		v.commits.Selection, v.commits.Key = &v.chosen, a.logCommitKey
	}
	focusRow := -1
	if reveal := l.reveal; reveal != logRevealNone {
		l.reveal = logRevealNone
		if at := l.visibleRow(l.selected); at >= 0 {
			v.commits.ScrollIntoView(at)
			if reveal == logRevealWithFocus {
				focusRow = at
			}
		}
	}
	// The list's choice follows the commit selected anywhere else: a reference located in
	// the graph, a selection that a filter dropped. With no row selected before or after, the
	// commits chosen are left as they are.
	if cur := v.commits.Selected(); !v.commits.Changed() && (cur < 0 || cur >= n || rows[cur].CommitHash != l.selected) {
		if at := l.visibleRow(l.selected); at >= 0 || cur >= 0 {
			v.commits.Select(at)
			v.chosen.Clear()
			if at >= 0 {
				v.chosen.Add(a.logCommitKey(at))
			}
		}
	}
	total := n
	if l.hasMore || l.loadingMore || l.limitReached || l.projFailed {
		total++
	}
	a.syncLogColumns()
	a.syncLogRootColumn(ui.Canvas(), p)
	v.graphHover.rows = v.graphHover.rows[:0]
	v.hoveredGraphArrow, v.focusedGraphArrow = logGraphArrowHighlight{}, logGraphArrowHighlight{}
	if ui.Canvas().Pressed().IsZero() {
		v.pressedGraphArrow = logGraphArrowPress{}
	}
	if v.columns.listDraw == nil {
		v.columns.listDraw = func(d *ui.DrawContext) { v.columns.listX = d.Rect.X }
	}
	var area ui.Box
	// Size the stack to the remaining viewport, not the full height of the commit history.
	ui.Stack().Fill().MinHeight(0).Draw(v.columns.listDraw).Children(func() {
		ui.Part("commits")
		area = ui.List(&v.commits, total, func(row ui.ListRow) {
			if row.Index == focusRow {
				ui.Canvas().RequestFocusOnce(row.ID)
			}
			a.drawLogRow(p, rows, row)
		}).Scrollbars().Fill().DrawOver(v.graphHoverDraw)
		a.drawLogColumnGrips(ui.Canvas())
	})
	if v.commits.Changed() {
		if i := v.commits.Selected(); i >= 0 && i < n {
			a.selectCommit(p, rows[i].CommitHash)
		}
	}
	s := area.ScrollState()
	if !l.hasMore || s.Viewport <= 0 {
		v.prefetch = logScrollSample{}
		return
	}
	margin := float32(logLoadMoreMargin)
	if a.now != nil {
		margin = v.prefetch.margin(a.now(), s.Offset)
	}
	// ScrollState.Content still describes the previous layout when a page arrives.
	// Use the current list's end so the old footer cannot trigger another read.
	if s.Offset+s.Viewport >= v.commits.RowOffset(total)-margin {
		// Viva repaints after delivering the click. Let the footer's click handler
		// start a page with its user operation before automatic paging runs again.
		if _, clicking := ui.Canvas().ClickTarget(); !clicking {
			a.within(operation{}, func(a *App) { a.loadMoreLog(p) })
		}
	}
}

// drawLogRow declares one row of the commit list: a commit, whose graph and texts the draw
// callback paints, or the row under the commits that loads the next page.
func (a *App) drawLogRow(p *project, rows []core.GraphRow, row ui.ListRow) {
	l, v := &p.log, &a.logView
	i := row.Index
	if i >= len(rows) {
		a.drawLogFooter(p, row.Element)
		return
	}
	box := row.Element.Height(logRowHeight).FillWidth()
	switch {
	case rows[i].CommitHash == l.selected || v.chosen.Len() > 1 && v.commits.Chosen(i):
		box = box.Background(a.colors.Selection)
	case l.currentRows[rows[i].CommitHash]:
		box = box.Background(currentBranchBackground(a.colors.Dark)).Hover(ui.Look{}.Background(a.colors.Hover))
	default:
		box = box.Hover(ui.Look{}.Background(a.colors.Hover))
	}
	// The menu hangs on the row the list already identifies: an identity of its own would
	// take the row's presses from the list, which then never chooses the commit.
	menu := a.logCommitMenu(p, i)
	ui.ContextMenu(box, menu)
	box.Draw(v.rowPainter(a, i))
	a.drawLogRootCell(p, p.logCommitRepo(rows[i].CommitHash), menu)
	a.drawLogGraphArrows(p, row, rows[i], menu)
}

// drawLogFooter declares the row under the list that loads the next page, or that says the log
// read as many commits as its settings let it and offers them.
func (a *App) drawLogFooter(p *project, footer ui.Box) {
	l, g := &p.log, a.text.Git
	footer.Height(logRowHeight * 1.5).FillWidth().Items(ui.Center).Gap(8).PadX(12).Children(func() {
		ui.Spacer()
		switch {
		case l.loadingMore || l.projStop != nil:
			ui.Text(g.LoadingCommits).Muted()
		case l.moreFailed || l.projFailed:
			ui.Text(g.LoadMoreFailed).Color(a.colors.Warning)
			ui.Part("retry-more")
			if ui.Button(g.Retry).Ghost().Clicked() {
				ui.After(func() {
					if a.project != p || p.logReads.retired || !l.projFailed && !l.moreFailed {
						return
					}
					a.performed("git.log.retryMore", surfaceButton)
					if l.projFailed {
						a.reproject(p, 0)
						return
					}
					l.moreFailed = false
					if l.walks == nil && l.cursor == "" {
						a.loadLog(p)
						return
					}
					a.loadMoreLog(p)
				})
			}
		case l.limitReached && !l.hasMore:
			ui.Text(g.LimitReached(len(l.commits))).Muted()
			ui.Part("adjust-limit")
			if ui.Button(g.AdjustLimit).Ghost().Clicked() {
				ui.After(a.openGitLogLimitSettings)
			}
		default:
			ui.Part("load-more")
			if ui.Button(g.LoadMore).Ghost().Clicked() {
				ui.After(func() {
					if a.project != p || p.logReads.retired || l.loadingMore || !l.hasMore {
						return
					}
					a.performed("git.log.loadMore", surfaceButton)
					a.loadMoreLog(p)
				})
			}
		}
		ui.Spacer()
	})
}

// logCommitKey keeps list focus and selection tied to a commit in its own
// repository. Zero belongs to the loading footer.
func (a *App) logCommitKey(i int) int {
	p := a.project
	if p == nil || i < 0 || i >= len(p.log.graph.Rows) {
		return 0
	}
	v := &a.logView
	id := p.logCommitIdentity(p.log.graph.Rows[i].CommitHash)
	if k, ok := v.keys[id]; ok {
		return k
	}
	if v.keys == nil {
		v.keys = make(map[logCommitIdentity]int)
	}
	// Viva needs a unique key below 2^31. Number the commits as they appear.
	k := len(v.keys) + 1
	v.keys[id] = k
	return k
}
