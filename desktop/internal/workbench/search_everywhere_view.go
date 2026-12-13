package workbench

import (
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/fileicons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginview"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	// everywherePrefetch is how close to the last loaded row the list may scroll
	// before the next page is asked for.
	everywherePrefetch = 8
	// everywherePreviewList is the list's height above the preview until the user
	// drags the splitter.
	everywherePreviewList = 180
)

// everywherePopup declares the Search Everywhere dialog while it is open: the
// scope tabs in its header, the query field and the results in its body.
func (a *App) everywherePopup() {
	p, v := a.project, &a.everywhereView
	if p == nil || !v.open {
		return
	}
	s := &p.everywhere
	scope := a.effectiveEverywhereScope()
	if p.everywhereActionsOnly() {
		scope = everywhereScopeActions
	}
	a.updateEverywhere(p, v.query.Text(), scope)
	if v.focus {
		ui.Canvas().RequestFocus(everywhereQueryID)
		v.focus = false
	}
	language := a.language()
	// The panel hangs from a point at the top of the window, as it always has:
	// centered, 84 high, without a scrim. A press outside closes it and goes on
	// to whatever is under the pointer.
	bounds := ui.PageBounds()
	width := min(float32(670), max(0, bounds.Width-32))
	var height float32 = 84 - 2*8
	if strings.TrimSpace(v.query.Text()) != "" || scope == everywhereScopeActions {
		height = min(684, max(84, bounds.Height-100)) - 16
	}
	var anchor ui.Box
	ui.Stack().Fill().Children(func() {
		anchor = ui.Row().Absolute().Left((bounds.Width - width) / 2).Top(84).Width(width).Height(1)
	})
	closed := ui.Popover(anchor, &v.open, ui.PopoverSpec{
		Width: width, Offset: 1, Align: ui.Start, KeepOpenOnAnchor: true,
	}, func() {
		ui.Column().FillWidth().Height(height).Gap(8).Children(func() {
			if p.everywhereActionsOnly() {
				ui.Text(i18n.Shared(language, "desktop.everywhere.actions")).Bold()
			} else {
				a.everywhereScopes(p, language)
			}
			field := ui.TextField(&v.query, i18n.Shared(language, "desktop.everywhere.title"),
				i18n.Shared(language, "native.typeToSeeCommands"), ui.WithID(everywhereQueryID)).
				Icon(icons.Search).Action(icons.X, i18n.Shared(language, "native.clearSearch"))
			// Claim the arrows before the text editor uses them to move the caret.
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown {
					return a.everywhereKey(p, event)
				}
				return gfx.EventResult{}
			})
			if field.ActionClicked() {
				a.performed("workspace.search.clear", surfaceButton)
				v.query.SetText("")
				a.focusEverywhere(p)
			}
			if scope == everywhereScopeActions {
				a.everywhereActions()
				return
			}
			if strings.TrimSpace(v.query.Text()) == "" {
				return
			}
			switch {
			case (s.loading || a.everywhereSymbolsLoading(p) || a.everywherePluginsLoading(p)) && len(s.matches) == 0:
				ui.Text(i18n.Shared(language, "quickOpen.searching")).Muted()
			case s.failed && len(s.matches) == 0:
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(i18n.Shared(language, "search.failed")).Color(a.theme.Danger)
					a.everywhereRetry(p, language)
				})
			case len(s.matches) == 0:
				ui.Text(i18n.Shared(language, "native.noMatches")).Muted()
			case v.preview:
				a.everywhereWithPreview(p, language)
			default:
				a.everywhereResults(p, language)
			}
		})
	})
	if closed {
		a.closeEverywhere(p)
	}
}

// everywhereScopes are the tabs that narrow the search, then the preview switch and
// the filter of the tab. Actions lists commands (commands.go).
func (a *App) everywhereScopes(p *project, language i18n.Language) {
	v := &a.everywhereView
	labels := [...]string{
		i18n.Shared(language, "desktop.everywhere.all"),
		i18n.Shared(language, "desktop.everywhere.types"),
		i18n.Shared(language, "desktop.everywhere.files"),
		i18n.Shared(language, "desktop.everywhere.symbols"),
		i18n.Shared(language, "desktop.everywhere.actions"),
		i18n.Shared(language, "desktop.everywhere.text"),
	}
	ui.Row().FillWidth().Gap(4).Items(ui.Center).Children(func() {
		for index, label := range labels {
			var clicked bool
			if key, help := everywhereScopeHelp(language, index); help != "" {
				ui.KeyInt(index)
				clicked = a.everywhereHelpTab(key, language, label, help, index == v.scope)
			} else {
				ui.KeyInt(index)
				tab := ui.Button(label).Ghost()
				if index == v.scope {
					tab.Secondary()
				}
				clicked = tab.Clicked()
			}
			if clicked {
				a.performed("workspace.searchEverywhere.scope", surfaceButton)
				v.scope = index
				v.pluginProviderKey = ""
				v.pluginOverflowOpen = false
				a.focusEverywhere(p)
			}
		}
		providers := a.everywherePluginProviders(p)
		visible, overflow := visibleEverywherePluginTabs(providers, v.scope == everywhereScopePlugin, v.pluginProviderKey, maxVisiblePluginTabs)
		for _, prov := range visible {
			ui.Key("plugin-tab-" + prov.Key)
			tab := ui.Button(prov.Title).Ghost()
			if v.scope == everywhereScopePlugin && v.pluginProviderKey == prov.Key {
				tab.Secondary()
			}
			if tab.Clicked() {
				a.performed("workspace.searchEverywhere.scope", surfaceButton)
				v.scope = everywhereScopePlugin
				v.pluginProviderKey = prov.Key
				v.pluginOverflowOpen = false
				a.focusEverywhere(p)
			}
		}
		if len(overflow) > 0 {
			moreLabel := i18n.Shared(language, "desktop.everywhere.moreProviders")
			ui.Key("everywhereMoreProviders")
			more := ui.Button(moreLabel).Icon(icons.Ellipsis).IconOnly().Ghost().Tooltip(moreLabel)
			if v.pluginOverflowOpen {
				more.Secondary()
			}
			if more.Clicked() {
				v.pluginOverflowOpen = !v.pluginOverflowOpen
			}
			ui.Popover(more, &v.pluginOverflowOpen, ui.PopoverSpec{Align: ui.Start, Width: 220}, func() {
				ui.Column().FillWidth().Gap(2).Children(func() {
					for _, prov := range overflow {
						ui.Key("plugin-overflow-" + prov.Key)
						item := ui.Button(prov.Title).Ghost().FillWidth()
						if icon, ok := pluginview.HostIcon(prov.Icon); ok {
							item.Icon(icon)
						}
						if item.Clicked() {
							a.performed("workspace.searchEverywhere.scope", surfaceButton)
							v.scope = everywhereScopePlugin
							v.pluginProviderKey = prov.Key
							v.pluginOverflowOpen = false
							a.focusEverywhere(p)
						}
					}
				})
			})
		}
		ui.Spacer().Grow(1)
		ui.Key("everywherePreview")
		preview := ui.Button(i18n.Shared(language, "native.showPreview")).Icon(icons.Eye).IconOnly().Ghost().
			Tooltip(i18n.Shared(language, "native.showPreview"))
		if v.preview {
			preview.Secondary()
		}
		if preview.Clicked() {
			a.performed("workspace.searchEverywhere.preview", surfaceButton)
			v.preview = !v.preview
			if !v.preview {
				v.source.close()
			}
			a.focusEverywhere(p)
		}
		if v.scope != everywhereScopeActions && v.scope != everywhereScopePlugin && !everywhereLanguageScope(v.scope) {
			a.everywhereFilter(p, language)
		}
	})
}

// A tab with an ⓘ starts with a button's own padding before its name, keeps the ⓘ close
// after the name, and leaves only a little room after the ⓘ, whose icon is already inset.
const (
	everywhereHelpTabStartPad = 10
	everywhereHelpTabGap      = 2
	everywhereHelpTabEndPad   = 4
	everywhereHelpInfoSize    = 18
)

// everywhereHelpTab declares a tab whose ⓘ explains it, and reports a click on the tab or
// its ⓘ. The ⓘ belongs to the tab, so both sit in one block: the chosen fill, the hover
// and the click cover the name and the ⓘ together. The block takes the colors, radius and
// height the theme gives the other tabs' buttons (Ghost, Secondary when chosen), so it
// reads as one of them; the ⓘ stays a button of its own, so the pointer and the keyboard
// both reach its tooltip.
func (a *App) everywhereHelpTab(infoKey string, language i18n.Language, label, help string, chosen bool) bool {
	variant := components.ButtonGhost
	if chosen {
		variant = components.ButtonSecondary
	}
	rest := components.ButtonRecipe(a.theme, variant, gfx.State{})
	hovered := components.ButtonRecipe(a.theme, variant, gfx.State{Hovered: true})
	pressed := components.ButtonRecipe(a.theme, variant, gfx.State{Pressed: true})
	focused := components.ButtonRecipe(a.theme, variant, gfx.State{FocusVisible: true})
	metrics := a.theme.Metrics
	tab := ui.ButtonBase(label).Height(metrics.ControlHeight).Shrink(0).
		PadSides(0, everywhereHelpTabEndPad, 0, everywhereHelpTabStartPad).Gap(everywhereHelpTabGap).
		Radius(rest.Radius).Items(ui.Center).
		Hover(ui.Look{}.Background(hovered.Background)).Pressed(ui.Look{}.Background(pressed.Background)).
		Focus(ui.Look{}.Ring(focused.RingWidth, focused.Ring))
	if rest.Filled {
		tab.Background(rest.Background)
	}
	var info ui.Box
	tab.Children(func() {
		ui.Text(label).FontSize(metrics.FontSizeM).Weight(gfx.WeightMedium).Color(rest.Foreground)
		ui.Key(infoKey)
		info = ui.Button(i18n.Shared(language, "native.moreInformation")).Icon(icons.Info).IconOnly().Ghost().
			Size(everywhereHelpInfoSize, everywhereHelpInfoSize).Tooltip(help)
	})
	return info.Clicked() || tab.Clicked()
}

// everywhereScopeHelp is the key and text of the ⓘ in a tab: what the tab lists and
// how far it reaches. Only the tabs that list what language servers report have one,
// since what they leave out (the standard library, dependencies) is not obvious.
func everywhereScopeHelp(language i18n.Language, scope int) (string, string) {
	switch scope {
	case 1:
		return "everywhereTypesHelp", i18n.Shared(language, "desktop.everywhere.typesHelp")
	case 3:
		return "everywhereSymbolsHelp", i18n.Shared(language, "desktop.everywhere.symbolsHelp")
	}
	return "", ""
}

// everywhereLanguageScope reports whether a tab lists only what language servers
// report (Types, Symbols): the file options of the filter do not reach those results,
// so these tabs have no filter.
func everywhereLanguageScope(scope int) bool {
	return scope == 1 || scope == 3
}

// everywhereFilter is the filter of the All tab (which kinds of names it lists) and
// the text options of the Text tab.
func (a *App) everywhereFilter(p *project, language i18n.Language) {
	v := &a.everywhereView
	label := i18n.Shared(language, "native.filterResults")
	if v.scope == 5 {
		label = i18n.Shared(language, "native.searchOptions")
	}
	ui.Key("everywhereFilter")
	button := ui.Button(label).Icon(icons.Settings).IconOnly().Ghost().Tooltip(label)
	if v.filtered() {
		button.Secondary()
	}
	if button.Clicked() {
		v.filterOpen = !v.filterOpen
	}
	ui.Popover(button, &v.filterOpen, ui.PopoverSpec{Align: ui.End, Width: 300}, func() {
		option := func(label, action string, value *bool) {
			// The checkbox writes the click into *value only once Changed is read or the
			// paint ends, so comparing *value right after it misses the click.
			if ui.Checkbox(value, label).Changed() {
				a.performed(action, surfaceButton)
			}
		}
		option(i18n.Shared(language, "desktop.search.includeIgnored"), "workspace.searchEverywhere.includeIgnored", &v.includeIgnored)
		option(i18n.Shared(language, "desktop.search.includeGenerated"), "workspace.searchEverywhere.includeGenerated", &v.includeGenerated)
		option(i18n.Shared(language, "desktop.search.followSymlinks"), "workspace.searchEverywhere.followSymlinks", &v.followSymlinks)
		ui.Wrap(i18n.Shared(language, "desktop.search.symlinkHelp")).FontSize(11).Muted()
		if v.scope == 5 {
			option(i18n.Shared(language, "native.matchCase"), "workspace.searchEverywhere.matchCase", &v.matchCase)
			option(i18n.Shared(language, "native.wholeWords"), "workspace.searchEverywhere.wholeWords", &v.wholeWords)
			option(i18n.Shared(language, "native.regularExpression"), "workspace.searchEverywhere.regularExpression", &v.regex)
			return
		}
		if v.scope != 0 {
			return
		}
		if v.hiddenKinds == nil {
			v.hiddenKinds = map[string]bool{}
		}
		if v.hiddenPluginProviders == nil {
			v.hiddenPluginProviders = map[string]bool{}
		}
		names := map[string]string{
			"file":    i18n.Shared(language, "desktop.everywhere.files"),
			"type":    i18n.Shared(language, "desktop.everywhere.types"),
			"symbol":  i18n.Shared(language, "desktop.everywhere.symbols"),
			"content": i18n.Shared(language, "desktop.everywhere.text"),
		}
		for _, kind := range everywhereKinds {
			shown := !v.hiddenKinds[kind]
			ui.Key("kind-" + kind)
			if ui.Checkbox(&shown, names[kind]).Changed() {
				a.performed("workspace.searchEverywhere.filter", surfaceButton)
				v.hiddenKinds[kind] = !shown
			}
		}
		var allProviders []string
		for _, prov := range a.everywherePluginProviders(p) {
			if !prov.IncludeInAll {
				continue
			}
			allProviders = append(allProviders, prov.Key)
			shown := !v.hiddenPluginProviders[prov.Key]
			ui.Key("plugin-kind-" + prov.Key)
			if ui.Checkbox(&shown, prov.Title).Changed() {
				a.performed("workspace.searchEverywhere.filter", surfaceButton)
				v.hiddenPluginProviders[prov.Key] = !shown
			}
		}
		ui.Row().Gap(6).Children(func() {
			ui.Key("kindsAll")
			if ui.Button(i18n.Shared(language, "native.all")).Outline().Clicked() {
				v.hiddenKinds = map[string]bool{}
				v.hiddenPluginProviders = map[string]bool{}
			}
			ui.Key("kindsNone")
			if ui.Button(i18n.Shared(language, "native.none")).Outline().Clicked() {
				for _, kind := range everywhereKinds {
					v.hiddenKinds[kind] = true
				}
				for _, key := range allProviders {
					v.hiddenPluginProviders[key] = true
				}
			}
			ui.Key("kindsInvert")
			if ui.Button(i18n.Shared(language, "native.invert")).Outline().Clicked() {
				for _, kind := range everywhereKinds {
					v.hiddenKinds[kind] = !v.hiddenKinds[kind]
				}
				for _, key := range allProviders {
					v.hiddenPluginProviders[key] = !v.hiddenPluginProviders[key]
				}
			}
		})
	})
}

// everywhereWithPreview puts the results above a read-only view of the selected
// result's file. A click then only selects; a double click or Enter opens.
func (a *App) everywhereWithPreview(p *project, language i18n.Language) {
	v, s := &a.everywhereView, &p.everywhere
	if v.split.Pos <= 0 {
		v.split.Pos = everywherePreviewList
	}
	if s.selected >= 0 && s.selected < len(s.matches) {
		result := s.matches[s.selected]
		if path, ok := everywhereResultPath(p, result); ok {
			line := 0
			if result.Line != nil {
				line = *result.Line
			}
			a.showSourcePreview(p, &v.source, path, line, func(a *App) bool {
				return a.everywhereView.open && a.everywhereView.preview
			})
		}
	}
	ui.Column().FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
		ui.Column().FillWidth().Height(v.split.Pos).Shrink(0).MinHeight(0).Children(func() {
			a.everywhereResults(p, language)
		})
		ui.Splitter(&v.split).Mins(72, 100).Label(a.text.Panel.Resize)
		a.sourcePreviewPane(&v.source, "everywherePreview", i18n.Shared(language, "native.selectAFileToPreview"))
	})
}

// everywhereResults is the virtualized list of matches. The arrows in the query
// field move its selection (everywhereKey), and a click or Enter opens a match;
// with the preview on, a click selects and a double click opens. Scrolling near the
// end of what was loaded asks for the next page.
func (a *App) everywhereResults(p *project, language i18n.Language) {
	v, s := &a.everywhereView, &p.everywhere
	v.list.Label = func(i int) string { return searchMatchLabel(s.matches[i]) }
	// The list learns its row count when it is declared, so the first paint with matches
	// cannot select one yet and the next does. Only a selection that moved scrolls the list;
	// otherwise that later selection would undo a wheel scroll made in between.
	if s.selected != v.list.Selected() {
		v.list.Select(s.selected)
	}
	if s.selected != v.scrolledTo {
		v.scrolledTo = s.selected
		v.list.ScrollIntoView(s.selected)
	}
	opened := -1
	ui.List(&v.list, len(s.matches), func(row ui.ListRow) {
		result := s.matches[row.Index]
		selected := row.Index == s.selected
		rowHeight := float32(everywhereFileHeight)
		if result.Kind == "content" {
			rowHeight = everywhereTextHeight
		}
		row.Element.FillWidth().Height(rowHeight).Items(ui.Center).PadX(10).Gap(8).Children(func() {
			a.everywhereRow(p, result, selected)
		})
		a.searchResultMenu(row.Element, p, result, language, "workspace.searchEverywhere", func() { a.closeEverywhere(p) })
		switch {
		case v.preview && row.Element.DoubleClicked():
			opened = row.Index
		case v.preview && row.Element.Clicked():
			s.selected = row.Index
		case !v.preview && row.Element.Clicked():
			opened = row.Index
		}
	}).Scrollbars().Label(i18n.Shared(language, "desktop.everywhere.title")).Grow(1).MinHeight(0)
	if opened >= 0 {
		s.selected = opened
		result := s.matches[opened]
		ui.After(func() {
			a.performed("workspace.searchEverywhere.openResult", surfaceButton)
			a.closeEverywhere(p)
			a.openEverywhereResult(p, result)
		})
		return
	}
	if v.list.Changed() {
		s.selected = max(v.list.Selected(), 0)
	}
	if s.failed {
		ui.Row().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(i18n.Shared(language, "search.failed")).Color(a.theme.Danger)
			a.everywhereRetry(p, language)
		})
		return
	}
	if s.cursor != nil && !s.loading && !s.running {
		// A wheel scroll paints without an event pass, which drops c.After, so the next page is
		// asked for through the window's queue.
		if _, last := v.list.Visible(); last >= len(s.matches)-everywherePrefetch {
			a.post(func(a *App) { a.runEverywhere(p, true) })
		}
	}
}

// everywhereRowIcon is the icon of a match's row. A type or symbol that a language server
// reported draws the icon of the SymbolKind the host kept for it; a file or text match, a match
// Core listed, and a symbol whose kind has no icon draw the icon of the match's file.
func (a *App) everywhereRowIcon(p *project, result core.WorkspaceSearchMatch) gfx.Icon {
	if result.Kind == everywherePluginMatchKind {
		if item, ok := p.everywherePlugins.rowItems[everywherePluginMatchKey(result)]; ok {
			if icon, found := pluginview.HostIcon(item.ProviderIcon); found {
				return icon
			}
		}
		return icons.Search
	}
	if result.Kind == "type" || result.Kind == "symbol" {
		if symbolKind, added := p.everywhereSymbols.lspKinds[everywhereMatchOf(result)]; added {
			if icon, ok := fileicons.ForSymbolKind(symbolKind, a.colors.Dark); ok {
				return icon
			}
		}
	}
	return fileicons.ForFile(path.Base(result.Path), a.colors.Dark)
}

// everywhereRow declares one match: the name, with Core's matched fragments marked
// on the selected row, the line of a type or symbol, the folder, and the module.
// A content match shows its line with the matches marked, above the file and line.
func (a *App) everywhereRow(p *project, result core.WorkspaceSearchMatch, selected bool) {
	if result.Kind == everywherePluginMatchKind {
		if item, ok := p.everywherePlugins.rowItems[everywherePluginMatchKey(result)]; ok {
			ui.Icon(a.everywhereRowIcon(p, result)).Size(16, 16).Color(a.colors.Subtle).Shrink(0)
			if item.Item.Badge != "" {
				ui.Row().Background(a.colors.Hover).Radius(4).PadSides(1, 5, 1, 5).Shrink(0).Children(func() {
					ui.Text(item.Item.Badge).FontSize(10).Weight(gfx.WeightMedium).Color(a.colors.Subtle)
				})
			}
			var ranges []core.SearchNameRange
			if selected {
				ranges = result.NameMatchRanges
			}
			ui.Row().Shrink(0).Children(func() { a.highlightedText(item.Item.Title, ranges, a.colors.Text, 13) })
			if sub := everywherePluginRowSubtitle(item); sub != "" {
				ui.Text(sub).Grow(1).Shrink(1).MinWidth(0).FontSize(12).Color(a.colors.Subtle).Ellipsis()
			}
			return
		}
	}
	name := path.Base(result.Path)
	ui.Icon(a.everywhereRowIcon(p, result)).Size(16, 16).Color(a.colors.Subtle).Shrink(0)
	folder := path.Dir(result.Path)
	if folder == "." {
		folder = ""
	}
	if result.Kind == "content" {
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
			// With the line asked for, Core gives the matches in the preview it cut.
			a.highlightedText(result.Preview, result.PreviewRanges, a.colors.Text, 13)
			location := name
			if result.Line != nil {
				location += ":" + strconv.Itoa(*result.Line)
			}
			if folder != "" {
				location += "  " + folder
			}
			ui.Text(location).FontSize(11).Color(a.colors.Subtle).Ellipsis()
		})
		return
	}
	label := name
	if result.SymbolName != nil && *result.SymbolName != "" {
		label = *result.SymbolName
	}
	var ranges []core.SearchNameRange
	if selected {
		ranges = result.NameMatchRanges
	}
	ui.Row().Shrink(0).Children(func() { a.highlightedText(label, ranges, a.colors.Text, 13) })
	if result.Kind != "file" && result.Line != nil {
		ui.Text(":" + strconv.Itoa(*result.Line)).FontSize(11).Color(a.colors.Subtle).Shrink(0)
	}
	if result.Kind != "file" {
		folder = result.Path
	}
	ui.Text(folder).Grow(1).Shrink(1).MinWidth(0).FontSize(13).Color(a.colors.Subtle).Ellipsis()
	if module := a.moduleName(p, result.Path); module != "" {
		ui.Text(module).FontSize(13).Color(a.colors.Subtle).Shrink(0)
	}
}

// highlightedText declares text as runs, the ranges Core marked (UTF-16 units) on
// the match color. Ranges that overlap, run backwards or leave the text are skipped.
func (a *App) highlightedText(text string, ranges []core.SearchNameRange, color gfx.Color, size float32) {
	spans := utf16Spans(text, ranges)
	declare := func(part string, marked bool) {
		if part == "" {
			return
		}
		t := ui.Text(part).FontSize(size).Color(color)
		if marked {
			t.Background(a.colors.Warning.WithAlpha(0.35))
		}
	}
	ui.Row().Shrink(1).MinWidth(0).Children(func() {
		cursor := 0
		for _, span := range spans {
			declare(text[cursor:span[0]], false)
			declare(text[span[0]:span[1]], true)
			cursor = span[1]
		}
		declare(text[cursor:], false)
	})
}

// utf16Spans turns ranges in UTF-16 code units into byte ranges of text, in order,
// dropping the ones that overlap an earlier range or do not fit.
func utf16Spans(text string, ranges []core.SearchNameRange) [][2]int {
	if len(ranges) == 0 {
		return nil
	}
	// offsets[u] is the byte offset of UTF-16 unit u, or -1 inside a surrogate pair.
	offsets := make([]int, 0, len(text)+1)
	for i, r := range text {
		offsets = append(offsets, i)
		if r >= 0x10000 {
			offsets = append(offsets, -1)
		}
	}
	offsets = append(offsets, len(text))
	var spans [][2]int
	last := 0
	for _, r := range ranges {
		start, end := r.Start, r.Start+r.Length
		if r.Length <= 0 || start < 0 || end >= len(offsets) || offsets[start] < 0 || offsets[end] < 0 || offsets[start] < last {
			continue
		}
		spans = append(spans, [2]int{offsets[start], offsets[end]})
		last = offsets[end]
	}
	return spans
}

// searchResultMenu is the context menu of a search result, in Search Everywhere and in
// Replace in Files results: open it, show it in the file manager, or copy its path. The actions
// are recorded under surface; leave, when set, runs before the result opens.
func (a *App) searchResultMenu(target ui.Box, p *project, result core.WorkspaceSearchMatch, language i18n.Language, surface string, leave func()) {
	full, ok := everywhereResultPath(p, result)
	if !ok {
		return
	}
	ui.ContextMenu(target, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(language, "desktop.files.open")).Clicked() {
			ui.After(func() {
				a.performed(surface+".openResult", surfaceContextMenu)
				if leave != nil {
					leave()
				}
				a.openEverywhereResult(p, result)
			})
		}
		// The placeholder path of a remote workspace's file is nothing the file manager can show.
		if p.remote == nil && menu.Item(revealLabel(language)).Clicked() {
			ui.After(func() {
				a.performed(surface+".reveal", surfaceContextMenu)
				a.revealPath(full)
			})
		}
		menu.Separator()
		a.copyPathMenu(menu, full, true, surface)
	})
}

// everywhereRetry asks again after a failure: the page that failed when results
// are already listed, the whole query otherwise.
func (a *App) everywhereRetry(p *project, language i18n.Language) {
	ui.Key("everywhereRetry")
	if !ui.Button(i18n.Shared(language, "desktop.everywhere.retry")).Outline().Disabled(p.everywhere.running).Clicked() {
		return
	}
	a.performed("workspace.searchEverywhere.retry", surfaceButton)
	ui.After(func() {
		s := &p.everywhere
		if len(s.matches) > 0 && s.cursor != nil {
			s.failed = false
			a.runEverywhere(p, true)
		} else {
			// A changed identity makes the next declaration search again.
			s.query, s.scope = "", -1
		}
		a.focusEverywhere(p)
	})
}

// everywhereResultPath is the absolute path of a result inside the project.
func everywhereResultPath(p *project, result core.WorkspaceSearchMatch) (string, bool) {
	relative := filepath.FromSlash(result.Path)
	if relative == "" || filepath.IsAbs(relative) {
		return "", false
	}
	full := filepath.Join(p.root, relative)
	if _, inside := projectRelative(p.root, full); !inside {
		return "", false
	}
	return full, true
}

// everywhereKey moves the selection with the arrows, opens it with Enter and moves
// between the tabs with Tab and Shift-Tab while the keyboard is in the query field.
// A plain key typed in a text field is the field's, so the page cannot declare
// these as shortcuts.
func (a *App) everywhereKey(p *project, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Target != everywhereQueryID {
		return gfx.EventResult{}
	}
	if input := a.root.TextInput(app.TextInputContext{ID: everywhereQueryID}); input != nil && input.Editor != nil {
		if _, composing := input.Editor.Composition(); composing {
			return gfx.EventResult{}
		}
		// NavigationKeys bypasses native editing even for modified arrows.
		if event.Modifiers != 0 && (event.Key == gfx.KeyUp || event.Key == gfx.KeyDown) {
			base := event.Modifiers &^ gfx.ModifierShift
			primary := primaryModifier()
			if base != 0 && base != primary && !(primary == gfx.ModifierMeta && base == gfx.ModifierAlt) {
				return gfx.EventResult{}
			}
			target := 0
			if event.Key == gfx.KeyDown {
				target = input.Editor.RuneCount()
			}
			input.Editor.MoveTo(target, event.Modifiers&gfx.ModifierShift != 0)
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	v := &a.everywhereView
	if !p.everywhereActionsOnly() && event.Key == gfx.KeyTab && (event.Modifiers == 0 || event.Modifiers == gfx.ModifierShift) {
		step := 1
		if event.Modifiers == gfx.ModifierShift {
			step = -1
		}
		a.cycleEverywhereScope(p, step)
		a.performed("workspace.searchEverywhere.scope", surfaceShortcut)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	if p.everywhereActionsOnly() || a.effectiveEverywhereScope() == everywhereScopeActions {
		switch event.Key {
		case gfx.KeyUp:
			v.actionSelected = max(0, v.actionSelected-1)
		case gfx.KeyDown:
			v.actionSelected = min(max(0, v.actionCount-1), v.actionSelected+1)
		case gfx.KeyEnter:
			a.runSelectedAction()
		default:
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	s := &p.everywhere
	switch event.Key {
	case gfx.KeyUp:
		s.selected = max(0, s.selected-1)
	case gfx.KeyDown:
		s.selected = min(max(0, len(s.matches)-1), s.selected+1)
	case gfx.KeyEnter:
		if s.selected >= 0 && s.selected < len(s.matches) {
			result := s.matches[s.selected]
			a.performed("workspace.searchEverywhere.openResult", surfaceShortcut)
			a.closeEverywhere(p)
			a.openEverywhereResult(p, result)
		}
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
