package aiwindow

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/1lck/Lithe-IDEA/desktop/internal/i18n"
	"github.com/1lck/Lithe-IDEA/desktop/internal/icons"
	"github.com/1lck/Lithe-IDEA/desktop/internal/rowkey"
	"github.com/1lck/Lithe-IDEA/desktop/module/agent-manager/internal/agents"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

// globalProvidersPage renders Lithe's global custom AI provider list: active providers,
// read-only logged-in agent subscription rows and a collapsible fold of disabled providers. The
// search and the actions that add or import providers are globalProvidersToolbar's, over the page.
func (w *window) globalProvidersPage() {
	m := w.model
	g := &m.globalProviders
	w.intro(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.intro"))
	if g.err != "" {
		ui.Part("error")
		w.errorBanner(g.err, m.loadGlobalProviders)
	}
	if g.notice != "" {
		ui.Part("notice")
		w.noticeBanner(g.notice, func() { g.notice = "" })
	}
	if !g.answered {
		if g.loading {
			w.skeleton(3, providerRowHeight)
		}
		return
	}

	query := strings.ToLower(strings.TrimSpace(g.query))
	var active, disabled []agents.GlobalProvider
	for _, p := range g.providers {
		if query != "" && !globalProviderMatches(p, query) {
			continue
		}
		if p.IsEnabled() {
			active = append(active, p)
		} else {
			disabled = append(disabled, p)
		}
	}
	subscriptions := m.subscriptionRows(query)

	if len(active) == 0 && len(disabled) == 0 && len(subscriptions) == 0 {
		if query != "" {
			ui.Part("noMatch")
			w.empty(
				i18n.Shared(w.lang, "desktop.aiWindow.providers.noMatch"),
				i18n.SharedFormat(w.lang, "desktop.aiWindow.providers.noMatchText", map[string]string{"query": strings.TrimSpace(g.query)}),
				nil,
			)
		} else {
			ui.Part("empty")
			w.empty(
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.empty"),
				i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.emptyText"),
				func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Part("add")
						if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addCustom"), icons.Plus, buttonPrimary, false) {
							ui.After(m.openNewGlobalProvider)
						}
						ui.Part("import")
						if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importAction"), icons.CloudDownload, buttonAction, false) {
							ui.After(m.openGlobalProviderImportDialog)
						}
					})
				},
			)
		}
		return
	}

	if len(active) > 0 || len(subscriptions) > 0 {
		ui.Part("activeCard")
		w.card().Children(func() {
			var keys rowkey.Keys
			first := true
			for _, provider := range active {
				if !first {
					w.rule()
				}
				first = false
				p := provider
				ui.Key(keys.Next("p:" + p.ID))
				w.globalProviderRow(p, false)
			}
			for _, sub := range subscriptions {
				if !first {
					w.rule()
				}
				first = false
				s := sub
				ui.Key(keys.Next("s:" + s.agentKey))
				w.subscriptionProviderRow(s)
			}
		})
	}

	if len(disabled) > 0 {
		ui.Part("disabledFold")
		w.globalProvidersDisabledFold(disabled)
	}
}

// headShown says the page has a head: once the list is read, unless there is nothing to search or
// mask, where the empty page has the buttons that add and import a provider.
func (g *globalProvidersModel) headShown(m *Model) bool {
	return g.answered && (len(g.providers) > 0 || strings.TrimSpace(g.query) != "" || len(m.subscriptionRows("")) > 0)
}

// globalProvidersToolbar is the head of the page: the search, the switch that masks accounts and
// the buttons that import and add a provider. It stays in place while the list scrolls under it, so
// adding a provider takes no scrolling however long the list is.
func (w *window) globalProvidersToolbar() {
	m := w.model
	ui.Row().FillWidth().Height(28).Shrink(0).Gap(10).Items(ui.Center).Children(func() {
		ui.Part("search")
		w.searchBox(&w.model.globalProviders.query, searchBoxSpec{
			label:    i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.search"),
			minWidth: filterSearchMin,
			maxWidth: filterSearchMax + 60,
		})
		ui.Spacer()
		ui.Part("mask")
		w.maskSwitch()
		ui.Part("import")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.importAction"), icons.CloudDownload, buttonAction, false) {
			ui.After(m.openGlobalProviderImportDialog)
		}
		ui.Part("addCustom")
		if w.textButton(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.addCustom"), icons.Plus, buttonPrimary, false) {
			ui.After(m.openNewGlobalProvider)
		}
	})
}

func (w *window) globalProvidersDisabledFold(disabled []agents.GlobalProvider) {
	p := &w.pal
	g := &w.model.globalProviders
	chevron := icons.ChevronRight
	if g.disabledOpen {
		chevron = icons.ChevronDown
	}
	label := i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.disabledFold", map[string]string{
		"count": strconv.Itoa(len(disabled)),
	})
	ui.Column().FillWidth().Gap(6).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Children(func() {
			ui.Part("head")
			btn := ui.ButtonBase(label).Height(26).PadX(4).Gap(6).Radius(6).Items(ui.Center).
				Hover(ui.Look{}.Background(p.pill)).Focus(w.focusRing())
			btn.Children(func() {
				ui.Text(label).FontSize(12).Weight(gfx.WeightMedium).Color(p.muted).Shrink(0)
				ui.Icon(chevron).Size(13, 13).Color(p.muted).Shrink(0)
			})
			if btn.Clicked() {
				ui.After(func() { g.disabledOpen = !g.disabledOpen })
			}
		})
		if g.disabledOpen {
			ui.Part("list")
			w.card().Children(func() {
				var keys rowkey.Keys
				for i, provider := range disabled {
					if i > 0 {
						w.rule()
					}
					pr := provider
					ui.Key(keys.Next("d:" + pr.ID))
					w.globalProviderRow(pr, true)
				}
			})
		}
	})
}

// globalProviderRow is a provider's row: a click on it opens its editor, a right click its menu, and
// its key and its switch act in place. The icons before the key are the agents that use it now.
func (w *window) globalProviderRow(provider agents.GlobalProvider, dimmed bool) {
	pal := &w.pal
	m := w.model
	g := &m.globalProviders
	busy := g.busy(provider.ID)
	nameColor := pal.fg
	if dimmed {
		nameColor = pal.muted
	}

	row := hoverRow(ui.Row().FillWidth().MinHeight(providerRowHeight).PadSides(5, 14, 5, 8).Gap(10).Items(ui.Center))
	row.Children(func() {
		ui.Part("open")
		label := i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.editNamed", map[string]string{"name": provider.Name})
		open := ui.ButtonBase(label).Grow(1).Shrink(1).MinWidth(0).PadSides(5, 6, 5, 6).Gap(10).Items(ui.Center).
			Radius(8).Disabled(busy).Hover(ui.Look{}.Background(pal.card2)).Focus(w.focusRing())
		open.Children(func() {
			ui.Part("icon")
			w.globalProviderBadge(provider, 28, dimmed)

			ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
				ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
					ui.Text(provider.Name).FontSize(13).Weight(gfx.WeightMedium).Color(nameColor).Ellipsis().Shrink(1).MinWidth(0)
					if dimmed {
						w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.disabledBadge"), tagFaint)
					}
				})
				subtitle := hostOfURL(provider.BaseURL)
				if len(provider.Models) > 0 {
					modelsText := i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.modelsCount", map[string]string{
						"count": strconv.Itoa(len(provider.Models)),
					})
					subtitle = subtitle + " · " + modelsText // i18n-exempt: format: host separator before translated model count
				}
				ui.Text(subtitle).FontSize(11.5).Color(pal.muted).Ellipsis()
			})
		})
		if open.Clicked() {
			id := provider.ID
			ui.After(func() { m.openEditGlobalProvider(id) })
		}
		// The button takes the pointer over most of the row, so it carries the menu too.
		w.globalProviderMenu(open, provider, busy)

		ui.Part("users")
		w.globalProviderUsers(provider)

		ui.Part("keyStatus")
		w.globalProviderRowKeyStatus(provider, dimmed, busy)

		on := provider.IsEnabled()
		ui.Part("switch")
		if w.toggle(&on, provider.Name, busy) {
			id := provider.ID
			want := on
			ui.After(func() { m.toggleGlobalProviderEnabled(id, want) })
		}

		ui.Part("edit")
		if w.iconButton(icons.ChevronRight, i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.editProvider"), busy) {
			id := provider.ID
			ui.After(func() { m.openEditGlobalProvider(id) })
		}
	})
	w.globalProviderMenu(row, provider, busy)
}

// globalProviderMenu is the menu a right click on a provider's row opens. Removing asks first, as
// the editor's own button does, and a provider that is switched off has it too.
func (w *window) globalProviderMenu(target ui.Box, provider agents.GlobalProvider, busy bool) {
	m := w.model
	id, name := provider.ID, provider.Name
	ui.ContextMenu(target, func(menu *ui.MenuItems) {
		if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.editProvider")).Icon(icons.Pencil).Disabled(busy).Clicked() {
			ui.After(func() { m.openEditGlobalProvider(id) })
		}
		menu.Separator()
		if menu.Item(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.remove")).Icon(icons.Trash2).Disabled(busy).Clicked() {
			ui.After(func() { m.askRemoveGlobalProvider(id, name) })
		}
	})
}

// globalProviderAgents are the agents whose CLI uses the global provider of id now, in the catalog's
// order.
func (m *Model) globalProviderAgents(id string) []Agent {
	var using []Agent
	for _, agent := range m.agents() {
		for _, owner := range m.providers.view.Agents {
			if owner.Agent == agent.Key && currentGlobalID(owner, m.globalProviders.providers) == id {
				using = append(using, agent)
				break
			}
		}
	}
	return using
}

// globalProviderUsers shows the agents that use provider now as their icons, each named by its
// tooltip.
func (w *window) globalProviderUsers(provider agents.GlobalProvider) {
	using := w.model.globalProviderAgents(provider.ID)
	ui.Row().Shrink(0).Gap(4).Items(ui.Center).Children(func() {
		for _, agent := range using {
			tip := i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.usedBy", map[string]string{"agent": w.agentName(agent.Key)})
			ui.Key(agent.Key)
			ui.Row().Size(20, 20).Shrink(0).Center().Hit(ui.ID(), tip).Tooltip(tip).Children(func() {
				w.agentIcon(agent.Key, 15)
			})
		}
	})
}

func (w *window) globalProviderRowKeyStatus(provider agents.GlobalProvider, dimmed, busy bool) {
	pal := &w.pal
	m := w.model
	g := &m.globalProviders
	dotColor := pal.green
	if dimmed || len(provider.Accounts) == 0 {
		dotColor = pal.faint
	}

	activeID := provider.ActiveAccount
	if activeID == "" && len(provider.Accounts) > 0 {
		activeID = provider.Accounts[0].ID
	}
	fullKey := provider.ID + "/" + activeID
	revealed := g.revealedRowKey == fullKey && g.revealedRowSecret != ""

	var text string
	key := revealed
	switch {
	case len(provider.Accounts) == 0:
		text = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.noKey")
	case len(provider.Accounts) > 1 && !revealed:
		text = i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.keysCount", map[string]string{
			"count": strconv.Itoa(len(provider.Accounts)),
		})
	case revealed:
		text = g.revealedRowSecret
	default:
		text, key = g.keyMasks[fullKey], true
		if text == "" {
			key = false
			text = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.noKey")
		}
	}

	ui.Row().Shrink(0).Gap(5).Items(ui.Center).Children(func() {
		ui.Row().Size(6, 6).Radius(3).Background(dotColor).Shrink(0)
		if len(provider.Accounts) == 0 {
			ui.Text(text).FontSize(11.5).Color(pal.faint).Shrink(0)
			return
		}
		pid, aid := provider.ID, activeID
		btn := ui.ButtonBase(text).Height(22).PadX(6).Radius(6).Shrink(0).Items(ui.Center).
			Disabled(busy).Hover(ui.Look{}.Background(pal.pill)).Focus(w.focusRing()).
			Tooltip(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.showKey"))
		if busy {
			btn = btn.Opacity(0.5)
		}
		btn.Children(func() {
			maxW := float32(150)
			if revealed {
				maxW = 280
			}
			t := ui.Text(text).FontSize(11.5).Color(pal.muted).Ellipsis().MaxWidth(maxW)
			// Only a key is in the fixed-width type; how many keys there are is a sentence.
			if key {
				t.Mono()
			}
		})
		if btn.Clicked() {
			ui.After(func() { m.revealGlobalRowKey(pid, aid) })
		}
		if revealed {
			ui.Part("copy")
			tip := i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.copyKey")
			if g.copiedKey == fullKey {
				tip = i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.copied")
			}
			if w.iconButton(icons.Copy, tip, busy) {
				secret := g.revealedRowSecret
				ui.After(func() { m.copyGlobalKey(pid, aid, secret) })
			}
		}
	})
}

// subscriptionRow is an agent logged in to a subscription: its key, name and account, and the
// windows of its latest allowance, the 5-hour and weekly ones of most plans, as Core read them with
// the Providers page's requests.
type subscriptionRow struct {
	agentKey  string
	agentName string
	account   string
	windows   []agents.RateWindow
}

// latestWindows are the windows of the newest allowance an agent reported among limits, nil when
// it reported none.
func latestWindows(limits []agents.RateSnapshot, agentKey string) []agents.RateWindow {
	var latest *agents.RateSnapshot
	for i := range limits {
		snapshot := &limits[i]
		if snapshot.PluginID+"/"+snapshot.AgentID != agentKey {
			continue
		}
		if latest == nil || snapshot.AtMs > latest.AtMs {
			latest = snapshot
		}
	}
	if latest == nil {
		return nil
	}
	return latest.Windows
}

func (m *Model) subscriptionRows(query string) []subscriptionRow {
	var out []subscriptionRow
	for _, agent := range m.providers.view.Agents {
		if agent.Account == nil || strings.TrimSpace(agent.Account.Label) == "" {
			continue
		}
		name := m.agentName(agent.Agent)
		if name == "" {
			name = agent.DisplayName
		}
		label := agent.Account.Label
		if m.maskAccounts {
			label = maskAccount(label)
		}
		if query != "" {
			hay := strings.ToLower(name + " " + agent.Account.Label)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		out = append(out, subscriptionRow{
			agentKey:  agent.Agent,
			agentName: name,
			account:   label,
			windows:   latestWindows(m.providers.byProvider.limits, agent.Agent),
		})
	}
	return out
}

func (w *window) subscriptionProviderRow(sub subscriptionRow) {
	pal := &w.pal
	ui.Row().FillWidth().MinHeight(providerRowHeight).PadSides(10, 14, 10, 14).Gap(10).Items(ui.Center).Children(func() {
		w.agentIcon(sub.agentKey, 28)
		ui.Column().Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(sub.agentName).FontSize(13).Weight(gfx.WeightMedium).Color(pal.fg).Ellipsis().Shrink(1).MinWidth(0)
				w.tag(i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.subscriptionBadge"), tagPlain)
			})
			subtitle := i18n.SharedFormat(w.lang, "desktop.aiWindow.globalProviders.subscriptionSubtitle", map[string]string{
				"account": sub.account,
				"agent":   sub.agentName,
			})
			ui.Text(subtitle).FontSize(11.5).Color(pal.muted).Ellipsis()
		})
		if len(sub.windows) > 0 {
			ui.Part("allowance")
			w.subscriptionAllowance(sub.windows)
		}
		ui.Row().Size(6, 6).Radius(3).Background(pal.green).Shrink(0)
	})
}

// subscriptionAllowanceBar is the width of the bar of one allowance window on a subscription row.
const subscriptionAllowanceBar = 44

// subscriptionAllowance is a subscription's allowance on its row, one compact item per window as
// the agent reports them: the window's name, a bar and the share used, colored as the Usage page's
// allowance cards are. The tooltip says when the window resets.
func (w *window) subscriptionAllowance(windows []agents.RateWindow) {
	pal := &w.pal
	now := w.model.now()
	ui.Row().Gap(14).Items(ui.Center).Shrink(0).Children(func() {
		for i, window := range windows {
			used, tone, reset := w.windowShare(window, now)
			value := percent(used / 100)
			tip := ""
			switch {
			case reset:
				value = i18n.Shared(w.lang, "desktop.aiWindow.usage.windowReset")
				tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetAgo", map[string]string{"time": w.relativeTime(window.ResetsAtMs)})
			case window.ResetsAtMs > now.UnixMilli():
				tip = i18n.SharedFormat(w.lang, "desktop.aiWindow.usage.resetsIn", map[string]string{"time": w.span(time.UnixMilli(window.ResetsAtMs).Sub(now))})
			}
			ui.KeyInt(i)
			item := ui.Row().Gap(6).Items(ui.Center).Shrink(0)
			if tip != "" {
				item = item.Hit(ui.ID(), window.ID).Tooltip(tip)
			}
			item.Children(func() {
				ui.Text(w.windowName(window)).FontSize(11.5).Color(pal.muted).Shrink(0)
				ui.Row().Width(subscriptionAllowanceBar).Shrink(0).Children(func() {
					w.shareBar(used/100, tone, 4)
				})
				ui.Text(value).FontSize(11.5).Weight(gfx.WeightSemibold).Color(tone).Shrink(0)
			})
		}
	})
}

func (w *window) globalProviderBadge(provider agents.GlobalProvider, size float32, dimmed bool) {
	w.renderProviderIcon(provider.Name, provider.Icon, provider.IconPath, gfx.Icon{}, size, dimmed)
}

func (w *window) renderProviderIcon(name string, iconSpec *agents.GlobalIcon, iconPath string, pendingBitmap gfx.Icon, size float32, dimmed bool) {
	pal := &w.pal
	bg := pal.pill
	fg := pal.fg2
	if dimmed {
		fg = pal.faint
	}
	box := ui.Row().Size(size, size).Shrink(0).Radius(7).Background(bg).Center().Clip()
	box.Children(func() {
		if pendingBitmap.Bitmap != nil {
			ui.Icon(pendingBitmap).Size(size, size)
			return
		}
		if iconSpec != nil {
			switch iconSpec.Kind {
			case "file":
				if bmp, ok := w.model.globalProviders.cachedFileIcon(iconPath); ok {
					ui.Icon(bmp).Size(size, size)
					return
				}
			case "builtin":
				if ic, ok := builtinProviderIcon(iconSpec.Name); ok {
					ui.Icon(ic).Size(size*0.62, size*0.62).Color(fg)
					return
				}
			}
		}
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			r, _ := utf8.DecodeRuneInString(trimmed)
			ui.Text(strings.ToUpper(string(r))).FontSize(size * 0.45).Weight(gfx.WeightSemibold).Color(fg)
			return
		}
		ui.Icon(icons.Cpu).Size(size*0.62, size*0.62).Color(fg)
	})
}

func globalProviderMatches(p agents.GlobalProvider, query string) bool {
	if strings.Contains(strings.ToLower(p.Name), query) ||
		strings.Contains(strings.ToLower(p.ID), query) ||
		strings.Contains(strings.ToLower(p.BaseURL), query) {
		return true
	}
	for _, m := range p.Models {
		if strings.Contains(strings.ToLower(m.ID), query) || strings.Contains(strings.ToLower(m.Name), query) {
			return true
		}
	}
	return false
}

func (w *window) wireProtocolLabel(proto string) string {
	switch proto {
	case agents.WireProtocolResponses:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.responses")
	case agents.WireProtocolAnthropicMessages:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.anthropic")
	case agents.WireProtocolGeminiGenerateContent:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.gemini")
	default:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.chat")
	}
}

func (w *window) wireProtocolShortLabel(proto string) string {
	switch proto {
	case agents.WireProtocolResponses:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.shortResponses")
	case agents.WireProtocolAnthropicMessages:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.shortAnthropic")
	case agents.WireProtocolGeminiGenerateContent:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.shortGemini")
	default:
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.protocol.shortChat")
	}
}

func (w *window) globalProbeCategoryText(category string) string {
	switch category {
	case "unauthorized":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.unauthorized")
	case "notFound":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.notFound")
	case "rateLimited":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.rateLimited")
	case "requestRejected":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.requestRejected")
	case "serverError":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.serverError")
	case "redirected":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.redirected")
	case "invalidResponse":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.invalidResponse")
	case "responseTooLarge":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.responseTooLarge")
	case "timeout":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.timeout")
	case "dnsFailed":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.dnsFailed")
	case "connectFailed":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.connectFailed")
	case "tlsFailed":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.probe.tlsFailed")
	case "noKey":
		return i18n.Shared(w.lang, "desktop.aiWindow.globalProviders.noActiveKey")
	default:
		return w.failureText(category)
	}
}
