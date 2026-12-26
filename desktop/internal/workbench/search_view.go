package workbench

import (
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/actionicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/shortcuts"
	"github.com/1lck/Lithe-IDEA/desktop/internal/treelist"
	"github.com/vivaui/viva/ui"
)

// searchPanel is the Find in Files tool window: the query and file mask fields,
// the option and refresh buttons and the list of matches.
func (a *App) searchPanel() {
	p, v := a.project, &a.searchView
	if p == nil {
		return
	}
	language := a.language()
	openFiles := v.scopeMode == "openFiles"
	query := searchQuery{
		text: v.query.Text(), mask: v.mask.Text(), scope: v.scope.Text(),
		openFiles: openFiles, includeIgnored: v.includeIgnored,
		includeGenerated: v.includeGenerated, followSymlinks: v.followSymlinks,
		matchCase: v.matchCase, wholeWords: v.wholeWords, regex: v.regex,
	}
	if openFiles {
		query.mask, query.scope, query.scopePathsKey = "", "", ""
		query.includeIgnored, query.includeGenerated, query.followSymlinks = false, false, false
	}
	if v.focus {
		ui.Canvas().RequestFocus(searchQueryID)
		v.focus = false
	}
	ui.Column().Fill().Children(func() {
		ui.Row().FillWidth().PadSides(3, 10, 6, 10).Items(ui.Center).Gap(6).Children(func() {
			label := i18n.Shared(language, "native.searchFilesAndContents")
			field := ui.TextField(&v.query, label, label, ui.WithID(searchQueryID)).Icon(icons.Search).
				Action(icons.X, i18n.Shared(language, "native.clearSearch")).Grow(1).MinWidth(0)
			if field.ActionClicked() {
				a.performed("workspace.search.clear", surfaceButton)
				v.query.SetText("")
				ui.Canvas().RequestFocus(searchQueryID)
			}
			a.searchReplaceToggle(openFiles)
			a.searchOptions(language, openFiles)
			refresh := ui.Button(i18n.Shared(language, "ui.refresh")).Icon(icons.RefreshCw).IconOnly().Ghost().
				Disabled(strings.TrimSpace(p.search.want.text) == "").Tooltip(i18n.Shared(language, "ui.refresh"))
			if refresh.Clicked() {
				a.performed("workspace.search.refresh", surfaceButton)
				ui.After(func() { a.refreshProjectSearch(p) })
			}
		})
		scopeEmpty := a.searchScopeControls(p, language)
		if openFiles {
			query.scope, query.scopePathsKey = "", ""
		} else {
			query.scope, query.scopePathsKey = v.activeScope()
		}
		if scopeEmpty != "" {
			query.text = ""
		}
		a.updateProjectSearch(p, query)
		a.searchReplaceRow(query)
		ui.Row().FillWidth().PadX(10).PadSides(0, 10, 10, 10).Children(func() {
			label := i18n.Shared(language, "native.fileMask")
			mask := ui.TextField(&v.mask, label, i18n.Shared(language, "desktop.search.fileMaskPlaceholder"), ui.WithID(searchMaskID)).
				Icon(icons.Search).Action(icons.X, i18n.Shared(language, "native.clearSearch")).Grow(1).MinWidth(0).Disabled(openFiles)
			if openFiles {
				mask.Tooltip(i18n.Shared(language, "desktop.search.openFilesUnsupported"))
			}
			if !openFiles && mask.ActionClicked() {
				a.performed("workspace.search.clear", surfaceButton)
				v.mask.SetText("")
				ui.Canvas().RequestFocus(searchMaskID)
			}
		})
		ui.Divider()
		switch {
		case scopeEmpty != "":
			ui.Column().Fill().Center().Children(func() { ui.Text(scopeEmpty).Muted() })
		case strings.TrimSpace(query.text) == "":
			ui.Column().Fill().Center().Gap(9).Children(func() {
				ui.Icon(icons.Search).Size(28, 28).Color(a.colors.Subtle)
				ui.Text(i18n.Shared(language, "native.searchAcrossTheProject")).Color(a.colors.Subtle)
			})
		case p.search.loading && len(p.search.matches) == 0:
			ui.Column().Fill().Center().Children(func() { ui.Text(i18n.Shared(language, "quickOpen.searching")).Muted() })
		case p.search.failed && len(p.search.matches) == 0:
			ui.Column().Fill().Center().Children(func() {
				ui.Text(i18n.Shared(language, "search.failed")).Color(a.theme.Danger)
				a.projectSearchRetry(p, language)
			})
		case len(p.search.matches) == 0:
			ui.Column().Fill().Center().Children(func() { ui.Text(i18n.Shared(language, "native.noMatches")).Muted() })
		default:
			a.searchResults(p, language)
		}
	})
}

// searchOptions is the button that opens the match case, whole word and regular
// expression switches.
func (a *App) searchOptions(language i18n.Language, openFiles bool) {
	v := &a.searchView
	button := ui.Button(i18n.Shared(language, "native.searchOptions")).Icon(icons.Settings).IconOnly().Ghost().
		Tooltip(i18n.Shared(language, "native.searchOptions"))
	if button.Clicked() {
		v.optionsOpen = !v.optionsOpen
	}
	ui.Popover(button, &v.optionsOpen, ui.PopoverSpec{Align: ui.End, Width: 300}, func() {
		option := func(label, action string, value *bool, disabled bool) {
			// The checkbox writes the click into *value only once Changed is read or the
			// paint ends, so comparing *value right after it misses the click.
			checkbox := ui.Checkbox(value, label).Disabled(disabled)
			if disabled {
				checkbox.Tooltip(i18n.Shared(language, "desktop.search.openFilesUnsupported"))
			}
			if !disabled && checkbox.Changed() {
				a.performed(action, surfaceButton)
			}
		}
		option(i18n.Shared(language, "native.matchCase"), "workspace.search.matchCase", &v.matchCase, false)
		option(i18n.Shared(language, "native.wholeWords"), "workspace.search.wholeWords", &v.wholeWords, false)
		option(i18n.Shared(language, "native.regularExpression"), "workspace.search.regularExpression", &v.regex, false)
		option(i18n.Shared(language, "desktop.search.includeIgnored"), "workspace.search.includeIgnored", &v.includeIgnored, openFiles)
		option(i18n.Shared(language, "desktop.search.includeGenerated"), "workspace.search.includeGenerated", &v.includeGenerated, openFiles)
		option(i18n.Shared(language, "desktop.search.followSymlinks"), "workspace.search.followSymlinks", &v.followSymlinks, openFiles)
		ui.Wrap(i18n.Shared(language, "desktop.search.symlinkHelp")).FontSize(11).Muted()
	})
}

// searchResults is the virtualized list of matches: a click or Enter opens one,
// and the arrows move between them.
func (a *App) searchResults(p *project, language i18n.Language) {
	v := &a.searchView
	results := p.search.matches
	projection := p.search.presentation
	rows := projection.Rows
	summary := i18n.SharedFormat(language, "desktop.search.count", map[string]string{"count": strconv.Itoa(projection.Lines), "files": strconv.Itoa(projection.Files)})
	if p.search.cursor != nil {
		summary = i18n.SharedFormat(language, "desktop.search.loadedCount", map[string]string{"count": strconv.Itoa(projection.Lines), "files": strconv.Itoa(projection.Files)})
	}
	if counts := p.search.counts; counts != nil {
		summary = i18n.SharedFormat(language, "desktop.search.totalCount", map[string]string{
			"count": strconv.Itoa(counts.Occurrences), "files": strconv.Itoa(counts.Files)})
	}
	ui.Row().FillWidth().PadX(11).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(summary).FontSize(12).Color(a.colors.Subtle)
		if p.search.countCancel != nil {
			ui.Text(i18n.Shared(language, "desktop.search.counting")).FontSize(11).Muted()
		}
		if p.search.countFailed {
			ui.Text(i18n.Shared(language, "desktop.search.countIncomplete")).FontSize(11).Muted()
			if ui.Button(i18n.Shared(language, "ui.retry")).Ghost().Clicked() {
				ui.After(func() { a.countProjectSearch(p, p.search.request, p.search.generation) })
			}
		}
	})
	v.list.Label = func(i int) string {
		if rows[i].MatchIndex == nil {
			if name, _, scratch, ok := openFileGroupTitle(p, rows[i].Path); ok && scratch {
				return name
			}
			return rows[i].Path
		}
		match := results[*rows[i].MatchIndex]
		if name, _, scratch, ok := openFileGroupTitle(p, match.Path); ok && scratch {
			if match.Line == nil {
				return name
			}
			return name + searchLinePosition(match)
		}
		return searchMatchLabel(match)
	}
	opened := -1
	resultList := ui.List(&v.list, len(rows), func(row ui.ListRow) {
		item := rows[row.Index]
		if item.MatchIndex == nil {
			row.Element.FillWidth().Height(searchResultHeight).PadX(11).Items(ui.Center).Gap(6).Children(func() {
				icon := icons.ChevronDown
				if p.search.collapsed[item.Path] {
					icon = icons.ChevronRight
				}
				ui.Icon(icon).Size(14, 14).Shrink(0)
				name, folder, scratch, isOpen := openFileGroupTitle(p, item.Path)
				if !isOpen {
					native := filepath.FromSlash(item.Path)
					name = filepath.Base(native)
					if dir := filepath.Dir(native); dir != "." {
						folder = filepath.ToSlash(dir)
					}
				}
				ui.Icon(fileicons.ForFile(name, a.colors.Dark)).Size(treelist.Icon, treelist.Icon).Shrink(0).Color(a.colors.Subtle)
				count := item.Count
				if p.search.counts != nil {
					if complete, ok := p.search.counts.FileOccurrences[item.Path]; ok {
						count = complete
					}
				}
				preview := a.sidebarName(row.ID, row.Selected())
				preview.Height, preview.Style.Size, preview.File = searchResultHeight, 13, true
				sidebarNameSlot().Children(func() { preview.Label(name) })
				countLabel := i18n.SharedFormat(language, "desktop.search.group", map[string]string{"path": "", "count": strconv.Itoa(count)})
				ui.Text(strings.TrimSpace(countLabel)).FontSize(13).Shrink(0)
				if scratch {
					ui.Text(i18n.Shared(language, "desktop.search.scratchBadge")).FontSize(11).Color(a.colors.Subtle).Shrink(0)
				} else if folder != "" {
					ui.Text(folder).FontSize(11).Color(a.colors.Subtle).Shrink(buildDetailShrink).MinWidth(0).Ellipsis()
				}
			})
			if row.Element.Clicked() {
				p.search.collapsed[item.Path] = !p.search.collapsed[item.Path]
				a.projectSearchPresentation(p)
			}
			a.searchPanelGroupMenu(row.Element, p, item.Path, language)
			return
		}
		matchIdx := *item.MatchIndex
		result := results[matchIdx]
		row.Element.FillWidth().Height(searchResultHeight).PadSides(0, 11, 0, 31).Items(ui.Center).Gap(8).Children(func() {
			if result.Line != nil {
				ui.Text(strings.TrimPrefix(searchLinePosition(result), ":")).Width(36).Shrink(0).FontSize(11).Color(a.colors.Subtle)
			}
			ui.Row().Grow(1).Shrink(1).MinWidth(0).Clip().Children(func() {
				a.highlightedText(result.Preview, result.PreviewRanges, a.colors.Text, 13)
			})
		})
		if row.Element.Clicked() {
			opened = row.Index
		}
		a.searchPanelMatchMenu(row.Element, p, matchIdx, result, language)
	}).Scrollbars().Label(i18n.Shared(language, "native.searchAcrossTheProject")).FillWidth().Grow(1).MinHeight(0)
	if row, ok := v.list.Submitted(); ok {
		opened = row
	}
	// Open Selected File (F4 unless the user rebinds it) opens the selected match at its line, as
	// Enter does; the match keeps its place.
	if a.elementShortcut(resultList, shortcuts.OpenSelected) && v.list.Selected() >= 0 {
		opened = v.list.Selected()
	}
	if opened >= 0 && opened < len(rows) && rows[opened].MatchIndex == nil {
		path := rows[opened].Path
		if p.search.collapsed == nil {
			p.search.collapsed = map[string]bool{}
		}
		p.search.collapsed[path] = !p.search.collapsed[path]
		a.projectSearchPresentation(p)
	}
	if opened >= 0 && opened < len(rows) && rows[opened].MatchIndex != nil {
		result := results[*rows[opened].MatchIndex]
		ui.After(func() {
			a.performed("workspace.search.openResult", surfaceButton)
			a.openSearchResult(p, result)
		})
	}
	if p.search.failed {
		a.projectSearchRetry(p, language)
	}
	if p.search.cursor != nil && !p.search.running && !p.search.failed {
		if _, last := v.list.Visible(); last >= len(rows)-8 {
			a.post(func(a *App) { a.loadMoreProjectSearch(p) })
		}
	}
}

// searchMatchLabel names a match by its path, line and column.
func searchMatchLabel(match core.WorkspaceSearchMatch) string {
	if match.Line == nil {
		return match.Path
	}
	return match.Path + searchLinePosition(match)
}

func (a *App) searchPanelGroupMenu(target ui.Box, p *project, relPath string, language i18n.Language) {
	a.searchPanelRowMenu(target, p, searchPanelRowMenuSpec{
		relPath:    relPath,
		matchIndex: -1,
		copyText:   relPath,
		language:   language,
	})
}

func (a *App) searchPanelMatchMenu(target ui.Box, p *project, matchIndex int, result core.WorkspaceSearchMatch, language i18n.Language) {
	fallback := searchMatchLabel(result)
	if name, _, scratch, ok := openFileGroupTitle(p, result.Path); ok && scratch {
		if result.Line == nil {
			fallback = name
		} else {
			fallback = name + searchLinePosition(result)
		}
	}
	a.searchPanelRowMenu(target, p, searchPanelRowMenuSpec{
		relPath:    result.Path,
		matchIndex: matchIndex,
		result:     result,
		copyText:   firstNonEmptyText(strings.TrimSpace(result.Preview), fallback),
		language:   language,
	})
}

type searchPanelRowMenuSpec struct {
	relPath    string
	matchIndex int
	result     core.WorkspaceSearchMatch
	copyText   string
	language   i18n.Language
}

func (a *App) searchPanelRowMenu(target ui.Box, p *project, spec searchPanelRowMenuSpec) {
	openTarget, isOpenTarget := p.search.openTargets[spec.relPath]
	var full string
	var hasFilePath, canJump bool
	if isOpenTarget {
		canJump = true
		if !openTarget.scratch && openTarget.fullPath != "" {
			full = openTarget.fullPath
			hasFilePath = true
		}
	} else {
		full, hasFilePath = everywhereResultPath(p, core.WorkspaceSearchMatch{Path: spec.relPath})
		canJump = hasFilePath
	}
	copyText := spec.copyText
	if isOpenTarget && openTarget.scratch && spec.matchIndex < 0 {
		copyText = openTarget.name
	}
	ui.ContextMenu(target, func(menu *ui.MenuItems) {
		language := spec.language
		menu.WidthRange(220, 300)
		if canJump {
			jumpItem := menu.Item(i18n.Shared(language, "git.jumpToSource"))
			if spec.matchIndex >= 0 {
				jumpItem = a.withCommandKeys(jumpItem, shortcuts.OpenSelected)
			}
			if jumpItem.Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
					a.performed("workspace.search.openResult", surfaceContextMenu)
					if spec.matchIndex >= 0 {
						a.openSearchResult(p, spec.result)
						return
					}
					if isOpenTarget {
						if d := p.docs.find(openTarget.docID); d != nil && !d.tabless {
							a.selectDocument(p, d.id)
							return
						}
						if openTarget.scratch {
							a.openScratch(p, spec.relPath)
							return
						}
					}
					if hasFilePath {
						a.openFile(p, full)
					}
				})
			}
			if menu.Item(i18n.Shared(language, "desktop.contextMenu.openInRightSplit")).Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
					a.performed("workspace.search.openInRightSplit", surfaceContextMenu)
					if spec.matchIndex >= 0 {
						a.openSearchResultInRightSplit(p, spec.result)
						return
					}
					if isOpenTarget {
						if d := p.docs.find(openTarget.docID); d != nil && !d.tabless {
							a.openExistingDocumentInRightSplit(p, d, activeEditorGroup(p))
							return
						}
						if openTarget.scratch {
							a.openScratch(p, spec.relPath)
							return
						}
					}
					if hasFilePath {
						a.openFileInRightSplit(p, full)
					}
				})
			}
			if hasFilePath && p.remote == nil && menu.Item(revealLabel(language)).Clicked() {
				ui.After(func() {
					if a.project != p {
						return
					}
					a.performed("workspace.search.reveal", surfaceContextMenu)
					a.revealPath(full)
				})
			}
			menu.Separator()
		}
		if menu.Item(i18n.Shared(language, "menu.copy")).Icon(a.actionIcon(actionicons.Copy)).Disabled(copyText == "").Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				a.performed("workspace.search.copy", surfaceContextMenu)
				a.copyMenuText(copyText)
			})
		}
		if hasFilePath {
			a.copyPathMenu(menu, full, true, "workspace.search")
		}
		if menu.Item(i18n.Shared(language, "desktop.contextMenu.excludeFromResults")).Clicked() {
			ui.After(func() {
				if a.project != p {
					return
				}
				if spec.matchIndex >= 0 {
					a.excludeProjectSearchMatch(p, spec.matchIndex)
					return
				}
				a.excludeProjectSearchFile(p, spec.relPath)
			})
		}
		menu.Separator()
		if menu.Item(i18n.Shared(language, "outline.expandAll")).Icon(a.actionIcon(actionicons.ExpandAll)).Clicked() {
			ui.After(func() { a.expandProjectSearch(p, true) })
		}
		if menu.Item(i18n.Shared(language, "outline.collapseAll")).Icon(a.actionIcon(actionicons.CollapseAll)).Clicked() {
			ui.After(func() { a.expandProjectSearch(p, false) })
		}
	})
}

// searchLinePosition is ":line" or ":line:column" of a content match.
func searchLinePosition(match core.WorkspaceSearchMatch) string {
	position := ":" + strconv.Itoa(*match.Line)
	if column := searchMatchColumn(match); column > 0 {
		position += ":" + strconv.Itoa(column)
	}
	return position
}
