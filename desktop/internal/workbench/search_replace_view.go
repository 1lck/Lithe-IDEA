package workbench

import (
	"strconv"
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// searchReplaceID names the replace field so the toggle can move the keyboard to it.
var searchReplaceID = tree.ID(shellPage, "project-search-replace")

// searchReplaceToggle is the search bar button that shows the Replace row.
func (a *App) searchReplaceToggle(disabled bool) {
	v := &a.searchView
	t := a.text.Search
	tooltip := t.ReplaceToggle
	if disabled {
		tooltip = i18n.Shared(a.language(), "desktop.search.openFilesUnsupported")
	}
	ui.Key("replace-toggle")
	button := ui.Button(t.ReplaceToggle).Primary().Icon(icons.ArrowLeftRight).IconOnly().Disabled(disabled).Tooltip(tooltip)
	if !v.replaceOpen || disabled {
		button = button.Ghost()
	}
	if !disabled && button.Clicked() {
		v.replaceOpen = !v.replaceOpen
		if v.replaceOpen {
			ui.Canvas().RequestFocus(searchReplaceID)
		}
	}
}

// searchReplaceRow is the replacement field and its Replace All button, under the query.
func (a *App) searchReplaceRow(query searchQuery) {
	v, p := &a.searchView, a.project
	if !v.replaceOpen || p == nil || query.openFiles {
		return
	}
	t := a.text.Search
	ui.Key("replace-row")
	ui.Row().FillWidth().PadSides(0, 10, 6, 10).Items(ui.Center).Gap(6).Children(func() {
		busy := p.replace.loading || p.replace.applying
		ui.TextField(&v.replace, t.Replace, t.ReplacePlaceholder, ui.WithID(searchReplaceID)).Grow(1).MinWidth(0).Disabled(busy)
		disabled := strings.TrimSpace(query.text) == "" || busy
		ui.Key("replace-all")
		if ui.Button(t.ReplaceAll).Primary().Small().Disabled(disabled).Clicked() {
			replacement := v.replace.Text()
			ui.After(func() { a.previewProjectReplace(p, query, replacement) })
		}
	})
}

// drawProjectReplace declares the Replace in Files preview: every file that changes
// with a box to leave it out, its changed lines on demand, and the confirmation.
func (a *App) drawProjectReplace(p *project) {
	r := &p.replace
	if p == nil || !r.open {
		return
	}
	t := a.text.Search
	open := true
	files, occurrences := r.replaceCounts()
	description := ""
	if !r.loading && r.failure == "" {
		description = t.ReplaceSummary(strconv.Itoa(occurrences), strconv.Itoa(files))
	}
	closed := ui.Modal(&open, t.PreviewTitle, ui.ModalSpec{Width: 620, Description: description, NoClose: r.applying}, func() {
		ui.Part("replace-preview")
		ui.Column().FillWidth().Gap(4).Children(func() {
			switch {
			case r.loading:
				ui.Text(t.Previewing).Muted()
			case r.failure != "":
				ui.Paragraph(r.failure, 4).Color(a.theme.Danger)
			case len(r.files) == 0:
				ui.Text(t.NoReplacements).Muted()
			default:
				ui.Part("replace-files")
				ui.Scroll().Scrollbars().FillWidth().MaxHeight(360).Children(func() {
					for i := range r.files {
						ui.KeyInt(i)
						a.replacePreviewFile(p, i)
					}
				})
			}
		})
	}, func() {
		if ui.Button(t.Cancel).Outline().Disabled(r.applying).Clicked() {
			ui.After(func() { a.closeProjectReplace(p) })
		}
		if ui.Button(t.ReplaceAll).Primary().Disabled(r.loading || r.applying || files == 0).Clicked() {
			ui.After(func() { a.applyProjectReplace(p) })
		}
	})
	if closed && !r.applying {
		ui.After(func() { a.closeProjectReplace(p) })
	}
}

// replacePreviewFile is one file of the preview: a box that keeps it in the
// replacement, its path and count, and its changed lines when expanded.
func (a *App) replacePreviewFile(p *project, index int) {
	r := &p.replace
	file := &r.files[index]
	path := file.Path
	count := 0
	for _, match := range file.Matches {
		count += match.OccurrenceCount
	}
	ui.Column().FillWidth().Gap(2).Children(func() {
		ui.Part("file")
		fileRow := ui.Row().FillWidth().Items(ui.Center).Gap(6).
			HitWith(ui.ID(), i18n.Shared(a.language(), "desktop.search.replaceFile"), gfx.HitOptions{Value: path, SkipFocus: true})
		fileRow.Children(func() {
			ui.Key("include")
			ui.Checkbox(&r.include[index], path).Disabled(r.applying)
			ui.Spacer()
			ui.Text(strconv.Itoa(count)).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
			label := i18n.Shared(a.language(), "desktop.search.expandFile")
			if r.expanded[path] {
				label = i18n.Shared(a.language(), "desktop.search.collapseFile")
			}
			ui.Key("expand")
			if ui.Button(label).Ghost().Small().Clicked() {
				r.expanded[path] = !r.expanded[path]
			}
		})
		// The file opens at its first changed line, as the earlier client's preview rows did;
		// the preview is modal, so opening the file closes it first.
		result := core.WorkspaceSearchMatch{Path: path}
		if len(file.Matches) > 0 {
			line := file.Matches[0].Line
			result.Line = &line
		}
		if !r.applying {
			a.searchResultMenu(fileRow, p, result, a.language(), "workspace.replace", func() { a.closeProjectReplace(p) })
		}
		if !r.expanded[path] {
			return
		}
		for i, match := range file.Matches {
			if i >= 50 {
				break
			}
			ui.KeyInt(i)
			ui.Column().FillWidth().PadX(22).Children(func() {
				line := strconv.Itoa(match.Line) + "  "
				ui.Text(line + "- " + match.Before).Mono().FontSize(11.5).Color(a.theme.Danger).Ellipsis()
				ui.Text(line + "+ " + match.After).Mono().FontSize(11.5).Color(a.theme.Success).Ellipsis()
			})
		}
	})
}
