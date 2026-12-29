package aiwindow

import (
	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// globalProvidersOverlays draws the Add/Edit custom provider modal, the Import from Agents
// modal, and the Remove confirmation modal when open.
func (w *window) globalProvidersOverlays() {
	g := &w.model.globalProviders
	if g.edit.open {
		ui.Part("globalProviderEdit")
		w.globalProviderModal()
	}
	if g.importDialog.open {
		ui.Part("globalProviderImport")
		w.globalProviderImportModal()
	}
	if g.confirmRemove.open {
		ui.Part("globalProviderConfirmRemove")
		w.globalProviderConfirmRemoveModal()
	}
}

func (w *window) globalProviderImportModal() {
	pal := &w.pal
	m := w.model
	d := &m.globalProviders.importDialog
	title := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importTitle")

	type importCandidate struct {
		agentKey  string
		agentName string
		provider  agents.ModelProvider
	}
	var candidates []importCandidate
	for _, agent := range m.providers.view.Agents {
		agentName := m.agentName(agent.Agent)
		if agentName == "" {
			agentName = agent.DisplayName
		}
		for _, p := range agent.Providers {
			if p.BuiltIn || !isValidGlobalEndpoint(p.BaseURL) {
				continue
			}
			candidates = append(candidates, importCandidate{
				agentKey:  agent.Agent,
				agentName: agentName,
				provider:  p,
			})
		}
	}

	open := true
	closed := ui.Modal(&open, title, ui.ModalSpec{Width: 520, NoClose: d.busy}, func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			if d.err != "" {
				ui.Wrap(w.failureText(d.err)).FontSize(12).Color(pal.red).FillWidth()
			}
			if len(candidates) == 0 {
				ui.Wrap(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importNone")).FontSize(12.5).Color(pal.muted).FillWidth()
				return
			}
			ui.Scroll().Scrollbars().FillWidth().MaxHeight(360).Children(func() {
				w.card().Children(func() {
					var keys rowkey.Keys
					for i, item := range candidates {
						if i > 0 {
							w.rule()
						}
						c := item
						key := c.agentKey + "/" + c.provider.ID
						already := d.imported[key]
						name := c.provider.Name
						if name == "" {
							name = c.provider.ID
						}
						ui.Key(keys.Next(key))
						ui.Row().FillWidth().PadSides(8, 12, 8, 12).Gap(10).Items(ui.Center).Children(func() {
							ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
								ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
									ui.Text(name).FontSize(12.5).Weight(gfx.WeightMedium).Color(pal.fg).Ellipsis().Shrink(1).MinWidth(0)
									w.tag(c.agentName, tagPlain)
								})
								ui.Text(c.provider.BaseURL).FontSize(11.5).Mono().Color(pal.muted).Ellipsis()
							})
							if already {
								w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importedBadge"), tagGreen)
							} else {
								ui.Part("import")
								if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importButton"), gfx.Icon{}, buttonAction, d.busy) {
									ui.After(func() { m.importAgentProvider(c.agentKey, c.provider) })
								}
							}
						})
					}
				})
			})
		})
	}, func() {
		ui.Part("close")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, d.busy) {
			ui.After(m.closeGlobalProviderImportDialog)
		}
	})
	if closed && !d.busy {
		ui.After(m.closeGlobalProviderImportDialog)
	}
}

func (w *window) globalProviderConfirmRemoveModal() {
	m := w.model
	d := &m.globalProviders.confirmRemove
	title := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.confirmRemoveTitle")
	ui.Modal(&d.open, title, ui.ModalSpec{Width: 420}, func() {
		ui.Wrap(i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.confirmRemoveText", map[string]string{
			"name": d.name,
		})).FontSize(12.5).LineHeight(18).Color(w.pal.fg2).FillWidth()
	}, func() {
		ui.Part("cancel")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.cancel"), gfx.Icon{}, buttonGhost, false) {
			ui.After(func() { d.open = false })
		}
		ui.Part("confirm")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.remove"), gfx.Icon{}, buttonDangerFill, false) {
			ui.After(m.confirmRemoveGlobalProvider)
		}
	})
}
