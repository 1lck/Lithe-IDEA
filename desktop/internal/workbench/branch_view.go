package workbench

import (
	"slices"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// This file declares the branch popup of the title bar and the dialogs it opens, in the
// overlay page (git_overlay.go). The popup hangs off the branch button, which the title bar
// still declares with the Frame (branch_chrome.go); its state and the writes it starts are in
// branch.go.

const (
	// branchPopupWidth and branchPopupMaxHeight size the popup; a longer list scrolls.
	branchPopupWidth       = 360
	branchPopupMaxHeight   = 560
	branchPopupMinWidth    = 280
	branchPopupMargin      = 8
	branchPopupDragInside  = 12
	branchPopupDragOutside = 8
	branchPopupKeyStep     = 16
	// branchRowHeight is the height of every row of the popup, as dense as IDEA's popup, and
	// branchIndent the step of each level of a tree: a folder's chevron sits one step left of
	// its icon, so the icons of one level line up whether or not the row folds.
	branchRowHeight = 24
	branchIndent    = chromeMarkSize + chromeGap
	// branchDialogWidth is the width of the dialogs.
	branchDialogWidth = 440
	// branchBlockingHeight caps the list of paths the conflict dialog shows.
	branchBlockingHeight = 160
)

// branchSectionKeys are the keys of the sections of the list, recent ones first, as
// branchSession.collapsed keeps them. The last three follow branchSession.sections.
var branchSectionKeys = [4]string{"recent", "local", "remote", "tag"}

// branchRowKey is the key of the row of r in the section key: a branch is listed under
// Recent and under Local, and each row has a menu of its own.
func branchRowKey(section string, r core.GitReference) string {
	return section + "\x00" + r.FullName
}

// branchInset is the left padding of a row at depth in the list: depth 0 is a section's head.
func branchInset(depth int) float32 { return chromeEdge + float32(depth)*branchIndent }

// drawBranchPopup hangs the shared popover from the title-bar branch button.
func (a *App) drawBranchPopup(p *project, anchor ui.Box) {
	b, t := &a.branch, a.text.Branch
	resize := ui.State[branchPopupDrag]("branch-popup-drag")
	width, offset := resize.layout(ui.PageBounds(), &b.popupWidth)
	anchor.Draw(resize.recordAnchor)
	padding := a.theme.Metrics.PadSurface
	spec := ui.PopoverSpec{
		Align: ui.Start, AlignOffset: offset, Offset: chromeMenuOffset, Width: width,
		Margin: branchPopupMargin, Padding: padding, ConsumeOutsidePress: true,
	}
	ui.Popover(anchor, &b.open, spec, func() {
		ui.Column().FillWidth().MaxHeight(branchPopupMaxHeight).Gap(chromeMenuItems).Draw(resize.recordPanel).Children(func() {
			a.drawBranchPanel(p, t)
			ui.Part("resize")
			resize.handle(a.text.Panel.Resize, padding, a.theme.Ring)
		})
	})
	if !b.open {
		// The press outside or Escape closed it; a closed popup has no repository panel or row menu.
		b.repoOpen, b.menu = false, ""
		resize.active, resize.placed = false, false
	}
}

// branchPopupDrag keeps the temporary width and left edge in the popover view.
// Only a completed drag or a keyboard adjustment changes the preferred width.
type branchPopupDrag struct {
	input                           ui.Handlers
	viewport                        gfx.Rect
	anchorX, left, origin           float32
	width, startX, startWidth, live float32
	chosenWidth                     *float32
	active, placed                  bool
}

func (d *branchPopupDrag) layout(viewport gfx.Rect, chosenWidth *float32) (width, offset float32) {
	if d.viewport != viewport && !d.active {
		d.placed = false
	}
	d.viewport, d.chosenWidth = viewport, chosenWidth

	left := viewport.X + branchPopupMargin
	right := viewport.Right() - branchPopupMargin
	if d.placed {
		left = max(left, min(d.origin, right-branchPopupMinWidth))
		offset = left - d.anchorX
	}
	width = *chosenWidth
	if width == 0 {
		width = branchPopupWidth
	}
	if d.active {
		width = d.live
	}
	d.width = min(width, max(1, right-left))
	return d.width, offset
}

func (d *branchPopupDrag) recordAnchor(ctx *ui.DrawContext) { d.anchorX = ctx.Rect.X }

func (d *branchPopupDrag) recordPanel(ctx *ui.DrawContext) {
	// The full-width inner column has the same inset on both sides.
	d.left = ctx.Rect.X - (d.width-ctx.Rect.Width)/2
}

func (d *branchPopupDrag) handle(label string, padding float32, focusColor gfx.Color) {
	if d.input.Key == nil {
		d.input = ui.Handlers{Role: gfx.RoleSeparator, Key: d.key, Pointer: d.pointer, Cursor: gfx.PointerCursorResizeHorizontal}
	}
	// Straddle the border without taking the search or scrollbar's hit area.
	gripWidth := min(padding, branchPopupDragInside) + branchPopupDragOutside
	ui.Control(label, &d.input).Absolute().Top(-padding).Bottom(-padding).Right(-padding - branchPopupDragOutside).
		Width(gripWidth).Focus(ui.Look{}.Ring(2, focusColor)).Draw(d.pointerStrip)
}

func (d *branchPopupDrag) pointerStrip(ctx *ui.DrawContext) {
	// The focusable separator handles keys. Its pointer part keeps the current
	// focus when grabbed, so a mouse drag does not interrupt search.
	ctx.Canvas.HitWithOptions(d.input.Parts().At(0), ctx.Rect, "", gfx.HitOptions{
		Cursor: gfx.PointerCursorResizeHorizontal, Presentational: true,
	})
}

func (d *branchPopupDrag) limit(width float32) float32 {
	right := d.viewport.Right() - branchPopupMargin
	return min(max(1, right-d.left), max(branchPopupMinWidth, width))
}

func (d *branchPopupDrag) key(event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Modifiers != 0 || d.active {
		return gfx.EventResult{}
	}
	width := d.width
	switch event.Key {
	case gfx.KeyLeft:
		width -= branchPopupKeyStep
	case gfx.KeyRight:
		width += branchPopupKeyStep
	case gfx.KeyHome:
		width = branchPopupMinWidth
	case gfx.KeyEnd:
		width = d.viewport.Width
	default:
		return gfx.EventResult{}
	}
	width = d.limit(width)
	if width == d.width {
		return gfx.EventResult{Handled: true}
	}
	d.origin, d.placed = d.left, true
	if d.chosenWidth != nil {
		*d.chosenWidth = width
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (d *branchPopupDrag) finish() {
	if d.chosenWidth != nil && d.live != d.startWidth {
		*d.chosenWidth = d.live
	}
	d.active = false
}

func (d *branchPopupDrag) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		d.origin, d.placed = d.left, true
		d.startX, d.startWidth, d.live, d.active = event.ScreenX, d.width, d.width, true
	case gfx.PointerMove:
		if !d.active {
			return gfx.EventResult{}
		}
		if !event.Captured {
			d.finish()
			return gfx.EventResult{Repaint: true}
		}
		// Keep the laid-out left edge still as the right edge follows the pointer.
		next := d.limit(d.startWidth + event.ScreenX - d.startX)
		if next == d.live {
			return gfx.EventResult{Handled: true}
		}
		d.live = next
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerUp, gfx.PointerExit:
		if !d.active {
			return gfx.EventResult{}
		}
		d.finish()
		return gfx.EventResult{Handled: true, Repaint: true}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true}
}

// drawBranchPanel declares the popup's contents: the search field, the actions, and the
// references. Without a search the sections show Core's folder trees; a search lists every match
// by its full name. A project folder with several repositories lists them instead, as IDEA does
// (drawWorkspaceBranchPanel).
func (a *App) drawBranchPanel(p *project, t i18n.BranchMessages) {
	if p.workspaceMode() {
		a.drawWorkspaceBranchPanel(p, t)
		return
	}
	b := &a.branch
	current := b.currentReference()
	query := branchQuery(b)
	root := a.branchRoot(p)
	ui.TextField(&b.search, t.Search, t.Search).FillWidth().AutoFocus()
	if a.drawBranchActions(p, current, query, true) {
		ui.Divider()
	}
	ui.Part("view-toggles")
	a.drawBranchViewToggles(p, root)
	ui.Part("references")
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(branchPopupMaxHeight).Children(func() {
		a.drawBranchReferences(p, t, query, i18n.Shared(a.language(), "desktop.branch.favorites"), [4]string{t.Recent, t.Local, t.Remote, t.Tags})
	})
}

func (a *App) drawBranchViewToggles(p *project, root string) {
	lang := a.language()
	grouped := a.branchGroupByPrefix(p, root)
	groupDisabled := a.branch.busy || a.branch.loading || !a.branch.loaded
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Gap(4).PadX(chromeEdge).Children(func() {
		ui.Spacer()
		ui.Part("favorites-only")
		if a.branchToolbarToggle(i18n.Shared(lang, "desktop.branch.favoritesOnly"), icons.Pin, a.branch.favoritesOnly, false) {
			ui.After(func() { a.toggleBranchPopupFavoritesOnly(p) })
		}
		ui.Part("group-by-prefix")
		if a.branchToolbarToggle(i18n.Shared(lang, "desktop.branch.groupByPrefix"), icons.ListTree, grouped, groupDisabled) {
			ui.After(func() { a.toggleBranchGroupByPrefix(p, root, surfaceButton) })
		}
	})
}

func (a *App) branchToolbarToggle(label string, icon gfx.Icon, on, disabled bool) bool {
	button := ui.Button(label).Icon(icon).IconOnly().Ghost().Size(shellHideSize, shellHideSize).Shrink(0).Tooltip(label).Disabled(disabled)
	if on {
		button = button.Background(a.colors.Active)
	}
	return button.Clicked()
}

// branchQuery is the search of the popup, trimmed and in lower case.
func branchQuery(b *branchState) string {
	return strings.ToLower(strings.TrimSpace(b.search.Text()))
}

// drawBranchReferences declares the sections of the references the popup read, under labels in
// the order of branchSectionKeys, filtered by query.
func (a *App) drawBranchReferences(p *project, t i18n.BranchMessages, query, favLabel string, labels [4]string) {
	b := &a.branch
	switch {
	case b.err != nil && !b.loading:
		ui.Paragraph(t.LoadFailed(b.err.Error()), 4).Color(a.colors.Subtle).PadX(chromeEdge)
		return
	case !b.loaded:
		a.drawBranchNote(t.Loading)
		return
	}
	current := b.currentReference()
	root := a.branchRoot(p)
	org := a.branchOrganization(p, root)
	favOnly := b.favoritesOnly
	listed := false
	foldable := query == "" && !favOnly
	if foldable {
		collapsed := b.collapsed[branchFavoritesSectionKey]
		if favs := branchPopupFavorites(&b.sections, org.favorites, collapsed); len(favs) > 0 {
			listed = true
			if a.drawBranchSection(branchFavoritesSectionKey, favLabel, collapsed, true) {
				ui.After(func() { b.collapsed[branchFavoritesSectionKey] = !b.collapsed[branchFavoritesSectionKey] })
			}
			if !collapsed {
				for _, r := range favs {
					a.drawBranchRow(p, branchFavoritesSectionKey, r, r.ShortName, 1, r.FullName == current.FullName)
				}
			}
		}
	}
	for i, key := range branchSectionKeys {
		collapsed := foldable && b.collapsed[key]
		grouped := i != 0 && query == "" && org.groupByPrefix
		var refs []core.GitReference
		if i == 0 {
			if !foldable {
				// Recent branches are already in Local; search and favorites-only list each once.
				continue
			}
			refs = b.refs.RecentReferences
		} else {
			refs = branchPopupSectionRefs(&b.sections[i-1], collapsed || grouped, query, favOnly, org.favorites)
		}
		if len(refs) == 0 {
			continue
		}
		listed = true
		if a.drawBranchSection(key, labels[i], collapsed, foldable) {
			ui.After(func() { b.collapsed[key] = !b.collapsed[key] })
		}
		switch {
		case collapsed:
		case !grouped:
			for _, r := range refs {
				a.drawBranchRow(p, key, r, r.ShortName, 1, r.FullName == current.FullName)
			}
		default:
			s := &b.sections[i-1]
			a.drawBranchNodes(p, s, key, s.nodes, 1, current, org.favorites, favOnly)
		}
	}
	if !listed {
		if favOnly && query == "" {
			a.drawBranchNote(i18n.Shared(a.language(), "desktop.branch.noFavorites"))
		} else {
			a.drawBranchNote(t.NoMatches)
		}
	}
}

// drawWorkspaceBranchPanel declares the popup of a project folder with several repositories, as
// IDEA's: the search field, the shared actions spanning every repository (Update Project, Commit,
// Push, Pull, New Branch, and Fetch while searching), a row per repository in Core's order with
// its color, its name and the branch it is on, and the branches every repository has
// (drawCommonBranches). A click on a repository's row opens its panel beside it with its actions
// and references; every write there acts in that repository alone, and every write on a common
// branch acts in all of them.
func (a *App) drawWorkspaceBranchPanel(p *project, t i18n.BranchMessages) {
	b := &a.branch
	query := branchQuery(b)
	ui.TextField(&b.search, t.Search, t.Search).FillWidth().AutoFocus()
	if a.drawWorkspaceBranchActions(p, t, query) {
		ui.Divider()
	}
	ui.Scroll().Scrollbars().FillWidth().MaxHeight(branchPopupMaxHeight).Children(func() {
		for _, repo := range p.workspaceRepositories() {
			a.drawWorkspaceBranchRepo(p, t, repo, query)
		}
		a.drawCommonBranches(p, t, query)
	})
}

// drawWorkspaceBranchActions declares the workspace-wide actions at the top of a multi-repository
// branch popup in IDEA's order and reports whether any were shown. A search keeps the actions
// whose names contain it; Fetch shows while the search names it, as in drawBranchActions.
func (a *App) drawWorkspaceBranchActions(p *project, t i18n.BranchMessages, query string) bool {
	b, g := &a.branch, a.text.Git
	lang := a.language()
	// Each action waits only for its own kind of work; Core queues the Git operations that change
	// the same state and runs the others side by side.
	sync := &p.log.sync
	_, canPush := a.workspacePusher()
	commonCurrent := b.common.current()
	named := func(label string) bool { return query == "" || strings.Contains(strings.ToLower(label), query) }
	shown := 0
	if query != "" && named(g.Fetch) {
		shown++
		if a.drawBranchAction("ws-fetch", icons.Download, g.Fetch, sync.running(p.root, "git_workspace_fetch")) {
			ui.After(func() {
				a.closeBranches()
				a.fetchAllWorkspace(p, surfaceButton)
			})
		}
	}
	if update := i18n.Shared(lang, "desktop.branch.updateProject"); named(update) {
		shown++
		if a.drawBranchAction("ws-update", icons.ArrowDownLeft, update, sync.running(p.root, "git_workspace_update")) {
			ui.After(func() {
				a.closeBranches()
				a.updateWorkspaceProject(p, surfaceButton)
			})
		}
	}
	if commit := i18n.Shared(lang, "desktop.command.commit"); named(commit) {
		shown++
		if a.drawBranchAction("ws-commit", icons.GitCommitHorizontal, commit, false) {
			ui.After(a.commitFromBranches)
		}
	}
	if push := i18n.Shared(lang, "git.contextMenu.push"); named(push) {
		shown++
		if a.drawBranchAction("ws-push", icons.ArrowUp, push, !canPush) {
			ui.After(func() {
				a.closeBranches()
				a.openWorkspacePushAll(p, surfaceButton)
			})
		}
	}
	if pull := a.text.Sync.Pull.MenuItem; named(pull) {
		shown++
		if a.drawBranchAction("ws-pull", icons.ArrowDown, pull, false) {
			ui.After(func() {
				a.closeBranches()
				a.openPullDialog(p)
			})
		}
	}
	if shown > 0 && named(t.NewBranch) {
		ui.Divider()
	}
	if named(t.NewBranch) {
		shown++
		if a.drawBranchAction("ws-new", icons.Plus, t.NewBranch, b.busy || !commonCurrent.IsCurrent) {
			ui.After(func() { a.beginCreateCommon(p, commonCurrent) })
		}
	}
	return shown > 0
}

// drawWorkspaceBranchRepo declares the row of one repository of the folder's popup and, while it is
// open, its panel beside it: the actions of drawBranchActions and the sections of its references,
// each named after the repository.
func (a *App) drawWorkspaceBranchRepo(p *project, t i18n.BranchMessages, repo workspaceRepository, query string) {
	b := &a.branch
	open := b.repoOpen && a.branchRoot(p) == repo.root
	branch := p.branchOf(repo.id)
	ahead, behind := p.trackingOf(repo.id)
	label := repo.name
	if branch != "" {
		label = i18n.SharedFormat(a.language(), "desktop.branch.repositoryPanel", map[string]string{"repository": repo.name, "branch": branch})
	}
	ui.Key("repo/" + repo.id)
	row := ui.Row().Height(branchRowHeight).Shrink(0).FillWidth().Items(ui.Center).Gap(chromeMenuGap).PadX(chromeEdge).
		Radius(a.theme.Metrics.RadiusItem()).HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand, Expandable: true, Expanded: open})
	if open {
		row = row.Background(a.colors.Selection)
	} else {
		row = a.chromeHover(row)
	}
	row.Children(func() {
		a.drawRepositorySwatch(p, repo.id)
		ui.Text(repo.name).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis().Shrink(1)
		a.drawBranchTracking(ahead, behind)
		ui.Spacer()
		if branch != "" {
			ui.Text(branch).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).LineHeight(chromeLineHeight).
				Ellipsis().MaxWidth(branchPopupWidth / 2)
		}
		ui.Icon(icons.ChevronRight).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
	})
	if row.Clicked() {
		ui.After(func() { a.toggleBranchRepo(p, repo.root) })
	}
	if !open {
		return
	}
	// The press that closes the panel goes on to the popup, so a click on another repository opens
	// that one's panel at once.
	spec := ui.PopoverSpec{Side: components.PopoverRight, Align: ui.Start, Offset: chromeMenuOffset, Width: branchPopupWidth}
	ui.Popover(row, &b.repoOpen, spec, func() {
		ui.Column().FillWidth().MaxHeight(branchPopupMaxHeight).Gap(chromeMenuItems).Children(func() {
			if a.drawBranchActions(p, b.currentReference(), query, false) {
				ui.Divider()
			}
			ui.Part("view-toggles")
			a.drawBranchViewToggles(p, repo.root)
			ui.Part("references")
			ui.Scroll().Scrollbars().FillWidth().MaxHeight(branchPopupMaxHeight).Children(func() {
				lang := a.language()
				a.drawBranchReferences(p, t, query,
					i18n.SharedFormat(lang, "desktop.branch.favoritesIn", map[string]string{"repository": repo.name}),
					[4]string{
						i18n.SharedFormat(lang, "desktop.branch.recentIn", map[string]string{"repository": repo.name}),
						i18n.SharedFormat(lang, "desktop.branch.localIn", map[string]string{"repository": repo.name}),
						i18n.SharedFormat(lang, "desktop.branch.remoteIn", map[string]string{"repository": repo.name}),
						i18n.SharedFormat(lang, "desktop.branch.tagsIn", map[string]string{"repository": repo.name}),
					})
			})
		})
	})
	if !b.repoOpen {
		// A closed panel has no row menu.
		b.menu = ""
	}
}

// commitFromBranches opens the Commit tool window's changes from the branch popup.
func (a *App) commitFromBranches() {
	a.performed("git.showChanges", surfaceButton)
	a.closeBranches()
	a.layout.commitTab = commitTabChanges
	a.showChanges()
}

// drawBranchActions declares the actions at the top of the popup in IDEA's order and reports
// whether it showed any: Fetch, which shows only while the search names it, then updating,
// committing, unless commit is false, and pushing the current branch, then creating a branch,
// checking out a revision and creating a tag. A search keeps the actions whose names contain it.
// Every action works in the repository the popup lists.
func (a *App) drawBranchActions(p *project, current core.GitReference, query string, commit bool) bool {
	b, t, g := &a.branch, a.text.Branch, a.text.Git
	lang := a.language()
	root := a.branchRoot(p)
	// Each action waits only for its own kind of work; Core queues the Git operations that change
	// the same state and runs the others side by side.
	busy := b.busy
	onBranch := current.IsCurrent
	named := func(label string) bool { return query == "" || strings.Contains(strings.ToLower(label), query) }
	shown := 0
	if query != "" && named(g.Fetch) {
		shown++
		if a.drawBranchAction("fetch", icons.Download, g.Fetch, p.log.sync.running(root, "git_fetch")) {
			ui.After(func() {
				a.closeBranches()
				a.fetchAllAt(p, root, surfaceButton)
			})
		}
	}
	if named(g.UpdateBranch) {
		shown++
		if a.drawBranchAction("update", icons.ArrowDownLeft, g.UpdateBranch, !onBranch || a.syncUpdating(p, root, current.ShortName)) {
			ui.After(func() {
				a.closeBranches()
				a.updateCurrentBranchAt(p, root, current.ShortName, surfaceButton)
			})
		}
	}
	if label := i18n.Shared(lang, "desktop.command.commit"); commit && named(label) {
		shown++
		if a.drawBranchAction("commit", icons.GitCommitHorizontal, label, false) {
			ui.After(a.commitFromBranches)
		}
	}
	if push := i18n.Shared(lang, "git.contextMenu.push"); named(push) {
		shown++
		if a.drawBranchAction("push", icons.ArrowUp, push, !onBranch) {
			ui.After(func() {
				a.closeBranches()
				a.openPushOf(p, root, core.GitReference{}, surfaceButton)
			})
		}
	}
	tag := i18n.Shared(lang, "desktop.tags.newTag")
	if shown > 0 && (named(t.NewBranch) || named(t.CheckoutRevision) || named(tag)) {
		ui.Divider()
	}
	if named(t.NewBranch) {
		shown++
		if a.drawBranchAction("new", icons.Plus, t.NewBranch, busy) {
			ui.After(func() { a.beginCreate(p, current) })
		}
	}
	if named(t.CheckoutRevision) {
		shown++
		if a.drawBranchAction("revision", gfx.Icon{}, t.CheckoutRevision, busy) {
			ui.After(a.beginRevision)
		}
	}
	if named(tag) {
		shown++
		if a.drawBranchAction("tag", icons.Tag, tag, busy) {
			ui.After(func() { a.beginCreateTag(p) })
		}
	}
	return shown > 0
}

// matchingReferences returns the references of refs whose short name contains query, which
// is already lower case.
func matchingReferences(refs []core.GitReference, query string) []core.GitReference {
	var out []core.GitReference
	for _, r := range refs {
		if strings.Contains(strings.ToLower(r.ShortName), query) {
			out = append(out, r)
		}
	}
	return out
}

// drawBranchAction declares one of the actions at the top of the popup, an icon and its
// name, and reports a click on it. A zero icon leaves its place empty, so the names line up.
func (a *App) drawBranchAction(part string, icon gfx.Icon, label string, disabled bool) bool {
	options := gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand, Disabled: disabled}
	if disabled {
		options.Cursor = gfx.PointerCursorDefault
	}
	ui.Part(part)
	row := ui.Row().Height(branchRowHeight).Shrink(0).FillWidth().Items(ui.Center).Gap(chromeMenuGap).PadX(chromeEdge).
		Radius(a.theme.Metrics.RadiusItem()).HitWith(ui.ID(), label, options)
	if !disabled {
		row = a.chromeHover(row)
	}
	text, mark := a.colors.Text, a.colors.Subtle
	if disabled {
		text = a.colors.Subtle
	}
	row.Children(func() {
		if len(icon.Commands) == 0 {
			ui.Spacer().Size(chromeIconSize, chromeIconSize).Grow(0).Shrink(0)
		} else {
			ui.Icon(icon).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(mark)
		}
		ui.Text(label).Color(text).LineHeight(chromeLineHeight).Ellipsis()
	})
	return !disabled && row.Clicked()
}

// drawBranchNote declares a line of the list that says why it shows no branch.
func (a *App) drawBranchNote(note string) {
	ui.Row().Height(branchRowHeight).Shrink(0).Items(ui.Center).PadX(chromeEdge).Children(func() {
		ui.Text(note).Color(a.colors.Subtle).LineHeight(chromeLineHeight)
	})
}

// drawBranchSection declares the head of a section and reports a click on it. A head folds
// its section while the list is not filtered; a filtered list shows every match.
func (a *App) drawBranchSection(key, label string, collapsed, foldable bool) bool {
	options := gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Expandable: true, Expanded: !collapsed}
	if !foldable {
		options.Cursor, options.Disabled = gfx.PointerCursorDefault, true
	}
	ui.Key("section/" + key)
	head := ui.Row().Height(branchRowHeight).Shrink(0).FillWidth().Items(ui.Center).Gap(chromeGap).PadX(chromeEdge).
		Radius(a.theme.Metrics.RadiusItem()).HitWith(ui.ID(), label, options)
	if foldable {
		head = a.chromeHover(head)
	}
	head.Children(func() {
		chevron := icons.ChevronDown
		if collapsed {
			chevron = icons.ChevronRight
		}
		ui.Icon(chevron).Size(chromeMarkSize, chromeMarkSize).Color(a.colors.Subtle)
		ui.Text(label).FontSize(a.theme.Metrics.FontSizeS).Bold().Color(a.colors.Subtle).LineHeight(chromeLineHeight)
	})
	return foldable && head.Clicked()
}

// drawBranchNodes declares the folders and references of nodes, a level of the folder tree
// Core built for section s, at depth. A folder starts closed; an open one shows its level
// under it. A reference row shows the last part of its name, which its folders spell out.
func (a *App) drawBranchNodes(p *project, s *logSection, section string, nodes []core.ReferenceTreeNode, depth int, current core.GitReference, favorites map[string]bool, favoritesOnly bool) {
	b := &a.branch
	for i := range nodes {
		node := &nodes[i]
		if favoritesOnly && !nodeHasFavorite(s, node, favorites) {
			continue
		}
		if node.Reference != nil {
			if r := *node.Reference; r >= 0 && r < len(s.refs) {
				ref := s.refs[r]
				if !favoritesOnly || favorites[ref.FullName] {
					a.drawBranchRow(p, section, ref, node.Name, depth, ref.FullName == current.FullName)
				}
			}
			continue
		}
		key := "f" + s.kind + "/" + node.Path
		open := b.expanded[key]
		if favoritesOnly {
			open = !b.favCollapsed[key]
		}
		if a.drawBranchFolder(key, node.Name, depth, open) {
			ui.After(func() {
				if favoritesOnly {
					if b.favCollapsed == nil {
						b.favCollapsed = map[string]bool{}
					}
					b.favCollapsed[key] = !b.favCollapsed[key]
				} else {
					b.expanded[key] = !b.expanded[key]
				}
			})
		}
		if open {
			a.drawBranchNodes(p, s, section, node.Children, depth+1, current, favorites, favoritesOnly)
		}
	}
}

// drawBranchFolder declares the row of a folder of references at depth, its chevron one step
// left of its icon, and reports a click on it.
func (a *App) drawBranchFolder(key, name string, depth int, open bool) bool {
	chevron := icons.ChevronRight
	if open {
		chevron = icons.ChevronDown
	}
	ui.Key("folder/" + key)
	row := ui.Row().Height(branchRowHeight).Shrink(0).FillWidth().Items(ui.Center).Gap(chromeGap).
		PadLeft(branchInset(depth)-branchIndent).PadRight(chromeEdge).Radius(a.theme.Metrics.RadiusItem()).
		HitWith(ui.ID(), name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Expandable: true, Expanded: open})
	a.chromeHover(row).Children(func() {
		ui.Icon(chevron).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
		ui.Row().Items(ui.Center).Gap(chromeMenuGap).Grow(1).Children(func() {
			ui.Icon(icons.Folder).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(a.colors.Subtle)
			ui.Text(name).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis()
		})
	})
	return row.Clicked()
}

// drawBranchTracking declares how far a branch and its upstream are apart: an incoming arrow and
// count for the behind commits to pull, then an outgoing arrow and count for the ahead commits to
// push, each only when there are any. Both the title bar and the branch popup use the same marks.
func (a *App) drawBranchTracking(ahead, behind int) {
	a.drawTrackingMark(icons.ArrowDownLeft, a.colors.Accent, behind)
	a.drawTrackingMark(icons.ArrowUpRight, a.colors.Success, ahead)
}

// drawTrackingMark declares one arrow of drawBranchTracking in color followed by n, and nothing
// when n is zero.
func (a *App) drawTrackingMark(icon gfx.Icon, color gfx.Color, n int) {
	if n <= 0 {
		return
	}
	// The number keeps close to its arrow, closer than the row spaces its parts.
	ui.Row().Items(ui.Center).Shrink(0).Children(func() {
		ui.Icon(icon).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(color)
		ui.Text(strconv.Itoa(n)).FontSize(a.theme.Metrics.FontSizeS).Color(color).LineHeight(chromeLineHeight).Shrink(0)
	})
}

// drawBranchRow declares the row of reference r in section key at depth, named label: its
// mark, its name, how far it and its upstream are apart, the upstream on the right, and the
// chevron of its menu. A click opens the menu of the row beside it: drawCommonBranchRowMenu for a
// row of a common section, whose actions run in every repository, drawBranchRowMenu otherwise.
func (a *App) drawBranchRow(p *project, section string, r core.GitReference, label string, depth int, current bool) {
	b, t := &a.branch, a.text.Branch
	rowKey := branchRowKey(section, r)
	open := b.menu == rowKey
	kind := map[string]string{"local": "branch", "remote": "remote", "tag": "tag"}[r.Kind]
	icon := icons.GitBranch
	switch {
	case r.Kind == "tag":
		icon = icons.Tag
	case current:
		kind, icon = "head", icons.Tag
	}
	options := gfx.HitOptions{Role: gfx.RoleMenuItem, Cursor: gfx.PointerCursorHand, Expandable: true, Expanded: open, Selected: current}
	if current {
		options.Value = t.Current
	}
	ui.Key(rowKey)
	row := ui.Row().Height(branchRowHeight).Shrink(0).FillWidth().Items(ui.Center).Gap(chromeMenuGap).
		PadLeft(branchInset(depth)).PadRight(chromeEdge).Radius(a.theme.Metrics.RadiusItem()).HitWith(ui.ID(), r.ShortName, options)
	if open {
		row = row.Background(a.colors.Selection)
	} else {
		row = a.chromeHover(row)
	}
	row.Children(func() {
		ui.Icon(icon).Size(chromeIconSize, chromeIconSize).Shrink(0).Color(referenceColor(kind, a.colors.Dark))
		ui.Text(label).Color(a.colors.Text).LineHeight(chromeLineHeight).Ellipsis().Shrink(1)
		a.drawBranchTracking(r.Ahead, r.Behind)
		if !strings.HasPrefix(section, commonSectionPrefix) && a.branchFavorite(p, a.branchRoot(p), r.FullName) {
			ui.Icon(icons.Pin).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Accent)
		}
		ui.Spacer()
		if r.UpstreamShortName != "" {
			ui.Text(r.UpstreamShortName).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).LineHeight(chromeLineHeight).
				Ellipsis().MaxWidth(branchPopupWidth / 3)
		}
		ui.Icon(icons.ChevronRight).Size(chromeMarkSize, chromeMarkSize).Shrink(0).Color(a.colors.Subtle)
	})
	if row.Clicked() {
		ui.After(func() {
			if b.menu == rowKey {
				b.menu = ""
			} else {
				b.menu = rowKey
			}
		})
	}
	if !open {
		return
	}
	ui.Menu(row, &open, func(menu *ui.MenuItems) {
		menu.Beside()
		if strings.HasPrefix(section, commonSectionPrefix) {
			a.drawCommonBranchRowMenu(menu, p, r, current)
		} else {
			a.drawBranchRowMenu(menu, p, r, current)
		}
	})
	if !open {
		b.menu = ""
	}
}

// drawBranchRowMenu declares the items of the menu of reference r in IDEA's order: a branch
// from it and the two comparisons, the checkout, the update and push of a local branch, its
// rename, and the delete. The checked-out branch is not checked out again, compared with
// itself or deleted; only a local branch is updated, pushed or renamed. A remote branch is deleted
// from its remote. The comparisons, the update and the push work in the repository the popup lists.
func (a *App) drawBranchRowMenu(menu *ui.MenuItems, p *project, r core.GitReference, current bool) {
	b, t, g := &a.branch, a.text.Branch, a.text.Git
	lang := a.language()
	root := a.branchRoot(p)
	// Each item waits only for its own kind of work, as in drawBranchActions.
	busy := b.busy
	head := b.currentReference()
	fav := a.branchFavorite(p, root, r.FullName)
	favLabel := i18n.Shared(lang, "desktop.branch.addToFavorites")
	if fav {
		favLabel = i18n.Shared(lang, "desktop.branch.removeFromFavorites")
	}
	if menu.Item(favLabel).Icon(a.actionIcon(actionicons.Pin)).Disabled(busy).Clicked() {
		ui.After(func() {
			a.branch.menu = ""
			a.toggleBranchFavorite(p, root, r, surfaceMenu)
		})
	}
	menu.Separator()
	if menu.Item(t.NewBranchFrom(r.ShortName)).Disabled(busy).Clicked() {
		ui.After(func() { a.beginCreate(p, r) })
	}
	if menu.Item(g.CompareWorkingTree).Disabled(p.log.comparing).Clicked() {
		ui.After(func() {
			a.closeBranches()
			a.compareReferencesAt(p, root, r, nil)
		})
	}
	if !current && head.IsCurrent && menu.Item(g.CompareWithCurrent).Disabled(p.log.comparing).Clicked() {
		ui.After(func() {
			a.closeBranches()
			a.compareReferencesAt(p, root, head, &r)
		})
	}
	if !current {
		menu.Separator()
		if menu.Item(t.Checkout).Disabled(busy).Clicked() {
			ui.After(func() { a.checkoutBranch(p, r, surfaceMenu) })
		}
	}
	if r.Kind == "local" {
		menu.Separator()
		// Any other local branch fast-forwards from its upstream in place, as in IDEA.
		if menu.Item(i18n.Shared(lang, "git.log.updateBranch")).Disabled(a.syncUpdating(p, root, r.ShortName) || !current && r.UpstreamShortName == "").Clicked() {
			ui.After(func() {
				a.closeBranches()
				a.updateBranchAt(p, root, r, surfaceMenu)
			})
		}
		if menu.Item(i18n.Shared(lang, "git.contextMenu.push")).Clicked() {
			ui.After(func() {
				a.closeBranches()
				a.openPushOf(p, root, r, surfaceMenu)
			})
		}
		if menu.Item(t.Rename).Disabled(busy).Clicked() {
			ui.After(func() { a.beginRename(p, r) })
		}
	}
	if r.Kind == "tag" || deletableBranch(r) && !current {
		menu.Separator()
		if menu.Item(t.Delete).Destructive().Disabled(busy).Clicked() {
			if r.Kind == "tag" {
				ui.After(func() { a.beginDeleteTag(r) })
			} else {
				ui.After(func() { a.beginDelete(r) })
			}
		}
	}
}

// drawBranchDialog declares the dialog the popup opened, if any.
func (a *App) drawBranchDialog(p *project) {
	b := &a.branch
	switch b.dialog {
	case branchDialogCreate, branchDialogRename:
		a.drawBranchNameDialog(p)
	case branchDialogRevision:
		a.drawBranchRevisionDialog(p)
	case branchDialogConflict:
		a.drawBranchConflictDialog(p)
	case branchDialogDelete:
		a.drawBranchDeleteDialog(p)
	case branchDialogDeleteUnmerged, branchDialogForceDelete, branchDialogDeleteResult:
		a.drawBranchForceDeleteDialog(p)
	case branchDialogTag:
		a.drawTagDialog(p)
	case branchDialogTagDelete:
		a.drawTagDeleteDialog(p)
	case branchDialogRollback:
		a.drawBranchRollbackDialog(p)
	case branchDialogRestoreFailure:
		a.drawBranchRestoreFailureDialog(p)
	}
}

// branchDialog shows one dialog of the popup with its words, and closes it when the user
// dismisses it.
func (a *App) branchDialogOf(title, description string, body, footer func()) {
	open := true
	if ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: branchDialogWidth, NoClose: a.branch.busy}, body, footer) {
		ui.After(a.cancelBranchDialog)
	}
}

// drawBranchNameDialog declares the dialog that creates a branch or renames one: the name
// field, cleaned by the kernel as the user types, and why the name cannot be used.
func (a *App) drawBranchNameDialog(p *project) {
	b, t := &a.branch, a.text.Branch
	a.syncBranchName(p)
	creating := b.dialog == branchDialogCreate
	title, description, confirm := t.RenameTitle, t.RenameFrom(b.target.ShortName), t.RenameButton
	if creating {
		title, description, confirm = t.NewBranchTitle, t.CreateFrom(b.target.ShortName), t.Create
		if b.across {
			description = i18n.SharedFormat(a.language(), "desktop.branch.createFromInAll", map[string]string{"name": b.target.ShortName})
		}
	}
	problem := a.branchNameError()
	name := b.preview.CleanedName
	ready := !b.busy && problem == "" && name != "" && (creating || name != b.target.ShortName)
	submitted := false
	a.branchDialogOf(title, description, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			submitted = ui.TextField(&b.name, t.BranchName, t.BranchName).FillWidth().Disabled(b.busy).Submitted()
			if problem != "" {
				ui.Paragraph(problem, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
			if creating {
				ui.Checkbox(&b.checkout, t.CheckoutAfter).Disabled(b.busy)
			}
		})
	}, func() {
		if ui.Button(t.Cancel).Outline().Disabled(b.busy).Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if ui.Button(confirm).Primary().Disabled(!ready).Clicked() {
			ui.After(func() { a.submitBranchName(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitBranchName(p) })
	}
}

// submitBranchName creates or renames the branch of the open name dialog.
func (a *App) submitBranchName(p *project) {
	if a.branch.dialog == branchDialogCreate {
		a.submitCreate(p)
	} else {
		a.submitRename(p)
	}
}

// drawBranchRevisionDialog declares the dialog that checks out a typed tag or revision.
func (a *App) drawBranchRevisionDialog(p *project) {
	b, t := &a.branch, a.text.Branch
	ready := !b.busy && strings.TrimSpace(b.revision.Text()) != ""
	submitted := false
	a.branchDialogOf(t.RevisionTitle, t.RevisionPrompt, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			submitted = ui.TextField(&b.revision, t.Revision, t.Revision).FillWidth().Disabled(b.busy).Submitted()
			ui.Paragraph(t.DetachedNote, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
	}, func() {
		if ui.Button(t.Cancel).Outline().Disabled(b.busy).Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if ui.Button(t.Checkout).Primary().Disabled(!ready).Clicked() {
			ui.After(func() { a.submitRevision(p) })
		}
	})
	if submitted && ready {
		ui.After(func() { a.submitRevision(p) })
	}
}

// drawBranchConflictDialog declares the dialog that lists the local changes a checkout
// would overwrite and offers to carry them over or to discard them.
func (a *App) drawBranchConflictDialog(p *project) {
	b, t := &a.branch, a.text.Branch
	a.branchDialogOf(t.ConflictTitle, t.ConflictPrompt(b.target.ShortName), func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Scroll().Scrollbars().FillWidth().MaxHeight(branchBlockingHeight).Children(func() {
				ui.Column().FillWidth().Gap(2).Children(func() {
					for _, path := range b.blocking {
						ui.Text(path).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis()
					}
				})
			})
			ui.Paragraph(t.ConflictHint, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
	}, func() {
		if ui.Button(t.Cancel).Outline().Disabled(b.busy).Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if ui.Button(t.ForceCheckout).Danger().Disabled(b.busy).Clicked() {
			ui.After(func() { a.resolveConflict(p, core.CheckoutForce) })
		}
		if ui.Button(t.SmartCheckout).Primary().Disabled(b.busy).Clicked() {
			ui.After(func() { a.resolveConflict(p, core.CheckoutSmart) })
		}
	})
}

const branchRestoreFailureWidth = 540

// drawBranchRestoreFailureDialog presents Smart Checkout failure recovery details: conflicted
// paths, kept auto-stash metadata, and direct jumps to Commit, Stashes, or Conflict Resolution.
func (a *App) drawBranchRestoreFailureDialog(p *project) {
	rf := &a.branch.restoreFailure
	lang := a.language()
	title := i18n.Shared(lang, "desktop.branch.restoreFailure.title")
	branchName := rf.targetBranch
	if rf.switched && rf.currentBranch != "" {
		branchName = rf.currentBranch
	}
	description := i18n.SharedFormat(lang, "desktop.branch.restoreFailure.prompt", map[string]string{"branch": branchName})
	if rf.switched {
		description = i18n.SharedFormat(lang, "desktop.branch.restoreFailure.switchedPrompt", map[string]string{"branch": branchName})
	}
	open := true
	if ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: branchRestoreFailureWidth}, func() {
		ui.Column().FillWidth().Gap(8).Children(func() {
			if rf.reason != "" {
				ui.Paragraph(rf.reason, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
			}
			if len(rf.conflictedPaths) > 0 {
				ui.Text(i18n.SharedFormat(lang, "desktop.gitConflicts.files", map[string]string{"count": strconv.Itoa(len(rf.conflictedPaths))})).
					FontSize(a.theme.Metrics.FontSizeS).Weight(gfx.WeightMedium).Color(a.colors.Text)
				ui.Scroll().Scrollbars().FillWidth().MaxHeight(branchBlockingHeight).Children(func() {
					ui.Column().FillWidth().Gap(2).Children(func() {
						for _, path := range rf.conflictedPaths {
							ui.Text(path).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text).Ellipsis()
						}
					})
				})
			}
			if rf.stashRef != "" {
				stashText := i18n.SharedFormat(lang, "desktop.branch.restoreFailure.keptStash", map[string]string{"reference": rf.stashRef})
				if rf.stashMessage != "" {
					stashText = i18n.SharedFormat(lang, "desktop.branch.restoreFailure.keptStashMessage", map[string]string{"reference": rf.stashRef, "message": rf.stashMessage})
				}
				ui.Paragraph(stashText, 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Text)
			}
			ui.Paragraph(i18n.Shared(lang, "desktop.branch.restoreFailure.hint"), 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
	}, func() {
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.close")).Outline().Clicked() {
			ui.After(a.cancelBranchDialog)
		}
		if p.git.isRepository() {
			if ui.Button(i18n.Shared(lang, "desktop.branch.restoreFailure.openCommit")).Outline().Clicked() {
				ui.After(func() { a.openRestoreFailureCommit(p) })
			}
			if (rf.stashRef != "" || rf.stashOID != "") && rf.root == p.git.repositoryRoot(p.root) {
				if ui.Button(i18n.Shared(lang, "desktop.branch.restoreFailure.viewStashes")).Outline().Clicked() {
					ui.After(func() { a.openRestoreFailureStashes(p) })
				}
			}
		}
		if (len(rf.conflictedPaths) > 0 || len(rf.markerPaths) > 0) && p.remote == nil {
			if ui.Button(i18n.Shared(lang, "desktop.gitConflicts.resolve")).Primary().Clicked() {
				ui.After(func() { a.openRestoreFailureConflicts(p) })
			}
		}
	}) {
		ui.After(a.cancelBranchDialog)
	}
}

func (a *App) openRestoreFailureCommit(p *project) {
	a.performed("git.checkout.restoreOpenCommit", surfaceButton)
	a.cancelBranchDialog()
	a.showChanges()
}

func (a *App) openRestoreFailureStashes(p *project) {
	a.performed("git.checkout.restoreOpenStashes", surfaceButton)
	oid := a.branch.restoreFailure.stashOID
	a.cancelBranchDialog()
	if p != nil && oid != "" {
		p.stash.pendingSelectOID = oid
	}
	a.showStashesView()
}

func (a *App) openRestoreFailureConflicts(p *project) {
	rf := a.branch.restoreFailure
	a.cancelBranchDialog()
	if p == nil {
		return
	}
	if rf.root != "" && rf.root != p.git.repositoryRoot(p.root) {
		p.gitHistory.operationRoot = rf.root
	} else {
		p.gitHistory.operationRoot = ""
	}
	if len(p.gitHistory.operation.ConflictedPaths) == 0 && len(rf.conflictedPaths) > 0 {
		p.gitHistory.operation.ConflictedPaths = slices.Clone(rf.conflictedPaths)
	}
	if len(p.gitHistory.markerPaths) == 0 && len(rf.markerPaths) > 0 {
		p.gitHistory.markerPaths = slices.Clone(rf.markerPaths)
	}
	a.showGitConflicts(p)
	if paths := p.gitHistory.operation.ConflictedPaths; len(paths) > 0 {
		p.gitHistory.conflicts.lists[0].Select(0)
		a.selectConflictFile(p, paths[0], false)
	} else if markers := p.gitHistory.markerPaths; len(markers) > 0 {
		p.gitHistory.conflicts.lists[1].Select(0)
		a.selectConflictFile(p, markers[0], false)
	}
}
