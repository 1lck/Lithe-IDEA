package settingswindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// ideAPIPage is the IDE Connection page: one project's connection, its two grants and the
// client configuration to copy. Grants stay fixed while the connection is on.
func (w *window) ideAPIPage() {
	loader := w.ctrl.opts.IDEAPI
	st := loader.State()
	text := &w.text.IDEAPI
	p := &w.pal
	w.pageScroll(pageIDEAPI, func() {
		ui.Wrap(text.Intro).FontSize(12).Color(p.muted)
		w.card(text.Project, "", func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				if !st.HasProject {
					ui.Wrap(text.NoProject).FontSize(12).Color(p.muted)
					return
				}
				if st.HelperMissing {
					ui.Wrap(text.HelperMissing).FontSize(12).Color(p.muted)
				}
				status := text.StatusDisabled
				if st.Enabled {
					status = text.StatusEnabled
				}
				ui.Text(status).FontSize(12).Weight(gfx.WeightSemibold).Color(p.muted)
				// Each switch writes the click into its copy only once Changed is read.
				configure := st.Configure
				ui.Key("configure")
				if ui.Switch(&configure, text.AllowConfigure).Disabled(st.Enabled).Changed() {
					ui.After(func() { loader.Allow(configure, st.Execute) })
				}
				ui.Wrap(text.AllowConfigureHelp).FontSize(12).Color(p.muted)
				execute := st.Execute
				ui.Key("execute")
				if ui.Switch(&execute, text.AllowExecute).Disabled(st.Enabled).Changed() {
					ui.After(func() { loader.Allow(st.Configure, execute) })
				}
				ui.Wrap(text.AllowExecuteHelp).FontSize(12).Color(p.muted)
				ui.Wrap(text.GrantsFixed).FontSize(12).Color(p.muted)
				ui.Row().Gap(8).Children(func() {
					ui.Key("enable")
					if st.Enabled {
						ui.Key("disable")
						if ui.Button(text.Disable).Outline().Clicked() {
							ui.After(func() { loader.Disable() })
						}
					} else if ui.Button(text.Enable).Primary().Disabled(st.HelperMissing).Clicked() {
						ui.After(func() { loader.Enable(st.Configure, st.Execute) })
					}
					ui.Key("copy")
					if ui.Button(text.CopyConfiguration).Outline().Disabled(!st.Enabled).Clicked() {
						ui.After(func() { loader.CopyConfiguration() })
					}
				})
				if st.Error != "" {
					ui.Wrap(i18n.IDEAPIFailed(w.marketLanguage(), st.Error)).FontSize(12).Color(p.muted)
				}
			})
		})
	})
}
