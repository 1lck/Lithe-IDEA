package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// referencesPanel declares the References tool window: the toolbar, the tree of usages and,
// beside it, the preview of the selected usage's file.
func (a *App) referencesPanel(p *project) {
	s := &a.editor.refs
	if s.project != p || len(s.targets) == 0 {
		a.panelMessage(i18n.Shared(a.language(), "desktop.references.empty"), a.colors.Subtle)
		return
	}
	lang := a.language()
	ui.Row().Fill().Clip().Children(func() {
		a.referencesToolbar(p, lang)
		ui.Divider()
		if s.hidePreview {
			ui.Column().Grow(1).Basis(0).Shrink(1).MinWidth(0).FillHeight().MinHeight(0).Children(func() { a.referencesTree(p, lang) })
			return
		}
		a.syncReferencePreview(p)
		a.split("references.tree", &s.split, referenceTreeWidth)
		ui.Row().Grow(1).Basis(0).Shrink(1).MinWidth(0).FillHeight().MinHeight(0).Children(func() {
			ui.Column().Width(s.split.Pos).Shrink(0).FillHeight().MinHeight(0).Children(func() { a.referencesTree(p, lang) })
			ui.Splitter(&s.split).Mins(referenceTreeMin, referencePreviewMin).Label(a.text.Panel.Resize)
			a.referencesPreviewPane(lang)
		})
	})
}

// referencesToolbar declares the column of actions left of the tree, as IDEA's Find tool window
// puts them: ask again, step to the previous or next usage, open or close every file's node, and
// turn the preview on or off.
func (a *App) referencesToolbar(p *project, lang i18n.Language) {
	s := &a.editor.refs
	ui.Column().FillHeight().Shrink(0).Gap(2).Pad(4).Children(func() {
		ui.Part("rerun")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "native.rerun"), icons.RotateCcw, false, s.queryDocument(p) == nil); clicked {
			ui.After(func() {
				a.performed("editor.references.rerun", surfaceButton)
				a.rerunReferences(p)
			})
		}
		_, hasPrevious := s.stepTarget(false)
		ui.Part("previous")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "desktop.references.previousUsage"), icons.ArrowUp, false, !hasPrevious); clicked {
			ui.After(func() {
				a.performed("editor.references.previous", surfaceButton)
				a.stepReference(false)
			})
		}
		_, hasNext := s.stepTarget(true)
		ui.Part("next")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "desktop.references.nextUsage"), icons.ArrowDown, false, !hasNext); clicked {
			ui.After(func() {
				a.performed("editor.references.next", surfaceButton)
				a.stepReference(true)
			})
		}
		ui.Part("expand")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "outline.expandAll"), icons.ChevronsUpDown, false, false); clicked {
			ui.After(func() { a.expandReferences(true) })
		}
		ui.Part("collapse")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "outline.collapseAll"), icons.ChevronsDownUp, false, false); clicked {
			ui.After(func() { a.expandReferences(false) })
		}
		ui.Part("preview")
		if _, clicked := a.toolIconButton(i18n.Shared(lang, "desktop.references.showPreview"), icons.PanelRight, !s.hidePreview, false); clicked {
			show := s.hidePreview
			ui.After(func() {
				a.performed("editor.references.preview", surfaceButton)
				a.setReferencePreview(show)
			})
		}
	})
}

// referencesTree declares the tree of usages. A click selects a row, and the preview follows it;
// a double click or Enter opens a usage, or opens or closes a node. With the preview off, a click
// on a usage opens it, as there is nothing else to show it.
func (a *App) referencesTree(p *project, lang i18n.Language) {
	s := &a.editor.refs
	if s.view.Node == nil {
		s.view.Node = s.node
		s.view.Key = s.key
		s.view.Label = func(i int) string { return a.referenceRowLabel(i) }
		s.view.RowHeight = treelist.RowHeight
		s.view.Indent = treelist.Indent
	}
	s.view.Disclosure = &components.TreeDisclosure{
		Collapsed: fileicons.TreeChevron(false, a.colors.Dark),
		Expanded:  fileicons.TreeChevron(true, a.colors.Dark),
		Size:      16,
	}
	a.syncReferenceSelection(ui.Canvas())
	ui.Tree(&s.view, len(s.rows), s.view.Label, func(i int) {
		a.drawReferenceRow(p, s.view.RowID(i), i, lang)
	}).Scrollbars().Label(i18n.Shared(lang, "desktop.semantics.references")).Grow(1).FillWidth().MinHeight(0).PadY(treelist.PadY)
	if i, ok := s.view.Toggled(); ok && i < len(s.rows) {
		key := s.rows[i].Key
		ui.After(func() { a.toggleReference(key) })
	}
	i, ok := s.view.Chosen()
	if !ok || i >= len(s.rows) {
		return
	}
	info, clicked := ui.Canvas().ClickInfo()
	repeated := clicked && info.Clicks >= 2
	row := s.rows[i]
	// The row a click chose takes the keyboard, so the arrow keys go on from it.
	ui.Canvas().RequestFocus(s.view.RowID(i))
	ui.After(func() {
		if !s.selectRow(row.Key) {
			return // a node above it closed in this frame
		}
		if clicked && !repeated && (row.Kind != core.ReferenceRowUsage || !s.hidePreview) {
			return // a single click only selects
		}
		if row.Kind == core.ReferenceRowUsage {
			a.performed("editor.references.open", surfaceButton)
			a.openReference(s.targets[row.Shows])
			return
		}
		a.toggleReference(row.Key)
	})
}

// syncReferenceSelection makes the selection follow the keyboard: a row the arrow keys moved the
// focus to is selected. Only a move of the focus selects, so a selection the toolbar made stays
// while the focus is on another row. A selection asked to show is scrolled into view, and takes
// the keyboard when the tree has it.
func (a *App) syncReferenceSelection(canvas *gfx.Canvas) {
	s := &a.editor.refs
	focused := canvas.Focused()
	inTree := false
	if focused != s.focus || s.reveal {
		i, found := treelist.FocusedRow(&s.view, len(s.rows), focused)
		inTree = found
		if found && focused != s.focus {
			s.selected, s.selectedRow = s.rows[i].Key, i
		}
		s.focus = focused
	}
	selected := s.selectedRow
	if selected >= len(s.rows) {
		selected = -1
	}
	if s.reveal && selected >= 0 {
		if first, last := s.view.Visible(); selected < first || selected > last {
			s.view.ScrollTo(selected, ui.ListCenter)
			canvas.RequestFrame()
		}
		if inTree {
			canvas.RequestFocus(s.view.RowID(selected))
		}
		s.reveal = false
	}
	if s.view.Selected() != selected {
		s.view.Select(selected)
	}
}

// referenceRowLabel names row i to assistive technology: the Usages node with the number found, a
// file with its path and number of usages, or a usage with its file, line and text.
func (a *App) referenceRowLabel(i int) string {
	s := &a.editor.refs
	if i < 0 || i >= len(s.rows) {
		return ""
	}
	lang := a.language()
	switch r := s.rows[i]; r.Kind {
	case core.ReferenceRowRoot:
		return i18n.Shared(lang, "desktop.references.usages") + " " + referenceResults(lang, len(s.targets))
	case core.ReferenceRowFile:
		g := s.groups[referenceRowGroup(r)]
		return g.DisplayPath + " " + referenceUsages(lang, len(g.Indices))
	default:
		at := s.targets[r.Shows].Range.Start.Line + 1
		return s.groups[referenceRowGroup(r)].DisplayPath + ":" + strconv.Itoa(at) + " " + s.lines[r.Shows].Text
	}
}

// referenceResults is how many usages were found, as the Usages node and the preview say it.
func referenceResults(lang i18n.Language, n int) string {
	if n == 1 {
		return i18n.Shared(lang, "desktop.references.resultCountOne")
	}
	return i18n.SharedFormat(lang, "desktop.references.resultCount", map[string]string{"count": strconv.Itoa(n)})
}

// referenceUsages is how many usages a file holds.
func referenceUsages(lang i18n.Language, n int) string {
	if n == 1 {
		return i18n.Shared(lang, "desktop.references.usageCountOne")
	}
	return i18n.SharedFormat(lang, "desktop.references.usageCount", map[string]string{"count": strconv.Itoa(n)})
}

// drawReferenceRow declares what row i shows after its chevron: the Usages node in bold with the
// number found; a file's icon, name, folder and number of usages; or a usage's line number and
// line, the usage in bold. A usage row has no chevron, so it keeps the chevron's room empty and
// its text lines up under its file's icon.
func (a *App) drawReferenceRow(p *project, row gfx.ID, i int, lang i18n.Language) {
	s := &a.editor.refs
	switch r := s.rows[i]; r.Kind {
	case core.ReferenceRowRoot:
		preview := a.sidebarName(row, i == s.selectedRow)
		preview.Style.Weight = gfx.WeightSemibold
		rootLabel := sidebarNameSlot().Children(func() { preview.Label(i18n.Shared(lang, "desktop.references.usages")) })
		a.referenceRowMenu(p, rootLabel.LabelFor(row), referenceRowMenuSpec{
			rowKey:        r.Key,
			copyText:      a.referenceRowLabel(i),
			excludeTarget: -1,
		})
		ui.Text(referenceResults(lang, len(s.targets))).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(0)
	case core.ReferenceRowFile:
		g := s.groups[referenceRowGroup(r)]
		ui.Icon(fileicons.ForFile(g.Name, a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(a.colors.Subtle)
		preview := a.sidebarName(row, i == s.selectedRow)
		preview.File = true
		name := sidebarNameSlot().Children(func() { preview.Label(g.Name) })
		var loc core.PluginSemanticLocation
		hasLocation := r.Shows >= 0 && r.Shows < len(s.targets)
		if hasLocation {
			loc = s.targets[r.Shows]
		}
		a.referenceRowMenu(p, name.LabelFor(row), referenceRowMenuSpec{
			rowKey:        r.Key,
			hasLocation:   hasLocation,
			location:      loc,
			copyText:      firstNonEmptyText(g.DisplayPath, g.Name),
			excludeTarget: -1,
			excludeFile:   g.FileKey,
		})
		if g.Folder != "" {
			ui.Text(g.Folder).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(1).MinWidth(0).Ellipsis()
		}
		ui.Text(referenceUsages(lang, len(g.Indices))).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(0)
	default:
		if r.Shows < 0 || r.Shows >= len(s.targets) || r.Shows >= len(s.lines) {
			return
		}
		line := strconv.Itoa(s.targets[r.Shows].Range.Start.Line + 1)
		ui.Row().Shrink(1).MinWidth(0).Items(ui.Center).Gap(ui.PageTheme().Metrics.GapItem).PadLeft(treeChevron).Children(func() {
			lineLabel := ui.Text(line).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(0)
			a.referenceRowMenu(p, lineLabel.LabelFor(row), referenceRowMenuSpec{
				rowKey:        r.Key,
				hasLocation:   true,
				location:      s.targets[r.Shows],
				copyText:      firstNonEmptyText(strings.TrimSpace(s.lines[r.Shows].Text), a.referenceRowLabel(i)),
				excludeTarget: r.Shows,
			})
			a.referenceLineText(s.lines[r.Shows])
		})
	}
}

type referenceRowMenuSpec struct {
	rowKey        string
	hasLocation   bool
	location      core.PluginSemanticLocation
	copyText      string
	excludeTarget int
	excludeFile   string
}

func (a *App) referenceRowMenu(p *project, target ui.Box, spec referenceRowMenuSpec) {
	ui.ContextMenu(target, func(menu *ui.MenuItems) {
		lang := a.language()
		menu.WidthRange(200, 280)
		open := func(rightSplit bool, action string) {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.editor.refs.selectRow(spec.rowKey)
				a.performed(action, surfaceContextMenu)
				if rightSplit {
					a.openReferenceInRightSplit(spec.location)
					return
				}
				a.openReference(spec.location)
			})
		}
		if spec.hasLocation {
			if menu.Item(i18n.Shared(lang, "git.jumpToSource")).Clicked() {
				open(false, "editor.references.open")
			}
			if menu.Item(i18n.Shared(lang, "desktop.contextMenu.openInRightSplit")).Clicked() {
				open(true, "editor.references.openInRightSplit")
			}
			menu.Separator()
		}
		if menu.Item(i18n.Shared(lang, "menu.copy")).Icon(a.actionIcon(actionicons.Copy)).Disabled(spec.copyText == "").Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.editor.refs.selectRow(spec.rowKey)
				a.performed("editor.references.copy", surfaceContextMenu)
				a.copyMenuText(spec.copyText)
			})
		}
		if spec.excludeTarget >= 0 || spec.excludeFile != "" {
			if menu.Item(i18n.Shared(lang, "desktop.contextMenu.excludeFromResults")).Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
					if spec.excludeTarget >= 0 {
						a.excludeReferenceTarget(p, spec.excludeTarget)
						return
					}
					a.excludeReferenceFile(p, spec.excludeFile)
				})
			}
		}
		menu.Separator()
		if menu.Item(i18n.Shared(lang, "outline.expandAll")).Icon(a.actionIcon(actionicons.ExpandAll)).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("editor.references.expandAll", surfaceContextMenu)
				a.expandReferences(true)
			})
		}
		if menu.Item(i18n.Shared(lang, "outline.collapseAll")).Icon(a.actionIcon(actionicons.CollapseAll)).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("editor.references.collapseAll", surfaceContextMenu)
				a.expandReferences(false)
			})
		}
	})
}

// referenceLineText declares a usage's line in the editor's font, the usage in bold (semibold barely
// shows in a fixed-pitch face), cut short at the row's end.
func (a *App) referenceLineText(line core.ReferenceLine) {
	spans := utf16Spans(line.Text, line.Ranges)
	part := func(text string, bold bool) {
		if text == "" {
			return
		}
		t := ui.Text(text).Mono().FontSize(treeFontSize).Color(a.colors.Text)
		if bold {
			t.Weight(gfx.WeightBold).Shrink(0)
		} else {
			t.Shrink(1).MinWidth(0).Ellipsis()
		}
	}
	ui.Row().Shrink(1).MinWidth(0).Clip().Children(func() {
		cursor := 0
		for _, span := range spans {
			part(line.Text[cursor:span[0]], false)
			part(line.Text[span[0]:span[1]], true)
			cursor = span[1]
		}
		part(line.Text[cursor:], false)
	})
}

// referencesPreviewPane declares the preview of the selected usage's file: its name and how many
// usages it holds over the read-only source.
func (a *App) referencesPreviewPane(lang i18n.Language) {
	s := &a.editor.refs
	ui.Column().Grow(1).Basis(0).Shrink(1).MinWidth(0).FillHeight().MinHeight(0).Children(func() {
		if target, ok := s.shownTarget(); ok {
			g := s.groups[s.groupOf[target]]
			ui.Row().FillWidth().Height(treelist.RowHeight + 6).Shrink(0).Items(ui.Center).Gap(6).PadX(10).Children(func() {
				ui.Icon(fileicons.ForFile(g.Name, a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(a.colors.Subtle)
				ui.Text(g.Name).FontSize(treeFontSize).Color(a.colors.Accent).Shrink(0)
				if g.Folder != "" {
					ui.Text(g.Folder).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(1).MinWidth(0).Ellipsis()
				}
				ui.Spacer()
				ui.Text(referenceUsages(lang, len(g.Indices))).FontSize(treeFontSize).Color(a.colors.Subtle).Shrink(0)
			})
			ui.Divider()
		}
		a.sourcePreviewPane(&s.preview, "referencesPreview", i18n.Shared(lang, "desktop.references.previewEmpty"))
	})
}

// referencesSearchTab declares the header's tab of the shown answer, named for the symbol it was
// asked for, as IDEA's Find tool window names its tab, with the × that closes it. Closing the
// only tab closes the tool window, as IDEA does. The row takes the room a spacer would.
func (a *App) referencesSearchTab(p *project) {
	s := &a.editor.refs
	ui.Row().Grow(1).Shrink(1).MinWidth(0).Height(panelHeaderHeight).Items(ui.Center).Gap(2).Clip().Children(func() {
		if s.project == p && len(s.targets) > 0 {
			lang := a.language()
			name := s.symbol
			if name == "" {
				name = i18n.Shared(lang, "desktop.references.usages")
			}
			ui.Key("referencesSearch")
			chip := ui.Row().Height(rowHeight).Shrink(1).MinWidth(0).Items(ui.Center).Gap(6).PadSides(0, 2, 0, toolTabPad).
				Background(a.colors.TabIdle).Stroke(1, a.colors.TabIdleBorder).Radius(6).
				HitWith(ui.ID(), name, gfx.HitOptions{Role: gfx.RoleTab, Selected: true, PosInSet: 1, SetSize: 1}).
				Tooltip(name)
			var closeButton ui.Box
			chip.Children(func() {
				ui.Text(name).Color(a.colors.Text).Ellipsis().Shrink(1)
				ui.Part("close")
				label := i18n.Shared(lang, "desktop.references.closeSearch")
				closeButton = ui.Row().Size(terminalCloseSize, terminalCloseSize).Shrink(0).Center().
					Radius(a.theme.Metrics.RadiusItem()).
					HitWith(ui.ID(), label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).
					Tooltip(label).
					Hover(ui.Look{}.Background(a.colors.Hover)).Pressed(ui.Look{}.Background(a.colors.Active))
				closeButton.Children(func() {
					ui.Icon(icons.X).Size(terminalCloseIcon, terminalCloseIcon).Color(a.colors.Subtle).
						StateFrom(closeButton).Hover(ui.Look{}.Color(a.colors.Text))
				})
			})
			if closeButton.Clicked() {
				ui.After(func() {
					a.performed("editor.references.close", surfaceButton)
					a.closeReferences()
					a.reduceChrome(core.SetChromeOpen(itemReferences, false))
				})
			}
		}
		ui.Spacer()
	})
}
