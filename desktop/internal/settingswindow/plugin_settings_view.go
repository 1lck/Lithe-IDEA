package settingswindow

import (
	"errors"
	"strconv"

	"github.com/1lck/Lithe-IDEA/desktop/internal/configfile"
	"github.com/1lck/Lithe-IDEA/desktop/internal/core"
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/pluginbackend"
	"github.com/1lck/Lithe-IDEA/desktop/internal/uistyle"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// scopeChoices are the two scopes a plugin's settings are edited in: global, then project.
var (
	scopeChoices               = []int{0, 1}
	openPluginSettingFiles     = app.OpenFiles
	openPluginSettingDirectory = app.OpenDirectory
)

// scopeLabel is the words of scope.
func (w *window) scopeLabel(scope int) string {
	if scope == 1 {
		return i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.project")
	}
	return i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.global")
}

// pluginSettingsPanel is the form of the plugin id: the toolbar that reloads or saves it,
// what the last request said, the scope and then Core's rows in Core's order. The drafts
// live in the form, so the panel can come and go without losing them. ruled draws a line
// above the toolbar, which parts the form from what its parent shows above it; a page that
// opens on the form leaves it out.
//
// The panel has no scroll of its own: its header, the plugin's region and all of its rows
// are declared whole and scroll with the page its parent scrolls. Core caps a page at
// MAX_SETTINGS settings and MAX_SETTING_ACTIONS actions, so the rows of one form are a short
// form, which the project's scrolling rules let a view declare without virtualizing it. A
// scroll of the panel's own would take only the height a tall region leaves it, scroll inside
// that height once the page is at its end, and cut its first rows off under the region.
func (w *window) pluginSettingsPanel(id string, ruled bool) {
	if !w.selectPluginForm(id) {
		ui.Wrap(i18n.Shared(w.marketLanguage(), "desktop.pluginSettings.draftLimit")).Color(w.pal.danger)
		return
	}
	p := w.pluginSettings
	if p.pageKey != w.dynamicPage {
		p.pageKey = w.dynamicPage
		p.layoutRows()
	}
	if p.loader == nil {
		return
	}
	language := w.marketLanguage()
	if p.id != id {
		p.language = language
		p.load(id)
	}
	p.follow(language)
	if p.sources != nil {
		w.sourceSettingsPanel(p.sources)
		return
	}
	page := w.dynamic.selected(w.dynamicPage)
	compiler := page != nil && page.Kind == "compiler"
	// A view that owns all its values has no host draft to save. Tool pickers on
	// contributed pages still need the host's global/project scope switch.
	state := &p.editor.Snapshot.State
	noRows := p.loaded && len(state.Rows) == 0 && len(p.layout) == 0
	standalone := noRows && len(state.Actions) == 0 && w.pluginRegionOf(p).ViewFunction() != "" &&
		(w.region == nil || !w.region.hasTools)
	regionOnly := standalone || (noRows && w.dynamicPage == "")
	ui.Column().FillWidth().Grow(1).Gap(10).Children(func() {
		if !compiler && !standalone {
			if ruled {
				ui.Row().FillWidth().Height(1).Background(w.pal.line)
			}
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Text(i18n.Shared(language, "desktop.pluginSettings.title")).FontSize(14).Weight(gfx.WeightSemibold).Color(w.pal.text)
				if regionOnly {
					return
				}
				ui.Spacer()
				reloadLabel := i18n.Shared(language, "desktop.pluginSettings.reload")
				if p.hasDraft() {
					reloadLabel = i18n.Shared(language, "desktop.pluginSettings.discardReload")
				}
				if ui.Button(reloadLabel).Outline().Disabled(p.running).Clicked() {
					p.load(id)
				}
				if ui.Button(i18n.Shared(language, "desktop.pluginSettings.save")).Primary().Disabled(p.running || p.stale || !p.loaded || !p.hasDraft()).Clicked() {
					p.save()
				}
			})
		}
		if p.stale {
			ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.sourceChanged")).Color(w.pal.danger)
		}
		if p.failed != nil {
			message := i18n.Shared(language, "desktop.pluginSettings.failed")
			var rejection *core.MarketplaceRejection
			if errors.As(p.failed, &rejection) {
				switch rejection.Code {
				case "plugin.settings.invalidEdit":
					message = i18n.Shared(language, "desktop.pluginSettings.invalidEdit")
				case "plugin.settings.invalidDocument":
					message = i18n.Shared(language, "desktop.pluginSettings.invalidDocument")
				case "plugin.settings.ownerChanged":
					message = i18n.Shared(language, "desktop.pluginSettings.conflict")
				}
			}
			if errors.Is(p.failed, pluginbackend.ErrNoSession) {
				message = i18n.Shared(language, "desktop.pluginSettings.actionProviderUnavailable")
			}
			if errors.Is(p.failed, configfile.ErrConflict) {
				message = i18n.Shared(language, "desktop.pluginSettings.conflict")
			}
			ui.Wrap(message).FontSize(12).Color(w.pal.danger)
			var unavailable *pluginbackend.SessionUnavailableError
			if errors.As(p.failed, &unavailable) && unavailable.Detail != "" {
				ui.Wrap(unavailable.Detail).FontSize(12).Color(w.pal.danger)
			}
		}
		if p.running {
			ui.Text(i18n.Shared(language, "native.loading")).FontSize(12).Color(w.pal.muted)
		}
		if w.ctrl.opts.PluginRuntime != nil {
			runtime := w.ctrl.opts.PluginRuntime(id)
			if runtime.RestartRequired || runtime.Restarting {
				ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.restartRequired")).FontSize(12).Color(w.pal.muted)
				if w.ctrl.opts.RestartPlugin != nil && ui.Button(i18n.Shared(language, "desktop.pluginSettings.restart")).Primary().Disabled((!runtime.Running && !runtime.Failed) || runtime.Restarting || p.running || !p.loaded || runtime.Version != p.editor.Snapshot.State.Metadata.Version).Clicked() {
					scope := "global"
					if p.scope == 1 {
						scope = "project"
					}
					w.ctrl.opts.RestartPlugin(id, p.editor.Snapshot.State.Metadata.Version, scope, p.editor.Snapshot.Workspace())
				}
			}
		}
		if p.saved {
			ui.Text(i18n.Shared(language, "desktop.pluginSettings.saved")).FontSize(12).Color(w.pal.muted)
		}
		if p.editor.Snapshot.State.PluginID != id || (!p.loaded && len(p.controls[p.scope]) == 0) {
			return
		}
		if compiler {
			w.pluginSettingActions()
			w.pluginRegion(p, true)
			for _, item := range p.layout {
				if item.action {
					w.pluginSettingActionRow(item.row)
				}
			}
			return
		}
		if regionOnly {
			w.pluginRegion(p, false)
			if w.region == nil {
				ui.Text(i18n.Shared(language, "desktop.pluginSettings.empty")).FontSize(12).Color(w.pal.muted)
			}
			return
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			scopeLabel := i18n.Shared(language, "desktop.pluginSettings.scope")
			if p.running || p.hasDraft() {
				// A scope change would drop the draft of the other scope's rows. Use a
				// separate identity and value copy so any open popup closes immediately.
				shown := p.scope
				ui.Part("scope-disabled")
				ui.Select(&shown, scopeChoices, w.scopeLabel).Width(180).Label(scopeLabel).Disabled(true)
			} else {
				ui.Part("scope")
				if ui.Select(&p.scope, scopeChoices, w.scopeLabel).Width(180).Label(scopeLabel).Changed() {
					p.saved = false
					p.failed = nil
				}
			}
			w.infoButton(i18n.Shared(language, "desktop.pluginSettings.scopeHelp"))
		})
		source := p.editor.Snapshot.GlobalPath()
		if p.scope == 1 {
			source = p.editor.Snapshot.ProjectPath()
		}
		if source == "" {
			ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.openProject")).FontSize(12).Color(w.pal.muted)
		} else {
			if remote := p.editor.Snapshot.ProjectConnectionName(); p.scope == 1 && remote != "" {
				label := i18n.SharedFormat(language, "desktop.pluginSettings.remoteConnection", map[string]string{"name": remote})
				ui.Wrap(label).FontSize(11).Color(w.pal.muted)
			}
			ui.Wrap(source).FontSize(11).Color(w.pal.muted)
		}
		w.pluginSettingActions()
		// The plugin's region sits between the header and its declared rows, which stay.
		w.pluginRegion(p, source != "")
		if len(p.layout) == 0 {
			if w.region == nil {
				ui.Text(i18n.Shared(language, "desktop.pluginSettings.empty")).FontSize(12).Color(w.pal.muted)
			}
			return
		}
		// Core's section references are walked in Core's order, without sorting or
		// regrouping them. The rows hold their own vertical padding, so they sit in a
		// column of their own rather than taking the gap the panel parts its header with.
		ui.Part("rows")
		ui.Column().FillWidth().Shrink(0).Children(func() {
			for index := range p.layout {
				ui.KeyInt(index)
				w.pluginSettingsFormRow(p.layout[index], source != "")
			}
		})
	})
}

// pluginSettingsFormRow declares one row of the form: a section title, a setting or an
// action.
func (w *window) pluginSettingsFormRow(item pluginSettingLayout, hasSource bool) {
	switch {
	case item.action:
		w.pluginSettingActionRow(item.row)
	case item.row < 0:
		ui.Row().FillWidth().Shrink(0).Height(28).Items(ui.Center).Children(func() {
			ui.Text(item.title).FontSize(13).Weight(gfx.WeightSemibold).Color(w.pal.text)
		})
	default:
		w.pluginSettingRow(item.row, hasSource)
	}
}

// pluginSettingRow declares one setting on one line: its title on the leading side, and on
// the trailing side the control for its kind and Reset, so the controls of a page line up
// down its trailing edge. A text, path or list takes most of the line, and moves under the
// title where the pane is too narrow for both. What is known about the value, and the
// options of a multiple choice, follow under the line. Whatever the user does with the
// control changes the draft only.
func (w *window) pluginSettingRow(index int, hasSource bool) {
	p := w.pluginSettings
	language := w.marketLanguage()
	row := &p.editor.Snapshot.State.Rows[index]
	declaration := &row.Declaration
	editor := p.editor.Snapshot.State.Editors.Global[index]
	if p.scope == 1 {
		editor = p.editor.Snapshot.State.Editors.Project[index]
	}
	control := &p.controls[p.scope][index]
	disabled := p.running || !p.loaded || !editor.Editable || !hasSource
	text := declaration.Kind != "boolean" && declaration.Kind != "enum" && declaration.Kind != "multiSelect"
	uistyle.SettingsRow().Children(func() {
		// The title starts the line, and the value with its buttons ends it. A value typed in
		// or chosen from a list shares the line with the title two to three, and moves under
		// it, buttons and all, when the pane has no room for both at their minimum widths; a
		// switch leaves the title the rest of the line.
		uistyle.SettingsLine().Children(func() {
			uistyle.SettingsTitle().Children(func() {
				ui.Text(declaration.Title).FontSize(12).Weight(gfx.WeightSemibold).Color(w.pal.text).Shrink(1).MinWidth(0).Ellipsis()
				if declaration.Description != "" {
					w.infoButton(declaration.Description)
				}
			})
			ui.Part("value")
			value := ui.Row().Shrink(0).Justify(ui.End).Items(ui.Center).Gap(8)
			switch declaration.Kind {
			case "enum":
				value = value.Basis(0).Grow(3).MinWidth(220)
			case "boolean", "multiSelect":
			default:
				value = value.Basis(0).Grow(3).MinWidth(260)
			}
			value.Children(func() {
				switch declaration.Kind {
				case "boolean":
					// The title on the line names the switch, so the switch carries the title
					// for assistive technology only and shows no caption of its own.
					if ui.Switch(&control.input.On, "").Label(declaration.Title).Disabled(disabled).Changed() {
						control.reset = false
					}
				case "enum":
					labels := declaration.Options
					label := func(option int) string { return labels[option].Title }
					if disabled {
						// Render under a separate identity and value copy so an open popup closes
						// immediately on transition and cannot mutate the draft.
						shown := control.input.Selected
						ui.Part("enum-disabled")
						ui.Select(&shown, control.options, label).Grow(1).MinWidth(120).MaxWidth(230).Label(declaration.Title).Disabled(true)
					} else {
						ui.Part("enum")
						if ui.Select(&control.input.Selected, control.options, label).Grow(1).MinWidth(120).MaxWidth(230).Label(declaration.Title).Changed() {
							control.reset = false
						}
					}
				case "multiSelect":
					// Its options are listed under the line.
				default:
					before := control.text
					ui.TextField(&control.text, declaration.Title, declaration.Placeholder).ReadOnly(disabled).Grow(1).MinWidth(0).Height(30)
					if control.text != before {
						w.inv.Invalidate()
					}
					if declaration.Kind == "file" || declaration.Kind == "directory" {
						if ui.Button(i18n.Shared(language, "desktop.pluginSettings.browse")).Outline().Small().Shrink(0).Disabled(disabled).Clicked() && !disabled {
							// The native picker blocks, so it runs after the paint.
							ui.After(func() { w.pickPluginSettingPath(index) })
						}
					}
				}
				if ui.Button(i18n.Shared(language, "desktop.pluginSettings.reset")).Outline().Small().Shrink(0).Disabled(disabled).Clicked() && !disabled {
					control.apply(editor.ResetInput)
					control.reset = true
				}
			})
		})
		if text && control.text != control.input.Text {
			control.reset = false
		}
		if declaration.Kind == "multiSelect" {
			for i, option := range declaration.Options {
				ui.Key(option.Value)
				ui.Row().Height(26).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					if ui.Checkbox(&control.input.Checks[i], option.Title).Disabled(disabled).Changed() {
						control.reset = false
					}
				})
			}
		}
		if declaration.Kind == "integer" && declaration.Minimum != nil && declaration.Maximum != nil {
			ui.Text(i18n.SharedFormat(language, "desktop.pluginSettings.range", map[string]string{"minimum": strconv.FormatInt(*declaration.Minimum, 10), "maximum": strconv.FormatInt(*declaration.Maximum, 10), "unit": declaration.Unit})).FontSize(11).Color(w.pal.muted).Ellipsis()
		}
		if editor.InvalidStored {
			ui.Text(i18n.Shared(language, "desktop.pluginSettings.invalidStored")).FontSize(11).Color(w.pal.danger)
		} else if !editor.Editable {
			ui.Text(i18n.Shared(language, "desktop.pluginSettings.globalOnly")).FontSize(11).Color(w.pal.muted)
		}
	})
}

func pluginSettingRowEditable(p *pluginSettingsForm, scope, index int) bool {
	if p == nil || p.running || !p.loaded || scope < 0 || scope >= len(p.controls) {
		return false
	}
	if index < 0 || index >= len(p.editor.Snapshot.State.Rows) || index >= len(p.controls[scope]) {
		return false
	}
	source := p.editor.Snapshot.GlobalPath()
	editors := p.editor.Snapshot.State.Editors.Global
	if scope == 1 {
		source = p.editor.Snapshot.ProjectPath()
		editors = p.editor.Snapshot.State.Editors.Project
	}
	if source == "" || index >= len(editors) {
		return false
	}
	return editors[index].Editable
}

func (w *window) pickPluginSettingPath(index int) {
	p := w.pluginSettings
	if p == nil {
		return
	}
	scope := p.scope
	if !pluginSettingRowEditable(p, scope, index) {
		return
	}
	pluginID := p.editor.Snapshot.State.PluginID
	declaration := p.editor.Snapshot.State.Rows[index].Declaration
	var path string
	var err error
	if declaration.Kind == "directory" {
		path, err = openPluginSettingDirectory(app.OpenDirectoryOptions{Title: declaration.Title})
	} else {
		var paths []string
		paths, err = openPluginSettingFiles(app.OpenFileOptions{Title: declaration.Title})
		if len(paths) > 0 {
			path = paths[0]
		}
	}
	// log-exempt: 用户取消：关闭原生文件选择器不修改草稿。
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	// Drop late picker results and errors once the form is replaced, switched, or disabled.
	if w.pluginSettings != p || p.scope != scope || p.editor.Snapshot.State.PluginID != pluginID || !pluginSettingRowEditable(p, scope, index) {
		return
	}
	if err != nil {
		p.failed = err
		if w.ctrl.opts.MarketplaceError != nil {
			w.ctrl.opts.MarketplaceError(err)
		}
		return
	}
	if path == "" {
		return
	}
	control := &p.controls[scope][index]
	control.text = path
	control.reset = false
	w.inv.Invalidate()
}
