package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/toolchain"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// structureView is an independent, project-scoped dialog. Its sidebar belongs
// to this window, not to the last page or search in Settings.
func (w *window) structureView() {
	s := w.structure
	language := w.marketLanguage()
	ui.PopupLayer(1)
	escape := ui.ID()
	canvas := ui.Canvas()
	canvas.SetEscapeTarget(escape)
	applying := s.saving >= 0 || w.apply.active()
	modal := false
	if s.selected >= 0 {
		p := s.entries[s.selected].form
		modal = p.confirmOpen || p.sources != nil && p.sources.chooser.open
	}
	if !modal && !applying {
		if canvas.Clicked(escape) || ui.Shortcut(ui.Primary, "w") {
			w.cancel()
		}
		if canvas.Focused().IsZero() && !s.busy() && !w.toolchains.busy() && ui.Shortcut(0, "enter") {
			w.applyStructure(true)
		}
	}
	ui.Column().Fill().Children(func() {
		w.title()
		ui.Row().FillWidth().Grow(1).Shrink(1).MinHeight(0).Children(func() {
			w.structureSidebar(language)
			ui.Column().Width(1).FillHeight().Shrink(0).Background(w.pal.line)
			ui.Column().Grow(1).MinWidth(0).FillHeight().Pad(18).Gap(12).Children(func() {
				if s.selected < 0 {
					w.structureSDKPage(language)
					return
				}
				w.structureSourcePage(language)
			})
		})
		ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
		w.structureFooter(language, applying)
	})
	w.toolDownloadModal()
	w.toolchains.declare()
	s.declare()
}

func (w *window) structureSidebar(language i18n.Language) {
	s := w.structure
	heading := func(title string) {
		ui.Row().FillWidth().Height(32).PadX(10).Items(ui.Center).Children(func() {
			ui.Text(title).Color(w.pal.muted).FontSize(12).Weight(gfx.WeightSemibold).Ellipsis()
		})
	}
	row := func(at int, label string, dirty bool) {
		ui.KeyInt(at)
		b := ui.ButtonBase(label).FillWidth().PadX(22).Height(29).Radius(5).Gap(8).Items(ui.Center).Hover(ui.Look{}.Background(w.pal.hover))
		if at == s.selected {
			b.Background(w.pal.selection)
		}
		if b.Clicked() {
			w.selectStructure(at)
		}
		b.Children(func() {
			ui.Text(label).FontSize(13).Color(w.pal.text).Shrink(1).Ellipsis()
			ui.Spacer()
			if dirty {
				dot(6, w.pal.accent)
			}
		})
	}
	ui.Scroll().Width(210).Shrink(0).FillHeight().Scrollbars().Background(w.pal.sidebar).Pad(8).Children(func() {
		heading(i18n.Shared(language, "desktop.structure.projectSettings"))
		row(structureProject, i18n.Shared(language, "desktop.structure.project"), w.toolchains.drafts(scopeProject) > 0)
		for i, e := range s.entries {
			row(i, e.title, e.form != nil && e.form.sources != nil && len(e.form.sources.pending) > 0)
		}
		if !s.loaded {
			ui.Text(i18n.Shared(language, "native.loading")).PadX(10).FontSize(12).Color(w.pal.muted)
		}
		if s.failed != nil {
			ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.failed")).FontSize(12).Color(w.pal.danger)
			if w.button(buttonSmall, i18n.Shared(language, "desktop.pluginSettings.reload"), s.busy() || s.dirty() > 0) {
				s.refresh()
			}
		}
		if w.toolchains.scopes[scopeGlobal] != nil {
			ui.Row().Height(12)
			heading(i18n.Shared(language, "desktop.structure.platformSettings"))
			row(structureSDKs, i18n.Shared(language, "desktop.structure.sdks"), w.toolchains.drafts(scopeGlobal) > 0)
		}
	})
}

func (w *window) structureSourcePage(language i18n.Language) {
	s := w.structure
	e := &s.entries[s.selected]
	p := e.form
	ui.Row().FillWidth().Shrink(0).Gap(12).Items(ui.Center).Children(func() {
		ui.Text(e.title).FontSize(16).Weight(gfx.WeightSemibold).Color(w.pal.text).Shrink(1).Ellipsis()
		ui.Spacer()
		if p.running {
			ui.Text(i18n.Shared(language, "native.loading")).Color(w.pal.muted).FontSize(12)
		}
		if !p.running && (p.sources != nil || p.actionConfirmation == nil) {
			busy := s.saving >= 0 || w.apply.active() || p.sources != nil && p.sources.busy
			if w.button(buttonSmall, i18n.Shared(language, "desktop.pluginSettings.reload"), busy) {
				if p.sources == nil {
					p.act(e.action.ID, false)
				} else {
					p.sources.start(true)
				}
			}
		}
	})
	if p.sources != nil {
		w.sourceSettingsPanel(p.sources)
		return
	}
	if e.action.Description != "" {
		ui.Wrap(e.action.Description).FontSize(13).Color(w.pal.muted)
	}
	if p.failed != nil {
		ui.Wrap(i18n.Shared(language, "desktop.pluginSettings.failed")).FontSize(12).Color(w.pal.danger)
	}
	w.pluginSettingActions()
}

func (w *window) structureSDKPage(language i18n.Language) {
	t := w.toolchains
	scope := t.current()
	header := i18n.Shared(language, "desktop.structure.project")
	if w.structure.selected == structureSDKs {
		header = i18n.Shared(language, "desktop.structure.sdks")
	}
	ui.Row().FillWidth().Shrink(0).Items(ui.Center).Children(func() {
		ui.Text(header).FontSize(16).Weight(gfx.WeightSemibold).Color(w.pal.text)
		ui.Spacer()
		if scope != nil && w.button(buttonSmall, i18n.Shared(language, "desktop.pluginSettings.reload"), t.busy() || t.drafts(t.scope) > 0) {
			t.reload()
		}
	})
	if scope == nil {
		w.unavailablePage()
		return
	}
	t.ensureLoaded()
	w.toolchainsNotices(language, scope)
	if !scope.loaded {
		if scope.failed == nil {
			w.toolchainsEmpty(i18n.Shared(language, "desktop.toolchains.loading"))
		}
		return
	}
	if t.scope == scopeProject && t.noProject() {
		w.toolchainsEmpty(i18n.Shared(language, "desktop.toolchains.noProject"))
		return
	}
	ui.Scroll().FillWidth().Grow(1).MinHeight(0).Scrollbars().Gap(12).Children(func() {
		field := func(label, value string) {
			ui.Row().FillWidth().Gap(12).Items(ui.Center).Children(func() {
				ui.Text(label).Width(120).FontSize(13).Color(w.pal.muted).Ellipsis()
				ui.Text(value).FontSize(13).Color(w.pal.text).Shrink(1).Ellipsis()
			})
		}
		if t.scope == scopeProject {
			field(i18n.Shared(language, "desktop.structure.name"), t.projectName())
			field(i18n.Shared(language, "desktop.structure.location"), scope.snapshot.Root)
		}
		ui.Row().FillWidth().Height(1).Shrink(0).Background(w.pal.line)
		title := i18n.Shared(language, "desktop.structure.sdk")
		if t.scope == scopeGlobal {
			title = i18n.Shared(language, "desktop.buildSettings.optionsGlobal")
		}
		ui.Text(title).FontSize(13).Color(w.pal.text).Weight(gfx.WeightSemibold)
		found := false
		for i := range scope.snapshot.Tools {
			tool := &scope.snapshot.Tools[i]
			if tool.Category != "runtime" || tool.Audience == "plugin" || tool.ManagedOnly {
				continue
			}
			found = true
			ui.Key(tool.ID)
			w.structureSDK(language, scope, tool)
		}
		if !found {
			ui.Wrap(i18n.Shared(language, "desktop.structure.noSDKs")).FontSize(13).Color(w.pal.muted)
		}
	})
}

func (w *window) structureSDK(language i18n.Language, scope *toolchainScope, tool *toolchain.Tool) {
	t := w.toolchains
	name := toolchainName(tool)
	pick := scope.wanted(tool.ID)
	var choices []string
	labels := make(map[string]string)
	for _, option := range t.options(language, scope, tool) {
		if option.why != "" && option.home != pick {
			continue
		}
		label := strings.TrimSpace(option.version + "    " + option.home)
		if option.auto {
			label = toolchainAutoLabel(language, scope, tool)
		}
		choices = append(choices, option.home)
		labels[option.home] = label
	}
	if _, ok := labels[pick]; !ok {
		choices = append(choices, pick)
		labels[pick] = pick
	}
	ui.Column().FillWidth().MinWidth(0).Gap(4).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Text(name).FontSize(13).Color(w.pal.text).Width(120).Ellipsis()
			ui.Column().Grow(1).Shrink(1).MinWidth(0).Children(func() {
				if ui.Select(&pick, choices, func(id string) string { return labels[id] }).FillWidth().Label(name).
					Disabled(t.busy() || w.apply.active() || w.structure.saving >= 0).Changed() {
					scope.choose(tool.ID, pick)
				}
			})
		})
		ui.Column().FillWidth().MinWidth(0).PadLeft(132).Children(func() {
			result := toolchainNext(scope, tool)
			if result.ok {
				ui.Text(result.home).FontSize(12).Color(w.pal.muted).Ellipsis()
			} else {
				ui.Wrap(toolchainReasonLabel(language, result.reason)).FontSize(12).Color(w.pal.warning)
			}
			w.toolchainAddRow(language, scope, tool, nil)
		})
	})
}

func (w *window) structureFooter(language i18n.Language, applying bool) {
	s := w.structure
	count, targets := w.buildDrafts(language)
	for _, e := range s.entries {
		if p := e.form; p != nil && p.sources != nil && len(p.sources.pending) > 0 {
			count += len(p.sources.pending)
			targets = append(targets, e.title)
		}
	}
	busy := applying || s.busy() || w.toolchains.busy()
	ui.Row().FillWidth().Height(footerHeight).Shrink(0).Background(w.bp.surface).PadX(footerPad).Gap(8).Items(ui.Center).Children(func() {
		w.footerMessage(language, applying, count, targets)
		if w.button(buttonPlain, w.text.Settings.Cancel, applying) {
			w.cancel()
		}
		if w.button(buttonPlain, i18n.Shared(language, "desktop.buildSettings.apply"), busy || count == 0) {
			w.applyStructure(false)
		}
		if w.button(buttonPrimary, w.text.Settings.OK, busy) {
			w.applyStructure(true)
		}
	})
}
