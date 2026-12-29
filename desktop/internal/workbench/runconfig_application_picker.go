package workbench

import (
	"context"
	"strings"
	"time"

	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/listfield"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// One request and search per draft. Closing the draft cancels any outstanding
// server query. A result arriving after a new picker opened is ignored.
type applicationPicker struct {
	title, field, query string
	targets             []core.ApplicationTarget
	matches             []int
	list                ui.ListState
	selected            int
	cancel              context.CancelFunc
	loading, failed     bool
}

func (f *runConfigForm) closeApplicationPicker() {
	if picker := f.application; picker != nil && picker.cancel != nil {
		picker.cancel()
	}
	f.application = nil
}

func (a *App) openApplicationPicker(p *project, f *runConfigForm, title string, launcher core.ApplicationLauncher) {
	if launcher.Targets == nil || a.project != p || !f.ready() {
		return
	}
	f.closeApplicationPicker()
	target := &applicationPicker{title: title, field: launcher.Targets.Field, selected: -1, loading: true}
	f.application = target
	a.startApplicationLanguage(p, launcher)
	root, key, plugins := p.root, f.kind.runType, a.plugins
	target.cancel = a.background(p, 3*time.Minute, func(ctx context.Context) func(*App) {
		err := a.awaitApplication(ctx, p, key, launcher)
		var rows []core.ApplicationTarget
		if err == nil {
			rows, err = plugins.ApplicationTargets(ctx, root, key, launcher)
		}
		return func(a *App) {
			if !f.ready() || f.application != target {
				return
			}
			target.loading = false
			if err != nil {
				target.failed = true
				a.operationFailed("run_configuration_targets", err)
				return
			}
			target.targets = rows
			target.filter()
		}
	})
}

func (s *applicationPicker) filter() {
	query := strings.ToLower(strings.TrimSpace(s.query))
	s.matches = s.matches[:0]
	for i, row := range s.targets {
		if query == "" || strings.Contains(strings.ToLower(row.Title), query) || strings.Contains(strings.ToLower(row.Detail), query) {
			s.matches = append(s.matches, i)
		}
	}
	s.selected = -1
	if len(s.matches) > 0 {
		s.selected = 0
	}
	s.list.Select(s.selected)
	s.list.ScrollTo(0, ui.ListStart)
}

func (f *runConfigForm) applyApplicationTarget(picker *applicationPicker, index int) bool {
	if !f.ready() || f.application != picker || index < 0 || index >= len(picker.matches) {
		return false
	}
	item := picker.targets[picker.matches[index]]
	if f.texts["field:"+picker.field] == nil || strings.TrimSpace(item.Values[picker.field]) == "" {
		return false
	}
	for _, field := range f.fields {
		key, ok := strings.CutPrefix(field.ID, "field:")
		if !ok || field.Kind != runFieldText || f.texts[field.ID] == nil {
			continue
		}
		if value, exists := item.Values[key]; exists {
			*f.texts[field.ID] = value
			delete(f.errors, field.ID)
		}
	}
	if name := f.texts["name"]; name != nil && strings.TrimSpace(*name) == "" {
		*name = item.Title
		delete(f.errors, "name")
	}
	f.closeApplicationPicker()
	return true
}

func (a *App) drawApplicationPicker(p *project) {
	d := &p.runConfigs.dialog
	draft := d.drafts[d.selected]
	if !d.open || draft == nil || draft.form == nil || draft.form.application == nil {
		return
	}
	f := draft.form
	s := f.application
	lang := a.language()
	confirm := func(index int) {
		if a.project == p && f.applyApplicationTarget(s, index) {
			a.runConfigFormEdited(p, f)
		}
	}
	open := true
	closed := ui.Modal(&open, s.title, ui.ModalSpec{Width: 600}, func() {
		ui.Part("application-picker")
		ui.Column().FillWidth().Gap(8).Children(func() {
			search := i18n.Shared(lang, "desktop.runConfig.filterTargets")
			field := ui.TextField(&s.query, search, search).FillWidth().AutoFocus().Icon(icons.Search)
			if s.query != "" {
				field = field.Action(icons.X, i18n.Shared(lang, "native.clearSearch"))
				if field.ActionClicked() {
					s.query = ""
					ui.Canvas().RequestFocusOnce(field.N().ID)
					s.filter()
				}
			}
			if field.Changed() {
				s.filter()
			}
			fieldID := field.N().ID
			field.OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if result, stop := listfield.Key(a.root.TextInput(app.TextInputContext{ID: fieldID}), event); stop {
					return result
				}
				n := len(s.matches)
				if n == 0 {
					return gfx.EventResult{}
				}
				switch event.Key {
				case gfx.KeyUp:
					s.selected = (s.selected + n - 1) % n
				case gfx.KeyDown:
					s.selected = (s.selected + 1) % n
				case gfx.KeyEnter:
					confirm(s.selected)
					return gfx.EventResult{Handled: true, Repaint: true}
				default:
					return gfx.EventResult{}
				}
				s.list.Select(s.selected)
				s.list.ScrollIntoView(s.selected)
				return gfx.EventResult{Handled: true, Repaint: true}
			})
			ui.Column().FillWidth().Height(292).Radius(5).Border(1, a.colors.Line).Background(a.colors.Panel).Clip().Children(func() {
				if len(s.matches) == 0 {
					message := i18n.Shared(lang, "native.noMatches")
					switch {
					case s.loading:
						message = i18n.Shared(lang, "desktop.runConfig.loadingTargets")
					case s.failed:
						message = i18n.Shared(lang, "desktop.runConfig.targetsFailed")
					case len(s.targets) == 0:
						message = i18n.Shared(lang, "desktop.runConfig.noTargets")
					}
					ui.Column().Fill().Center().Pad(12).Children(func() {
						ui.Paragraph(message, 3).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle)
					})
					return
				}
				a.drawApplicationTargets(s, confirm)
			})
		})
	}, func() {
		ui.Part("application-picker-footer")
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			ui.Spacer()
			if ui.Button(i18n.Shared(lang, "desktop.git.cancel")).Outline().Clicked() {
				open = false
			}
			if ui.Button(i18n.Shared(lang, "desktop.runConfig.ok")).Primary().Disabled(s.selected < 0).Clicked() {
				ui.After(func() { confirm(s.selected) })
			}
		})
	})
	if closed || !open {
		ui.After(func() {
			if f.application == s {
				f.closeApplicationPicker()
			}
		})
	}
}

func (a *App) drawApplicationTargets(s *applicationPicker, confirm func(int)) {
	s.list.Label = func(i int) string {
		if i < 0 || i >= len(s.matches) {
			return ""
		}
		return s.targets[s.matches[i]].Title
	}
	chosen, submitted := -1, -1
	ui.Part("targets")
	ui.List(&s.list, len(s.matches), func(row ui.ListRow) {
		item := s.targets[s.matches[row.Index]]
		box := row.Element.FillWidth().Height(33).Items(ui.Center).Gap(9).PadX(10)
		if row.Index == s.selected {
			box = box.Background(a.colors.Selection)
		} else {
			box = box.Hover(ui.Look{}.Background(a.colors.Hover))
		}
		box.Children(func() {
			ui.Icon(icons.FileCode).Size(16, 16).Shrink(0).Color(a.colors.Subtle)
			ui.Text(item.Title).Color(a.colors.Text).MinWidth(0).Shrink(1).Ellipsis()
			if item.Detail != "" {
				ui.Text(item.Detail).FontSize(a.theme.Metrics.FontSizeS).Color(a.colors.Subtle).Shrink(2).MinWidth(0).Ellipsis()
			}
		})
		if row.Element.DoubleClicked() {
			submitted = row.Index
		} else if row.Element.Clicked() {
			chosen = row.Index
		}
	}).Scrollbars().Label(s.title).Fill()
	if s.list.Changed() {
		chosen = s.list.Selected()
	}
	if i, ok := s.list.Submitted(); ok {
		submitted = i
	}
	if submitted >= 0 {
		ui.After(func() { confirm(submitted) })
	} else if chosen >= 0 && chosen < len(s.matches) {
		s.selected = chosen
		s.list.Select(chosen)
	}
}
