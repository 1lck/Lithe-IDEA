package workbench

import (
	"path/filepath"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	compareBranchDialogWidth = 440
	compareBranchListHeight  = 280
	compareBranchRowHeight   = 28
)

func (a *App) compareBranchPickerDescription(p *project) string {
	cp := &p.comparePicker
	repoName := filepath.Base(cp.root)
	if cp.rel == "" {
		return repoName
	}
	if p != nil && filepath.Clean(cp.root) != filepath.Clean(p.root) {
		return repoName + " · " + cp.rel
	}
	return cp.rel
}

func (a *App) drawCompareBranchPicker(p *project) {
	if p == nil || !p.comparePicker.open {
		return
	}
	if !a.compareBranchSessionValid(p) {
		ui.After(func() { p.comparePicker.close() })
		return
	}
	cp := &p.comparePicker
	lang := a.language()
	searchLabel := i18n.Shared(lang, "desktop.contextMenu.searchBranches")
	clearLabel := i18n.Shared(lang, "native.clearSearch")
	currentLabel := i18n.Shared(lang, "desktop.branch.current")
	title := i18n.Shared(lang, "desktop.files.compareBranch")
	description := a.compareBranchPickerDescription(p)
	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Description: description, Width: compareBranchDialogWidth}, func() {
		ui.Part("compare-branch-picker")
		ui.Column().FillWidth().Gap(8).Children(func() {
			ui.Part("search")
			field := ui.TextField(&cp.query, searchLabel, searchLabel).
				FillWidth().
				Icon(icons.Search).
				AutoFocus()
			if cp.query != "" {
				field = field.Action(icons.X, clearLabel)
				if field.ActionClicked() {
					cp.query = ""
					ui.Canvas().RequestFocusOnce(field.N().ID)
				}
			}
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				return a.compareBranchPickerKey(p, event)
			})
			cp.fieldID = field.N().ID
			a.syncCompareBranchSearch(p)

			ui.Part("panel")
			ui.Column().FillWidth().Height(compareBranchListHeight).Radius(6).Border(1, a.colors.Line).Background(a.colors.Panel).Clip().Children(func() {
				switch {
				case cp.failure != "":
					ui.Column().Fill().Center().Pad(12).Children(func() {
						ui.Paragraph(cp.failure, 4).FontSize(a.theme.Metrics.FontSizeS).Color(a.theme.Danger)
					})
				case cp.loading:
					ui.Column().Fill().Center().Pad(12).Children(func() {
						ui.Text(i18n.Shared(lang, "desktop.editorFind.loading")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
					})
				case len(cp.indices) == 0:
					ui.Column().Fill().Center().Pad(12).Children(func() {
						ui.Text(i18n.Shared(lang, "git.noMatchingBranches")).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
					})
				default:
					branches := cp.branches
					indices := cp.indices
					cp.list.Label = func(i int) string {
						if i < 0 || i >= len(indices) {
							return ""
						}
						return branches[indices[i]].ShortName
					}
					cp.list.Name = func(i int) string {
						if i < 0 || i >= len(indices) {
							return ""
						}
						ref := branches[indices[i]]
						if ref.IsCurrent {
							return ref.ShortName + ", " + currentLabel
						}
						return ref.ShortName
					}
					if cp.selected >= 0 && cp.selected < len(cp.indices) && cp.selected != cp.list.Selected() {
						cp.list.Select(cp.selected)
					}
					pick, confirm := -1, -1
					ui.Part("branches")
					ui.List(&cp.list, len(cp.indices), func(row ui.ListRow) {
						ref := cp.branches[cp.indices[row.Index]]
						selected := row.Index == cp.selected
						element := row.Element.FillWidth().Height(compareBranchRowHeight).Items(ui.Center).Gap(8).PadX(10)
						if selected {
							element = element.Background(a.colors.Selection)
						} else {
							element = element.Hover(ui.Look{}.Background(a.colors.Hover))
						}
						element.Children(func() {
							iconTint := a.colors.Subtle
							if ref.IsCurrent {
								iconTint = a.colors.Accent
							}
							ui.Icon(icons.GitBranch).Size(14, 14).Color(iconTint).Shrink(0)
							ui.Text(ref.ShortName).FontSize(13).Color(a.colors.Text).Ellipsis().Grow(1).Shrink(1).MinWidth(0)
							if ref.IsCurrent {
								ui.Part("current")
								ui.Row().Shrink(0).Items(ui.Center).PadX(6).PadY(1).Radius(4).Background(a.colors.Hover).Children(func() {
									ui.Text(currentLabel).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(0)
								})
							}
						})
						if row.Element.DoubleClicked() {
							confirm = row.Index
						} else if row.Element.Clicked() {
							pick = row.Index
						}
					}).Scrollbars().Label(i18n.Shared(lang, "git.branches")).Fill()
					if cp.list.Changed() && cp.list.Selected() >= 0 && cp.list.Selected() < len(cp.indices) {
						pick = cp.list.Selected()
					}
					if subRow, submitted := cp.list.Submitted(); submitted && subRow >= 0 && subRow < len(cp.indices) {
						confirm = subRow
					}
					if confirm >= 0 {
						chosen := confirm
						ui.After(func() {
							cp.selected = chosen
							cp.list.Select(chosen)
							a.confirmCompareBranchPicker(p)
						})
					} else if pick >= 0 && pick != cp.selected {
						chosen := pick
						ui.After(func() {
							cp.selected = chosen
							cp.list.Select(chosen)
						})
					}
				}
			})
		})
	}, func() {
		ui.Part("cancel")
		if ui.Button(i18n.Shared(lang, "desktop.gitReview.cancel")).Outline().Clicked() {
			open = false
		}
		ready := !cp.loading && cp.failure == "" && !p.log.comparing && cp.selected >= 0 && cp.selected < len(cp.indices)
		ui.Part("compare")
		if ui.Button(i18n.Shared(lang, "desktop.contextMenu.compareBranchAction")).Primary().Disabled(!ready).Clicked() {
			ui.After(func() { a.confirmCompareBranchPicker(p) })
		}
	})
	if closed || !open {
		ui.After(func() { p.comparePicker.close() })
	}
}
