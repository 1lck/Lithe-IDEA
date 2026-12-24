package settingswindow

import (
	"strings"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/vivaui/viva/ui"
)

// agentsPage is the Agents page under AI: one switch per plugin that asks to read the session
// files its agents' CLIs write. Lithe reads none of them until the user turns a switch on, and
// turning it off drops what Lithe cached from them. A separate switch lets the MCP clients of
// an IDE connection search the sessions the user allowed.
func (w *window) agentsPage() {
	loader := w.ctrl.opts.Agents
	st := loader.State()
	lang := w.marketLanguage()
	p := &w.pal
	w.pageScroll(pageAgents, func() {
		ui.Wrap(i18n.Shared(lang, "desktop.agents.settings.intro")).FontSize(12).Color(p.muted)
		w.card(i18n.Shared(lang, "desktop.agents.settings.readSessions"), i18n.Shared(lang, "desktop.agents.settings.readSessionsHelp"), func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				switch {
				case !st.Loaded:
					ui.Text(i18n.Shared(lang, "desktop.agents.history.loading")).FontSize(12).Color(p.muted)
					return
				case len(st.Plugins) == 0:
					ui.Wrap(i18n.Shared(lang, "desktop.agents.settings.noPlugins")).FontSize(12).Color(p.muted)
					return
				}
				for _, plugin := range st.Plugins {
					ui.Key(plugin.PluginID)
					w.agentSessionPlugin(lang, loader, plugin)
				}
			})
		})
		if st.Loaded && len(st.Plugins) > 0 {
			w.card(i18n.Shared(lang, "desktop.agents.settings.mcpSearch"), i18n.Shared(lang, "desktop.agents.settings.mcpSearchHelp"), func() {
				// The switch writes the click into allowed only once Changed is read.
				allowed := st.MCPSearch
				ui.Key("mcpSearch")
				if ui.Switch(&allowed, i18n.Shared(lang, "desktop.agents.settings.mcpSearchSwitch")).Changed() {
					ui.After(func() { loader.SetMCPSearch(allowed) })
				}
			})
		}
		stored := w.storedWorkbenchPreferences()
		stored.AgentAlertsMode, stored.AgentIdleMinutes = st.AlertsMode, st.IdleMinutes
		if prefs, ok := w.resolveWorkbenchPreferences(stored); ok {
			w.card(i18n.Shared(lang, "desktop.agents.settings.alertsTitle"), i18n.Shared(lang, "desktop.agents.settings.alertsHelp"), func() {
				mode := prefs.AgentAlertsMode.Value
				modes := []string{AgentAlertsPanelOnly, AgentAlertsIndicators, AgentAlertsToast}
				modeLabel := func(m string) string {
					switch m {
					case AgentAlertsPanelOnly:
						return i18n.Shared(lang, "desktop.agents.settings.alertsPanel")
					case AgentAlertsToast:
						return i18n.Shared(lang, "desktop.agents.settings.alertsToast")
					default:
						return i18n.Shared(lang, "desktop.agents.settings.alertsIndicators")
					}
				}
				label := i18n.Shared(lang, "desktop.agents.settings.alertsLabel")
				w.settingsRow(label, "", func() {
					ui.Part("alerts-mode")
					if ui.Select(&mode, modes, modeLabel).Grow(1).MaxWidth(240).Label(label).Changed() {
						// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
						loader.SetAlertsMode(mode)
					}
				})
			})
			w.card(i18n.Shared(lang, "desktop.agents.settings.idleTitle"), i18n.Shared(lang, "desktop.agents.settings.idleHelp"), func() {
				minutes := prefs.AgentIdleMinutes.Value
				minutesLabel := func(choice string) string {
					switch choice {
					case AgentIdleNever:
						return i18n.Shared(lang, "desktop.agents.settings.idleNever")
					case prefs.AgentIdleMinutes.Default:
						return i18n.SharedFormat(lang, "desktop.agents.settings.idleMinutesDefault", map[string]string{"minutes": choice})
					default:
						return i18n.SharedFormat(lang, "desktop.agents.settings.idleMinutes", map[string]string{"minutes": choice})
					}
				}
				label := i18n.Shared(lang, "desktop.agents.settings.idleLabel")
				w.settingsRow(label, "", func() {
					ui.Part("idle-minutes")
					if ui.Select(&minutes, agentIdleChoices, minutesLabel).Grow(1).MaxWidth(240).Label(label).Changed() {
						// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
						loader.SetIdleMinutes(minutes)
					}
				})
			})
		}
		w.card(i18n.Shared(lang, "desktop.agents.settings.versionsTitle"), i18n.Shared(lang, "desktop.agents.settings.versionsHelp"), func() {
			// The switch writes the click into on only once Changed is read.
			on := st.VersionCheck
			ui.Key("versionCheck")
			if ui.Switch(&on, i18n.Shared(lang, "desktop.agents.settings.versionsSwitch")).Changed() {
				ui.After(func() { loader.SetVersionCheck(on) })
			}
		})
		w.card(i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageTitle"), i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageHelp"), func() {
			storageMode := NormalizeProviderKeyStorage(st.ProviderKeyStorage)
			storageModes := []string{ProviderKeyStorageFile, ProviderKeyStorageKeychain}
			storageLabel := func(m string) string {
				if m == ProviderKeyStorageKeychain {
					return i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageKeychain")
				}
				return i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageFile")
			}
			label := i18n.Shared(lang, "desktop.agents.settings.providerKeyStorageLabel")
			w.settingsRow(label, "", func() {
				ui.Part("provider-key-storage")
				if ui.Select(&storageMode, storageModes, storageLabel).Grow(1).MaxWidth(280).Label(label).Changed() {
					// Call directly because keyboard Select commits fire Changed() outside the pointer event pass.
					loader.SetProviderKeyStorage(storageMode)
				}
			})
		})
		if st.Error != "" {
			ui.Wrap(i18n.SharedFormat(lang, "desktop.agents.settings.failed", map[string]string{"reason": st.Error})).FontSize(12).Color(p.muted)
		}
	})
}

// agentSessionPlugin is one plugin's switch, its agents and, behind ⓘ, the directories it
// would read.
func (w *window) agentSessionPlugin(lang i18n.Language, loader AgentSessionsLoader, plugin AgentSessionPlugin) {
	p := &w.pal
	ui.Column().FillWidth().Gap(2).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			// The switch writes the click into allowed only once Changed is read.
			allowed := plugin.Allowed
			ui.Key("allow")
			if ui.Switch(&allowed, plugin.Name).Changed() {
				id := plugin.PluginID
				ui.After(func() { loader.SetAllowed(id, allowed) })
			}
			if len(plugin.Roots) > 0 {
				w.infoButton(i18n.SharedFormat(lang, "desktop.agents.settings.roots", map[string]string{"roots": strings.Join(plugin.Roots, "\n")}))
			}
		})
		if len(plugin.Agents) > 0 {
			ui.Text(strings.Join(plugin.Agents, ", ")).FontSize(11).Color(p.muted).Ellipsis()
		}
	})
}
