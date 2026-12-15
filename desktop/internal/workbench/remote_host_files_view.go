package workbench

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// remoteHostFilesRowHeight is the height of a row of the popup's list.
const remoteHostFilesRowHeight = 28

// remoteHostFilesPopup declares Open File on Host (remote_host_files.go) while it is open: it
// hangs from the top of the window as Search Everywhere does, and a press outside closes it.
func (a *App) remoteHostFilesPopup() {
	p := a.project
	if p == nil || p.remote == nil || !p.remote.hostFiles.open {
		return
	}
	f := &p.remote.hostFiles
	a.syncRemoteHostFiles(p)
	if f.focus {
		ui.Canvas().RequestFocus(remoteHostFilesQueryID)
		f.focus = false
	}
	language := a.language()
	bounds := ui.PageBounds()
	width := min(float32(640), max(0, bounds.Width-32))
	height := min(float32(420), max(120, bounds.Height-100)) - 16
	var anchor ui.Box
	ui.Part("remote-host-files-anchor")
	ui.Stack().Fill().Children(func() {
		anchor = ui.Row().Absolute().Left((bounds.Width - width) / 2).Top(84).Width(width).Height(1)
	})
	ui.Part("remote-host-files")
	closed := ui.Popover(anchor, &f.open, ui.PopoverSpec{
		Width: width, Offset: 1, Align: ui.Start, KeepOpenOnAnchor: true,
	}, func() {
		ui.Column().FillWidth().Height(height).Gap(8).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text(i18n.Shared(language, "desktop.remote.hostFile.title")).Bold().Shrink(0)
				ui.Text(p.remote.remoteLocation()).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis().Shrink(1).MinWidth(0)
			})
			field := ui.TextField(&f.query, i18n.Shared(language, "desktop.remote.hostFile.title"),
				i18n.Shared(language, "desktop.remote.hostFile.placeholder"), ui.WithID(remoteHostFilesQueryID)).Icon(icons.FolderOpen)
			// Claim the arrows before the text editor uses them to move the caret.
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Key == gfx.KeyUp || event.Key == gfx.KeyDown {
					return a.remoteHostFilesKey(p, event)
				}
				return gfx.EventResult{}
			})
			a.remoteHostFilesList(p)
			if text := remoteSkippedText(language, f.skipped); text != "" {
				ui.Text(text).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Ellipsis()
			}
			ui.Paragraph(i18n.Shared(language, "desktop.remote.hostFile.readOnlyNote"), 2).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
		})
	})
	if closed {
		p.closeRemoteHostFiles()
	}
}

// remoteHostFilesList declares the entries shown, or why there are none.
func (a *App) remoteHostFilesList(p *project) {
	f := &p.remote.hostFiles
	language := a.language()
	if f.loading || f.readErr != "" || len(f.rows) == 0 {
		text := i18n.Shared(language, "desktop.remote.hostFile.empty")
		color := a.colors.Subtle
		switch {
		case f.loading:
			text = i18n.Shared(language, "native.loading")
		case f.readErr != "":
			text, color = f.readErr, a.theme.Danger
		}
		ui.Part("remote-host-files-empty")
		ui.Column().FillWidth().Grow(1).MinHeight(0).Pad(12).Children(func() {
			ui.Paragraph(text, 3).FontSize(a.theme.Metrics.FontSizeS).Color(color)
		})
		return
	}
	f.list.Label = func(row int) string {
		if row < 0 || row >= len(f.rows) {
			return ""
		}
		return f.entries[f.rows[row]].name
	}
	// The list learns its row count when it is declared, so a selection made before is applied
	// on the next paint; only a selection that moved scrolls the list.
	if f.selected != f.list.Selected() {
		f.list.Select(f.selected)
	}
	if f.selected != f.scrolledTo {
		f.scrolledTo = f.selected
		f.list.ScrollIntoView(f.selected)
	}
	chosen := -1
	ui.Part("remote-host-files-rows")
	ui.List(&f.list, len(f.rows), func(row ui.ListRow) {
		entry := f.entries[f.rows[row.Index]]
		icon := icons.File
		if entry.folder {
			icon = icons.Folder
		}
		element := row.Element.FillWidth().Height(remoteHostFilesRowHeight).PadX(10).Gap(8).Items(ui.Center)
		if row.Index == f.selected {
			element = element.Background(a.colors.Selection)
		} else {
			element = element.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		element.Children(func() {
			ui.Icon(icon).Size(15, 15).Shrink(0).Color(a.colors.Subtle)
			name := entry.name
			if entry.folder {
				name += "/"
			}
			ui.Text(name).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
		})
		if row.Element.Clicked() {
			chosen = row.Index
		}
	}).Scrollbars().Label(i18n.Shared(language, "desktop.remote.hostFile.title")).FillWidth().Grow(1).MinHeight(0)
	if chosen >= 0 {
		f.selected = chosen
		ui.After(func() { a.chooseRemoteHostRow(p, chosen, surfaceButton) })
		return
	}
	if f.list.Changed() {
		f.selected = max(f.list.Selected(), 0)
	}
}

// remoteHostFilesKey moves the selection with the arrows, chooses with Enter and completes the
// selected name with Tab while the keyboard is in the popup's field. A plain key typed in a text
// field is the field's, so the popup cannot declare these as shortcuts.
func (a *App) remoteHostFilesKey(p *project, event gfx.KeyEvent) gfx.EventResult {
	if event.Release || event.Target != remoteHostFilesQueryID {
		return gfx.EventResult{}
	}
	if input := a.root.TextInput(app.TextInputContext{ID: remoteHostFilesQueryID}); input != nil && input.Editor != nil {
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
	if event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	f := &p.remote.hostFiles
	switch event.Key {
	case gfx.KeyUp:
		f.selected = max(0, f.selected-1)
	case gfx.KeyDown:
		f.selected = min(max(0, len(f.rows)-1), f.selected+1)
	case gfx.KeyTab:
		p.completeRemoteHostRow(f.selected)
	case gfx.KeyEnter:
		a.submitRemoteHostFiles(p, surfaceShortcut)
	case gfx.KeyEscape:
		p.closeRemoteHostFiles()
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}
